package runner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"workbench/internal/api"
	"workbench/internal/visible"
)

// Agents may work on a project only in a folder that the person approved here, on their own computer.
// The list in this computer's file decides. The server gets a copy without the paths. It can take an
// approval back, but it can't add one or name a folder.

const folderLimit = 100

// folderLabel keeps the local path intact. The server accepts only visible.Text
// in a folder name, so spell out symbols it would refuse, such as emoji.
func folderLabel(path string) string {
	name := filepath.Base(path)
	if visible.Text(name) == name {
		return name
	}
	var label strings.Builder
	for _, r := range name {
		if r != ' ' && visible.Text(string(r)) == "" {
			fmt.Fprintf(&label, "[%U]", r)
		} else {
			label.WriteRune(r)
		}
	}
	if letters := []rune(label.String()); len(letters) > 255 {
		return string(letters[:254]) + "…"
	}
	return label.String()
}

// approval is one yes of the person.
type approval struct {
	ID        string `json:"id"` // new for each yes, so taking one back never hits a later one
	ProjectID string `json:"projectId"`
	Prefix    string `json:"prefix"` // as it was then
	Project   string `json:"project"`
	Folder    place  `json:"folder"`
	Rules     *rules `json:"rules,omitempty"` // nil until the person chooses some. Only this computer knows them
}

// Allow approves a folder for a project, after a yes in this window. It takes the place of the
// project's older folder, if there is one.
func (r *Runner) Allow(ctx context.Context, prefix, path string) error {
	computer, err := r.connectedComputer()
	if err != nil {
		return err
	}
	folder, err := r.look(path)
	if err != nil {
		return ending{"badFolder", err.Error()}
	}
	// First, what was removed on the page. Afterwards nobody can mistake the new yes for the old one.
	if err := r.syncFolders(ctx, *computer); err != nil {
		return err
	}
	project, err := r.serverAt(computer.Server, computer.Key).project(ctx, prefix)
	if refusedWith(err, api.NotFound) {
		return fmt.Errorf("you see no project with the prefix %s in the workspace %s. Check the prefix on the Projects page", quoted(prefix), quoted(computer.Workspace))
	}
	if err != nil {
		return err
	}
	if project.Id == "" || !strings.EqualFold(project.Prefix, strings.TrimSpace(prefix)) {
		return errNotWorkbench
	}
	yes := approval{ID: newApprovalID(), ProjectID: project.Id, Prefix: visible.Text(project.Prefix), Project: visible.Text(project.Name), Folder: folder}
	list, err := r.store.loadFolders(*computer)
	if err != nil {
		return err
	}
	r.say("\nProject:  %s, %s, in the workspace %s\nFolder:   %s\n", yes.Prefix, quoted(yes.Project), quoted(project.WorkspaceName), folder.Path)
	instead := ""
	for _, old := range list {
		if old.ProjectID == yes.ProjectID && old.Folder != folder {
			// A different folder at the same path also loses the old rules.
			instead = old.Folder.Path
			r.say("Instead of: %s\n", instead)
			r.say("The old folder's rules won't carry over.\n")
		}
	}
	r.say("\nAgents on this computer may then work on %s in a copy of this folder.\n"+
		"The project's own scripts and programs can run on this computer, with your rights. They can do everything that you can do on it.\n%s\n"+projectRisk+"\n"+
		"People who can see the project also see the folder's name, %s, but not where it is.\n", yes.Prefix, whoElse(project.People), quoted(folderLabel(folder.Path)))
	var allowed bool
	if r.app != nil {
		people := []string{} // never null
		for _, name := range project.People {
			people = append(people, visible.Text(name))
		}
		allowed = r.askApp(ctx, "folderQuestion", fields{
			"server": computer.Server, "prefix": yes.Prefix, "project": yes.Project, "workspace": visible.Text(project.WorkspaceName),
			"folder": folder.Path, "instead": instead, "people": people, "name": folderLabel(folder.Path),
		})
	} else {
		w := openWindow(r.in, r.out)
		allowed = w.isYes(ctx, "Allow it?")
		if w.ended {
			return w.cancelled(ending{"refused", "no new folder was allowed"})
		}
	}
	if !allowed {
		r.say("\n")
		return ending{"refused", "no new folder was allowed. To try again, run " + ProgramName() + " allow <project> <folder>"}
	}
	// The question can stay open for hours.
	if now, err := r.look(folder.Path); err != nil {
		return ending{"badFolder", err.Error()}
	} else if now != folder {
		return ending{"badFolder", "the folder changed in the meantime, so nothing was allowed. Try again"}
	}
	if err := r.addFolder(ctx, *computer, yes); err != nil {
		return err
	}
	r.say("\nAllowed. To take it back: %s forbid %s\n", ProgramName(), yes.Prefix)
	r.tellServer(ctx, *computer)
	return nil
}

