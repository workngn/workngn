//go:build darwin || linux

package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

// channel is a pretend server with questions from a channel, beside the run of queue.
type channel struct {
	queue
	waiting  []api.QuestionForRunner
	asked    []api.QuestionClaim
	reported []string // every question that the computer said it works on
	reports  int      // how often it reported
	halt     string   // the question that must stop
	old      bool     // it knows nothing of questions
	refused  []api.ChatAnswerResult
	got      []api.ChatAnswerResult
}

func (c *channel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	text, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(text))
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/runner/")
	answers := strings.HasPrefix(path, "answers/")
	switch {
	case answers && c.away:
		if strings.HasSuffix(path, "/end") {
			var body api.ChatAnswerResult
			json.Unmarshal(text, &body)
			c.refused = append(c.refused, body)
		}
		problem(w, 500, api.ServerError, "No.")
	case answers && c.old:
		problem(w, 404, api.NotFound, "No.")
	case path == "answers/take":
		var body api.QuestionClaim
		json.Unmarshal(text, &body)
		c.asked = append(c.asked, body)
		var reply api.TakenQuestion
		if len(c.got) < len(c.waiting) {
			reply.Answer = &c.waiting[len(c.got)]
		}
		json.NewEncoder(w).Encode(reply)
	case answers:
		var body api.ChatAnswerResult
		json.Unmarshal(text, &body)
		c.got = append(c.got, body)
		w.WriteHeader(http.StatusNoContent)
	case path == "work" && !c.away:
		var body api.RunnerReport
		json.Unmarshal(text, &body)
		c.reported = append(c.reported, body.Answers...)
		c.reports++
		stop := []string{}
		if c.halt != "" {
			stop = append(stop, c.halt)
		}
		json.NewEncoder(w).Encode(api.RunnerWork{Stop: stop})
	default:
		c.mu.Unlock()
		c.queue.ServeHTTP(w, r)
		return
	}
	c.mu.Unlock()
}

func aQuestion(n int) api.QuestionForRunner {
	return api.QuestionForRunner{Id: answerID(n), LeftOut: 3, ProjectId: appID, Instructions: "Be kind.", Thread: []api.QuestionMessage{{Author: question.Author, SentAt: question.SentAt, Text: question.Text}}}
}

// aChannel starts a worker whose agent answers when the test lets it. Closing over the returned function ends it.
func aChannel(t *testing.T, c *channel, change func(w *worker)) (answer chan string, started chan *pretendAgent, end func()) {
	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	w, started := newWorker(t, &c.queue, t.TempDir())
	w.server = (&Runner{limit: patient, transport: testTransport(t)}).serverAt(server.URL, newKey())
	answer = make(chan string)
	w.chat = &questions{server: w.server, say: t.Logf, projects: w.projects,
		answer: func(ctx context.Context, ask asking) (chatAnswer, error) {
			select {
			case text := <-answer:
				return chatAnswer{Text: text, From: "main", Commit: "3f2a91c", Cost: 0.05, Known: true}, nil
			case <-ctx.Done():
				return chatAnswer{Cost: 1}, ctx.Err()
			}
		}}
	if change != nil {
		change(w)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.work(ctx) }()
	end = func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	return answer, started, end
}

// Somebody waits for an answer in the channel, so it goes first. A run never works beside it.
func TestAnAnswerGoesBeforeARun(t *testing.T) {
	t.Parallel()
	c := &channel{queue: queue{run: oneRun, open: true}, waiting: []api.QuestionForRunner{aQuestion(1)}}
	answer, started, end := aChannel(t, c, nil)
	defer end()
	c.until(t, "the server hears of the question", func() bool { return len(c.reported) > 3 })
	c.until(t, "only one question is asked for", func() bool { return len(c.asked) == 1 && len(c.claims) == 0 })
	answer <- "In login.go."
	c.until(t, "the answer arrives", func() bool { return len(c.got) == 1 })
	if got := c.got[0]; got.State != api.ChatAnswered || got.Text != "In login.go." || got.Branch != "main" || got.Commit != "3f2a91c" || got.Cost != 0.05 || !got.CostKnown || got.Reason != "" {
		t.Errorf("%+v", got)
	}
	(<-started).finish(tool.Finished) // now the run may start
}

// The desktop app neither quits nor updates itself without asking while an agent answers.
func TestTheAppHearsOfAnAnswer(t *testing.T) {
	t.Parallel()
	c := &channel{queue: queue{open: true}, waiting: []api.QuestionForRunner{aQuestion(1)}}
	var told strings.Builder
	answer, _, end := aChannel(t, c, func(w *worker) { w.chat.busy = (&Runner{out: &told, app: &app{}}).tellWork })
	answer <- "In login.go."
	c.until(t, "the answer arrives", func() bool { return len(c.got) == 1 })
	end()
	if want := `{"kind":"work","tickets":["a question in a channel"]}` + "\n" + `{"kind":"work","tickets":[]}` + "\n"; told.String() != want {
		t.Errorf("%q", told.String())
	}
}

