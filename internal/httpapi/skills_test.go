package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/skills"
)

func TestSkillJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bo.expect("GET", acme+"/skills", "", 200, `{"skills":[]}`)
	page := ana.watch(acme, "")
	page.next()
	made := bo.newSkill(acme, "database-changes") // two versions
	if made.Name != "database-changes" || made.Version != 2 || made.AuthorName != "Bo" || made.Archived || made.ChangedAt.IsZero() {
		t.Errorf("%+v", made)
	}
	if got := page.next(); got.Kind != api.SkillsChanged {
		t.Errorf("Ana's page hears %q", got.Kind)
	}
	one := acme + "/skills/" + made.Id
	edit := func(from int, instructions, files string) string {
		return fmt.Sprintf(`{"from":%d,"content":{"description":"One","instructions":%q,"files":[%s]}}`, from, instructions, files)
	}

	// Everyone can read and change it, also somebody else's.
	ana.expect("GET", acme+"/skills", "", 200, `"name":"database-changes"`)
	ana.expect("GET", one+"/versions/1", "", 200, `"instructions":"First"`)
	ana.expect("GET", one+"/versions/2", "", 200, `"files":[{"path":"scripts/a.sh","text":"echo \"hi\"\n"}]`)
	ana.expect("POST", one+"/versions", edit(2, "Third", ""), 200, `"version":3`)
	bo.expect("POST", one+"/versions", edit(2, "Mine", ""), 409, `"changed_meanwhile"`)
	bo.expect("POST", one+"/versions/1/restore", `{"from":2}`, 409, `"changed_meanwhile"`)
	bo.expect("POST", one+"/versions/1/restore", `{"from":3}`, 200, `"version":4`)
	bo.expect("GET", one, "", 200, `"restoredFrom":1`)
	bo.expect("GET", one+"/versions/4", "", 200, `"instructions":"First"`)
	bo.expect("PUT", one+"/archive", "", 200, `"archived":true`)
	bo.expect("POST", one+"/versions", edit(4, "Fifth", ""), 409, `"skill_archived"`)
	bo.expect("DELETE", one+"/archive", "", 200, `"archived":false`)

	// What goes wrong has its own words.
	create := func(name string) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"content":{"description":"One","instructions":"Two","files":[]}}`, newID(), name)
	}
	bo.expect("POST", acme+"/skills", create("database-changes"), 409, `"name_taken"`)
	bo.expect("POST", acme+"/skills", create("Database changes"), 400, "small letters")
	bo.expect("POST", one+"/versions", `{"from":4,"content":{"description":"","instructions":"Two","files":[]}}`, 400, "when to use this skill")
	bo.expect("POST", one+"/versions", edit(4, "Two", `{"path":"../a","text":""}`), 400, `The file \"../a\" needs another name`)
	bo.expect("GET", one+"/versions/5", "", 404, "no such version")
	bo.expect("GET", one+"/versions/x", "", 404, "no such version")
	bo.expect("GET", acme+"/skills/"+unknownID, "", 404, "This skill doesn't exist")
	bo.expect("POST", acme+"/skills", "{", 400, `"invalid_request"`)

	// The largest version that is allowed also gets through as JSON.
	lines := strings.Repeat("\n", 190_000)
	files := make([]string, 5)
	for i := range files {
		text, _ := json.Marshal(lines)
		files[i] = fmt.Sprintf(`{"path":"%d.txt","text":%s}`, i, text)
	}
	bo.expect("POST", one+"/versions", edit(4, "Large", strings.Join(files, ",")), 200, `"version":5`)
}

// The package skills tests the import itself, against a pretend GitHub.
func TestImportSaysWhatWentWrong(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bo.expect("POST", acme+"/skill-imports", `{"address":"https://example.com/acme/tools"}`, 400, "Use the address of a folder on GitHub")
	bo.expect("POST", acme+"/skill-imports", `{}`, 400, `"invalid_request"`)
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	bo.expect("POST", other+"/skill-imports", `{"address":"https://example.com/acme/tools"}`, 404, `"not_found"`)

	reply := httptest.NewRecorder()
	writeJSON(reply, 200, folderReply(skills.Imported{Folder: "a", Source: "b", Files: []skills.File{{Path: "SKILL.md", Text: "c"}}, LeftOut: []skills.LeftOut{{Path: ".git/", Why: skills.Hidden}}}))
	if want := `{"files":[{"path":"SKILL.md","text":"c"}],"folder":"a","leftOut":[{"path":".git/","why":"hidden"}],"source":"b"}`; strings.TrimSpace(reply.Body.String()) != want {
		t.Errorf("%s", reply.Body)
	}
	for err, want := range map[error]int{
		skills.ErrNoSkillThere: 400, skills.ErrProjectTooLarge: 400, skills.ErrTooManyFiles: 400, skills.ErrTooLarge: 400, skills.ErrGitHubNotFound: 404,
		skills.ErrImportRuns: 429, skills.ErrTooManyImports: 429, skills.ErrGitHubLimit: 429, skills.ErrGitHubFailed: 502,
	} {
		reply := httptest.NewRecorder()
		if writeProblem(reply, err); reply.Code != want {
			t.Errorf("%v: %d", err, reply.Code)
		}
	}
}

// Bo's agent gets a skill that Ana can still edit. Ana owns the workspace, and may only look.
func TestGivingASkillJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	skill := ana.newSkill(acme, "tests") // two versions
	agent := bo.newAgent(acme, "Claude", bo.connected(acme).id)
	all := acme + "/agents/" + agent.Id + "/skills"
	one := all + "/" + skill.Id
	ana.expect("GET", all, "", 200, `{"skills":[]}`)
	page := ana.watch(acme, "")
	page.next()
	ana.expect("PUT", one, `{"version":2}`, 403, "someone else's agent")
	bo.expect("PUT", one, `{}`, 404, "no such version") // so nobody can forget which one they read
	bo.expect("PUT", one, `{"version":1}`, 200, `"accepted":1`)
	if got := page.next(); got.Kind != api.SkillsChanged {
		t.Errorf("Ana's page hears %q", got.Kind)
	}
	ana.expect("GET", all, "", 200, `"version":2`)
	ana.expect("GET", acme+"/skills/"+skill.Id, "", 200, `"agents":[{"accepted":1,"agentId":"`+agent.Id+`","agentName":"Claude","ownerName":"Bo"}]`)
	bo.expect("PUT", one, `{"version":2}`, 200, `"accepted":2`)
	ana.expect("DELETE", one, "", 403, "someone else's agent")
	bo.expect("DELETE", one, "", 200, `{"skills":[]}`)
	ana.expect("PUT", acme+"/skills/"+skill.Id+"/archive", "", 200, "")
	bo.expect("PUT", one, `{"version":2}`, 409, `"skill_archived"`)
	bo.expect("GET", acme+"/agents/"+unknownID+"/skills", "", 404, "This agent doesn't exist")
}

// newSkill makes a skill and edits it once.
func (b *browser) newSkill(workspace, name string) (made api.Skill) {
	b.t.Helper()
	id := newID()
	b.expect("POST", workspace+"/skills", fmt.Sprintf(`{"id":%q,"name":%q,"content":{"description":"One","instructions":"First","files":[]}}`, id, name), 201, `"version":1`)
	reply := b.read("POST", workspace+"/skills/"+id+"/versions", `{"from":1,"content":{"description":"One","instructions":"Second","files":[{"path":"scripts/a.sh","text":"echo \"hi\"\n"}]}}`)
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &made); err != nil || made.Id != id {
		b.t.Fatalf("edit a skill: %s", reply)
	}
	return made
}
