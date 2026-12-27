package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"workbench/internal/prices"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/tool"
)

// work is a job for Codex.
type work struct {
	tool.Job
	chatGPT                             bool
	reservation, generation, connection string
	all                                 string // our folder for all sessions of Codex
	home                                string // the one of this session, as CODEX_HOME
	system                              string // the folder with the computer's settings for Codex, from an administrator
	wanted                              table  // the settings that must count
}

// table is a part of Codex's settings, with the names that its file uses.
type table = map[string]any

const profile = "workbench" // the name of our permission profile

var levelName = regexp.MustCompile(`^[a-z]{1,20}$`)

func (job work) check(home string) error {
	if job.Level != "" && !levelName.MatchString(job.Level) {
		return fmt.Errorf("%q isn't a thinking level", tool.Short(job.Level))
	}
	if !filepath.IsLocal(job.Run) || filepath.Base(job.Run) != job.Run {
		return errors.New("the run's ID can't be the name of a folder")
	}
	if err := tool.Plain(job.all); err != nil {
		return err
	}
	for _, open := range append([]string{job.Copy, job.Temp}, job.Read...) {
		if tool.Inside(job.all, open) || tool.Inside(open, job.all) {
			return errors.New("the agent could open the folder with Codex's settings")
		}
	}
	return job.CheckFolders(home, job.closed(home))
}

// closed returns everything that stays shut, whatever the rules of the computer say.
func (job work) closed(home string) []string {
	return slices.Concat([]string{job.Folder, job.all}, keyplaces.In(home), job.Closed)
}

// Whatever Codex could do outside of its sandbox, or without us seeing it. "shell_snapshot" would keep what is
// set in the person's terminal.
var switchedOff = []string{"apps", "plugins", "remote_plugin", "hooks", "memories", "multi_agent", "multi_agent_v2", "enable_fanout", "goals", "browser_use",
	"computer_use", "in_app_browser", "image_generation", "tool_suggest", "remote_control", "shell_snapshot", "skill_mcp_dependency_install", "request_permissions_tool",
	"exec_permission_approvals"}

// settings are everything that we ask for. The sandbox closes what isn't named here, and the closest folder
// decides. sandbox_mode must never be here: with it, Codex would leave out our profile.
func (job work) settings(home string, get func(string) string) table {
	files := table{":minimal": "read", job.Copy: "write", job.Temp: "write"}
	for _, folder := range job.Read {
		files[folder] = "read"
	}
	open := append([]string{job.Copy, job.Temp}, job.Read...)
	for _, path := range tool.BothWays(slices.Concat(job.closed(home), []string{filepath.Join(job.Copy, ".git")}, tool.Shared())) {
		// Nothing opens the rest of a folder that has the copy in it, and that is enough.
		if !slices.ContainsFunc(open, func(one string) bool { return tool.Inside(one, path) }) {
			files[path] = "deny"
		}
	}
	network := table{"enabled": len(job.Websites) > 0}
	if len(job.Websites) > 0 {
		domains := table{}
		for _, website := range job.Websites {
			domains[website] = "allow"
		}
		network["domains"] = domains
	}
	features := table{"network_proxy": true} // without it, the list of websites has no effect
	for _, name := range switchedOff {
		features[name] = false
	}
	// Commands get only this. The key isn't in it, and we never set it for Codex either.
	forCommands := table{"HOME": home, "TMPDIR": job.Temp, "TERM": "dumb", "GOCACHE": filepath.Join(job.Temp, "go-build"),
		"GIT_CEILING_DIRECTORIES": filepath.Dir(job.Copy)} // the copy has no .git, and Git would look further up
	for _, name := range []string{"PATH", "USER", "LOGNAME", "SHELL", "LANG", "LC_ALL", "LC_CTYPE", "TZ"} {
		if value := get(name); value != "" {
			forCommands[name] = value
		}
	}
	all := table{
		"default_permissions":            profile,
		"permissions":                    table{profile: table{"filesystem": files, "network": network}},
		"approval_policy":                "never", // what isn't allowed is refused, and nobody has to answer
		"web_search":                     "disabled",
		"cli_auth_credentials_store":     "ephemeral", // the key stays in memory
		"check_for_update_on_startup":    false,
		"allow_login_shell":              false,
		"project_doc_max_bytes":          0, // we send the project's rules, so that everyone sees them
		"model_auto_compact_token_limit": prices.LongestInput * 4 / 5,
		"features":                       features,
		"agents":                         table{"enabled": false},
		"analytics":                      table{"enabled": false},
		"feedback":                       table{"enabled": false},
		"history":                        table{"persistence": "none"},
		"projects":                       table{job.Copy: table{"trust_level": "untrusted"}}, // so its own settings don't count
		"shell_environment_policy":       table{"inherit": "none", "set": forCommands},
	}
	if job.chatGPT {
		all["cli_auth_credentials_store"] = "file"
		all["forced_login_method"] = "chatgpt"
	}
	if job.Level != "" {
		all["model_reasoning_effort"] = job.Level
	}
	return all
}

