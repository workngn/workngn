package codex

import (
	"bufio"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"workbench/internal/runner/tool"
)

// The numbers of our requests. Codex repeats them in its answers.
const (
	hello = iota + 1
	signIn
	settingsThere
	companyLimits
	openThread
	startTurn
	steers // and all above
)

// language is how we talk to Codex. We ask one thing after the other, and the task is the last: before it, we
// know what Codex loaded, and nothing has cost anything.
type language struct {
	job work

	mu      sync.Mutex
	thread  string
	turn    string      // empty until the agent works
	waiting [][2]string // messages from before that, with their IDs
	steered int
}

func request(id int, method string, params any) []byte {
	text, _ := json.Marshal(table{"id": id, "method": method, "params": params}) // only texts and numbers, so it never fails
	return append(text, '\n')
}

func written(text string) []any { return []any{table{"type": "text", "text": text}} }

// DiscardStderr keeps Codex's private sign-in diagnostics off the ticket.
func (l *language) DiscardStderr() bool { return l.job.chatGPT }

// Task says hello. The task itself follows in Read.
func (l *language) Task(string) []byte {
	return request(hello, "initialize", table{
		"clientInfo": table{"name": "workbench_runner", "title": "Workbench", "version": "1"},
		// Only with this, Codex says which permission profile counts.
		"capabilities": table{"experimentalApi": true, "optOutNotificationMethods": []string{"item/agentMessage/delta", "item/reasoning/textDelta",
			"item/reasoning/summaryTextDelta", "item/commandExecution/outputDelta", "item/fileChange/outputDelta", "turn/diff/updated"}},
	})
}

// Message adds a text to the working turn. Before it begins, the text waits.
func (l *language) Message(id, text string) []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.turn == "" {
		l.waiting = append(l.waiting, [2]string{id, text})
		return nil
	}
	return l.steer(id, text)
}

func (l *language) steer(id, text string) []byte {
	l.steered++
	return request(steers+l.steered, "turn/steer", table{"threadId": l.thread, "expectedTurnId": l.turn, "clientUserMessageId": id, "input": written(text)})
}

// began sends what has waited.
func (l *language) began(turn string, to *tool.Working) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.turn = turn
	for _, one := range l.waiting {
		to.Send(l.steer(one[0], one[1]))
	}
	l.waiting = nil
}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	Params struct {
		AuthMode  string   `json:"authMode"`
		Thread    string   `json:"threadId"`
		In        string   `json:"turnId"`
		Item      item     `json:"item"`
		Turn      turn     `json:"turn"`
		Error     *problem `json:"error"`
		WillRetry bool     `json:"willRetry"`
		ToModel   string   `json:"toModel"`
		Summary   string   `json:"summary"`
		Usage     struct {
			Total *tokens `json:"total"`
			Last  *tokens `json:"last"`
		} `json:"tokenUsage"`
	} `json:"params"`
}

// A new notification may use names like "item" for unrelated data. Only
// ignore a type mismatch if the envelope is intact and we don't rely on it.
func otherNotice(line []byte) bool {
	var notice struct {
		Method string
		ID     json.RawMessage
		Params struct {
			Thread string `json:"threadId"`
		}
	}
	if json.Unmarshal(line, &notice) != nil || len(notice.ID) > 0 {
		return false
	}
	switch notice.Method {
	case "", "configWarning", "item/started", "item/completed", "model/rerouted",
		"thread/tokenUsage/updated", "error", "turn/started", "turn/completed":
		return false
	}
	return true
}

type turn struct {
	ID     string   `json:"id"`
	Status string   `json:"status"`
	Error  *problem `json:"error"`
}

type problem struct {
	Message string          `json:"message"`
	Info    json.RawMessage `json:"codexErrorInfo"` // a word, or an object
}

// opened is the answer to thread/start and thread/resume.
type opened struct {
	Thread struct {
		ID string `json:"id"`
	} `json:"thread"`
	Model        string          `json:"model"`
	Provider     string          `json:"modelProvider"`
	Folder       string          `json:"cwd"`
	Approval     json.RawMessage `json:"approvalPolicy"`
	Instructions []string        `json:"instructionSources"`
	Sandbox      struct {
		Type string `json:"type"`
	} `json:"sandbox"`
	Profile *struct {
		ID      string  `json:"id"`
		Extends *string `json:"extends"`
	} `json:"activePermissionProfile"`
	Level *string `json:"reasoningEffort"`
	Tier  *string `json:"serviceTier"` // how fast OpenAI answers, and for what price
}

