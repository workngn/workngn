package localtools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"sync"
	"time"

	"workbench/internal/api"
	"workbench/internal/known"
	"workbench/internal/mcp"
	"workbench/internal/runner/area"
	"workbench/internal/runner/process"
)

// The protocol is MCP over a program's input and output, one message in each line.

const (
	startLimit = 30 * time.Second // until we know what it can do
	callLimit  = 60 * time.Second // for one call
	mostLine   = 2 << 20          // bytes, for one message
	mostPages  = 20               // of a list of actions
	mostErrors = 4096             // bytes that we keep of its errors
	grace      = 2 * time.Second  // to end after a polite request
)

var probeLimit = 5 * time.Second // an older program can stay silent. A test shortens it

var errGone = errors.New("the program ended, or said something that we can't read")

// Running is a started program.
type Running struct {
	program *process.Running
	asking  sync.Mutex // one question after the other
	older   bool

	mu      sync.Mutex
	write   sync.Mutex
	number  int
	answer  chan mcp.Message // for the question with this number
	errors  []byte
	drained chan struct{}
	gone    chan struct{} // closed when nothing more can come
	once    sync.Once
}

// Place says for whom a program starts.
type Place struct {
	Helper  []string // as in process.Command
	Run     string   // nothing else uses it
	Record  string
	Longest time.Duration
}

