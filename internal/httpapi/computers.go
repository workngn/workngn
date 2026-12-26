package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/buildinfo"
	"workbench/internal/computers"
)

// Everything here is for the page and runs after the access check. runner.go is for the computers.

// LookUpPairing shows which computer a code is from, before the person connects it.
func (s server) LookUpPairing(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.PairingCode
	if !readJSON(w, r, &body) {
		return
	}
	found, err := s.computers.Look(r.Context(), workspaceOf(r).ID, accountOf(r).ID, body.Code)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.PairingComputer{Name: found.Name, System: found.System})
}

// ClaimPairing makes the computer ask its owner. Nothing is connected yet.
func (s server) ClaimPairing(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.PairingCode
	if !readJSON(w, r, &body) {
		return
	}
	id, err := s.computers.Claim(r.Context(), sessionCode(r), workspaceOf(r).ID, accountOf(r).ID, body.Code)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.Pairing{Id: id, State: api.PairingStateAsked})
}

// GetPairing tells the person who entered a code what the computer answered.
func (s server) GetPairing(w http.ResponseWriter, r *http.Request, _, pairingID string) {
	state, err := s.computers.State(r.Context(), workspaceOf(r).ID, accountOf(r).ID, pairingID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	names := map[computers.State]api.PairingState{
		computers.Asked: api.PairingStateAsked, computers.Yes: api.PairingStateConnected, computers.No: api.PairingStateRefused, computers.Ended: api.PairingStateEnded,
	}
	writeJSON(w, http.StatusOK, api.Pairing{Id: pairingID, State: names[state]})
}

func (s server) ListComputers(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.computers.List(r.Context(), workspaceOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.ComputerList{Computers: []api.Computer{}} // an empty list, never null
	for _, computer := range list {
		status := api.ComputerStatusOffline
		if computer.Online {
			status = api.ComputerStatusOnline
		} else if computer.Disconnected {
			status = api.ComputerStatusDisconnected
		}
		shown := api.Computer{
			Id: computer.ID, Name: computer.Name, System: computer.System, OwnerId: computer.OwnerID,
			OwnerName: computer.OwnerName, Status: status, LastSeenAt: computer.LastSeenAt,
			Channel: channelOf(computer.Version),
		}
		if found := computer.Tools; found != nil {
			shown.Tools = &api.ComputerTools{Git: api.GitState(found.Git), GitVersion: found.GitVersion, Tools: []api.ToolOnComputer{}, CheckedAt: found.CheckedAt}
			for _, one := range found.Coding {
				shown.Tools.Tools = append(shown.Tools.Tools, api.ToolOnComputer{Tool: api.CodingTool(one.Tool), State: api.ToolState(one.State), Version: one.Version, Key: api.KeyState(one.Key), Connected: one.Connected})
			}
		}
		reply.Computers = append(reply.Computers, shown)
	}
	writeJSON(w, http.StatusOK, reply)
}

// channelOf says only if a runner is a beta, a canary or from the test build of a pull request. The page needs that for the name in its commands.
func channelOf(version string) *api.RunnerChannel {
	channel := api.RunnerChannel(buildinfo.ChannelOf(version))
	if channel == "" {
		return nil
	}
	return &channel
}

// DisconnectComputer ends a computer's connection for good.
func (s server) DisconnectComputer(w http.ResponseWriter, r *http.Request, _, computerID string) {
	if err := s.computers.Disconnect(r.Context(), workspaceOf(r).ID, accountOf(r).ID, computerID); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