func (o opened) check(job work) string {
	switch {
	case o.Folder != job.Copy:
		return "it works in another folder"
	case o.Profile == nil || o.Profile.ID != profile || o.Profile.Extends != nil:
		return "our permissions don't count"
	case o.Sandbox.Type == "dangerFullAccess" || o.Sandbox.Type == "externalSandbox":
		return "its sandbox is off"
	case string(o.Approval) != `"never"`:
		return "it would ask for more permissions"
	case o.Provider != "openai":
		return "it would ask another AI service"
	case len(o.Instructions) > 0:
		return "it loaded instructions that aren't ours"
	case !sessionID.MatchString(o.Thread.ID) || job.GoesOn && o.Thread.ID != job.Session:
		return "it has another session"
	case job.Model != "" && o.Model != job.Model:
		return "it chose the model " + tool.Short(o.Model)
	case job.Level != "" && (o.Level == nil || *o.Level != job.Level):
		return "it has another thinking level"
	case o.Tier != nil && *o.Tier != "default":
		return "it chose the service tier " + tool.Short(*o.Tier) + ", which can have another price"
	}
	return ""
}

// A sign-in is checked without asking for credentials or keeping account details.
func (m message) chatGPTAccount() bool {
	var got struct {
		Account  struct{ Type string } `json:"account"`
		Required bool                  `json:"requiresOpenaiAuth"`
	}
	return m.Error == nil && json.Unmarshal(m.Result, &got) == nil && got.Required && got.Account.Type == "chatgpt"
}

var agentVersion = regexp.MustCompile(`^[^/]*/(\d+\.\d+\.\d+)`)