// whoElse names the people a new folder opens to, besides the computer's owner.
func whoElse(people []string) string {
	const shown = 10
	var names []string
	for _, name := range people[:min(len(people), shown)] {
		names = append(names, quoted(name))
	}
	switch more := len(people) - shown; {
	case len(people) == 0:
		return "Nobody else can use an agent on this computer now. If you share one, they can work with this folder too."
	case more > 0:
		return fmt.Sprintf("Besides you, %s and %d more can use an agent on this computer, and so can work with this folder.", strings.Join(names, ", "), more)
	case len(names) == 1:
		return "Besides you, " + names[0] + " can use an agent on this computer, and so can work with this folder."
	default:
		return "Besides you, " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " can use an agent on this computer, and so can work with this folder."
	}
}

// Forbid takes an approval back. It works without the server too.
func (r *Runner) Forbid(ctx context.Context, prefix string) error {
	computer, err := r.connectedComputer()
	if err != nil {
		return err
	}
	var gone []approval
	err = r.changeFolders(ctx, *computer, func(list []approval) ([]approval, error) {
		return slices.DeleteFunc(list, func(one approval) bool {
			match := strings.EqualFold(one.Prefix, strings.TrimSpace(prefix))
			if match {
				gone = append(gone, one)
			}
			return match
		}), nil
	})
	if err != nil {
		return err
	}
	if len(gone) == 0 && r.app != nil {
		return fmt.Errorf("no folder is allowed for %s", quoted(prefix))
	}
	if len(gone) == 0 {
		return fmt.Errorf("no folder is allowed for %s. To see the list, run: %s folders", quoted(prefix), ProgramName())
	}
	for _, one := range gone {
		r.say("No new work starts for %s in %s. The folder itself stays as it is.\n", one.Prefix, one.Folder.Path)
	}
	r.tellServer(ctx, *computer)
	return nil
}

// Folders shows every approved folder, and checks each one again. The app also gets the other projects
// that the person can choose from.
func (r *Runner) Folders(ctx context.Context) error {
	computer, err := r.connectedComputer()
	if err != nil {
		return err
	}
	r.tellServer(ctx, *computer) // something may have been removed on the page
	list, err := r.store.loadFolders(*computer)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		r.say("No folder is allowed, so agents can't work on this computer.\nTo allow one, run: %s allow <project's prefix> <folder>\n", ProgramName())
	}
	shown := []fields{} // never null
	for _, one := range list {
		problem := ""
		r.say("%s, %s\n    %s\n", one.Prefix, quoted(one.Project), one.Folder.Path)
		if err := r.stillThere(one.Folder); err != nil {
			problem = Sentence(err)
			r.warn("%s: Not used: %v.\n", one.Prefix, folderAdvice(one, err))
		}
		shown = append(shown, fields{"prefix": one.Prefix, "project": one.Project, "folder": one.Folder.Path, "problem": problem})
	}
	if r.app != nil {
		choices, err := r.serverAt(computer.Server, computer.Key).choices(ctx)
		if err != nil {
			r.app.but = "The other projects can't be loaded now, so the list has only the allowed folders."
		}
		for _, one := range choices {
			if !slices.ContainsFunc(list, func(old approval) bool { return old.ProjectID == one.Id }) {
				shown = append(shown, fields{"prefix": visible.Text(one.Prefix), "project": visible.Text(one.Name), "folder": "", "problem": ""})
			}
		}
	}
	r.tell("folders", fields{"server": computer.Server, "workspace": computer.Workspace, "list": shown})
	return nil
}

func folderAdvice(one approval, err error) error {
	return fmt.Errorf("%w. To use a new folder, run: %s allow %s <folder>", err, ProgramName(), one.Prefix)
}

// Folder returns the approved folder of a project, as a full path without links. Every run must ask
// this right before it uses the folder. An error means that nothing may start.
func (r *Runner) Folder(projectID string) (string, error) {
	computer, err := r.connectedComputer()
	if err != nil {
		return "", err
	}
	list, err := r.store.loadFolders(*computer)
	if err != nil {
		return "", err
	}
	for _, one := range list {
		if one.ProjectID == projectID {
			if err := r.stillThere(one.Folder); err != nil {
				return "", err
			}
			return one.Folder.Path, nil
		}
	}
	return "", errors.New("no folder on this computer is allowed for this project")
}

// Projects returns the IDs of all projects whose folder can be used right now.
func (r *Runner) Projects() ([]string, error) { return r.projects(false) }

// claimProjects adds the projects whose folder is gone. Their tickets are taken and refused, so that they
// say why instead of waiting for ever. Never use it for an agent that works.
func (r *Runner) claimProjects() ([]string, error) { return r.projects(true) }

