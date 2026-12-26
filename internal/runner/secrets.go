package runner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

// An agent's secrets come from its owner, through our server, right before each start. Their values are only
// in this program's memory: never in a file, an argument or a text of ours.

// noSecrets says why the agent's secrets couldn't be there. It never works without them silently.
type noSecrets struct{ error }

// agentSecret is one that the agent may use at one website.
type agentSecret struct {
	Name, Website string
	value         Key
}

const (
	mostSecrets  = 20
	secretAnswer = 100_000 // bytes. A value has 4,000 characters at most, and some need six bytes or more
)

var (
	secretName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,99}$`)
	secretSite = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)
	// Programs find a secret under its name. With one of these, a secret would change what they start or load.
	otherUse = regexp.MustCompile(`^(PATH|HOME|SHELL|USER|TMPDIR|IFS|ENV|BASH_ENV|EDITOR|PAGER|(LD|DYLD|CLAUDE|ANTHROPIC)_.*|(HTTPS?|ALL|NO)_PROXY|SSL_CERT_.*` +
		`|GIT_(SSH|SSH_COMMAND|EXEC_PATH|CONFIG.*|EDITOR|SEQUENCE_EDITOR|PAGER|ASKPASS|PROXY_COMMAND|TEMPLATE_DIR|EXTERNAL_DIFF|DIR|WORK_TREE)` +
		`|NODE_(OPTIONS|PATH|EXTRA_CA_CERTS)|PYTHON(PATH|HOME|STARTUP)|RUBY(OPT|LIB)|PERL5(OPT|LIB)|JAVA_TOOL_OPTIONS)$`)
)

// giveSecrets fetches the secrets that the yes to this run was about. Before the first one, it notes that the run
// has some. Each value goes to the known ones at once, so that the hider has it before anything else is said,
// written or sent. Everyone who sees the ticket can read what we tell, so that has no name of a secret.
func giveSecrets(ctx context.Context, from server, run api.RunForRunner, notes *secretNotes, tell func(tool.Event)) (list []agentSecret, err error) {
	if run.Text.Secrets == nil || len(*run.Text.Secrets) == 0 {
		return nil, nil
	}
	if _, risky, err := checkAddress(from.address, true); err != nil || risky {
		return nil, noSecrets{errors.New("the server's address has no https, so others on the network could read the agent's secrets")}
	}
	wanted := *run.Text.Secrets
	if len(wanted) > mostSecrets {
		return nil, noSecrets{errNotWorkbench}
	}
	for i, one := range wanted {
		if !secretName.MatchString(one.Name) || len(one.Website) > 200 || !secretSite.MatchString(one.Website) ||
			slices.ContainsFunc(wanted[:i], func(other api.AgentTextSecret) bool { return other.Name == one.Name }) {
			return nil, noSecrets{errNotWorkbench}
		}
		if otherUse.MatchString(one.Name) {
			return nil, noSecrets{fmt.Errorf("programs use the name %s for something else. Enter the secret under another name", quoted(one.Name))}
		}
	}
	if err := notes.write(localName(run)); err != nil {
		return nil, noSecrets{fmt.Errorf("couldn't note that the agent gets secrets: %w", err)}
	}
	gone := 0
	for _, one := range wanted {
		var got api.SecretForRun
		err := from.askUpTo(ctx, secretAnswer, "POST", "/api/v1/runner/runs/"+run.Id+"/secrets/"+one.Name, nil, http.StatusOK, &got)
		if err != nil {
			return nil, noSecrets{fmt.Errorf("couldn't get the secret %s: %w", quoted(one.Name), err)}
		}
		if got.Value == nil {
			gone++
			continue
		}
		notes.keys.add(*got.Value)
		// The server promises the same. The hider could miss anything else.
		if len(*got.Value) < 8 || !tool.CanHide(*got.Value) || strings.ContainsFunc(*got.Value, unseen) || got.Website != one.Website {
			return nil, noSecrets{errNotWorkbench}
		}
		list = append(list, agentSecret{one.Name, one.Website, keyFrom(*got.Value)})
	}
	if gone > 0 {
		tell(tool.Event{Kind: tool.Note, Text: fmt.Sprintf("The agent's owner took %s away, so the agent works without.", countSecrets(gone))})
	}
	if len(list) > 0 {
		tell(tool.Event{Kind: tool.Note, Text: fmt.Sprintf("The computer got %s for the agent from its owner.", countSecrets(len(list)))})
	}
	return list, nil
}

func countSecrets(number int) string {
	if number == 1 {
		return "1 secret"
	}
	return fmt.Sprintf("%d secrets", number)
}

// secretNotes remember on the disk which runs got secrets, but never a value or a name: each run has an empty
// file. The values are only in the memory of the program that fetched them. So after a crash, the note says that
// nobody knows any more what to look for in the files of that run. It stays until the run's copy is gone.
type secretNotes struct {
	folder string
	keys   *usedKeys
}

// errSecretsLost says why the files of a run can't get onto a branch, and its changes not to the server.
var errSecretsLost = errors.New("this program has ended since it got the agent's secrets, so it doesn't know them any more")

func (n *secretNotes) path(run string) string { return filepath.Join(n.folder, run) }

// write must come before the first value.
func (n *secretNotes) write(run string) error {
	if err := n.check(run); err != nil {
		return err
	}
	if err := os.MkdirAll(n.folder, 0o700); err != nil {
		return err
	}
	if err := replaceFile(n.path(run), nil); err != nil {
		return err
	}
	n.keys.knowSecretsOf(run)
	return nil
}

// check returns errSecretsLost if one of the runs got secrets that this program doesn't know.
func (n *secretNotes) check(runs ...string) error {
	for _, run := range runs {
		_, err := os.Lstat(n.path(run))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return fmt.Errorf("find out if the agent got secrets: %w", err)
		case !n.keys.knowsSecretsOf(run):
			return errSecretsLost
		}
	}
	return nil
}

// tidyNotes removes the notes of runs that have no copy any more, and whose changes don't wait. While there is a
// copy, a file in it can still hold a secret of any run that worked there. The values stay in memory.
//
// Another program of ours may do the same, or start a run. The copy always comes before the note. So we first
// look which notes there are, and only then for the copies.
func (d desk) tidyNotes(sent string) {
	files, _ := os.ReadDir(d.notes.folder) // it isn't there before the first secret
	if len(files) == 0 {
		return
	}
	needs, err := d.runsWithCopy()
	if err != nil {
		return
	}
	for _, file := range files {
		waits, err := os.Stat(filepath.Join(sent, file.Name()))
		if err == nil && waits.Size() > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if _, _, ok := runOf(file.Name()); ok && !needs[file.Name()] {
			os.Remove(d.notes.path(file.Name())) // the next time finds it again
		}
	}
}

// tidyMemory removes what Codex, OpenCode or Kimi remembers of runs that have no copy any more, because everything that was
// said is in there. folder is that tool's own. Each session has a folder with the name of its first run. While there is a copy, a run can go on with it.
// As in tidyNotes, the copy comes first, so we look for the copies last. After an error, something may be left.
func (d desk) tidyMemory(folder string) error {
	folders, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) { // there was no run with this tool yet
		return nil
	}
	if err != nil || len(folders) == 0 {
		return err
	}
	needs, err := d.runsWithCopy()
	if err != nil {
		return err
	}
	for _, one := range folders {
		if _, _, ok := runOf(one.Name()); !ok || !one.IsDir() || needs[one.Name()] {
			continue
		}
		err = errors.Join(err, os.RemoveAll(filepath.Join(folder, one.Name())))
	}
	return err
}

// memoryTidier is tidyMemory for all these tools, for somebody who calls it again and again. It says the same problem
// only once.
func (d desk) memoryTidier() func() {
	said := map[tool.Name]string{}
	return func() {
		for name, folder := range map[tool.Name]string{tool.Codex: d.codex, tool.OpenCode: d.openCode, tool.Kimi: d.kimi} {
			problem := ""
			if err := d.tidyMemory(folder); err != nil {
				problem = visible.Text(err.Error())
			}
			if problem != "" && problem != said[name] {
				d.say("Couldn't remove what %s remembers of old runs: %s.\n", name.Title(), problem)
			}
			said[name] = problem
		}
	}
}

// runsWithCopy are all runs whose files or words can still be needed. After an error, nobody knows whose are missing.
func (d desk) runsWithCopy() (map[string]bool, error) {
	list, err := d.allCopies()
	needs := map[string]bool{}
	for _, one := range list {
		for _, run := range runsIn(one) {
			needs[run] = true
		}
	}
	return needs, err
}

// runsIn are all runs whose secrets can be in the files of a copy, or in what its agent remembers.
func runsIn(one copies.Copy) []string { return append(slices.Clone(one.Runs), one.RunID) }

// unseen is true for a letter that ends a line, or that the hider takes out of a text before it looks.
func unseen(letter rune) bool {
	return unicode.IsControl(letter) || unicode.In(letter, unicode.Cf, unicode.Zl, unicode.Zp)
}