// toml writes one setting in each line. A text in JSON is also one in TOML.
func toml(all table) string {
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(all)) {
		out.WriteString(name + " = " + value(all[name]) + "\n")
	}
	return out.String()
}

func value(of any) string {
	if t, ok := of.(table); ok {
		var parts []string
		for _, name := range slices.Sorted(maps.Keys(t)) {
			parts = append(parts, value(name)+" = "+value(t[name]))
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	text, _ := json.Marshal(of) // only texts, numbers, and yes or no
	return string(text)
}

// environment is everything that Codex itself gets. Whatever else is set in the person's terminal stays away,
// for example a forgotten OPENAI_API_KEY. Its home folder is ours, so it finds nothing of the person's.
func environment(get func(string) string, home, temp string) []string {
	env := []string{"CODEX_HOME=" + home, "HOME=" + home, "TMPDIR=" + temp, "TERM=dumb"}
	for _, name := range []string{"USER", "LOGNAME", "PATH", "SHELL", "LANG", "LC_ALL", "LC_CTYPE", "TZ"} {
		if value := get(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// instructions are ours, with the list of commands as advice.
func (job work) instructions() string {
	text := job.Instructions
	if len(job.Commands) > 0 {
		text += "\n\nThe owner of this computer wants you to run only these commands, and simple ones for files: " + strings.Join(job.Commands, ", ")
	}
	return text
}

// loaded is Codex's answer to config/read.
type loaded struct {
	Config table `json:"config"`
	Layers []struct {
		Name struct {
			Type string `json:"type"`
			File string `json:"file"`
		} `json:"name"`
		Config   table   `json:"config"`
		Disabled *string `json:"disabledReason"`
	} `json:"layers"`
}

// check compares the settings that count with what we asked for. Whatever is different could give the agent
// more than the owner allowed.
func (l loaded) check(job work) string {
	ours := false
	for _, layer := range l.Layers {
		switch {
		case layer.Name.Type == "user" && layer.Name.File == filepath.Join(job.home, "config.toml"):
			ours = true
		case len(layer.Config) > 0 && layer.Disabled == nil:
			return "it loaded more settings than ours (" + tool.Short(layer.Name.Type) + ")"
		}
	}
	if !ours {
		return "it doesn't say that it loaded our settings"
	}
	for _, name := range []string{"sandbox_mode", "sandbox_workspace_write", "mcp_servers", "plugins", "marketplaces", "hooks", "notify", "model_provider", "model_providers", "openai_base_url", "chatgpt_base_url", "profile", "service_tier"} {
		// Codex 0.180.0 reports its default ChatGPT endpoint even without an override.
		if job.chatGPT && name == "chatgpt_base_url" && l.Config[name] == "https://chatgpt.com/backend-api/" {
			continue
		}
		switch value := l.Config[name].(type) {
		case nil:
		case table:
			if len(value) > 0 {
				return "it uses the setting " + name
			}
		case []any:
			if len(value) > 0 {
				return "it uses the setting " + name
			}
		default:
			return "it uses the setting " + name
		}
	}
	for _, name := range slices.Sorted(maps.Keys(job.wanted)) {
		// More permissions than ours would be a danger, and more of the other settings only news.
		if !same(job.wanted[name], l.Config[name], name == "permissions" || name == "shell_environment_policy") {
			return "its setting " + name + " is another one"
		}
	}
	if err := checkSystemSettings(job.system); err != nil {
		return err.Error()
	}
	if !job.chatGPT {
		if _, err := os.Lstat(job.keyFile()); err == nil {
			return "it keeps a key on the disk"
		}
	}
	return ""
}

// Codex doesn't name what else lies there. A rule can take a command out of the sandbox.
func checkSystemSettings(folder string) error {
	if folder == "" {
		folder = "/etc/codex"
	}
	if found, err := os.ReadDir(folder); len(found) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.New("this computer has settings for everyone in " + folder)
	}
	return nil
}

// keyFile is the managed sign-in, or a file that must never hold an API key.
func (job work) keyFile() string { return filepath.Join(job.home, "auth.json") }

// forgetKey deletes an unexpected key file. The managed sign-in belongs to Codex.
func (job work) forgetKey() bool {
	if job.chatGPT {
		return false
	}
	if _, err := os.Lstat(job.keyFile()); err != nil {
		return false
	}
	os.Remove(job.keyFile()) // if it stays, the session never goes on, see loaded.check
	return true
}

// same compares what we want with what counts. Null is the same as nothing. With exactly, there may be no more.
func same(want, got any, exactly bool) bool {
	wanted, ok := want.(table)
	if !ok {
		return value(want) == value(got)
	}
	found, ok := got.(table)
	if !ok {
		return false
	}
	for name, one := range wanted {
		if !same(one, found[name], exactly) {
			return false
		}
	}
	for name, one := range found {
		if _, known := wanted[name]; exactly && !known && one != nil {
			return false
		}
	}
	return true
}