// Start starts the program, if it's still what the person said yes to. It gets nothing from our own
// environment that could hold a key. Close must be called.
func Start(at Place, p Program) (*Running, error) {
	if changes := p.Changed(); len(changes) > 0 {
		return nil, &ChangedError{changes}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	var env []string
	for _, name := range []string{"HOME", "PATH", "LANG", "TMPDIR"} {
		if value := os.Getenv(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	program, err := process.Start(process.Command{Helper: at.Helper, Area: area.Light, Run: at.Run, Record: at.Record, Path: p.Path, Args: p.Args, Env: env, Folder: home, Grace: grace, Longest: at.Longest})
	if err != nil {
		return nil, err
	}
	r := &Running{program: program, gone: make(chan struct{}), drained: make(chan struct{})}
	go r.read()
	go r.keepErrors()
	return r, nil
}

// ChangedError says that a program isn't what the person said yes to any more.
type ChangedError struct{ Changes []string }

func (e *ChangedError) Error() string { return "the program has changed since your yes" }

// Close ends the program and everything that it started.
func (r *Running) Close() {
	r.end()
	r.program.Stdin.Close()
	r.program.Stop()
	r.program.Wait()
}

func (r *Running) end() { r.once.Do(func() { close(r.gone) }) }

// read handles every message. Only the answer to our last question goes on.
func (r *Running) read() {
	defer io.Copy(io.Discard, r.program.Stdout)
	defer r.end()
	lines := bufio.NewScanner(r.program.Stdout)
	lines.Buffer(nil, mostLine)
	for lines.Scan() {
		var got struct {
			mcp.Message
			Method string `json:"method"`
		}
		if json.Unmarshal(lines.Bytes(), &got) != nil {
			continue // some programs also write their log here
		}
		if got.Method != "" {
			if len(got.ID) > 0 && string(got.ID) != "null" {
				go r.refuse(got.ID, got.Method)
			}
			continue
		}
		var number int
		r.mu.Lock()
		if json.Unmarshal(got.ID, &number) == nil && number == r.number && r.answer != nil && (got.Result == nil) != (got.Error == nil) {
			r.answer <- got.Message // there is room for one
			r.answer = nil
		}
		r.mu.Unlock()
	}
}

// refuse answers a question of the program. We only say that we are here.
func (r *Running) refuse(id json.RawMessage, method string) {
	reply := map[string]any{"jsonrpc": "2.0", "id": id}
	if method == "ping" {
		reply["result"] = map[string]any{}
	} else {
		reply["error"] = map[string]any{"code": mcp.NoMethod, "message": "Not here"}
	}
	r.send(reply)
}

func (r *Running) keepErrors() {
	defer close(r.drained)
	part := make([]byte, 1024)
	for {
		n, err := r.program.Stderr.Read(part)
		r.mu.Lock()
		r.errors = append(r.errors, part[:n]...)
		r.errors = r.errors[max(0, len(r.errors)-mostErrors):]
		r.mu.Unlock()
		if err != nil {
			return
		}
	}
}

var wantsKey = regexp.MustCompile(`(?i)api[ _-]?key|access[ _-]?key|token|credential|password|secret|unauthori[sz]ed|log ?in`)

// allErrors returns the end of what the program wrote as errors. Nobody gets to see them: we only look for what
// they sound like, for example as if it needed a key.
func (r *Running) allErrors() []byte {
	select {
	case <-r.drained:
	case <-time.After(500 * time.Millisecond):
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.errors)
}

func (r *Running) send(message map[string]any) error {
	var line bytes.Buffer
	to := json.NewEncoder(&line) // it ends with a line break, and has no other
	to.SetEscapeHTML(false)
	if err := to.Encode(message); err != nil {
		return err
	}
	r.write.Lock()
	defer r.write.Unlock()
	_, err := r.program.Stdin.Write(line.Bytes())
	return err
}

// ask sends one question, and never a second time.
func (r *Running) ask(ctx context.Context, method string, params map[string]any) (mcp.Message, error) {
	answer := make(chan mcp.Message, 1)
	r.mu.Lock()
	r.number++
	number := r.number
	r.answer = answer
	r.mu.Unlock()
	if !r.older && method != "initialize" {
		params["_meta"] = mcp.Meta()
	}
	sent := make(chan error, 1) // a program that reads nothing holds us up only until the time is over
	go func() {
		sent <- r.send(map[string]any{"jsonrpc": "2.0", "id": number, "method": method, "params": params})
	}()
	for {
		select {
		case got := <-answer:
			return got, nil
		case err := <-sent:
			if err != nil {
				return mcp.Message{}, errGone
			}
			sent = nil
		case <-r.gone:
			select { // perhaps it came right before
			case got := <-answer:
				return got, nil
			default:
				return mcp.Message{}, errGone
			}
		case <-ctx.Done():
			return mcp.Message{}, ctx.Err()
		}
	}
}

// greet finds out which version of the protocol the program speaks.
func (r *Running) greet(ctx context.Context) error {
	probe, cancel := context.WithTimeout(ctx, probeLimit)
	defer cancel()
	got, err := r.ask(probe, "server/discover", map[string]any{})
	if errors.Is(err, errGone) || ctx.Err() != nil {
		return errGone
	}
	var knows struct {
		Versions []string `json:"supportedVersions"`
	}
	if err == nil && got.Error == nil && json.Unmarshal(got.Result, &knows) == nil && slices.Contains(knows.Versions, mcp.Newest) {
		return nil
	}
	r.older = true
	got, err = r.ask(ctx, "initialize", map[string]any{"protocolVersion": mcp.Older[0], "capabilities": map[string]any{}, "clientInfo": mcp.Us()})
	var agreed struct {
		Version string `json:"protocolVersion"`
	}
	if err != nil || got.Error != nil || json.Unmarshal(got.Result, &agreed) != nil || !slices.Contains(append(slices.Clone(mcp.Older), "2024-11-05"), agreed.Version) {
		return errGone
	}
	return r.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
}

// Actions asks what the program can do. Call it once, right after Start.
func (r *Running) Actions(ctx context.Context) (list []mcp.Action, leftOut int, err error) {
	r.asking.Lock()
	defer r.asking.Unlock()
	ctx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	raw, err := r.list(ctx)
	if err != nil {
		said := r.allErrors()
		if home, err := os.UserHomeDir(); err == nil {
			if why := area.Why(home, said); why != "" {
				return nil, 0, errors.New(why)
			}
		}
		if wantsKey.Match(said) {
			return nil, 0, ErrNeedsKey
		}
		return nil, 0, errors.New("the program didn't answer as a tool that speaks MCP. If it needs a key or a password, it can't be used yet")
	}
	list, leftOut = mcp.Clean(raw)
	if len(list) == 0 {
		return nil, 0, errors.New("the program has no action that agents could use")
	}
	return list, leftOut, nil
}

func (r *Running) list(ctx context.Context) (all []mcp.RawAction, err error) {
	if err := r.greet(ctx); err != nil {
		return nil, err
	}
	params := map[string]any{}
	for range mostPages {
		got, err := r.ask(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools *[]mcp.RawAction `json:"tools"`
			Next  string           `json:"nextCursor"`
		}
		if got.Error != nil || json.Unmarshal(got.Result, &page) != nil || page.Tools == nil {
			return nil, errGone
		}
		if all = append(all, *page.Tools...); page.Next == "" {
			return all, nil
		}
		params = map[string]any{"cursor": page.Next}
	}
	return nil, errors.New("too many actions")
}

const (
	notThere = "The program doesn't work any more. Nothing was done. Go on without it."
	noKnown  = "There was no clear answer, so nobody knows if this happened. Check before you try it again. If you can't check, go on without trying again."
)

// Call makes one call, and never a second time. The text is for the agent.
func (r *Running) Call(ctx context.Context, action, values string) (state api.ToolCallState, text string) {
	r.asking.Lock()
	defer r.asking.Unlock()
	select {
	case <-r.gone:
		return api.ToolCallFailed, notThere
	default:
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callLimit)
	defer cancel()
	got, err := r.ask(ctx, "tools/call", map[string]any{"name": action, "arguments": json.RawMessage(values)})
	nothing := known.New()
	if err != nil {
		if ctx.Err() != nil { // whatever it does now, nobody waits for it
			r.end()
			r.program.Kill()
		}
		return api.ToolCallUnknown, noKnown
	}
	if got.Error != nil {
		return api.ToolCallFailed, "The program answered with an error: " + mcp.ForAgent(nothing, got.Error.Message)
	}
	text, ok, clear := mcp.Read(nothing, got.Result)
	switch {
	case !clear:
		return api.ToolCallUnknown, noKnown
	case !ok:
		return api.ToolCallFailed, "The program says that it didn't work: " + text
	}
	return api.ToolCallDone, text
}
