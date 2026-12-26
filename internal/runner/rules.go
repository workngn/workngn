package runner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"workbench/internal/runner/kimi"
	"workbench/internal/visible"
)

// rules say what a run may do in one project. The computer's owner chooses them here, in a terminal or in the
// app's own window.
// They are a part of the approval of the folder, so they end with it. The server never hears of them.
type rules struct {
	From     string   `json:"from"`     // the branch that a copy starts from. Empty for the one that is open
	Prepare  string   `json:"prepare"`  // runs in each new copy, with all rights of the person
	Commands []string `json:"commands"` // such as "go test *"
	Read     []string `json:"read"`     // more folders that an agent may read, as full paths without links
	Websites []string `json:"websites"`
	// Show lets people read the changed lines on the server. Without a yes, it gets only names and numbers.
	Show bool `json:"show"`
	// Approve lets the computer's owner allow single commands on the page. Without a yes, whatever isn't in
	// Commands is refused, and nobody is asked.
	Approve bool `json:"approve,omitempty"`
	// Answers lets agents answer questions in the project's home channel, and quote its code there. So it
	// needs a yes of its own. No command asks for it yet.
	Answers bool `json:"answers,omitempty"`
	// OpenCode lets agents that work with OpenCode into this folder. It holds less tightly than Claude Code, so
	// it needs a yes of its own. The terminal and the app ask for it once this program may start it, see
	// tool.OpenCodeIsOn.
	OpenCode bool `json:"openCode,omitempty"`
	// Codex is the same for agents that work with Codex. The terminal and the app ask for it once this program may
	// start it, see tool.CodexIsOn.
	Codex bool `json:"codex,omitempty"`
	// Kimi is the same for agents that work with Kimi, see tool.KimiIsOn.
	Kimi bool `json:"kimi,omitempty"`

	asks string // the company that answers OpenCode, or nothing. Only for the question, and never saved
}

// Rules shows the rules of a project. With change, it asks for new ones, and saves them after a yes.
func (r *Runner) Rules(ctx context.Context, prefix string, change bool) error {
	computer, err := r.connectedComputer()
	if err != nil {
		return err
	}
	list, err := r.store.loadFolders(*computer)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(list, func(one approval) bool { return strings.EqualFold(one.Prefix, strings.TrimSpace(prefix)) })
	if at < 0 && r.app != nil {
		return fmt.Errorf("no folder is allowed for %s", quoted(prefix))
	}
	if at < 0 {
		return fmt.Errorf("no folder is allowed for %s. Allow one first: %s allow <project> <folder>", quoted(prefix), ProgramName())
	}
	mine := list[at]
	if err := r.stillThere(mine.Folder); err != nil {
		if r.app == nil {
			return folderAdvice(mine, err)
		}
		return err
	}
	if r.app != nil {
		return r.rulesForApp(ctx, *computer, mine)
	}
	now := mine.Rules
	if now != nil {
		copied := *now // the ones that were shown stay as they are, see saveRules
		now = &copied
		now.Read = r.readable(now.Read, mine.Folder.Path)
		r.say("The rules for %s, %s\n\n", mine.Prefix, quoted(mine.Project))
	} else {
		r.say("There are no rules for %s, %s. An agent can change files in its copy, but it can't run the project's tests.\nA suggestion, which doesn't count yet:\n\n",
			mine.Prefix, quoted(mine.Project))
		now = r.suggest(mine.Folder.Path)
	}
	r.showRules(*now)
	if !change {
		r.say("\nTo choose rules, run: %s rules %s --change\n", ProgramName(), mine.Prefix)
		return nil
	}
	w := openWindow(r.in, r.out)
	chosen, err := r.chooseRules(ctx, w, mine.Folder.Path, *now)
	if err != nil {
		return err
	}
	chosen.asks = r.openCodeAsks()
	r.say("\nThe new rules for %s\n\n", mine.Prefix)
	r.showRules(chosen)
	r.say("\n%s\n", chosen.risks())
	if !w.isYes(ctx, "Save these rules?") {
		r.say("\n")
		return w.cancelled(errors.New("nothing was changed"))
	}
	if err := r.saveRules(ctx, *computer, mine, chosen); err != nil {
		return err
	}
	r.say("\nSaved. %s\n", rulesTiming)
	return nil
}