// Read follows the messages until the program closes its output.
func (l *language) Read(from io.Reader, to *tool.Working) (seen tool.Seen) {
	job := l.job
	t := translator{job: job, hide: to.Hide}
	bill := bill{at: time.Now}
	lines := bufio.NewReaderSize(from, 64<<10)
	begun, skipped := false, 0
	ours := "" // the ID of our turn
	defer func() {
		if job.forgetKey() { // it promised to keep it in its memory
			seen.Wrong = "it wrote the API key to this computer's disk. The file is deleted"
		}
		seen.Did, seen.How = t.did, tool.Unknown
		if !begun {
			seen.How, seen.Spent = tool.Estimated, max(job.Spent, 0) // nobody asked the model yet
			seen.Tokens = &tool.Tokens{}
		} else if cost, known := bill.sum(); known && seen.Ended {
			seen.How, seen.Cost, seen.Spent = tool.Estimated, cost, cost
			if job.GoesOn {
				if seen.Spent += job.Spent; job.Spent < 0 {
					seen.Spent = -1
				}
			}
		} else {
			seen.Cost = cost
		}
		if begun && seen.Ended {
			seen.Tokens = bill.tokens()
		}
	}()
	// A managed sign-in can put account details in any diagnostic. Keep task
	// output, but explain protocol and provider failures in our own words.
	wrong := func(why string) {
		if job.chatGPT {
			why = "we couldn't verify its settings or response"
		}
		seen.Wrong = why
		to.Wrong()
	}
	// Until the agent works, everything must be as we expect.
	first := func(m message, what any) bool {
		if m.Error == nil && json.Unmarshal(m.Result, what) == nil {
			return true
		}
		if m.Error != nil {
			wrong(m.Error.Message)
		} else {
			wrong("we can't read its answer")
		}
		return false
	}
	failed := func(why tool.Reason, detail string) {
		seen.Ended, seen.Why = true, why
		if !job.chatGPT {
			seen.Result = detail
			return
		}
		switch why {
		case tool.SignedOut:
			seen.Own = "Ask the computer’s owner to sign in for this ticket again. Choose Retry to start from the beginning. A new sign-in cannot resume earlier work."
		case tool.UsageLimit:
			seen.Own = "ChatGPT reached a usage limit. Try again later."
		default:
			seen.Own = "Codex couldn't complete the request. Try again."
		}
	}
	signedOut := func() {
		failed(tool.SignedOut, "")
		to.Result(false)
		if begun {
			bill.miss() // a final count may still be missing
			to.Wrong()  // don't keep working under another account
		}
	}
	// One answer at a time. A thread reply must never skip the account check.
	next := hello
	answers := func(m message) {
		if next == steers {
			return // a steering message is confirmed by the message itself
		}
		var id int
		if json.Unmarshal(m.ID, &id) != nil || id != next {
			wrong("it answered a different request")
			return
		}
		switch id {
		case hello:
			var got struct {
				Agent string `json:"userAgent"`
				Home  string `json:"codexHome"`
			}
			if !first(m, &got) {
				return
			}
			found := agentVersion.FindStringSubmatch(got.Agent)
			if found == nil || tool.Older(found[1], OldestVersion) {
				wrong("we need version " + OldestVersion + " or newer")
				return
			}
			seen.Version = found[1]
			if got.Home != job.home {
				wrong("it uses another folder for its settings")
				return
			}
			to.Send([]byte(`{"method":"initialized","params":{}}` + "\n"))
			next = settingsThere
			to.Send(request(settingsThere, "config/read", table{"includeLayers": true, "cwd": job.Copy}))
		case settingsThere:
			var got loaded
			if !first(m, &got) {
				return
			}
			if why := got.check(job); why != "" {
				wrong(why)
				return
			}
			next = companyLimits
			to.Send(request(companyLimits, "configRequirements/read", nil))
		case companyLimits:
			var got struct {
				Limits json.RawMessage `json:"requirements"`
			}
			if !first(m, &got) {
				return
			}
			if string(got.Limits) != "null" && !(job.chatGPT && onlyChatGPT(got.Limits)) { // they can bring programs and websites of their own
				wrong("a company or an administrator has set limits for it")
				return
			}
			next = signIn
			if job.chatGPT {
				to.Send(request(signIn, "account/read", table{"refreshToken": false}))
			} else {
				to.Send(request(signIn, "account/login/start", table{"type": "apiKey", "apiKey": job.APIKey()}))
			}
		case signIn:
			if job.chatGPT {
				if !m.chatGPTAccount() || !job.active() || !m.matchesChatGPT(job.reservation) {
					signedOut()
					return
				}
			} else {
				var got struct{ Type string }
				if m.Error != nil {
					failed(tool.SignedOut, m.Error.Message)
					to.Result(false)
					return
				}
				if !first(m, &got) {
					return
				}
			}
			next = openThread
			method, params := "thread/start", table{"cwd": job.Copy, "developerInstructions": job.instructions()}
			if job.GoesOn {
				method, params["threadId"], params["excludeTurns"] = "thread/resume", job.Session, true
			}
			if job.Model != "" {
				params["model"] = job.Model
			}
			to.Send(request(openThread, method, params))
		case openThread:
			if !job.active() {
				signedOut()
				return
			}
			var got opened
			if !first(m, &got) {
				return
			}
			if why := got.check(job); why != "" {
				wrong(why)
				return
			}
			if !bill.model(got.Model) {
				wrong(noPrice(got.Model).Error())
				return
			}
			seen.Model, seen.Session = got.Model, got.Thread.ID
			l.mu.Lock()
			l.thread = got.Thread.ID
			l.mu.Unlock()
			next = startTurn
			begun = true
			to.Send(request(startTurn, "turn/start", table{"threadId": got.Thread.ID, "input": written(job.Task)}))
		case startTurn:
			next = steers
			var got struct{ Turn turn }
			if m.Error != nil {
				failed("", m.Error.Message)
				to.Result(false)
			} else if first(m, &got) {
				seen.Turns, ours = 1, got.Turn.ID
				l.began(got.Turn.ID, to)
			}
		}
	}
	for {
		line, tooLong, err := tool.ReadLine(lines)
		if err != nil {
			return seen
		}
		if seen.Wrong != "" || seen.Ended || len(line) == 0 && !tooLong {
			continue
		}
		var m message
		readable := !tooLong && (!job.chatGPT || utf8.Valid(line)) && json.Unmarshal(line, &m) == nil
		if job.chatGPT && m.Method == "" && (len(m.ID) == 0 || string(m.ID) == "null" || len(m.Result) == 0 && m.Error == nil) {
			readable = false // neither a notification nor an answer
		}
		if !readable {
			if job.chatGPT {
				// A lost message might have changed the account or the cost.
				if strings.HasPrefix(m.Method, "account/") {
					signedOut()
					continue
				}
				if m.Method == "" || !otherNotice(line) {
					bill.miss()
					wrong("we can't read its message")
					continue
				}
			}
			if m.Method == "thread/tokenUsage/updated" && begun {
				bill.miss()
				wrong("we can't read the token counts needed to check the limit")
				continue
			}
			if !begun && !tooLong && m.Method == "" {
				wrong("we can't read what it loaded")
				continue
			}
			if m.Params.Item.Type != "" { // rather end it than miss what it does
				wrong("we can't read what it does")
				continue
			}
			if skipped++; skipped == 1 {
				to.Tell(tool.Event{Kind: tool.Note, Text: "Codex wrote something that we can't read. It isn't shown here."})
			}
			continue
		}
		asks, tells := len(m.ID) > 0 && string(m.ID) != "null" && m.Method != "", m.Method != ""
		switch {
		case job.chatGPT && m.Method == "account/chatgptAuthTokens/refresh":
			signedOut() // only an external sign-in asks us for tokens
		case m.Method == "account/updated":
			// Even another ChatGPT sign-in could belong to someone else. A
			// notification doesn't identify the account we just checked.
			if job.chatGPT && (m.Params.AuthMode != "chatgpt" || next == openThread || begun) {
				signedOut()
			}
		case asks:
			to.Send(refusal(m))
			note := "Codex asked for something that nobody answers here"
			if !job.chatGPT {
				note += " (" + tool.Short(m.Method) + ")"
			}
			to.Tell(tool.Event{Kind: tool.Note, Text: note + ". It was refused."})
		case !tells:
			answers(m)
		case m.Method == "configWarning" && !begun:
			wrong("it warns about our settings: " + m.Params.Summary)
		case m.Params.Thread != "" && begun && m.Params.Thread != seen.Session:
			wrong("it started another agent")
		case strings.HasPrefix(m.Method, "item/") && !begun:
			wrong("it began before the task")
		case m.Method == "item/started" || m.Method == "item/completed":
			if m.Params.Item.Type != "userMessage" {
				seen.Worked = true
			}
			if m.Params.Item.Type == "contextCompaction" {
				bill.miss() // we don't know whether Codex counts the request for it
			}
			events, strange := t.item(m.Params.Item, m.Method == "item/completed")
			for _, e := range events {
				if e.Kind == tool.Heard && !to.Heard(e.Text) {
					continue
				}
				if e.Kind == tool.Said {
					seen.Message, seen.Asked = e.Text, t.asked
				}
				to.Tell(e)
			}
			if strange != "" {
				wrong("it used " + tool.Short(strange))
			}
		case m.Method == "model/rerouted":
			if job.Model != "" {
				wrong("OpenAI answers with the model " + tool.Short(m.Params.ToModel) + " instead of " + tool.Short(job.Model))
			} else if !bill.model(m.Params.ToModel) {
				wrong(noPrice(m.Params.ToModel).Error())
			} else {
				seen.Model = m.Params.ToModel
				to.Tell(tool.Event{Kind: tool.Note, Text: "OpenAI answers with the model " + tool.Short(m.Params.ToModel) + " from here on."})
			}
		case m.Method == "thread/tokenUsage/updated":
			if !begun {
				continue // from an earlier run of the session
			}
			if !bill.started && m.Params.In != ours {
				if job.GoesOn && m.Params.Usage.Total.complete() { // Codex repeats the last count of the session
					bill.before(*m.Params.Usage.Total)
					continue
				}
				bill.miss() // nobody knows what this one is
			}
			if !bill.add(m.Params.Usage.Total, m.Params.Usage.Last) {
				wrong("it didn't report all the token counts needed to check the limit")
				continue
			}
			if cost, _ := bill.sum(); cost >= job.Budget {
				to.TooMuch()
			}
		case m.Method == "error":
			bill.miss() // Codex doesn't count a request that broke, and OpenAI may
		case m.Method == "turn/started":
			ours = m.Params.Turn.ID
		case m.Method == "turn/completed":
			seen.Ended = true
			good := m.Params.Turn.Status == "completed"
			if !good {
				bill.miss()
			}
			if p := m.Params.Turn.Error; !good && p != nil {
				failed(p.why(), p.Message)
				if string(p.Info) == `"modelNotFound"` && seen.Model != "" {
					seen.Own = tool.Codex.MissingModel(seen.Model)
				}
			}
			to.Result(good)
		case slices.Contains(quiet, m.Method):
		default:
			to.Tell(tool.Codex.UnknownEvent())
		}
	}
}