func TestAnAnswerIsStopped(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(c *channel, off func())
		state  api.ChatAnswerResultState
		reason string
	}{
		"on the page":  {func(c *channel, _ func()) { c.halt = answerID(1) }, api.ChatStopped, ""},
		"in the rules": {func(_ *channel, off func()) { off() }, api.ChatFailed, "off"},
		"no server":    {func(c *channel, _ func()) { c.away = true }, api.ChatFailed, "runner-stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := &channel{waiting: []api.QuestionForRunner{aQuestion(1)}}
			allowed, ended := []string{appID}, make(chan struct{})
			_, _, end := aChannel(t, c, func(w *worker) {
				if name == "no server" {
					w.alone = 200 * time.Millisecond
				}
				answer := w.chat.answer
				w.chat.answer = func(ctx context.Context, ask asking) (chatAnswer, error) {
					defer close(ended)
					return answer(ctx, ask)
				}
				w.chat.projects = func() ([]string, error) { c.mu.Lock(); defer c.mu.Unlock(); return allowed, nil }
			})
			defer end()
			c.until(t, "it's in work", func() bool { return len(c.reported) > 0 })
			c.set(func() { test.change(c, func() { allowed = nil }) })
			if name == "no server" {
				select {
				case <-ended:
				case <-time.After(patient):
					t.Fatal("the runner did not give up without the server")
				}
				c.set(func() { c.away = false })
			}
			c.until(t, "the server hears the end", func() bool { return len(c.got) == 1 })
			if got := c.got[0]; got.State != test.state || got.Reason != test.reason || got.Text != "" || got.CostKnown {
				t.Errorf("%+v", got)
			}
		})
	}
}

// The answer is ready, but the server is away. Then the owner says no, so nobody gets to read it.
func TestANoWhileTheAnswerWaits(t *testing.T) {
	t.Parallel()
	for name, atTheEnd := range map[string]bool{"later": false, "at the runner's end": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := &channel{waiting: []api.QuestionForRunner{aQuestion(1)}}
			allowed := []string{appID}
			answer, _, end := aChannel(t, c, func(w *worker) {
				w.chat.projects = func() ([]string, error) { c.mu.Lock(); defer c.mu.Unlock(); return allowed, nil }
				if atTheEnd {
					// Hold the next retry so only shutdown can deliver the result.
					pause := w.pause
					w.pause = func() <-chan time.Time {
						c.mu.Lock()
						defer c.mu.Unlock()
						if len(c.refused) > 0 {
							return nil
						}
						return pause()
					}
				}
			})
			c.until(t, "it's in work", func() bool { return len(c.reported) > 0 })
			c.set(func() { c.away = true })
			select {
			case answer <- "Code of the project":
			case <-time.After(patient):
				t.Fatal("the agent never accepted the answer")
			}
			c.until(t, "the server refuses the finished answer", func() bool { return len(c.refused) > 0 })
			c.set(func() {
				if c.refused[0].Text != "Code of the project" {
					t.Error("no answer before the rules changed")
				}
				allowed = nil
			})
			if !atTheEnd {
				c.until(t, "the runner withdraws the answer", func() bool {
					return c.refused[len(c.refused)-1].Reason == "off"
				})
			}
			c.set(func() { c.away = false })
			if atTheEnd {
				end()
			} else {
				defer end()
			}
			c.until(t, "the server hears the end", func() bool { return len(c.got) == 1 })
			if got := c.got[0]; got.State != api.ChatFailed || got.Reason != "off" || got.Text != "" || got.Commit != "" || got.Cost != 0.05 || !got.CostKnown {
				t.Errorf("%+v", got)
			}
		})
	}
}

// A program of an earlier answer that nobody could end may still read or cost something. So nothing starts
// beside it, neither a run nor an answer.
func TestNothingStartsBesideALeftProgram(t *testing.T) {
	t.Parallel()
	c := &channel{queue: queue{run: oneRun, open: true}, waiting: []api.QuestionForRunner{aQuestion(1)}}
	left := true
	answer, started, end := aChannel(t, c, func(w *worker) {
		w.chat.clear = func() error {
			c.mu.Lock()
			defer c.mu.Unlock()
			if left {
				return errors.New("1 programs of the run may still work")
			}
			return nil
		}
	})
	defer end()
	c.until(t, "the computer still reports", func() bool { return c.reports > 3 })
	c.set(func() {
		if len(c.asked)+len(c.claims) > 0 {
			t.Errorf("it asked for work: %v, %v", c.asked, c.claims)
		}
		left = false
	})
	answer <- "x"
	(<-started).finish(tool.Finished)
}