// changedRules says that somebody else has changed the rules since the person saw them.
type changedRules struct{ now approval }

func (c changedRules) Error() string {
	return fmt.Sprintf("the rules were changed in the meantime, so nothing was saved. To see them, run: %s rules %s", ProgramName(), c.now.Prefix)
}

// sameRules compares two sets of rules as they are saved. A project can also have none yet.
func sameRules(one, two *rules) bool {
	if one == nil || two == nil {
		return one == two
	}
	return one.typed() == two.typed() && one.Answers == two.Answers
}

// saveRules looks at everything once more, because the question can stay open for hours. What the person was shown
// is in mine. If other rules count by now, it saves nothing and returns changedRules.
func (r *Runner) saveRules(ctx context.Context, computer saved, mine approval, chosen rules) error {
	seen := chosen.Read
	if err := errors.Join(r.stillThere(mine.Folder), r.checkRules(mine.Folder.Path, &chosen)); err != nil {
		return err
	}
	if !slices.Equal(seen, chosen.Read) {
		return errors.New("a folder that an agent may read leads somewhere else now, so nothing was changed")
	}
	return r.changeFolders(ctx, computer, func(list []approval) ([]approval, error) {
		at := slices.IndexFunc(list, func(one approval) bool { return one.ID == mine.ID })
		if at < 0 {
			return nil, errors.New("the folder was taken back or allowed again in the meantime, so nothing was changed")
		}
		if !sameRules(list[at].Rules, mine.Rules) {
			return nil, changedRules{list[at]}
		}
		list[at].Rules = &chosen
		return list, nil
	})
}

// ruleLine is one choice as people read it, and what a yes to it exposes.
type ruleLine struct {
	Label string `json:"name"`
	Value string `json:"value"`
	Risk  string `json:"risk"`
}

// lines are the choices in the order in which they are asked for. The terminal and the app show the same.
func (now rules) lines(most string) []ruleLine {
	or := func(text, empty string) string {
		if text == "" {
			return empty
		}
		return text
	}
	all := []ruleLine{
		{"Starts from", or(now.From, "the branch that is open in the project"), ""},
		{"Prepare with", or(now.Prepare, "nothing"), ""},
		{"Commands", or(strings.Join(now.Commands, ", "), "none added"), ""},
		{"May also read", or(strings.Join(now.Read, ", "), "nothing"), ""},
		{"Websites", or(strings.Join(now.Websites, ", "), "none"), ""},
		{"Show changes", yesOrNo(now.Show), ""},
		{"Approve on the page", yesOrNo(now.Approve), ""},
		{"Limits", most, ""},
	}
	if now.Answers { // not offered yet, so a no isn't worth a line
		all = append(all, ruleLine{"Answers in chat", "yes", ""})
	}
	if now.OpenCode { // the same
		all = append(all, ruleLine{"OpenCode", "yes", ""})
	}
	if now.Codex {
		all = append(all, ruleLine{"Codex", "yes", ""})
	}
	if now.Kimi {
		all = append(all, ruleLine{"Kimi", "yes", ""})
	}
	for i := range all {
		all[i].Risk = now.risk(all[i].Label)
	}
	return all
}

// limitsLine names what agents may use on this computer. The rules of one project don't change it.
func (r *Runner) limitsLine() string {
	chosen, err := r.spending().limits()
	if err == nil {
		return chosen.String()
	}
	const warning = "unknown, because their file can't be read. No agent starts until it can"
	if r.app != nil {
		return warning
	}
	return warning + ". To see why, run: " + ProgramName() + " rules"
}

func (r *Runner) showRules(now rules) {
	for _, one := range now.lines(r.limitsLine()) {
		r.say("%-21s%s\n", one.Label, one.Value)
	}
}

