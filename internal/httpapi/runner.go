package httpapi

import (
	"net/http"
	"regexp"

	"workbench/internal/api"
	"workbench/internal/computers"
)

// These requests come from the runner on a person's computer. Each one goes by the computer's own
// key and never by a session. The other way round, no other request looks at the key.

var keyHeader = regexp.MustCompile(`^Bearer ([A-Z2-7]{26})$`)

// runnerKey returns the hash of the computer's key. If there is no key, it answers the request itself.
// The key itself never leaves this function, so nothing after it can write it to a log.
func runnerKey(w http.ResponseWriter, r *http.Request) (computers.KeyHash, bool) {
	found := keyHeader.FindStringSubmatch(r.Header.Get("Authorization"))
	if found == nil {
		writeProblem(w, computers.ErrUnknownKey)
		return computers.KeyHash{}, false
	}
	return computers.HashKey(found[1]), true
}

// StartPairing gives a computer its code. Anyone may ask for one.
func (s server) StartPairing(w http.ResponseWriter, r *http.Request) {
	key, ok := runnerKey(w, r)
	if !ok {
		return
	}
	var body api.NewPairing
	if !readJSON(w, r, &body) {
		return
	}
	code, err := s.computers.Start(r.Context(), key, computers.Details{Name: body.Name, System: body.System, Version: body.Version}, s.visitor(r))
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, api.NewCode{Code: code, SecondsLeft: int(computers.CodeLength.Seconds())})
}

// GetPairingQuestion tells the computer who entered its code.
func (s server) GetPairingQuestion(w http.ResponseWriter, r *http.Request) {
	key, ok := runnerKey(w, r)
	if !ok {
		return
	}
	question, err := s.computers.Question(r.Context(), key)
	if err != nil {
		writeProblem(w, err)
		return
	}
	var reply api.PairingQuestion
	if question != (computers.Question{}) {
		reply.Asked = &api.PairingPerson{Name: question.Name, Email: question.Email, WorkspaceName: question.Workspace}
	}
	writeJSON(w, http.StatusOK, reply)
}

// AnswerPairing is the yes or no from the computer's own window.
func (s server) AnswerPairing(w http.ResponseWriter, r *http.Request) {
	key, ok := runnerKey(w, r)
	if !ok {
		return
	}
	var body api.PairingAnswer
	if !readJSON(w, r, &body) {
		return
	}
	if !body.Connect {
		if err := s.computers.Refuse(r.Context(), key); err != nil {
			writeProblem(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	connected, err := s.computers.Accept(r.Context(), key)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.ConnectedComputer{ComputerName: connected.Computer, WorkspaceName: connected.Workspace})
}
