package httpapi

import (
	"errors"
	"net/http"

	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/runs"
)

// These requests run after the access check.

func (s server) ListRunComments(w http.ResponseWriter, r *http.Request, _, runID string) {
	list, err := s.runs.Comments(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID)
	if err != nil {
		writeCommentProblem(w, err)
		return
	}
	reply := api.RunCommentList{Comments: []api.RunComment{}} // an empty list, never null
	for _, one := range list {
		reply.Comments = append(reply.Comments, commentToAPI(one))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) AddRunComment(w http.ResponseWriter, r *http.Request, _, runID string) {
	var body api.NewRunComment
	if !readJSON(w, r, &body) {
		return
	}
	comment := runs.NewComment{ID: body.Id, Text: body.Text}
	if body.File != nil || body.Side != nil || body.Line != nil {
		if body.File == nil || body.Side == nil || body.Line == nil || *body.File < 1 {
			writeJSON(w, http.StatusBadRequest, api.Problem{Code: api.InvalidRequest, Message: "The request can't be read."})
			return
		}
		comment.File, comment.Side, comment.Line = *body.File, string(*body.Side), *body.Line
	}
	saved, err := s.runs.AddComment(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, comment)
	writeComment(w, saved, err)
}

func (s server) ChangeRunComment(w http.ResponseWriter, r *http.Request, _, runID, commentID string) {
	var body api.RunCommentText
	if !readJSON(w, r, &body) {
		return
	}
	saved, err := s.runs.ChangeComment(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, commentID, body.Text)
	writeComment(w, saved, err)
}

func (s server) DeleteRunComment(w http.ResponseWriter, r *http.Request, _, runID, commentID string) {
	if err := s.runs.DeleteComment(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, commentID); err != nil {
		writeCommentProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func commentToAPI(one runs.Comment) api.RunComment {
	shown := api.RunComment{Id: one.ID, Author: api.Author{Id: one.AuthorID, Name: one.AuthorName}, Text: one.Text, CreatedAt: one.CreatedAt, Changed: one.Changed}
	if at := one.Place; at != nil {
		side := api.RunCommentSide(at.Side)
		shown.File, shown.Side, shown.Line = &at.File, &side, &at.Line
		if at.Quote != "" {
			shown.Quote = &at.Quote
		}
	}
	if one.SentWith > 0 {
		shown.SentWith = &one.SentWith
	}
	return shown
}

func writeComment(w http.ResponseWriter, comment runs.Comment, err error) {
	if err != nil {
		writeCommentProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, commentToAPI(comment))
}

func writeCommentProblem(w http.ResponseWriter, err error) {
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	switch {
	case errors.Is(err, runs.ErrInvalidComment):
		reply(http.StatusBadRequest, api.InvalidRequest, "Write a comment with up to 10,000 characters.")
	case errors.Is(err, runs.ErrNoLine):
		reply(http.StatusConflict, api.CommentNotPossible, "This line isn't among the changes any more. Load the page again.")
	case errors.Is(err, runs.ErrNotEnded):
		reply(http.StatusConflict, api.CommentNotPossible, "You can comment as soon as this run has ended.")
	case errors.Is(err, runs.ErrFullComments):
		reply(http.StatusConflict, api.CommentNotPossible, "These comments are too much for one run. It can have 200, with 40,000 characters together.")
	case errors.Is(err, runs.ErrSent):
		reply(http.StatusConflict, api.CommentSent, "This was sent to the agent already, so it can't change any more. You can delete it.")
	case errors.Is(err, runs.ErrNotWriter):
		reply(http.StatusForbidden, api.NotYours, "Only the person who wrote this comment can change or delete it.")
	case errors.Is(err, runs.ErrIDTaken):
		reply(http.StatusConflict, api.IdTaken, "This comment can't be saved. Load the page again, then try again.")
	case errors.Is(err, channels.ErrArchived):
		reply(http.StatusConflict, api.ChannelArchived, "This project is archived, so nobody can comment.")
	default:
		writeRunProblem(w, err)
	}
}