func yesOrNo(is bool) string {
	if is {
		return "yes"
	}
	return "no"
}

// projectRisk stands in every question whose yes lets the project's file leave the computer.
const projectRisk = "An agent gets the project's CLAUDE.md or AGENTS.md, as it is committed. Everyone who can see the ticket can read that text in Workngn, " +
	"also people who can't open the project. Known kinds of keys are hidden before, but that can't catch everything."

// macRisk is a gap for every coding tool on a Mac: we found no rule of its sandbox that closes it, see docs/architecture.md.
const macRisk = "On a Mac, a command can also read the start settings (environment variables) of your other programs, where keys often stand. The sandbox of macOS can't prevent that. " +
	"So don't keep keys in the start settings of your terminal while agents work."

// codexCostRisk stands wherever people allow Codex or choose limits.
const codexCostRisk = "With Codex, a run can go past its cost limit, because we learn what a request cost only when it's over. One long answer of an expensive model can cost many dollars."

// openCodeCostRisk stands wherever people let OpenCode ask a company.
const openCodeCostRisk = "What a run costs is our estimate, from the company's price list. A run can go a little past its cost limit, by one request."

const rulesTiming = "New rules count when a run starts, or goes on after a question. “Show changes” counts at once, also for a run that works now."

// alwaysRisks count for every choice.
var alwaysRisks = []string{"Everyone who can use an agent on this computer works with these rules.", rulesTiming, projectRisk}

// risk says plainly what a yes to one of the lines means, or nothing.
func (now rules) risk(name string) string {
	switch {
	case name == "Prepare with" && now.Prepare != "" && now.From == "":
		return "The prepare command won't run until you also choose a branch. The one that is open could be an agent's work."
	case name == "Prepare with" && now.Prepare != "":
		return "The prepare command runs in every new copy with all your rights, outside the sandbox. It also starts the project's own scripts. Only a Workngn on this same computer stays closed to it, and beside one, it can't use Docker or other programs for containers, or change what your terminal and your sign-in start. It can still change other files that you start later, such as Git hooks or programs in your home folder, and those then reach that Workngn too."
	case name == "Commands" && len(now.Commands) > 0:
		return "A permitted command can start any other, because the agent writes the files that it runs, for example the tests. " +
			"The sandbox limits what they can do, but it isn't a perfect protection. Allow this only for projects and people you trust. " + macRisk
	case name == "May also read" && len(now.Read) > 0:
		return "Everything in the folders that it may also read can end up in the run's log, which everyone who can see the ticket can read, and in what Claude Code sends to Anthropic."
	case name == "Websites" && len(now.Websites) > 0:
		return "Every website is also a way out: an agent can send there whatever it can read, such as the project's code."
	case name == "Show changes" && now.Show:
		return "Everyone who can see the ticket can read the changed code, also people who can't open the project. The server keeps it for 90 days. " +
			"Known kinds of keys are hidden before, but that can't catch everything."
	case name == "Answers in chat" && now.Answers:
		return "Agents answer questions in the project's channel. An answer can quote the project's code, and everyone in the channel can read it."
	case name == "OpenCode" && now.OpenCode:
		company := ""
		if now.asks != "" {
			company = "OpenCode sends what an agent reads to " + now.asks + ", and every run costs money on your key there. " + openCodeCostRisk + " "
		}
		return company + "OpenCode has no protection of its own, so it runs inside another program, Sandbox Runtime. That holds less tightly than Claude Code, in two ways. " +
			"On a Mac, an agent's commands can reach every program that listens on this computer, for example a local database without a password. " +
			"And its commands can change what OpenCode remembers of the session, and use the AI service themselves, up to the cost limit."
	case name == "Codex" && now.Codex:
		return "Codex sends what an agent reads to OpenAI. It holds less tightly than Claude Code, in two ways. " +
			"An agent can run every command, not only those in your list, and nobody is asked. The sandbox still limits what a command can do. " + macRisk + " " +
			codexCostRisk
	case name == "Kimi" && now.Kimi:
		return "Kimi sends what an agent reads to Moonshot AI, and every run costs money on your key there. " + kimi.Training + " " + openCodeCostRisk +
			" Kimi has no protection of its own, so it runs inside another program, Sandbox Runtime. That holds less tightly than Claude Code: " +
			"an agent's commands can change what Kimi remembers of the session, and use the AI service themselves, up to the cost limit. " + macRisk
	case name == "Approve on the page" && now.Approve:
		return "Agents can ask you for a command, and you allow or refuse it in Workngn. Whoever gets into your account there could allow commands in your name. " +
			"They would run with the same protections, and open no other folder and no other website."
	}
	return ""
}

