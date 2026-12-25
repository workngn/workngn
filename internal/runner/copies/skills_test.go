//go:build !windows

package copies

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Skills lie beside the copy. So they never get into a commit, and they go away with it.
func TestSkillsBesideTheCopy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.make()
	give := func(files ...SkillFile) (string, error) { return w.copies.WriteSkills(t.Context(), made.Name, files) }
	if _, err := give(SkillFile{"tests/SKILL.md", "x"}); err == nil {
		t.Error("before Prepare")
	}
	if err := w.copies.Prepare(t.Context(), made.Name, "", time.Minute, nil, nil); err != nil {
		t.Fatal(err)
	}
	folder, err := give(SkillFile{"tests/SKILL.md", "Run them"}, SkillFile{"tests/scripts/a.sh", "ls"})
	if err != nil || folder != made.Folder+"-skills" || w.read(folder+"/tests/scripts/a.sh") != "ls" {
		t.Fatalf("%q, %v", folder, err)
	}
	if info, err := os.Stat(folder + "/tests/scripts/a.sh"); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info.Mode(), err)
	}

	// The next ones replace all of them.
	if _, err := give(SkillFile{"words/SKILL.md", "Write"}); err != nil || w.exists(folder+"/tests") || !w.exists(folder+"/words/SKILL.md") {
		t.Errorf("the earlier ones are still there: %v", err)
	}
	for _, path := range []string{"../out.md", "/out.md", "a/../../out.md", "", "."} {
		if got, err := give(SkillFile{path, "x"}); err == nil || got != "" || w.exists(folder) {
			t.Errorf("%q: %q, %v", path, got, err)
		}
	}
	if _, err := give(SkillFile{"a/b", "x"}, SkillFile{"a/b", "y"}); err == nil {
		t.Error("two files with one name")
	}
	if got, err := give(); err != nil || got != "" || w.exists(folder) {
		t.Errorf("without skills: %q, %v", got, err)
	}

	if _, err := give(SkillFile{"tests/SKILL.md", "Run them"}); err != nil {
		t.Fatal(err)
	}
	w.save()
	if list := strings.Join(w.committed(), " "); strings.Contains(list, "SKILL") {
		t.Errorf("a skill is in the commit: %s", list)
	}
	w.remove()
	if w.exists(folder) {
		t.Error("the skills are still there")
	}
}

// A person's own folder with that name stays as it is.
func TestSkillsNeverReplaceAnotherFolder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	mine := made.Folder + "-skills/mine"
	w.write(mine, "important")
	if _, err := w.copies.WriteSkills(t.Context(), made.Name, []SkillFile{{"tests/SKILL.md", "x"}}); err == nil {
		t.Error("it wrote into someone's folder")
	}
	if w.read(mine) != "important" {
		t.Error("the person's file is gone")
	}
	// The same if someone puts one in the place of ours.
	if err := os.RemoveAll(made.Folder + "-skills"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.copies.WriteSkills(t.Context(), made.Name, []SkillFile{{"tests/SKILL.md", "x"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(made.Folder+"-skills", w.root+"/moved"); err != nil {
		t.Fatal(err)
	}
	w.write(mine, "important")
	w.save()
	if err := w.copies.Remove(t.Context(), made.Name); err == nil || w.read(mine) != "important" || !w.exists(made.Folder) {
		t.Errorf("%v", err)
	}
}
