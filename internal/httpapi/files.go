package httpapi

import (
	"context"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"time"

	"workbench/internal/api"
	"workbench/internal/files"
)

const (
	// The server allows 30 seconds for an ordinary request. A large file on a slow line takes longer,
	// so an upload goes on while something arrives every 30 seconds, but not forever.
	uploadSilence = 30 * time.Second
	uploadTime    = 30 * time.Minute
)

// UploadFile saves a file that its uploader can send afterwards.
func (s server) UploadFile(w http.ResponseWriter, r *http.Request, _ string, params api.UploadFileParams) {
	name := ""
	if params.WorkbenchFileName != nil {
		var err error
		if name, err = url.PathUnescape(*params.WorkbenchFileName); err != nil {
			writeProblem(w, files.ErrBadName)
			return
		}
	}
	content := &patientReader{body: r.Body, control: http.NewResponseController(w), end: time.Now().Add(uploadTime)}
	file, err := s.files.Upload(r.Context(), workspaceOf(r).ID, accountOf(r).ID, name, r.ContentLength, content)
	if err != nil {
		if r.ContentLength >= 0 && r.ContentLength <= files.SizeLimit {
			// A browser that is still sending may never see an answer. So let it finish first.
			io.Copy(io.Discard, content)
		}
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, fileToAPI(file))
}

// DeleteFile takes back a file that wasn't sent yet.
func (s server) DeleteFile(w http.ResponseWriter, r *http.Request, _, fileID string) {
	if err := s.files.Delete(r.Context(), workspaceOf(r).ID, accountOf(r).ID, fileID); err != nil {
		writeProblem(w, err)
		return
	}
	s.sweepFiles(r)
	w.WriteHeader(http.StatusNoContent)
}

// sweepFiles deletes the contents of removed files. Nobody can open them any more, so if this fails,
// the hourly clean-up does it.
func (s server) sweepFiles(r *http.Request) {
	if err := s.files.Sweep(context.WithoutCancel(r.Context())); err != nil {
		slog.Error("delete removed files", "error", err)
	}
}

// patientReader gives the browser more time whenever something arrived.
type patientReader struct {
	body    io.Reader
	control *http.ResponseController
	end     time.Time
}

func (p *patientReader) Read(into []byte) (int, error) {
	next := time.Now().Add(uploadSilence)
	if next.After(p.end) {
		next = p.end
	}
	p.control.SetReadDeadline(next) // if it can't, the usual limit stays
	return p.body.Read(into)
}

// OpenFile sends a file to someone who can see its message. What people upload must never run as a
// part of our site, where it could do everything that the person can. So these headers matter:
//   - Content-Type is what the server found in the content, and nosniff stops the browser from guessing.
//   - Only pictures and PDFs open in the browser. It saves everything else, such as a web page or an SVG.
//   - If one opens as a page anyway, the policy allows it nothing, and the sandbox makes it a stranger to our site.
func (s server) OpenFile(w http.ResponseWriter, r *http.Request, _, fileID string) {
	file, content, err := s.files.Open(r.Context(), workspaceOf(r).ID, accountOf(r).ID, fileID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	defer content.Close()
	header := w.Header()
	header.Set("Content-Type", file.Type)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cross-Origin-Resource-Policy", "same-origin") // other websites can't show it
	// The browser may keep it, but must ask each time whether the person can still see it.
	header.Set("Cache-Control", "private, no-cache")
	header.Set("ETag", `"`+file.ID+`"`) // a content never changes
	how := "inline"
	switch file.Type {
	case files.Unknown:
		how = "attachment"
		fallthrough
	default:
		header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; sandbox")
	case "application/pdf":
		// A browser's own PDF viewer doesn't work in a sandbox. It keeps a PDF's scripts away from our site itself.
		// But they can ask for a text, so a PDF never opens inside a page, where that would look like our own question.
		header.Set("Content-Security-Policy", "frame-ancestors 'none'")
	}
	header.Set("Content-Disposition", mime.FormatMediaType(how, map[string]string{"filename": file.Name}))
	http.ServeContent(w, r, "", time.Time{}, content)
}

func fileToAPI(file files.File) api.File {
	shown := api.File{Id: file.ID, Name: file.Name, Size: file.Size, Type: file.Type}
	if file.Width > 0 {
		shown.Width, shown.Height = &file.Width, &file.Height
	}
	return shown
}

// idsOf returns the IDs in a request, where the whole list may be missing.
func idsOf(list *[]string) []string {
	if list == nil {
		return nil
	}
	return *list
}
