package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// exportSilence is how long someone who downloads an export may take nothing.
const exportSilence = time.Minute

// A browser can be turned away even before ExportWorkspace, during the session or workspace check.
// Programs still get the usual JSON problem.
func exportProblem(w requestWriter, status int, message string, err error) bool {
	if !strings.Contains(w.request.Header.Get("Accept"), "text/html") {
		return false
	}
	if method, path := requestRoute(w); method != "GET" || path != "/api/v1/workspaces/{workspaceId}/export" {
		return false
	}
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		message = "The server doesn't have room for the temporary file. Ask the server administrator to free up space, then try again."
	case status == http.StatusUnauthorized:
		message = "You were signed out. Sign in again, then download the export."
	case status == http.StatusForbidden:
		message = "Only owners can export a workspace. Ask an owner for a copy."
	case status == http.StatusNotFound:
		message += " Check your list of workspaces or ask an owner."
	}
	http.Error(w, "The export couldn't start. "+message, status)
	return true
}

// ExportWorkspace sends an owner everything that is public in the workspace.
func (s server) ExportWorkspace(w http.ResponseWriter, r *http.Request, _ string) {
	export, err := s.exports.Prepare(r.Context(), workspaceOf(r).ID, accountOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	defer export.Close()
	sendExport(w, r, export.Name, export.Send)
}

func sendExport(w http.ResponseWriter, r *http.Request, name string, send func(context.Context, io.Writer) error) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	control := http.NewResponseController(w)
	out := &patientWriter{to: w, control: control}
	if err := send(r.Context(), out); err != nil {
		if !out.started {
			w.Header().Del("Content-Disposition")
			w.Header().Del("Content-Type")
			writeProblem(w, err)
			return
		}
		slog.Error("export a workspace", "error", err)
		panic(http.ErrAbortHandler) // so the browser says that the download failed, and nobody keeps half of it
	}
	control.SetWriteDeadline(time.Time{}) // the same connection may bring another request
}

// patientWriter goes on as long as something leaves the server.
type patientWriter struct {
	started bool
	to      io.Writer
	control *http.ResponseController
}

func (p *patientWriter) Write(from []byte) (int, error) {
	p.started = true
	p.control.SetWriteDeadline(time.Now().Add(exportSilence)) // if it can't, there is no limit
	return p.to.Write(from)
}
