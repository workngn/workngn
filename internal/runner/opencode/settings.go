package opencode

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"workbench/internal/prices"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/tool"
)

// work is a job for OpenCode.
type work struct {
	tool.Job
	folders
	service service
}

// folders are ours. all has one folder for each session, and one is that of this session.
type folders struct{ all, one string }

// settings is OpenCode's home folder, with nothing of the person's. OpenCode can read it, and never write in it:
// a command could leave a plugin there. memory has what was said, so it's open.
func (f folders) settings() string { return filepath.Join(f.one, "settings") }
func (f folders) memory() string   { return filepath.Join(f.one, "memory") }

type table = map[string]any

func asJSON(of any) []byte {
	text, _ := json.MarshalIndent(of, "", "\t") // only texts, numbers, and yes or no, so it never fails
	return text
}

// check refuses a job whose folders, commands or programs could open more than they should.
func (job work) check(home string, protects ...string) error {
	if !filepath.IsLocal(job.Run) || filepath.Base(job.Run) != job.Run || job.Run == "." {
		return errors.New("the run's ID can't be the name of a folder")
	}
	if err := tool.Plain(job.all); err != nil {
		return err
	}
	for _, open := range append([]string{job.Copy, job.Temp}, job.Read...) {
		if tool.Inside(job.all, open) || tool.Inside(open, job.all) {
			return errors.New("the agent could open the folder with OpenCode's settings")
		}
	}
	// An agent could change what protects us the next time, also only the link to it.
	for _, program := range append(protects, job.Program) {
		for _, way := range []string{program, tool.Spelled(program)} {
			if tool.Inside(way, job.Copy) || tool.Inside(way, job.Temp) {
				return errors.New("OpenCode or Sandbox Runtime lies in a folder that agents can change")
			}
		}
	}
	for _, shut := range job.closed(home) {
		if tool.Inside(tool.Spelled(job.Program), shut) {
			return errors.New("OpenCode lies in a folder that must stay closed")
		}
	}
	if err := tool.Plain(tool.Spelled(job.Program)); err != nil {
		return err
	}
	// In a rule, some of these would stand for more than this one command.
	if job.Once != strings.TrimSpace(job.Once) || strings.ContainsAny(job.Once, "*?()<>;|&$`\\") || strings.ContainsFunc(job.Once, unicode.IsControl) {
		return fmt.Errorf("%q can't be allowed as one command", tool.Short(job.Once))
	}
	return job.CheckFolders(home, job.closed(home))
}

// closed returns everything that stays shut, whatever the rules of the computer say.
func (job work) closed(home string) []string {
	return slices.Concat([]string{job.Folder, job.all}, keyplaces.In(home), job.Closed)
}

// sandbox are the settings of Sandbox Runtime. For reading, everything outside the home folder is open, and in
// it only what is named. For writing and the network, only what is named is open.
func (job work) sandbox(home, relay string) table {
	write := []string{job.Copy, job.Temp, job.memory()}
	read := slices.Concat(write, []string{job.settings()}, job.Read, tool.BothWays([]string{job.Program}))
	git := filepath.Join(job.Copy, ".git")
	websites := append([]string{}, job.Websites...)
	mac := runtime.GOOS == "darwin"
	if !mac { // see host
		websites = append(websites, relay)
	}
	return table{
		"network": table{
			"allowedDomains": websites, "deniedDomains": []string{}, "strictAllowlist": true, "allowUnixSockets": []string{}, "allowAllUnixSockets": false,
			// OpenCode talks to a second part of itself over a port that the system chooses. On a Mac, that can only
			// be allowed for all ports together, see docs/architecture.md.
			"allowLocalBinding": mac,
		},
		"filesystem": table{
			// What is allowed by name comes first, and what is closed inside of that stays closed.
			"denyRead":  tool.BothWays(slices.Concat([]string{home}, job.closed(home), tool.Shared(), []string{git})),
			"allowRead": read,
			// The last one is a folder of Sandbox Runtime that all programs would share.
			"allowWrite": write, "denyWrite": slices.Concat(job.Read, []string{job.settings(), git}, tool.BothWays([]string{"/tmp/claude"})),
		},
		"enableWeakerNestedSandbox": false, "enableWeakerNetworkIsolation": false, "allowAppleEvents": false,
	}
}

const (
	provider  = "workbench" // the only one that OpenCode knows, and that is our relay
	modelID   = "chosen"
	model     = provider + "/" + modelID
	agent     = "workbench"
	longest   = prices.LongestInput * 4 / 5 // when OpenCode shortens its memory
	longAsk   = 20_000                      // tokens of one answer. The relay holds commands to it too
	fromHere  = "allow"
	fromThere = "deny"
)

