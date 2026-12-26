package kimi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"workbench/internal/prices"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/relay"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/tool"
)

// work is a job for Kimi.
type work struct {
	tool.Job
	folders
	service relay.Service
}

// folders are ours. all has one folder for each session, and one is that of this session.
type folders struct{ all, one string }

// home is the home folder that Kimi sees, with nothing of the person's. It can never write there. memory is Kimi's own
// folder. It keeps what was said, so it's open, except for the settings in it.
func (f folders) home() string   { return filepath.Join(f.one, "home") }
func (f folders) memory() string { return filepath.Join(f.one, "memory") }

// remembered are the only things in memory that an earlier run may leave to the next one.
var remembered = []string{"sessions", "session_index.jsonl"}

// Folders in memory from which Kimi would load something. They're empty, and stay so.
var emptyFolders = []string{"skills", "plugins", "agents", "credentials"}

type table = map[string]any

// files are Kimi's settings in memory, by their names.
func (job work) files(between *relay.Relay) map[string]string {
	return map[string]string{
		"config.toml": job.config(between), "tui.toml": "", "mcp.json": `{"mcpServers":{}}`, "AGENTS.md": job.instructions(), "SYSTEM.md": "",
	}
}

// write makes the folders of a session, and the file for the sandbox in our own folder.
func (job work) write(home string, between *relay.Relay) (settings string, err error) {
	// All of this empties folders. A link in place of one would lead to somebody else's files.
	for _, folder := range []string{job.one, job.memory()} {
		if info, err := os.Lstat(folder); err == nil && !info.IsDir() {
			return "", errors.New("something else is in place of Kimi's own folder, so nothing was started or deleted")
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	// Anew before each run, so no settings that an earlier one may have left there count.
	if err := errors.Join(os.RemoveAll(job.home()), os.MkdirAll(job.home(), 0o700), os.MkdirAll(job.memory(), 0o700)); err != nil {
		return "", err
	}
	left, err := os.ReadDir(job.memory())
	if err != nil {
		return "", err
	}
	for _, one := range left {
		if !slices.Contains(remembered, one.Name()) || one.Type()&os.ModeSymlink != 0 {
			err = errors.Join(err, os.RemoveAll(filepath.Join(job.memory(), one.Name())))
		}
	}
	for _, name := range emptyFolders {
		err = errors.Join(err, os.Mkdir(filepath.Join(job.memory(), name), 0o700))
	}
	for name, text := range job.files(between) {
		err = errors.Join(err, os.WriteFile(filepath.Join(job.memory(), name), []byte(text), 0o600))
	}
	if err != nil {
		return "", err
	}
	text, err := json.MarshalIndent(job.sandbox(home, between.Place()), "", "\t")
	if err != nil {
		return "", err
	}
	settings = filepath.Join(job.Folder, "sandbox.json")
	return settings, os.WriteFile(settings, text, 0o600)
}

// check refuses a job whose folders, commands or programs could open more than they should.
func (job work) check(home string, protects ...string) error {
	if !filepath.IsLocal(job.Run) || filepath.Base(job.Run) != job.Run || job.Run == "." {
		return errors.New("the run's ID can't be the name of a folder")
	}
	if err := errors.Join(tool.Plain(job.all), tool.Plain(tool.Spelled(job.Program))); err != nil {
		return err
	}
	for _, open := range append([]string{job.Copy, job.Temp}, job.Read...) {
		if tool.Inside(job.all, open) || tool.Inside(open, job.all) {
			return errors.New("the agent could open the folder with Kimi's settings")
		}
	}
	// An agent could change what protects us the next time, also only the link to it.
	for _, program := range append(protects, job.Program) {
		for _, way := range []string{program, tool.Spelled(program)} {
			if tool.Inside(way, job.Copy) || tool.Inside(way, job.Temp) {
				return errors.New("Kimi or Sandbox Runtime lies in a folder that agents can change")
			}
		}
	}
	for _, shut := range job.closed(home) {
		if tool.Inside(tool.Spelled(job.Program), shut) {
			return errors.New("Kimi lies in a folder that must stay closed")
		}
	}
	if job.Once != strings.TrimSpace(job.Once) || strings.ContainsAny(job.Once, "*?()<>;|&$`\\") || strings.ContainsFunc(job.Once, unicode.IsControl) {
		return fmt.Errorf("%q can't be allowed as one command", tool.Short(job.Once))
	}
	return job.CheckFolders(home, job.closed(home))
}

// closed returns everything that stays shut, whatever the rules of the computer say.
func (job work) closed(home string) []string {
	return slices.Concat([]string{job.Folder, job.all}, keyplaces.In(home), job.Closed)
}

// sandbox are the settings of Sandbox Runtime.
func (job work) sandbox(home, relay string) table {
	git := srt.Git(job.Copy)
	fixed := slices.Concat(job.Read, []string{job.home(), git})
	for name := range job.files(nil) {
		fixed = append(fixed, filepath.Join(job.memory(), name))
	}
	for _, name := range emptyFolders {
		fixed = append(fixed, filepath.Join(job.memory(), name))
	}
	return srt.Settings(home, srt.Open{
		Write: []string{job.Copy, job.Temp, job.memory()}, Read: slices.Concat([]string{job.home()}, job.Read, tool.BothWays([]string{job.Program})),
		Shut: append(job.closed(home), git), Fixed: fixed, Websites: job.Websites, Relay: relay,
	})
}

const (
	provider = "workbench" // the only one that Kimi knows, and that is our relay
	model    = provider + "/chosen"
	mode     = "default" // it asks before it uses a tool
)

// config are Kimi's own settings. Everything that isn't ours is switched off. between is nil if only the names count.
func (job work) config(between *relay.Relay) string {
	if between == nil {
		return ""
	}
	return `default_model = ` + tomlText(model) + `
default_permission_mode = "manual"
default_plan_mode = false
merge_all_available_skills = false
builtin_product_skills = false
cloud_instructions = false
telemetry = false
auto_session_title = false
disable_feedback_survey = true

[providers.` + provider + `]
type = "kimi"
base_url = ` + tomlText(between.Address()) + `
api_key = ` + tomlText(between.Word) + `

[models.` + tomlText(model) + `]
provider = ` + tomlText(provider) + `
model = ` + tomlText(job.service.Model) + `
max_context_size = ` + fmt.Sprint(prices.LongestInput) + `
capabilities = ["thinking", "tool_use"]

[loop_control]
max_attempts_per_step = 3
compaction_trigger_ratio = 0.8

[task]
keep_alive_on_exit = false
bash_task_timeout_s = 600

[tools]
enabled = ` + tomlTexts(ourTools) + `

[[permission.rules]]
decision = "ask"
pattern = "*"
`
}

// instructions are ours. Kimi loads them as the person's own rules for all projects.
func (job work) instructions() string {
	text := strings.TrimSpace(job.Instructions)
	if job.Once != "" {
		return text + "\n\nIn this session you can read files and run exactly this command, once: " + job.Once + "\n"
	}
	return text + "\n\nYou can run only these commands. Everything else is refused, also variables, redirections and commands in the background: " + strings.Join(job.commands(), ", ") + "\n"
}

// environment is everything that Kimi gets, and its commands get the same. Whatever else is set in the person's terminal
// stays away.
func environment(get func(string) string, f folders, temp string) []string {
	home, memory := f.home(), f.memory()
	if f.one == "" { // only for a version
		home, memory = f.all, f.all
	}
	env := []string{"HOME=" + home, "KIMI_CODE_HOME=" + memory, "XDG_CONFIG_HOME=" + home, "XDG_DATA_HOME=" + filepath.Join(temp, "data"),
		"XDG_STATE_HOME=" + filepath.Join(temp, "state"), "XDG_CACHE_HOME=" + filepath.Join(temp, "cache"),
		"TMPDIR=" + temp, "CLAUDE_CODE_TMPDIR=" + temp, "TERM=dumb", // Sandbox Runtime makes the second one TMPDIR
		"KIMI_CODE_NO_AUTO_UPDATE=1", "KIMI_DISABLE_TELEMETRY=1", "KIMI_CODE_MODEL_CATALOG_REFRESH_ON_START=0", "KIMI_CODE_BACKGROUND_KEEP_ALIVE_ON_EXIT=0",
		"KIMI_MODEL_MAX_COMPLETION_TOKENS=" + fmt.Sprint(relay.LongestAnswer),
		"GOCACHE=" + filepath.Join(temp, "go-build"), "GOPATH=" + filepath.Join(temp, "go"), "npm_config_cache=" + filepath.Join(temp, "npm")}
	for _, name := range []string{"USER", "LOGNAME", "PATH", "SHELL", "LANG", "LC_ALL", "LC_CTYPE", "TZ"} {
		if value := get(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}
