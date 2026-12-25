package ai

import (
	"fmt"
	"strings"
	"testing"

	"workbench/internal/projects"
	"workbench/internal/secrets"
)

// The answer is text from a stranger. What we can't use is left out, and the rest stays.
func TestReadDraft(t *testing.T) {
	labels := []projects.Label{{ID: "bug", Name: "Bug"}, {ID: "later", Name: "Later"}}
	for _, tt := range []struct{ name, answer, want string }{
		{"good", `{"title":"Fix it","description":"a\n\n- b\n  - c","priority":"low","labels":[2,1]}`, `"Fix it" "a\n\n- b\n  - c" low [later bug]`},
		{"between other words", "Sure!\n```json\n{\"title\":\"Fix it\"}\n```", `"Fix it" "" none []`},
		{"strange parts", `{"title":" Fix\nit ","description":["a"],"priority":"huge","labels":[0,3,"2",2,null,"Bug",{}]}`, `"Fix it" "" none [later]`},
		{"other shapes", `{"title":"Fix it","description":null,"priority":5,"labels":"Bug"}`, `"Fix it" "" none []`},
		{"hidden letters", `{"title":"a\u202eb","description":"\u200b\n\n\na\u0000\u202e \n\n\n\nb\n\u200b","labels":[]}`, `"ab" "a\n\nb" none []`},
		{"repeats the key", `{"title":"Fix it","description":"The key is sk-recognizable-0123"}`, `"Fix it" "" none []`},
		{"the key as title", `{"title":"sk-recognizable-0123","description":"a"}`, ""},
		{"no title", `{"description":"a"}`, ""},
		{"cut off", `{"title":"Fix it","description":"a`, ""},
		{"no JSON", "No.", ""},
	} {
		draft, usable := readDraft(tt.answer, labels, secrets.NewText("sk-recognizable-0123456789"))
		got := fmt.Sprintf("%q %q %s %v", draft.Title, draft.Description, draft.Priority, draft.LabelIDs)
		if usable != (tt.want != "") || usable && got != tt.want {
			t.Errorf("%s: %s, usable: %v, want %s", tt.name, got, usable, tt.want)
		}
	}
	long, _ := readDraft(`{"title":"`+strings.Repeat("é", 300)+`","description":"`+strings.Repeat("é ", 5000)+`"}`, nil, secrets.NewText(""))
	if len([]rune(long.Title)) != draftTitle || len([]rune(long.Description)) > draftDescription {
		t.Error(len([]rune(long.Title)), len([]rune(long.Description)))
	}
}
