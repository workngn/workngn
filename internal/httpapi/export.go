package httpapi

import (
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"
)

// exportSilence is how long someone who downloads an export may take nothing.
const exportSilence = time.Minute

// ExportWorkspace sends an owner everything that is public in the workspace.
func (s server) ExportWorkspace(w http.ResponseWriter, r *http.Request, _ string) {
	export, err := s.exports.Prepare(r.Context(), workspaceOf(r).ID, accountOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	defer export.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": export.Name}))
	control := http.NewResponseController(w)
	if err := export.Send(r.Context(), patientWriter{w, control}); err != nil {
		slog.Error("export a workspace", "error", err)
		panic(http.ErrAbortHandler) // so the browser says that the download failed, and nobody keeps half of it
	}
	control.SetWriteDeadline(time.Time{}) // the same connection may bring another request
}

// patientWriter goes on as long as something leaves the server.
type patientWriter struct {
	to      io.Writer
	control *http.ResponseController
}

func (p patientWriter) Write(from []byte) (int, error) {
	p.control.SetWriteDeadline(time.Now().Add(exportSilence)) // if it can't, there is no limit
	return p.to.Write(from)
}
