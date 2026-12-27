package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

const (
	readLimit   = 2 * time.Minute // for comparing one run
	mostFiles   = 500             // of one run
	mostOfRun   = 5 << 20         // bytes of changed lines, as they are sent
	mostOfFile  = 200 << 10
	sendAgain   = 5 * time.Minute
	mostInPiece = 512 << 10 // one request, so a slow connection manages it in time
)

// sender tells the server what each saved run changed. It keeps a small file for each run: how to compare
// it, and nothing any more once the server knows. So nothing is forgotten after a crash, when a copy could
// only be saved later, or when the next run goes on in the same copy.
type sender struct {
	desk   desk
	folder string          // our own, with one file for each saved run. An empty one says that the server knows
	home   string          // of the person
	done   map[string]bool // runs that wait for the next start of the runner
	later  time.Time       // the server had a problem, so not before then
}

func (s *sender) path(run string) string { return filepath.Join(s.folder, run) }

// send sends everything that the server doesn't have. A problem never keeps the next run from starting, so
// it's only told. Call it when no agent works, and when the server knows how the last run ended.
func (s *sender) send(ctx context.Context, server server) {
	list, err := s.desk.copies.List() // keep reports a problem with the list when it matters
	if err != nil {
		return
	}
	s.note(list) // also while the server has a problem, because the next run can take over the copy
	if time.Now().Before(s.later) {
		return
	}
	for _, one := range s.unsent(list) {
		if s.done[one.RunID] {
			continue
		}
		err := s.sendOne(ctx, server, one)
		switch {
		case err == nil, errors.Is(err, copies.ErrBusy), errors.Is(err, copies.ErrNotSaved): // the copy goes on just now
		case ctx.Err() != nil:
			return
		case isLost(err) && !errors.As(err, new(unread)):
			s.later = time.Now().Add(sendAgain)
			return
		default:
			s.done[one.RunID] = true
			s.desk.say("Couldn't send what changed in %s: %s.\n", quoted(one.Name), visible.Text(err.Error()))
		}
	}
	s.desk.tidyNotes(s.folder)
}

// note writes down each saved run that isn't written down yet.
func (s *sender) note(list []copies.Copy) {
	for _, one := range list {
		if _, _, ok := runOf(one.RunID); !ok || one.Stage != copies.Saved {
			continue
		}
		if _, err := os.Lstat(s.path(one.RunID)); err == nil {
			continue
		}
		text, err := json.Marshal(one)
		if err == nil {
			err = os.MkdirAll(s.folder, 0o700)
		}
		if err == nil {
			err = replaceFile(s.path(one.RunID), text)
		}
		if err != nil {
			reason := "unknown reason" // without the path, which can hold a person's name
			if system := syscall.Errno(0); errors.As(err, &system) {
				reason = system.Error()
			}
			s.desk.say("Couldn't note what changed in %s: %s.\n", quoted(one.Name), reason)
		}
	}
}

// unsent returns the runs that the server doesn't know yet. It removes the files that nobody needs any
// more: of runs whose copy is gone, of runs that the server knows and whose copy has gone on, and of earlier
// stretches. The newest stretch has all changes of its run, and an older one must never replace them.
func (s *sender) unsent(list []copies.Copy) (all []copies.Copy) {
	known, _ := os.ReadDir(s.folder) // it isn't there before the first run
	newest := map[string]int{}
	for _, file := range known {
		if run, stretch, ok := runOf(file.Name()); ok {
			newest[run] = max(newest[run], stretch)
		}
	}
	for _, file := range known {
		if run, stretch, ok := runOf(file.Name()); ok && stretch < newest[run] {
			os.Remove(s.path(file.Name()))
			continue
		}
		text, err := os.ReadFile(s.path(file.Name()))
		if err != nil {
			continue
		}
		var one copies.Copy
		waits := len(text) > 0 && json.Unmarshal(text, &one) == nil && one.RunID == file.Name()
		if !slices.ContainsFunc(list, func(copy copies.Copy) bool { return copy.RunID == file.Name() || waits && copy.Name == one.Name }) {
			os.Remove(s.path(file.Name())) // the next time finds it again
		} else if waits {
			all = append(all, one)
		}
	}
	return all
}

// unread is a problem on this computer, not with the server.
type unread struct{ error }

