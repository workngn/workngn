package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"workbench/internal/models"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/tool"
)

// work is a job for Claude Code.
type work struct {
	tool.Job
	folders
}

// tools are the only ones that an agent gets.
func (job work) tools() []string {
	if job.OnlyReads {
		return []string{"Read", "Glob", "Grep"}
	}
	if job.Once != "" {
		return []string{"Bash", "Read"}
	}
	return []string{"Bash", "Read", "Edit", "Write"}
}

// ours are our own tools for the workspace, as Claude Code names them.
func (job work) ours() (names []string) {
	if job.Workspace != nil {
		for _, name := range job.Workspace.Tools {
			names = append(names, "mcp__"+job.Workspace.Name+"__"+name)
		}
	}
	return names
}

const mode = "dontAsk" // what isn't allowed is refused, and nobody has to answer

// With scrub, commands don't get an API key. But then Claude Code changes the mode to forced, and says so only in its
// first message. In that one, it would ask before everything that isn't allowed. Nobody can answer here: there are no
// hooks and no tool for the questions, and DenyAsking and an argument refuse them at once. So it refuses the same.
const (
	scrub  = "CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1"
	forced = "default"
)

// Commands that every agent may use. The sandbox keeps them inside the copy.
var simpleCommands = []string{"mkdir *", "touch *", "cp *", "mv *", "rm *"}

// temps are the folders for temporary files.
func (job work) temps() []string {
	if job.Short == "" {
		return []string{job.Temp}
	}
	return []string{job.Temp, job.Short}
}

// makeShort makes a second folder for temporary files, for a job with commands. Claude Code gives a command in its
// sandbox /tmp/claude-<user ID> instead of ours if the path of ours is long. All sessions of a person share that one, so
// it stays closed, and then every command that worked would end with an error. tool.Launch removes the folder.
func (job *work) makeShort() error {
	if job.OnlyReads {
		return nil
	}
	folder, err := os.MkdirTemp("/tmp", "w") // only this person can open it
	if err != nil {
		return err
	}
	job.Short, err = filepath.EvalSymlinks(folder)
	return err
}

// sharedByAll are folders that Claude Code opens for the commands of every session, if nobody closes them.
func sharedByAll() []string {
	return []string{"/tmp/claude", "/tmp/claude-" + strconv.Itoa(os.Getuid())}
}

// more are the folders besides the copy that Claude Code may open. Only its working folders stay
// readable, so these become working folders too.
func (job work) more() []string {
	if job.OnlyReads {
		return nil // the temporary folder is only for Claude Code itself
	}
	return append(job.temps(), job.Reads()...)
}

// check refuses a job whose folders could open more than they should.
func (job work) check(home string) error {
	if job.Run == "" || job.Session == "" || job.Task == "" || job.Time <= 0 || !(job.Budget > 0) {
		return errors.New("claude: a run, a session, a task and both limits are needed")
	}
	if job.OnlyReads && len(job.Commands)+len(job.Read)+len(job.Websites) > 0 {
		return errors.New("claude: who only reads gets no commands, folders or websites")
	}
	if !models.Good("claude", job.Model) || !models.GoodLevel("claude", job.Level) {
		return fmt.Errorf("Claude Code has no model %q or no thinking level %q", tool.Short(job.Model), tool.Short(job.Level))
	}
	// In a rule, some of these would stand for more than this one command.
	if job.Once != strings.TrimSpace(job.Once) || strings.ContainsAny(job.Once, "*()<>;|&$`\\") || strings.ContainsFunc(job.Once, unicode.IsControl) {
		return fmt.Errorf("%q can't be allowed as one command", tool.Short(job.Once))
	}
	return job.CheckFolders(home, job.closed(home))
}

// closed returns everything that stays shut, whatever the rules of the computer say: above all the places
// where programs keep keys. It can hold a folder with the copy inside. Then the
// copy is open and everything else in that folder isn't.
func (job work) closed(home string) []string {
	all := append([]string{job.Folder}, keyplaces.In(home)...)
	if other := os.Getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(other) && tool.Plain(filepath.Clean(other)) == nil {
		all = append(all, filepath.Clean(other))
	}
	if job.inOurArea() {
		all = append(all, job.all)
	}
	return append(all, job.Closed...)
}

type permissions struct {
	Mode   string `json:"defaultMode"`
	Bypass string `json:"disableBypassPermissionsMode"`
	// Whatever would need a person's yes is refused, in every mode.
	DenyAsking bool `json:"denyInsteadOfPrompting"`
	// It closes the folders of all people and other disks, also for commands. Working folders stay open.
	BlockReads bool     `json:"blockReadsOutsideWorkingDirectories"`
	Allow      []string `json:"allow"`
	Deny       []string `json:"deny"`
}