func (now rules) risks() string {
	all := slices.Clone(alwaysRisks)
	for _, one := range now.lines("") {
		if one.Risk != "" {
			all = append(all, one.Risk)
		}
	}
	return "- " + strings.Join(all, "\n- ")
}

// chooseRules asks for one rule after the other.
func (r *Runner) chooseRules(ctx context.Context, w *window, project string, now rules) (rules, error) {
	r.say("\nPress Enter to keep what is shown above, or type - for nothing.\n")
	for _, one := range []struct {
		question string
		set      func(chosen *rules, typed string)
	}{
		{"Which branch does each run start from? Not one of an agent. If you have merged an agent's work into the branch, that is your yes to it, also to its scripts.", func(chosen *rules, typed string) { chosen.From = typed }},
		{"Which command prepares a new copy, for example by installing packages? It runs with all your rights, outside the sandbox.", func(chosen *rules, typed string) { chosen.Prepare = typed }},
		{`Which other commands may an agent run? Put commas between them. "go test *" allows everything that begins with go test. Even without any, it can create, move and remove files in its copy, and Codex can run any command in its sandbox.`,
			func(chosen *rules, typed string) { chosen.Commands = parts(typed) }},
		{"Which folders may it also read? Everything in them can end up in the run's log and in what Claude Code sends to Anthropic. Put commas between them.", func(chosen *rules, typed string) { chosen.Read = parts(typed) }},
		{"Which websites may its commands reach, for example example.com? Put commas between them.",
			func(chosen *rules, typed string) { chosen.Websites = parts(strings.ToLower(typed)) }},
	} {
		for try := 1; ; try++ {
			typed, ok := w.answer(ctx, "\n"+one.question, "\n> ")
			if !ok {
				return now, w.cancelled(errors.New("nothing was changed"))
			}
			chosen := now
			switch typed = strings.TrimSpace(typed); typed {
			case "":
			case "-":
				one.set(&chosen, "")
			default:
				one.set(&chosen, typed)
			}
			err := r.checkRules(project, &chosen)
			if err == nil {
				now = chosen
				break
			}
			if try == 3 {
				return now, fmt.Errorf("%w. Run the command again to correct the rule", err)
			}
			r.warn("%s\n", Sentence(err))
		}
	}
	type choice struct {
		question string
		is       *bool
	}
	choices := []choice{
		{"May people read the changed code in Workngn? Everyone who can see the ticket can read it then, also people who can't open the project. Type yes or no.", &now.Show},
		{"May an agent ask you for a command that isn't in your list? You decide in Workngn each time, and nobody else can. Type yes or no.", &now.Approve},
	}
	if r.codexOn {
		choices = append(choices, choice{"May agents work here with Codex? It sends what they read to OpenAI, and it holds less tightly than Claude Code. Before you save, you see how. Type yes or no.", &now.Codex})
	}
	if r.openCodeOn {
		choices = append(choices, choice{"May agents work here with OpenCode? It holds less tightly than Claude Code. Before you save, you see how. Type yes or no.", &now.OpenCode})
	}
	if r.kimiOn {
		choices = append(choices, choice{"May agents work here with Kimi? It sends what they read to Moonshot AI, and it holds less tightly than Claude Code. " + kimi.Training + " Before you save, you see more. Type yes or no.", &now.Kimi})
	}
	for _, one := range choices {
		if err := r.chooseYes(ctx, w, one.question, one.is); err != nil {
			return now, err
		}
	}
	return now, nil
}