func (r *Runner) projects(claim bool) (ids []string, err error) {
	computer, err := r.connectedComputer()
	if err != nil {
		return nil, err
	}
	list, err := r.store.loadFolders(*computer)
	if err != nil {
		return nil, err
	}
	for _, one := range list {
		err := r.stillThere(one.Folder)
		if err == nil || claim && (errors.Is(err, errMissingGit) || errors.Is(err, errMissingFolder) && !isAway(one.Folder.Path)) {
			ids = append(ids, one.ProjectID)
		}
	}
	return ids, nil
}

// isAway says that the place around a folder is missing too, as with a drive that isn't connected. It can
// come back by itself, so the tickets wait for it.
func isAway(folder string) bool {
	_, err := os.Stat(filepath.Dir(folder))
	return errors.Is(err, fs.ErrNotExist)
}

func (r *Runner) connectedComputer() (*saved, error) {
	computer, err := r.store.load()
	if err == nil && (computer == nil || computer.Unfinished) {
		err = notConnected()
	}
	return computer, err
}

func (r *Runner) addFolder(ctx context.Context, computer saved, yes approval) error {
	return r.changeFolders(ctx, computer, func(list []approval) ([]approval, error) {
		list = slices.DeleteFunc(list, func(one approval) bool {
			if one.ProjectID == yes.ProjectID && one.Folder == yes.Folder {
				yes.Rules = one.Rules // the same folder again
			}
			return one.ProjectID == yes.ProjectID
		})
		if len(list) >= folderLimit {
			return nil, fmt.Errorf("this computer already has %d allowed folders. Forbid one first", folderLimit)
		}
		return append(list, yes), nil
	})
}

// changeFolders changes the list while no other window can.
func (r *Runner) changeFolders(ctx context.Context, computer saved, change func([]approval) ([]approval, error)) error {
	unlock, err := r.store.lockFolders(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return r.changeLocked(computer, change)
}

func (r *Runner) changeLocked(computer saved, change func([]approval) ([]approval, error)) error {
	if r.goneFromFile(computer) {
		return errOtherWindow
	}
	list, err := r.store.loadFolders(computer)
	if err != nil {
		return err
	}
	if list, err = change(list); err != nil {
		return err
	}
	return r.store.saveFolders(computer, list)
}

// tellServer sends the list, if that works now. If not, the server gets it as soon as this computer
// goes online, because the list here counts anyway.
func (r *Runner) tellServer(ctx context.Context, computer saved) {
	if err := r.syncFolders(ctx, computer); err != nil {
		r.warn("The page may show an older list. %s\n", TerminalProblem(err))
		if r.app != nil {
			r.app.but = "The page may show an older list."
		}
	}
}

// syncFolders sends the list to the server, and removes what was taken back on the page. It holds the
// lock all the time, so that an older list never arrives after a newer one.
func (r *Runner) syncFolders(ctx context.Context, computer saved) error {
	unlock, err := r.store.lockFolders(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	server := r.serverAt(computer.Server, computer.Key)
	for {
		list, err := r.store.loadFolders(computer)
		if err != nil {
			return err
		}
		removed, err := server.saveFolders(ctx, list)
		if err != nil {
			return err
		}
		var gone []approval
		for _, one := range list {
			if slices.Contains(removed, one.ID) {
				gone = append(gone, one)
			}
		}
		if len(gone) == 0 {
			return nil // also if the server names something that isn't in the list
		}
		err = r.changeLocked(computer, func(list []approval) ([]approval, error) {
			return slices.DeleteFunc(list, func(one approval) bool { return slices.Contains(removed, one.ID) }), nil
		})
		if err != nil {
			return err
		}
		r.wakeUp() // an agent may work in one of them, see checkFolder
		for _, one := range gone {
			r.say("The folder for %s was removed on the page: %s\n", one.Prefix, one.Folder.Path)
		}
	}
}

func (s server) project(ctx context.Context, prefix string) (project api.RunnerProject, err error) {
	err = s.ask(ctx, "GET", "/api/v1/runner/projects/"+url.PathEscape(prefix), nil, 200, &project)
	return project, err
}

func (s server) choices(ctx context.Context) ([]api.RunnerChoice, error) {
	var reply api.RunnerChoices
	err := s.ask(ctx, "GET", "/api/v1/runner/projects", nil, 200, &reply)
	return reply.Projects, err
}

func (s server) saveFolders(ctx context.Context, list []approval) (removed []string, err error) {
	body := api.RunnerFolderList{Folders: []api.RunnerFolder{}}
	for _, one := range list {
		body.Folders = append(body.Folders, api.RunnerFolder{ApprovalId: one.ID, ProjectId: one.ProjectID, Name: folderLabel(one.Folder.Path), Answers: one.Rules.allowAnswers()})
	}
	var reply api.RemovedFolders
	err = s.ask(ctx, "PUT", "/api/v1/runner/folders", body, 200, &reply)
	return reply.Removed, err
}

// newApprovalID returns a random ID in the usual form (UUID, version 4).
func newApprovalID() string {
	var id [16]byte
	rand.Read(id[:]) // it never fails
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
