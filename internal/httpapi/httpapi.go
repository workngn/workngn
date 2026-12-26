// Package httpapi answers the requests described in api/openapi.yaml.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"sync/atomic"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/ai"
	"workbench/internal/answers"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/compress"
	"workbench/internal/computers"
	"workbench/internal/connected"
	"workbench/internal/database"
	"workbench/internal/events"
	"workbench/internal/export"
	"workbench/internal/files"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/skills"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

// pingLimit is how long the health check waits for the database.
const pingLimit = database.PingLimit

const liveBeat = 25 * time.Second

// Pinger is the only thing the health check needs from a database.
type Pinger interface {
	Ping(ctx context.Context) error
}

const noAddress = "This address doesn't exist."

type server struct {
	db         Pinger
	accounts   *accounts.Service
	workspaces *workspaces.Service
	channels   *channels.Service
	messages   *messages.Service
	files      *files.Service
	exports    *export.Service
	computers  *computers.Service
	projects   *projects.Service
	tickets    *tickets.Service
	runs       *runs.Service
	answers    *answers.Service
	ai         *ai.Services
	agents     *agents.Service
	skills     *skills.Service
	connected  *connected.Service
	events     *events.Log
	version    string
	source     string         // where the program's source is
	trusted    []netip.Prefix // the programs in front whose X-Forwarded-For counts
	beat       time.Duration  // how often live connections are checked
	silence    time.Duration  // after which a computer's connection counts as lost
	patience   time.Duration  // how long a password reset, or a computer's connection, waits for the database
}

// New connects every address in the API description to the code that answers it.
// It refuses changes that another website tries to make through a signed-in person's browser.
func New(db Pinger, accounts *accounts.Service, workspaces *workspaces.Service, channels *channels.Service, messages *messages.Service, files *files.Service, exports *export.Service, projects *projects.Service, tickets *tickets.Service, runs *runs.Service, answers *answers.Service, computers *computers.Service, agents *agents.Service, skills *skills.Service, ai *ai.Services, connected *connected.Service, events *events.Log, version, source string, trusted []netip.Prefix) http.Handler {
	return server{
		db: db, accounts: accounts, workspaces: workspaces, channels: channels, messages: messages, files: files, exports: exports, projects: projects, tickets: tickets, runs: runs, answers: answers, computers: computers, agents: agents, skills: skills, ai: ai, connected: connected, events: events,
		version: version, source: source, trusted: trusted, beat: liveBeat, silence: time.Minute, patience: 5 * time.Second,
	}.handler()
}

// Keep the request for failures, including those before the API mux has matched a route.
type requestWriter struct {
	http.ResponseWriter
	lastFull     *atomic.Int64
	request      *http.Request
	mux          *http.ServeMux
	change, pack bool
	unavailable  *atomic.Bool // whether the answer was 503
}

func (w requestWriter) WriteHeader(status int) {
	if status == http.StatusServiceUnavailable && w.unavailable != nil {
		w.unavailable.Store(true)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w requestWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s server) handler() http.Handler {
	// Other loggers may have no repeat counter of their own.
	var lastFull *atomic.Int64
	if _, counted := slog.Default().Handler().(*serverLog); !counted {
		lastFull = new(atomic.Int64)
	}
	mux := http.NewServeMux()
	// Also for a known address with the wrong method. Without this, the answer would be plain text.
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		// Only an unknown route calls for a new page. A missing item is also a 404.
		w.Header().Set("Workbench-Reload", "1")
		writeJSON(w, http.StatusNotFound, api.Problem{Code: api.NotFound, Message: noAddress})
	})
	routes := api.HandlerFromMux(s, mux)
	checked := http.NewCrossOriginProtection().Handler(s.chooseSession(s.guardWorkspaces(routes)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answers are for one person, so no browser and no proxy may keep them. A request can choose otherwise.
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Add("Vary", "Accept-Encoding")
		reply := requestWriter{ResponseWriter: w, request: r, mux: mux, lastFull: lastFull, pack: mayPack(r), unavailable: new(atomic.Bool)}
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			reply.change = true
		}
		start := time.Now()
		checked.ServeHTTP(reply, r)
		// Whoever waited for a database that doesn't answer isn't slow. The log already says what is wrong.
		if took := time.Since(start); took >= time.Second && !reply.unavailable.Load() {
			if method, pattern := requestRoute(reply); !waitsForOthers(pattern) {
				slog.Warn("slow request", "method", method, "pattern", pattern, "duration", took)
			}
		}
	})
}

// GetHealth reports whether the server can reach its database.
func (s server) GetHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pingLimit)
	defer cancel()

	status, database := http.StatusOK, api.Ok
	if err := s.db.Ping(ctx); err != nil { // the log says it once, see internal/database/outage.go
		status, database = http.StatusServiceUnavailable, api.Unavailable
	}
	writeJSON(w, status, api.HealthResponse{Version: s.version, Source: s.source, Database: database})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	var reply bytes.Buffer
	if err := json.NewEncoder(&reply).Encode(body); err != nil {
		slog.Error("write reply", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	content := reply.Bytes()
	if out, ok := w.(requestWriter); ok && out.pack && len(content) >= worthPacking {
		content = compress.Quickly(content)
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.WriteHeader(status)
	if _, err := w.Write(content); err != nil {
		slog.Error("send reply", "error", err)
	}
}