// refusal answers a request of Codex with no. For commands and files, there is a word for that.
func refusal(m message) []byte {
	answer := table{"id": m.ID, "error": table{"code": -32601, "message": "Nobody answers this here."}}
	switch m.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		answer = table{"id": m.ID, "result": table{"decision": "decline"}}
	}
	text, _ := json.Marshal(answer)
	return append(text, '\n')
}

func (p problem) why() tool.Reason {
	var word string
	json.Unmarshal(p.Info, &word) // an object is a problem with the connection
	switch word {
	case "unauthorized":
		return tool.SignedOut
	case "usageLimitExceeded", "rateLimitExceeded", "sessionBudgetExceeded", "apiKeySpendLimitExceeded", "projectSpendLimitExceeded", "organizationSpendLimitExceeded", "gatewaySpendLimitExceeded":
		return tool.UsageLimit
	}
	return ""
}

// Codex 0.180.0 reports forced_login_method as a requirement with its
// default for local execution. Never accept an additional active policy.
func onlyChatGPT(data json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return false
	}
	var methods []string
	if json.Unmarshal(fields["allowedLoginMethods"], &methods) != nil || len(methods) != 1 || methods[0] != "chatgpt" || string(fields["allowLocal"]) != "true" {
		return false
	}
	for name, v := range fields {
		if name != "allowedLoginMethods" && name != "allowLocal" && string(v) != "null" {
			return false
		}
	}
	return true
}