// chooseYes changes a yes or no. Enter keeps it.
func (r *Runner) chooseYes(ctx context.Context, w *window, question string, is *bool) error {
	for try := 1; ; try++ {
		typed, ok := w.answer(ctx, "\n"+question, "\n> ")
		if !ok {
			return w.cancelled(errors.New("nothing was changed"))
		}
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "":
			return nil
		case "yes":
			*is = true
			return nil
		case "no", "-":
			*is = false
			return nil
		}
		if try == 3 {
			return errors.New("that was neither yes nor no. Run the command again and type yes or no")
		}
		r.warn("Type yes or no.\n")
	}
}

func parts(typed string) (all []string) {
	for part := range strings.SplitSeq(typed, ",") {
		if part = strings.TrimSpace(part); part != "" {
			all = append(all, part)
		}
	}
	return all
}

// rulesFor returns the rules that count for a run right now, or nil. A folder that has gone or changed
// since the yes is left out: then the agent can read less, and never more.
func (r *Runner) rulesFor(projectID string) (*rules, error) {
	computer, err := r.connectedComputer()
	if err != nil {
		return nil, err
	}
	list, err := r.store.loadFolders(*computer)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(list, func(one approval) bool { return one.ProjectID == projectID })
	if at < 0 || list[at].Rules == nil {
		return nil, nil
	}
	now, project := *list[at].Rules, list[at].Folder.Path
	now.Read = r.readable(now.Read, project)
	return &now, nil
}

// readable leaves out the folders that an agent can't read any more, and says which.
func (r *Runner) readable(folders []string, project string) []string {
	return slices.DeleteFunc(slices.Clone(folders), func(folder string) bool {
		real, err := r.mayRead(folder, project)
		if err == nil && real != folder {
			err = errors.New("it leads somewhere else now")
		}
		if err != nil {
			r.warn("The agent can't read %s: %v. Check the path and the project rules.\n", folder, err)
		}
		return err != nil
	})
}

// approves says if the computer's owner can allow commands of this project on the page right now.
func (r *Runner) approves(projectID string) bool {
	now, err := r.rulesFor(projectID)
	return err == nil && now != nil && now.Approve
}

const mostRules = 50 // of one kind

// checkRules refuses what can't be allowed. It also writes folders in the way of the disk.
func (r *Runner) checkRules(project string, now *rules) error {
	// The app receives only the text of a refusal. Name the field in both places.
	for _, list := range []struct {
		label string
		count int
	}{{"Commands", len(now.Commands)}, {"May also read", len(now.Read)}, {"Websites", len(now.Websites)}} {
		if list.count > mostRules {
			return fmt.Errorf("%s: these are too many. %d are possible", list.label, mostRules)
		}
	}
	if err := goodBranch(project, now.From); now.From != "" && err != nil {
		return fmt.Errorf("Starts from: %w", err)
	}
	if visible.Text(now.Prepare) != now.Prepare || len(now.Prepare) > 500 {
		return errors.New("Prepare with: the prepare command is too long or has characters that can't be shown here. Put it into a script of the project")
	}
	for _, command := range now.Commands {
		if err := goodCommand(command); err != nil {
			return fmt.Errorf("Commands: %w", err)
		}
	}
	for _, website := range now.Websites {
		if err := goodWebsite(website); err != nil {
			return fmt.Errorf("Websites: %w", err)
		}
	}
	var real []string
	for _, folder := range now.Read {
		path, err := r.mayRead(folder, project)
		if err != nil {
			return fmt.Errorf("May also read: an agent can't read %s: %w", quoted(folder), err)
		}
		real = append(real, path)
	}
	now.Read = real
	return nil
}

