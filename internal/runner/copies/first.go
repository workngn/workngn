package copies

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

const mostProjectFile = 1 << 20 // bytes

// ProjectFile returns the first of these files that the top folder of the project has, as people committed it
// before any run of the ticket. So neither an agent nor a change that isn't committed decides what is in it.
// A link is skipped, because its target could be a private file. Without such a file, the name is empty.
func (c *Copies) ProjectFile(ctx context.Context, copy string, names []string) (name string, text []byte, err error) {
	if len(names) == 0 {
		return "", nil, nil
	}
	r, err := c.open(ctx, copy, false)
	if err != nil {
		return "", nil, err
	}
	defer r.close()
	out, err := r.inProject(nil, append([]string{"ls-tree", "-z", "-l", r.First, "--"}, names...)...)
	if err != nil {
		return "", nil, err
	}
	found := map[string][]string{} // mode, type, hash and size
	for _, line := range fields(out) {
		facts, name, _ := strings.Cut(line, "\t")
		found[name] = strings.Fields(facts)
	}
	for _, name := range names {
		facts := found[name]
		if len(facts) != 4 || facts[0] != "100644" && facts[0] != "100755" {
			continue
		}
		if size, err := strconv.Atoi(facts[3]); err != nil || size > mostProjectFile {
			return "", nil, fmt.Errorf("%s is too large", name)
		} else if size == 0 {
			continue
		}
		text, err := r.inProject(nil, "cat-file", "blob", facts[2])
		return name, text, err
	}
	return "", nil, nil
}
