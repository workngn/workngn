package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The notes of a version for GitHub come from the same file as its page on the website.
func TestNotesOfAVersion(t *testing.T) {
	limits := ""
	notes := func(t *testing.T, name, text string) (string, error) {
		t.Helper()
		folder := t.TempDir()
		file, about := filepath.Join(folder, name), filepath.Join(folder, "about.md")
		for path, content := range map[string]string{file: text, about: "## Get it\n\nGet VERSION.\n" + limits} {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		out, err := exec.Command("node", "../scripts/release-notes.mjs", file, about).CombinedOutput()
		return string(out), err
	}
	head := "---\ndate: 2027-06-01\nsummary: The first version.\n"
	change := "change: Chat | Talk in channels.\n"
	good := head + change + "change: Files | Send them in a message.\npicture: channel | A channel\n---\n\n" +
		"## Chat\n\n![A channel](channel)\n\nRead the [guide](/docs/chat/).\n"
	want := "---\ndate: 2027-06-01\nsummary: The first version.\n---\n\nThe first version.\n\n## Key changes\n\n" +
		"- **Chat.** Talk in channels.\n- **Files.** Send them in a message.\n\n" +
		"## Chat\n\nRead the [guide](https://workngn.ai/docs/chat/).\n\n## Get it\n\nGet 0.1.0.\n"
	if got, err := notes(t, "0.1.0.md", good); err != nil || got != want {
		t.Errorf("the notes are %q (%v), not %q", got, err, want)
	}

	for _, wrong := range []struct{ name, text, says string }{
		{"first.md", good, "the name must be a version"},
		{"0.1.0.md", "Text", "two times three dashes"},
		{"0.1.0.md", head + "---\nText", "1 to 7 lines"},
		{"0.1.0.md", head + strings.Repeat(change, 8) + "---\nText", "has 8"},
		{"0.1.0.md", head + "change: Chat\n---\nText", `must look like "Title | One sentence."`},
		{"0.1.0.md", strings.Replace(good, "2027-06-01", "2027-02-30", 1), "isn't a real date"},
		{"0.1.0.md", good + "<b>x</b>", "HTML isn't allowed"},
		{"0.1.0.md", head + change + "---\n", "no text below"},
	} {
		if got, err := notes(t, wrong.name, wrong.text); err == nil || !strings.Contains(got, wrong.says) {
			t.Errorf("%s with %q says %q (%v), not %q", wrong.name, wrong.text, got, err, wrong.says)
		}
	}

	limits = "\n- **No agents.** Not yet. <!-- only in a trial -->\n- **No calls.** Never.\n"
	if got, err := notes(t, "0.1.0.md", good); err == nil || !strings.Contains(got, "- **No agents.**") || strings.Contains(got, "calls") {
		t.Errorf("a version came out although something is still missing: %q (%v)", got, err)
	}
}

// A mistake in a guide would otherwise show up only when somebody puts the website online.
func TestMistakesInAGuide(t *testing.T) {
	script := `import { checkGuide } from "../scripts/texts.mjs";
		try { checkGuide("a.md", process.argv[1], ["a.md", "chat.md"]) } catch (error) { console.log(error.message) }`
	head := "---\ntitle: A\nsummary: B.\ngroup: start\norder: 1\n---\n"
	for text, says := range map[string]string{
		head + "See [chat](/docs/chat/) and [more](https://example.com).\n\n```\n<b> # [x](y)\n```": "",
		head + "::: without mac\nNot yet.\n::: with mac\nVERSION\n:::":                              "",
		"Text": "three dashes",
		strings.Replace(head, "start", "x", 1) + "Text": `"group" must be one of`,
		head + "[chat](/docs/chta/)":                    "isn't a guide",
		head + "[chat](/docs/chat)":                     "isn't a guide",
		head + "[chat](chat.md)":                        "must start with https://",
		head + "# Title":                                `use "##"`,
		head + "::: with mac\nText":                     "has no end",
		head + "::: with amiga\nText\n:::":              "It can ask for",
	} {
		out, err := exec.Command("node", "--input-type=module", "-e", script, "--", text).CombinedOutput()
		got := strings.TrimSpace(string(out))
		if err != nil || (says == "") != (got == "") || !strings.Contains(got, says) {
			t.Errorf("%q says %q (%v), not %q", text, got, err, says)
		}
	}
}