// goodCommand accepts one command, perhaps with stars. Claude Code compares each part of a longer
// command by itself, so one rule for several would never fit.
func goodCommand(command string) error {
	first, _, _ := strings.Cut(command, " ")
	switch {
	case visible.Text(command) != command || len(command) > 200:
		return fmt.Errorf("the command %s is too long or has characters that can't be shown here", quoted(command))
	case first == "" || strings.Contains(first, "*"):
		return fmt.Errorf("%s would allow too much. Begin with the whole name of a program", quoted(command))
	case strings.ContainsAny(command, "()<>;|&$`\\"):
		return fmt.Errorf("%s has a character that isn't possible here. Allow each command by itself, or put them into a script", quoted(command))
	}
	return nil
}

var websiteName = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)

func goodWebsite(name string) error {
	if len(name) > 200 || !websiteName.MatchString(name) {
		return fmt.Errorf("%s isn't the name of a website, such as example.com or *.example.com", quoted(name))
	}
	return nil
}

var errBranchOfAnAgent = errors.New("this branch belongs to an agent, so its scripts could run with all your rights. Choose one of your own. You can merge the agent's work into it first")

// ofAnAgent compares only the name, in every spelling, because some disks don't tell them apart. After
// a merge, the person's own branch can have the same commit as an agent's, and that is fine.
func ofAnAgent(branch string) bool {
	first, _, _ := strings.Cut(branch, "/")
	return strings.EqualFold(first, "agent")
}

// goodBranch looks for the branch in Git's own files, so no program has to start.
func goodBranch(project, name string) error {
	missing := fmt.Errorf("the project has no branch named %s", quoted(name))
	if visible.Text(name) != name || strings.HasPrefix(name, "-") || strings.ContainsAny(name, " ~^:?*[\\") || !filepath.IsLocal(name) || filepath.Clean(name) != name {
		return missing
	}
	if ofAnAgent(name) {
		return errBranchOfAnAgent
	}
	git := filepath.Join(project, ".git")
	if _, err := os.Stat(filepath.Join(git, "reftable")); err == nil {
		return nil // a newer way to keep branches, which only Git can read. Each run asks Git anyway
	}
	if info, err := os.Lstat(filepath.Join(git, "refs", "heads", name)); err == nil && info.Mode().IsRegular() {
		return nil
	}
	packed, err := os.ReadFile(filepath.Join(git, "packed-refs"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for line := range strings.Lines(string(packed)) {
		if _, ref, ok := strings.Cut(strings.TrimSpace(line), " "); ok && ref == "refs/heads/"+name {
			return nil
		}
	}
	return missing
}

// mayRead returns the real path of a folder that an agent may read. It refuses everything that is or
// holds a known place for keys, our own settings, the home folder, the project or the copies.
func (r *Runner) mayRead(folder, project string) (string, error) {
	if rest, ok := strings.CutPrefix(folder, "~/"); ok || folder == "~" {
		folder = filepath.Join(r.home, rest)
	}
	if !filepath.IsAbs(folder) {
		return "", errors.New("write the full path, or begin it with ~/")
	}
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", errors.New("it doesn't exist, or it can't be opened")
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return "", errors.New("it isn't a folder")
	}
	if real, err = spelling(real); err != nil {
		return "", err
	}
	if visible.Text(real) != real || strings.ContainsAny(real, `*?[]{}()!\,`) {
		return "", errors.New("its path has a character that isn't possible here")
	}
	if err := r.tooMuch(real); err != nil {
		return "", err
	}
	for _, closed := range []string{project, filepath.Join(r.home, "workbench-runs")} {
		for _, pair := range [][2]string{{closed, real}, {real, closed}} {
			found, err := holds(pair[0], pair[1])
			if errors.Is(err, fs.ErrNotExist) {
				continue // no copies yet
			}
			if err != nil {
				return "", err
			}
			if found {
				return "", fmt.Errorf("it is, holds or lies in %s, which stays closed", closed)
			}
		}
	}
	return real, nil
}