// Commands that every agent may use. The sandbox keeps them inside the copy.
var simpleCommands = []string{"mkdir *", "touch *", "cp *", "mv *", "rm *"}

func (job work) commands() []string { return slices.Concat(simpleCommands, job.Commands) }

type rule struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

// rules say what the agent may do. The last one that fits counts, and there is no "ask".
func (job work) rules() []rule {
	all := []rule{{"*", "*", fromThere}, {"read", "*", fromHere}, {"glob", "*", fromHere}, {"grep", "*", fromHere}}
	for _, folder := range append([]string{job.Temp}, job.Read...) {
		all = append(all, rule{"external_directory", folder, fromHere}, rule{"external_directory", folder + "/*", fromHere})
	}
	if job.Once != "" {
		all = append(all, rule{"shell", job.Once, fromHere})
	} else {
		all = append(all, rule{"edit", "*", fromHere})
		for _, folder := range job.Read {
			all = append(all, rule{"edit", folder + "/*", fromThere})
		}
		for _, command := range job.commands() {
			all = append(all, rule{"shell", command, fromHere})
		}
	}
	for _, action := range []string{"read", "edit"} {
		all = append(all, rule{action, ".git", fromThere}, rule{action, ".git/*", fromThere})
	}
	return all
}

// config are OpenCode's own settings. Everything that isn't ours is switched off, in more than one way.
func (job work) config(relay *relay) table {
	rules := job.rules()
	policies := []rule{{"provider.use", "*", fromThere}, {"provider.use", provider, fromHere}}
	for _, action := range []string{"mcp.use", "skill.use", "plugin.use", "websearch.use", "integration.use", "integration.connect", "experimental.server.pair"} {
		policies = append(policies, rule{action, "*", fromThere})
	}
	policies = append(policies, rule{"integration.use", provider, fromHere}) // OpenCode asks for this too, before it knows a provider
	return table{
		"model": model, "default_agent": agent, "permissions": rules, "policies": policies,
		"agents": table{agent: table{"mode": "primary", "description": "Works on a ticket", "permissions": rules}},
		"providers": table{provider: table{
			"name": "Workbench", "package": "@opencode/ai/providers/openai-compatible",
			"settings": table{"baseURL": relay.address(), "apiKey": relay.word},
			"models": table{modelID: table{"modelID": job.service.model, "name": job.service.model,
				"limit": table{"context": prices.LongestInput, "output": longAsk}}},
		}},
		"compaction": table{"auto": true, "background": false, "buffer": prices.LongestInput - longest},
		"update":     "disable", "share": "disabled", "snapshots": false, "formatter": false, "lsp": false, "warming": false, "automations": false,
	}
}

// environment is everything that OpenCode gets, and its commands get the same. Whatever else is set in the
// person's terminal stays away. Its home folder is ours, so it finds nothing of the person's.
func environment(get func(string) string, f folders, temp string) []string {
	settings, memory := f.settings(), f.memory()
	if f.one == "" { // only for a version
		settings, memory = f.all, f.all
	}
	env := []string{"HOME=" + settings, "OPENCODE_CONFIG_DIR=" + settings, "XDG_CONFIG_HOME=" + settings,
		"XDG_DATA_HOME=" + filepath.Join(memory, "data"), "XDG_STATE_HOME=" + filepath.Join(memory, "state"), "XDG_CACHE_HOME=" + filepath.Join(memory, "cache"),
		"TMPDIR=" + temp, "CLAUDE_CODE_TMPDIR=" + temp, "TERM=dumb", // Sandbox Runtime makes the second one TMPDIR
		"GOCACHE=" + filepath.Join(temp, "go-build"), "GOPATH=" + filepath.Join(temp, "go"), "npm_config_cache=" + filepath.Join(temp, "npm")}
	for _, off := range []string{"OPENCODE_CONFIG_PROJECT_DISABLE", "OPENCODE_DISABLE_PROJECT_CONFIG", "OPENCODE_DISABLE_CLAUDE_CODE", "OPENCODE_DISABLE_AUTOUPDATE",
		"OPENCODE_DISABLE_MODELS_FETCH", "OPENCODE_DISABLE_FREE_MODELS", "OPENCODE_DISABLE_FILEWATCHER"} {
		env = append(env, off+"=1")
	}
	for _, name := range []string{"USER", "LOGNAME", "PATH", "SHELL", "LANG", "LC_ALL", "LC_CTYPE", "TZ"} {
		if value := get(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}