func (s *sender) sendOne(ctx context.Context, server server, one copies.Copy) error {
	values, err := s.desk.values(ctx, runsIn(one)) // now, because there can be new ones since the start
	if errors.Is(err, errSecretsLost) {
		return s.giveUp(ctx, server, one)
	}
	if err != nil {
		return unread{fmt.Errorf("we can't make sure that no line holds a key or a secret: %w", err)}
	}
	cleaner := tool.NewCodeCleaner(s.home, values...)
	// Whoever takes back the approval of a folder doesn't want us to read it any more.
	allowed, shown := s.desk.rights(one.Project, one.Ticket)
	whole := api.NewRunChanges{Work: *work(one.Name, one.Branch, one.Result, true, tool.NewHider("", values...).Clean), Shown: shown, Files: []api.RunChange{}}
	if allowed {
		if err := s.read(ctx, one, cleaner, &whole); err != nil {
			return unread{err}
		}
	}
	run, _, _ := runOf(one.RunID) // the server knows only one run, whatever its stretches are called here
	lostAccess := func() bool {
		stillAllowed, stillShown := s.desk.rights(one.Project, one.Ticket)
		return allowed && !stillAllowed || whole.Shown && !stillShown
	}
	files := whole.Files
	for {
		piece, size := whole, 0
		piece.Files = []api.RunChange{}
		for len(files) > 0 {
			if size += sent(files[0]); size > mostInPiece && len(piece.Files) > 0 {
				break
			}
			piece.Files, files = append(piece.Files, files[0]), files[1:]
		}
		piece.Last = len(files) == 0
		// The person may have said no in the meantime.
		if lostAccess() {
			return s.sendOne(ctx, server, one) // it begins again, so the server forgets the earlier pieces
		}
		send := func() error {
			return server.ask(ctx, "POST", "/api/v1/runner/runs/"+run+"/changes", piece, http.StatusNoContent, nil)
		}
		err := send()
		// Older servers reject unknown fields before storing a piece. Retry
		// once without the optional label, preserving the diff and counts.
		if refusedWith(err, api.InvalidRequest) && slices.ContainsFunc(piece.Files, func(change api.RunChange) bool { return change.File.Prepared != nil }) {
			for i := range piece.Files {
				piece.Files[i].File.Prepared = nil
			}
			if lostAccess() {
				return s.sendOne(ctx, server, one)
			}
			err = send()
		}
		if refusedWith(err, api.NotFound) {
			break // the ticket was deleted, or this computer was connected again since
		}
		if err != nil {
			return err
		}
		if piece.Last {
			break
		}
	}
	if !allowed { // perhaps the folder is only away for now
		s.done[one.RunID] = true
		return nil
	}
	if err := replaceFile(s.path(one.RunID), nil); err != nil {
		return unread{err}
	}
	return nil
}

// giveUp tells the server that the changes of a run never come. A removed line can hold a secret that nobody
// knows any more. The names in here can too, so none is sent.
func (s *sender) giveUp(ctx context.Context, server server, one copies.Copy) error {
	run, _, _ := runOf(one.RunID)
	whole := api.NewRunChanges{
		Work: *work(one.Name, one.Branch, one.Result, true, func(string) string { return "[hidden]" }), Files: []api.RunChange{}, Last: true, Lost: new(true),
	}
	err := server.ask(ctx, "POST", "/api/v1/runner/runs/"+run+"/changes", whole, http.StatusNoContent, nil)
	if err != nil && !refusedWith(err, api.NotFound) {
		return err
	}
	if err := replaceFile(s.path(one.RunID), nil); err != nil {
		return unread{err}
	}
	s.desk.say("The page can't show what changed in %s, because %s. The work is on the branch %s.\n", quoted(one.Name), errSecretsLost, one.Branch)
	return nil
}

func sent(value any) int {
	text, _ := json.Marshal(value)
	return len(text)
}

// read compares the run with its beginning, and cleans everything. If the lines aren't shown, it doesn't
// even look at them.
func (s *sender) read(ctx context.Context, run copies.Copy, cleaner tool.CodeCleaner, whole *api.NewRunChanges) error {
	ctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	all, err := s.desk.copies.OpenChanges(ctx, run)
	if err != nil {
		return err
	}
	defer all.Close()
	if more := len(all.Files) - mostFiles; more > 0 {
		whole.More, all.Files = &more, all.Files[:mostFiles]
	}
	total := 0
	for i, one := range all.Files {
		file := api.ChangedFile{
			Number: i + 1, Name: cleaner.Name(one.Name), Kind: api.ChangedFileKind(one.Kind), Added: one.Added, Removed: one.Removed, Executable: one.Executable,
		}
		if one.Prepared {
			file.Prepared = new(true)
		}
		if one.OldName != "" {
			old := cleaner.Name(one.OldName)
			file.OldName = &old
		}
		parts, missing, err := partsOf(all, one, cleaner, whole.Shown)
		if err != nil {
			return err
		}
		if size := sent(parts); missing == "" && size > mostOfFile {
			missing = api.ChangedFileMissingLarge
		} else if missing == "" && total+size > mostOfRun {
			missing = api.ChangedFileMissingFull
		} else if missing == "" {
			total += size
		}
		if missing != "" {
			file.Missing, parts = &missing, []api.ChangePart{}
		}
		for _, part := range parts {
			file.Hidden += len(part.Hidden)
		}
		whole.Files = append(whole.Files, api.RunChange{File: file, Parts: parts})
	}
	return nil
}

func partsOf(all *copies.Changes, one copies.Change, cleaner tool.CodeCleaner, shown bool) (parts []api.ChangePart, missing api.ChangedFileMissing, err error) {
	parts = []api.ChangePart{}
	switch {
	case !shown:
		return parts, api.ChangedFileMissingOff, nil
	case tool.HoldsSecrets(one.Name) || tool.HoldsSecrets(one.OldName):
		return parts, api.ChangedFileMissingSecret, nil
	}
	found, err := all.Parts(one)
	switch {
	case errors.Is(err, copies.ErrNoText):
		return parts, api.ChangedFileMissingBinary, nil
	case errors.Is(err, copies.ErrLarge):
		return parts, api.ChangedFileMissingLarge, nil
	case err != nil:
		return nil, "", err
	}
	for _, part := range found {
		lines, hidden := cleaner.Lines(part.Lines, one.Name, one.OldName)
		parts = append(parts, api.ChangePart{OldStart: part.OldStart, NewStart: part.NewStart, Lines: lines, Hidden: append([]int{}, hidden...)})
	}
	return parts, "", nil
}
