package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"workbench/internal/api"
	"workbench/internal/skills"
)

// Every request here runs after the access check. Everyone in the workspace may read and write skills.
// Only an agent's owner may give it one, and internal/skills checks that.

// skillLimit is for 1 MB of text. As JSON, a text is longer, above all one with many line breaks and quotes.
const skillLimit = 4_000_000 // bytes

func (s server) ListSkills(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.skills.List(r.Context(), workspaceOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.SkillList{Skills: []api.Skill{}} // an empty list, never null
	for _, skill := range list {
		reply.Skills = append(reply.Skills, skillReply(skill))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) CreateSkill(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewSkill
	if !readJSONUpTo(w, r, skillLimit, &body) {
		return
	}
	created, err := s.skills.Create(r.Context(), workspaceOf(r).ID, accountOf(r).ID,
		skills.Details{ID: body.Id, Name: body.Name, Content: contentOf(body.Content), Source: textOf(body.Source)})
	writeSkill(w, http.StatusCreated, created, err)
}

// ReadSkillFromGitHub makes the server fetch something from outside. See skills.FromGitHub.
func (s server) ReadSkillFromGitHub(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.GitHubAddress
	if !readJSON(w, r, &body) {
		return
	}
	found, err := s.skills.FromGitHub(r.Context(), accountOf(r).ID, body.Address)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, folderReply(found))
}

func folderReply(found skills.Imported) api.FolderOnGitHub {
	reply := api.FolderOnGitHub{Folder: found.Folder, Source: found.Source, Files: filesReply(found.Files), LeftOut: []api.LeftOutFile{}}
	for _, file := range found.LeftOut {
		reply.LeftOut = append(reply.LeftOut, api.LeftOutFile{Path: file.Path, Why: api.LeftOutFileWhy(file.Why)})
	}
	return reply
}

func filesReply(files []skills.File) []api.SkillFile {
	reply := []api.SkillFile{}
	for _, file := range files {
		reply = append(reply, api.SkillFile{Path: file.Path, Text: file.Text})
	}
	return reply
}

func (s server) ReadSkill(w http.ResponseWriter, r *http.Request, _, skillID string) {
	skill, versions, err := s.skills.History(r.Context(), workspaceOf(r).ID, skillID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	users, err := s.skills.Users(r.Context(), workspaceOf(r).ID, skillID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.SkillHistory{Skill: skillReply(skill), Versions: []api.SkillStep{}, Agents: []api.SkillUser{}}
	for _, user := range users {
		reply.Agents = append(reply.Agents, api.SkillUser{AgentId: user.AgentID, AgentName: user.AgentName, OwnerName: user.OwnerName, Accepted: user.Accepted})
	}
	for _, version := range versions {
		reply.Versions = append(reply.Versions, stepReply(version))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) EditSkill(w http.ResponseWriter, r *http.Request, _, skillID string) {
	var body api.SkillEdit
	if !readJSONUpTo(w, r, skillLimit, &body) {
		return
	}
	edited, err := s.skills.Edit(r.Context(), workspaceOf(r).ID, accountOf(r).ID, skillID, body.From, contentOf(body.Content), textOf(body.Source))
	writeSkill(w, http.StatusOK, edited, err)
}

func (s server) ReadSkillVersion(w http.ResponseWriter, r *http.Request, _, skillID, number string) {
	version, content, err := s.skills.Read(r.Context(), workspaceOf(r).ID, skillID, versionNumber(number))
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.SkillVersion{
		Step: stepReply(version), Content: api.SkillContent{Description: content.Description, Instructions: content.Instructions, Files: filesReply(content.Files)},
	})
}

func (s server) RestoreSkillVersion(w http.ResponseWriter, r *http.Request, _, skillID, number string) {
	var body api.SkillRestore
	if !readJSON(w, r, &body) {
		return
	}
	restored, err := s.skills.Restore(r.Context(), workspaceOf(r).ID, accountOf(r).ID, skillID, body.From, versionNumber(number))
	writeSkill(w, http.StatusOK, restored, err)
}

func (s server) ArchiveSkill(w http.ResponseWriter, r *http.Request, _, skillID string) {
	archived, err := s.skills.Archive(r.Context(), workspaceOf(r).ID, accountOf(r).ID, skillID)
	writeSkill(w, http.StatusOK, archived, err)
}

func (s server) UnarchiveSkill(w http.ResponseWriter, r *http.Request, _, skillID string) {
	restored, err := s.skills.Unarchive(r.Context(), workspaceOf(r).ID, accountOf(r).ID, skillID)
	writeSkill(w, http.StatusOK, restored, err)
}

func (s server) ListAgentSkills(w http.ResponseWriter, r *http.Request, _, agentID string) {
	list, err := s.skills.OfAgent(r.Context(), workspaceOf(r).ID, agentID)
	writeGiven(w, list, err)
}

func (s server) GiveSkill(w http.ResponseWriter, r *http.Request, _, agentID, skillID string) {
	var body api.SkillChoice
	if !readJSON(w, r, &body) {
		return
	}
	list, err := s.skills.Give(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID, skillID, body.Version)
	writeGiven(w, list, err)
}

func (s server) TakeSkill(w http.ResponseWriter, r *http.Request, _, agentID, skillID string) {
	list, err := s.skills.Take(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID, skillID)
	writeGiven(w, list, err)
}

func writeGiven(w http.ResponseWriter, list []skills.Given, err error) {
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.GivenSkillList{Skills: []api.GivenSkill{}}
	for _, one := range list {
		reply.Skills = append(reply.Skills, api.GivenSkill{Skill: skillReply(one.Skill), Accepted: one.Accepted})
	}
	writeJSON(w, http.StatusOK, reply)
}

// versionNumber returns 0 for anything that isn't a number. No version has that one.
func versionNumber(text string) int {
	number, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return 0
	}
	return int(number)
}

func textOf(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func contentOf(content api.SkillContent) skills.Content {
	files := []skills.File{}
	for _, file := range content.Files {
		files = append(files, skills.File{Path: file.Path, Text: file.Text})
	}
	return skills.Content{Description: content.Description, Instructions: content.Instructions, Files: files}
}

func writeSkill(w http.ResponseWriter, status int, skill skills.Skill, err error) {
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, status, skillReply(skill))
}

func skillReply(skill skills.Skill) api.Skill {
	return api.Skill{
		Id: skill.ID, Name: skill.Name, Archived: skill.Archived, Description: skill.Description, Version: skill.Version,
		AuthorId: skill.AuthorID, AuthorName: skill.AuthorName, ChangedAt: skill.ChangedAt,
	}
}

func stepReply(version skills.Version) api.SkillStep {
	step := api.SkillStep{Number: version.Number, AuthorId: version.AuthorID, AuthorName: version.AuthorName, CreatedAt: version.CreatedAt}
	if version.Source != "" {
		step.Source = &version.Source
	}
	if version.RestoredFrom != 0 {
		step.RestoredFrom = &version.RestoredFrom
	}
	return step
}

// fileOf names the file that a problem with a skill is about.
func fileOf(err error) string {
	var file skills.FileError
	if !errors.As(err, &file) {
		return ""
	}
	return " " + strconv.Quote(file.Path)
}