type filesystem struct {
	AllowRead  []string `json:"allowRead"`
	DenyRead   []string `json:"denyRead"`
	AllowWrite []string `json:"allowWrite"`
	DenyWrite  []string `json:"denyWrite"`
}

type network struct {
	AllowedDomains      []string `json:"allowedDomains"`
	StrictAllowlist     bool     `json:"strictAllowlist"`
	AllowLocalBinding   bool     `json:"allowLocalBinding"`
	AllowUnixSockets    []string `json:"allowUnixSockets"`
	AllowAllUnixSockets bool     `json:"allowAllUnixSockets"`
}

type sandbox struct {
	Enabled                  bool       `json:"enabled"`
	FailIfUnavailable        bool       `json:"failIfUnavailable"`        // otherwise commands would run without it
	AllowUnsandboxedCommands bool       `json:"allowUnsandboxedCommands"` // otherwise a permitted command could leave it without a question
	AutoAllowBash            bool       `json:"autoAllowBashIfSandboxed"`
	ExcludedCommands         []string   `json:"excludedCommands"`
	Filesystem               filesystem `json:"filesystem"`
	Network                  network    `json:"network"`
}

type settings struct {
	DisableAllHooks bool        `json:"disableAllHooks"`
	Permissions     permissions `json:"permissions"`
	Sandbox         sandbox     `json:"sandbox"`
}

// settings writes the two layers of protection. The permissions decide which commands and files the
// tools may use. The sandbox limits what a command can do once it runs.
func (job work) settings(home string) settings {
	git := filepath.Join(job.Copy, ".git")
	var s settings
	s.DisableAllHooks = true
	s.Permissions = permissions{Mode: mode, Bypass: "disable", DenyAsking: true, BlockReads: true}
	allow, deny := &s.Permissions.Allow, &s.Permissions.Deny
	// In these rules, a full path begins with two slashes. A rule for Edit also covers Write.
	if job.OnlyReads {
		// It doesn't have these tools. If a mistake ever gave it one, this still refuses it.
		*allow, *deny = append(*allow, "Read(/"+job.Copy+"/**)"), append(*deny, "Bash", "Edit", "Write")
	} else if job.Once != "" {
		// The command itself may write into the copy, but the agent's own tools can't.
		*allow = append(*allow, "Read(/"+job.Copy+"/**)", "Bash("+job.Once+")")
		for _, folder := range job.temps() {
			*allow = append(*allow, "Read(/"+folder+"/**)")
		}
		// In another folder, the same command could start a script that nobody has seen. Ending the run for that
		// could come too late, so it's refused.
		*deny = append(*deny, "Edit", "Write", "Bash(cd)", "Bash(cd *)")
	} else {
		for _, folder := range append([]string{job.Copy}, job.temps()...) {
			*allow = append(*allow, "Read(/"+folder+"/**)", "Edit(/"+folder+"/**)")
		}
		for _, command := range slices.Concat(simpleCommands, job.Commands) {
			*allow = append(*allow, "Bash("+command+")")
		}
	}
	for _, folder := range job.Reads() {
		*allow = append(*allow, "Read(/"+folder+"/**)")
	}
	*allow = append(*allow, job.ours()...)
	if job.inOurArea() {
		*deny = append(*deny, "Read(//**/*.pdf)") // the relay refuses them, and then the whole run would end
	}

	s.Sandbox = sandbox{
		Enabled: true, FailIfUnavailable: true, ExcludedCommands: []string{},
		Filesystem: filesystem{
			AllowRead:  slices.Concat([]string{job.Copy}, job.temps(), job.Reads()),
			DenyRead:   []string{home},
			AllowWrite: append([]string{job.Copy}, job.temps()...),
			DenyWrite:  []string{},
		},
		Network: network{AllowedDomains: append([]string{}, job.Websites...), StrictAllowlist: true, AllowUnixSockets: []string{}},
	}
	files := &s.Sandbox.Filesystem
	if job.OnlyReads {
		files.AllowRead, files.AllowWrite = []string{job.Copy}, []string{}
	}
	// Links in the copy may lead into these folders, for example from Python's .venv. So nothing may
	// ever write there, also not where the sandbox would allow it by itself.
	for _, folder := range job.Reads() {
		files.DenyWrite = append(files.DenyWrite, folder)
		*deny = append(*deny, "Edit(/"+folder+"/**)")
	}
	for _, path := range tool.BothWays(slices.Concat(job.closed(home), []string{git}, tool.Shared(), sharedByAll())) {
		files.DenyRead = append(files.DenyRead, path)
		if slices.ContainsFunc(append(job.more(), job.Copy), func(open string) bool { return tool.Inside(open, path) }) {
			// A refusal always wins over a permission, so refusing here would also close what is open.
			// Nothing allows the rest of this folder, and that is enough.
			continue
		}
		files.DenyWrite = append(files.DenyWrite, path)
		for _, name := range []string{"Read", "Edit"} {
			*deny = append(*deny, name+"(/"+path+")", name+"(/"+path+"/**)")
		}
	}
	return s
}