func (c *channel) set(change func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change()
}

// When the runner ends, the agent ends first, and the server hears it.
func TestTheRunnerEndsDuringAnAnswer(t *testing.T) {
	t.Parallel()
	c := &channel{waiting: []api.QuestionForRunner{aQuestion(1)}}
	_, _, end := aChannel(t, c, nil)
	c.until(t, "it's in work", func() bool { return len(c.reported) > 0 })
	end()
	if len(c.got) != 1 || c.got[0].Reason != "runner-stopped" {
		t.Errorf("%+v", c.got)
	}
}

// Without a yes in the rules, the server isn't even asked. And an older server doesn't hold up the runs.
func TestWithoutQuestionsTheRunsGoOn(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(c *channel, w *worker){
		"off": func(_ *channel, w *worker) { w.chat.projects = func() ([]string, error) { return nil, nil } },
		"unreadable": func(_ *channel, w *worker) {
			w.chat.projects = func() ([]string, error) { return nil, errors.New("damaged") }
		},
		"never at all": func(_ *channel, w *worker) { w.chat = nil },
		"an older one": func(c *channel, _ *worker) { c.old = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := &channel{queue: queue{run: oneRun, open: true}, waiting: []api.QuestionForRunner{aQuestion(1)}}
			_, started, end := aChannel(t, c, func(w *worker) { change(c, w) })
			(<-started).finish(tool.Finished)
			c.until(t, "the run ends", func() bool { return len(c.ended) == 1 })
			end()
			if len(c.asked) > 0 {
				t.Errorf("the server was asked: %+v", c.asked)
			}
		})
	}
}

// The whole way with the pretend Claude Code: the yes in the rules, the question, and the answer without
// anything from outside. After a crash, the same question isn't paid for twice.
func TestAQuestionFromTheServer(t *testing.T) {
	a, _, _ := canAnswer(t)
	c := &channel{waiting: []api.QuestionForRunner{aQuestion(1), aQuestion(1)}}
	_, _, end := aChannel(t, c, func(w *worker) { w.chat.projects, w.chat.answer = a.runner.answerProjects, a.answer })
	c.until(t, "both ends arrive", func() bool { return len(c.got) == 2 })
	end()
	first, second := c.got[0], c.got[1]
	if first.State != api.ChatAnswered || !strings.Contains(first.Text, "files all,login.go,notes.txt;") || strings.Contains(first.Text, "the secret outside") || first.Branch != "main" || !strings.Contains(first.Text, `"earlierMessagesLeftOut": 3`) {
		t.Errorf("%+v", first)
	}
	if second.State != api.ChatFailed || second.Reason != "runner-stopped" || second.CostKnown || a.counted() != 0.5 {
		t.Errorf("%+v, counted %v", second, a.counted())
	}
	if want := []string{appID}; !slices.Equal(c.asked[0].Projects, want) {
		t.Errorf("%v", c.asked[0].Projects)
	}
	allowAnswers(a.session, false)
	if projects, err := a.runner.answerProjects(); err != nil || len(projects) > 0 {
		t.Errorf("%v, %v", projects, err)
	}
	a.clean()
}

// An error can name a path of the computer. The server gets one word.
func TestWhyThereIsNoAnswer(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err  error
		want string
	}{
		{noAnswer{"no-folder", errors.New("/Users/bo/web-app has moved")}, "no-folder"},
		{errors.Join(noAnswer{"day-limit", errNoRoomToday}), "day-limit"},
		{errors.New("open /Users/bo/x: denied"), "failed"},
	} {
		got := resultOf(chatAnswer{Text: "half an answer", From: "main"}, test.err, nil, time.Second)
		if want := (api.ChatAnswerResult{State: api.ChatFailed, Reason: test.want, Seconds: 1}); got != want {
			t.Errorf("%+v", got)
		}
	}
}

// The files of an answer that was cut off go when the runner starts, also if the server can't be reached.
func TestACutOffAnswerIsClearedWithoutAServer(t *testing.T) {
	t.Parallel()
	c := &channel{queue: queue{away: true}}
	cleared := make(chan bool, 1000)
	_, _, end := aChannel(t, c, func(w *worker) {
		w.chat.clear = func() error { cleared <- true; return nil }
	})
	defer end()
	select {
	case <-cleared:
	case <-time.After(5 * time.Second):
		t.Error("nothing was cleared")
	}
}
