package kimi

import (
	"path/filepath"
	"slices"
	"strings"

	"workbench/internal/runner/srt"
	"workbench/internal/runner/tool"
)

// ourTools are all that the agent has. Kimi asks us before each use of one, see the rule in config.
var ourTools = []string{"Read", "Grep", "Glob", "Write", "Edit", "Bash"}

// Commands that every agent may use. The sandbox keeps them inside the copy.
var simpleCommands = []string{"mkdir *", "touch *", "cp *", "mv *", "rm *"}

func (job work) commands() []string { return slices.Concat(simpleCommands, job.Commands) }

// allows answers Kimi's question about one use of a tool. The sandbox holds besides, whatever we say here.
func (job work) allows(name string, input map[string]any) bool {
	text := func(field string) string {
		value, _ := input[field].(string)
		return value
	}
	switch name {
	case "Bash":
		if later, there := input["run_in_background"]; there && later != false {
			return false
		}
		if at := text("cwd"); at != "" && !job.opens(at, false) {
			return false
		}
		if job.Once != "" {
			return strings.TrimSpace(text("command")) == job.Once
		}
		return allowed(text("command"), job.commands())
	case "Write", "Edit":
		return job.Once == "" && job.opensAll(input, true, true)
	case "Read":
		return job.opensAll(input, true, false)
	case "Grep", "Glob":
		return job.opensAll(input, false, false)
	}
	return false
}

// opensAll looks at both names that Kimi knows for a path.
func (job work) opensAll(input map[string]any, needed, change bool) bool {
	seen := false
	for _, field := range []string{"path", "file_path"} {
		value, there := input[field]
		if !there {
			continue
		}
		if path, ok := value.(string); !ok || path == "" || !job.opens(path, change) {
			return false
		}
		seen = true
	}
	return seen || !needed
}

func (job work) opens(path string, change bool) bool {
	if strings.HasPrefix(path, "~") || strings.Contains(path, "://") {
		return false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(job.Copy, path)
	}
	path = tool.Spelled(filepath.Clean(path)) // a link counts as what it leads to
	if tool.Inside(path, srt.Git(job.Copy)) {
		return false
	}
	folders := []string{job.Copy, job.Temp}
	if !change {
		folders = append(folders, job.Read...)
	} else if slices.ContainsFunc(job.Read, func(folder string) bool { return tool.Inside(path, folder) }) {
		return false
	}
	return slices.ContainsFunc(folders, func(folder string) bool { return tool.Inside(path, folder) })
}

// allowed says if each part of a line for the shell is one of the permitted commands.
func allowed(line string, patterns []string) bool {
	parts, ok := split(line)
	if !ok {
		return false
	}
	for _, part := range parts {
		if !slices.ContainsFunc(patterns, func(pattern string) bool { return fits(pattern, part) }) {
			return false
		}
	}
	return true
}

// fits compares a command with one like "go test *". A * stands for any text, and " *" at the end also for none.
func fits(pattern, command string) bool {
	if short, ok := strings.CutSuffix(pattern, " *"); ok && command == short {
		return true
	}
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == command
	}
	rest, ok := strings.CutPrefix(command, parts[0])
	if !ok {
		return false
	}
	for _, part := range parts[1 : len(parts)-1] {
		_, after, found := strings.Cut(rest, part)
		if !found {
			return false
		}
		rest = after
	}
	return strings.HasSuffix(rest, parts[len(parts)-1])
}

// The only redirections. They change no file.
var harmless = []string{"2>&1", "2>/dev/null", ">/dev/null", "> /dev/null", "2> /dev/null"}

// split takes a line for the shell apart into its commands. It's no shell: whatever it doesn't know for sure isn't ok.
func split(line string) (parts []string, ok bool) {
	var now strings.Builder
	next := func() bool {
		part := strings.TrimSpace(now.String())
		now.Reset()
		parts = append(parts, part)
		return part != ""
	}
	line = strings.TrimSpace(line)
	for i := 0; i < len(line); {
		rest := line[i:]
		begins := i == 0 || strings.ContainsRune(" \t;|&\n", rune(line[i-1]))
		if at := slices.IndexFunc(harmless, func(one string) bool {
			after, is := strings.CutPrefix(rest, one)
			return is && (after == "" || strings.ContainsRune(" \t;|&\n", rune(after[0])))
		}); begins && at >= 0 {
			i += len(harmless[at])
			continue
		}
		switch c := line[i]; {
		case strings.HasPrefix(rest, "&&") || strings.HasPrefix(rest, "||"):
			if !next() {
				return nil, false
			}
			i += 2
			continue
		case c == ';' || c == '|' || c == '\n':
			if !next() {
				return nil, false
			}
		case c == '\'':
			end := strings.IndexByte(rest[1:], '\'')
			if end < 0 {
				return nil, false
			}
			now.WriteString(rest[:end+2])
			i += end + 2
			continue
		case c == '"':
			end := quoteEnd(rest)
			if end < 0 {
				return nil, false
			}
			now.WriteString(rest[:end+1])
			i += end + 1
			continue
		case strings.IndexByte("&<>()`$\\{}!", c) >= 0, c == '#' && begins, c < ' ' && c != '\t', c == 0x7f:
			return nil, false
		default:
			now.WriteByte(c)
		}
		i++
	}
	return parts, next()
}

// quoteEnd finds the end of a text in double quotes, or returns -1, also if something would run inside of it.
func quoteEnd(text string) int {
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '"':
			return i
		case '`', '$':
			return -1
		case '\\':
			i++
		}
	}
	return -1
}
