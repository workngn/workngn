package workspace

import (
	"strings"
	"testing"
)

func TestNamesOfConnectedActions(t *testing.T) {
	t.Parallel()
	c := &Connected{}
	for _, one := range [][2]string{{"Sentry", "list"}, {"SENTRY!", "list"}, {"search", "messages"}, {"Ünï", "a.b"}, {"x", strings.Repeat("long", 40)}, {"x", strings.Repeat("long", 41)}, {"", "comment"}} {
		c.Add(Action{Tool: one[0], Name: one[1]})
	}
	var names []string
	for _, one := range c.actions {
		names = append(names, one.shown)
		if len("mcp__"+Name+"__"+one.shown) > 64 {
			t.Error(one.shown)
		}
	}
	long := strings.Repeat("long", 40)
	if got, want := strings.Join(names, " "), "sentry_list sentry_list_2 search_messages_2 n_a_b x_"+long[:48]+" x_"+long[:46]+"_2 comment_2"; got != want {
		t.Errorf("%s\n%s", got, want)
	}
}
