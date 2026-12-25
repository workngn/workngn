package claude

import (
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// outside says if a reading tool looks anywhere but in the copy. Claude Code's own rules should refuse that
// already. This is the second look, in case they have a gap.
func (b block) outside(copy string) bool {
	switch b.Name {
	case "Read":
		return !inCopy(copy, b.Input.FilePath)
	case "Glob":
		return !inCopy(copy, b.Input.Path) || leaves(copy, b.Input.Pattern)
	default: // the pattern of Grep is a text to look for, not a place
		return !inCopy(copy, b.Input.Path)
	}
}

// inCopy follows ".." and links. A path without a beginning starts in the copy.
func inCopy(copy, path string) bool {
	if strings.HasPrefix(path, "~") {
		return false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(copy, path)
	}
	name, err := filepath.Rel(realPath(copy), realPath(path))
	return err == nil && filepath.IsLocal(name)
}

// leaves says if a pattern for names can match something outside. Rather one pattern too many.
func leaves(copy, pattern string) bool {
	pattern = strings.ReplaceAll(filepath.ToSlash(pattern), `\`, "")
	for _, sign := range []string{"..", "{/", ",/", "(/", "|/", "[/", "{~", ",~"} {
		if strings.Contains(pattern, sign) {
			return true
		}
	}
	all, ok := expand(pattern, nil)
	if !ok || slices.ContainsFunc(all, func(one string) bool { return slices.ContainsFunc(strings.Split(one, "/"), meansUp) }) {
		return true
	}
	if strings.HasPrefix(pattern, "/") || filepath.IsAbs(pattern) {
		fixed := pattern
		if i := strings.IndexAny(pattern, "*?[{(!@+"); i >= 0 {
			fixed = pattern[:strings.LastIndex(pattern[:i], "/")+1]
		}
		return !inCopy(copy, fixed)
	}
	return strings.HasPrefix(pattern, "~")
}

// expand writes a{b,c} as ab and ac. It gives up if a bracket is open, or if there are too many.
func expand(pattern string, all []string) ([]string, bool) {
	begin := strings.IndexByte(pattern, '{')
	if begin < 0 {
		return append(all, pattern), len(all) < 1000
	}
	deep, from := 0, begin+1
	var parts []string
	for i := begin; i < len(pattern); i++ {
		switch pattern[i] {
		case '{':
			deep++
		case ',':
			if deep == 1 {
				parts, from = append(parts, pattern[from:i]), i+1
			}
		case '}':
			if deep--; deep > 0 {
				continue
			}
			ok := true
			for _, part := range append(parts, pattern[from:i]) {
				if all, ok = expand(pattern[:begin]+part+pattern[i+1:], all); !ok {
					return nil, false
				}
			}
			return all, true
		}
	}
	return nil, false
}

var group = regexp.MustCompile(`[?*+@!]\(`)

// meansUp says if one part of a path could match "..". A star at the beginning never matches a dot.
func meansUp(part string) bool {
	if group.MatchString(part) {
		return strings.Contains(part, ".")
	}
	if strings.HasPrefix(part, "*") {
		return false
	}
	matches, err := path.Match(strings.ReplaceAll(part, "[!", "[^"), "..")
	return matches || err != nil
}

// realPath follows links, also if the end of the path doesn't exist.
func realPath(path string) string {
	path = filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	if parent := filepath.Dir(path); parent != path {
		return filepath.Join(realPath(parent), filepath.Base(path))
	}
	return path
}
