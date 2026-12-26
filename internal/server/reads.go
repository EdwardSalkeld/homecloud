package server

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/EdwardSalkeld/homecloud/internal/auth"
	"github.com/EdwardSalkeld/homecloud/internal/library"
)

func (s *Server) agentFiles(w http.ResponseWriter, r *http.Request, _ auth.Agent) {
	query := r.URL.Query()
	files, err := s.library.AgentFiles(r.Context(), query.Get("folder"), query.Get("q"))
	s.result(w, r, files, err)
}

func (s *Server) suggest(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	var body struct {
		Folder string `json:"folder"`
		Name   string `json:"name"`
	}
	if read(w, r, &body) {
		s.done(w, r, s.library.Suggest(r.Context(), agent.ID, r.PathValue("id"), body.Folder, body.Name))
	}
}

// agentReadRequest is what an agent sees of its own request.
type agentReadRequest struct {
	library.ReadRequest
	ApproveURL string `json:"approve_url"`
}

// readForAgent leaves out files hidden or deleted since, whose names may have
// changed, and adds the page where the user can answer.
func (s *Server) readForAgent(request library.ReadRequest) agentReadRequest {
	request.Files = slices.DeleteFunc(request.Files, func(file library.ReadFile) bool { return !file.Available })
	return agentReadRequest{request, s.cfg.Origin + "/reads/" + request.ID}
}

func (s *Server) askToRead(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	var body struct {
		FileIDs []string `json:"file_ids"`
		Seconds seconds  `json:"seconds"`
		Reason  string   `json:"reason"`
	}
	if read(w, r, &body) {
		request, err := s.library.AskToRead(r.Context(), agent.ID, body.FileIDs, body.Seconds.duration(), body.Reason)
		s.result(w, r, s.readForAgent(request), err)
	}
}

func (s *Server) agentReads(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	requests, err := s.library.AgentReadRequests(r.Context(), agent.ID)
	views := make([]agentReadRequest, len(requests))
	for i, request := range requests {
		views[i] = s.readForAgent(request)
	}
	s.result(w, r, views, err)
}

func (s *Server) agentRead(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	request, err := s.library.AgentReadRequest(r.Context(), agent.ID, r.PathValue("id"))
	s.result(w, r, s.readForAgent(request), err)
}

func (s *Server) withdrawRead(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	s.done(w, r, s.library.WithdrawRead(r.Context(), agent.ID, r.PathValue("id")))
}

// contents gives the address in the reply, not as a redirect, because many
// clients would send the agent's token on to it.
func (s *Server) contents(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	contents, err := s.library.Contents(r.Context(), agent.ID, r.PathValue("id"), r.PathValue("file"))
	s.result(w, r, contents, err)
}

func (s *Server) readRequests(w http.ResponseWriter, r *http.Request) {
	requests, err := s.library.OpenReadRequests(r.Context())
	s.result(w, r, requests, err)
}

func (s *Server) readRequest(w http.ResponseWriter, r *http.Request) {
	request, err := s.library.ReadRequest(r.Context(), r.PathValue("id"))
	s.result(w, r, request, err)
}

func (s *Server) approveRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FileIDs []string `json:"file_ids"`
		Seconds seconds  `json:"seconds"`
	}
	if read(w, r, &body) {
		request, err := s.library.ApproveRead(r.Context(), r.PathValue("id"), body.FileIDs, body.Seconds.duration())
		s.result(w, r, request, err)
	}
}

func (s *Server) dismissRead(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.library.DismissRead(r.Context(), r.PathValue("id")))
}

func (s *Server) endRead(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.library.EndRead(r.Context(), r.PathValue("id")))
}

func (s *Server) readLog(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	entries, err := s.library.ReadLog(r.Context(), before)
	s.result(w, r, entries, err)
}

func (s *Server) hiddenFolders(w http.ResponseWriter, r *http.Request) {
	folders, err := s.library.HiddenFolders(r.Context())
	s.result(w, r, folders, err)
}

func (s *Server) hideFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Folder string `json:"folder"`
		Hidden bool   `json:"hidden"`
	}
	if read(w, r, &body) {
		s.done(w, r, s.library.HideFolder(r.Context(), body.Folder, body.Hidden))
	}
}

func (s *Server) suggestions(w http.ResponseWriter, r *http.Request) {
	suggestions, err := s.library.Suggestions(r.Context())
	s.result(w, r, suggestions, err)
}