// write puts settings and instructions into our folder, and returns the arguments for Claude Code.
// Everyone on the computer can read arguments, so texts go into files.
func (job work) write(home string) (arguments []string, err error) {
	var all any = job.settings(home)
	folder := job.Folder
	if job.inOurArea() { // Claude Code itself can't open our folder there
		all, folder = map[string]any{"disableAllHooks": true, "permissions": job.settings(home).Permissions, "sandbox": map[string]any{"enabled": false}}, job.fixed()
	}
	text, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return nil, err
	}
	settingsPath := filepath.Join(folder, "settings.json")
	instructionsPath := filepath.Join(folder, "instructions.txt")
	if err := errors.Join(os.WriteFile(settingsPath, text, 0o600),
		os.WriteFile(instructionsPath, []byte(job.Instructions), 0o600)); err != nil {
		return nil, err
	}
	session := "--session-id"
	if job.GoesOn {
		session = "--resume" // it keeps the number
	}
	arguments = []string{
		"-p", "--verbose", "--input-format", "stream-json", "--output-format", "stream-json",
		"--setting-sources", "", "--strict-mcp-config", "--disable-slash-commands",
		"--settings", settingsPath, "--tools", strings.Join(job.tools(), ","), "--permission-mode", mode,
		"--permission-prompts", "none", // our input stays open, and it must never wait there for an answer
		session, job.Session, "--max-budget-usd", strconv.FormatFloat(job.Budget, 'f', 2, 64),
		"--append-system-prompt-file", instructionsPath,
	}
	if job.OnlyReads {
		arguments = append(arguments, "--no-session-persistence") // nobody goes on with it, and it holds a conversation
	} else {
		arguments = append(arguments, "--replay-user-messages") // so we know when it has a message, see tool.Run
	}
	for _, folder := range job.more() {
		arguments = append(arguments, "--add-dir", folder)
	}
	if job.Workspace != nil { // together with --strict-mcp-config, this is the only one
		text, err := json.Marshal(map[string]any{"mcpServers": map[string]any{
			job.Workspace.Name: map[string]any{"type": "stdio", "command": job.Workspace.Command[0], "args": job.Workspace.Command[1:]},
		}})
		path := filepath.Join(folder, "servers.json")
		if err = errors.Join(err, os.WriteFile(path, text, 0o600)); err != nil {
			return nil, err
		}
		arguments = append(arguments, "--mcp-config", path)
	}
	if job.Model != "" {
		arguments = append(arguments, "--model", job.Model)
	}
	if job.Level != "" {
		arguments = append(arguments, "--effort", job.Level)
	}
	return arguments, nil
}

// scrubbed says if Claude Code changes its mode because of us. Without scrub, another mode is a mistake.
func scrubbed() bool {
	return slices.Contains(environment(func(string) string { return "" }, "", ""), scrub)
}

// environment is everything that Claude Code gets. Whatever else is set in the person's terminal stays
// away. A forgotten ANTHROPIC_API_KEY, for example, would replace their sign-in and cost money.
// short is where commands put temporary files.
func environment(get func(string) string, temp, short string) []string {
	env := []string{
		"TMPDIR=" + temp, "CLAUDE_CODE_TMPDIR=" + short, "TERM=dumb",
		"GOCACHE=" + filepath.Join(temp, "go-build"), // Go can't work without one, and the usual one is in the closed home folder
		scrub,
		"CLAUDE_CODE_DISABLE_FILE_MENTIONS=1", // "@" in a ticket never opens a file
		"CLAUDE_CODE_DISABLE_CLAUDE_MDS=1",    // we send that file, so that everyone sees it
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1", "CLAUDE_CODE_DISABLE_GIT_INSTRUCTIONS=1",
		"CLAUDE_CODE_DISABLE_ARTIFACT=1", "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1",
		// Never silently another model: if the account can't use it, or a safety filter stops a request, the run fails.
		"CLAUDE_CODE_DISABLE_MODEL_ACCESS_FALLBACK=1", "CLAUDE_CODE_DISABLE_REFUSAL_FALLBACK=1",
	}
	for _, name := range []string{"HOME", "USER", "LOGNAME", "PATH", "SHELL", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "CLAUDE_CONFIG_DIR"} {
		if value := get(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}
