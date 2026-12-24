package server

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/auth"
	"github.com/EdwardSalkeld/homecloud/internal/library"
)

type agentHandler func(w http.ResponseWriter, r *http.Request, agent auth.Agent)

func (s *Server) forAgent(next agentHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			fail(w, http.StatusUnauthorized, "This needs an agent's token.")
			return
		}
		agent, err := s.auth.Agent(r.Context(), token)
		if errors.Is(err, auth.ErrDenied) {
			fail(w, http.StatusUnauthorized, "That token isn't valid.")
			return
		}
		if err != nil {
			s.error(w, r, err)
			return
		}
		next(w, r, agent)
	}
}

func (s *Server) startAgentUpload(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	var request library.NewUpload
	if read(w, r, &request) {
		upload, err := s.library.StartAgentUpload(r.Context(), agent.ID, agent.Label, request)
		s.result(w, r, upload, err)
	}
}

// startAgentPaste is finished in the same way as an upload.
func (s *Server) startAgentPaste(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	var body struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	if read(w, r, &body) {
		upload, err := s.library.StartAgentPaste(r.Context(), agent.ID, body.Name, body.Size)
		s.result(w, r, upload, err)
	}
}

// finishAgentUpload leaves out the details the user may have added since.
func (s *Server) finishAgentUpload(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	file, err := s.library.FinishAgentUpload(r.Context(), agent.ID, r.PathValue("id"))
	s.result(w, r, map[string]string{
		"id": file.ID, "name": file.Name, "url": s.cfg.Origin + "/files/" + file.ID,
	}, err)
}

// agentRequest is what an agent sees of its own request.
type agentRequest struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	ApproveURL string `json:"approve_url"`
	// These are set while an approved link works.
	PublicURL string     `json:"public_url,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func (s *Server) forAgentEyes(request library.Request) agentRequest {
	view := agentRequest{
		ID: request.ID, Name: request.Name, Status: request.Status,
		ApproveURL: s.cfg.Origin + "/requests/" + request.ID,
	}
	if request.Share != nil {
		view.PublicURL = s.cfg.ShareOrigin + "/" + request.Share.Token
		view.ExpiresAt = request.Share.ExpiresAt
	}
	return view
}

func (s *Server) requestShare(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	var body struct {
		Seconds seconds `json:"seconds"`
		Reason  string  `json:"reason"`
		Title   string  `json:"title"`
	}
	if read(w, r, &body) {
		request, err := s.library.RequestShare(r.Context(), agent.ID, r.PathValue("id"), body.Seconds.duration(), body.Reason, body.Title)
		s.result(w, r, s.forAgentEyes(request), err)
	}
}

func (s *Server) readPaste(w http.ResponseWriter, r *http.Request, _ auth.Agent) {
	text, err := s.library.Paste(r.Context(), r.PathValue("id"))
	if err != nil {
		s.error(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, text)
}

func (s *Server) agentRequests(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	requests, err := s.library.AgentRequests(r.Context(), agent.ID)
	views := make([]agentRequest, len(requests))
	for i, request := range requests {
		views[i] = s.forAgentEyes(request)
	}
	s.result(w, r, views, err)
}

func (s *Server) agentRequest(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	request, err := s.library.AgentRequest(r.Context(), agent.ID, r.PathValue("id"))
	s.result(w, r, s.forAgentEyes(request), err)
}

func (s *Server) withdrawRequest(w http.ResponseWriter, r *http.Request, agent auth.Agent) {
	s.done(w, r, s.library.Withdraw(r.Context(), agent.ID, r.PathValue("id")))
}

func (s *Server) requests(w http.ResponseWriter, r *http.Request) {
	requests, err := s.library.PendingRequests(r.Context())
	s.result(w, r, requests, err)
}

func (s *Server) request(w http.ResponseWriter, r *http.Request) {
	request, err := s.library.Request(r.Context(), r.PathValue("id"))
	s.result(w, r, request, err)
}

func (s *Server) approveRequest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seconds seconds `json:"seconds"`
		Title   string  `json:"title"`
	}
	if read(w, r, &body) {
		request, err := s.library.Approve(r.Context(), r.PathValue("id"), body.Seconds.duration(), body.Title)
		s.result(w, r, request, err)
	}
}

func (s *Server) dismissRequest(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.library.Dismiss(r.Context(), r.PathValue("id")))
}

func (s *Server) shareLog(w http.ResponseWriter, r *http.Request) {
	// Anything that is not a number starts from the latest.
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	entries, err := s.library.Log(r.Context(), before)
	s.result(w, r, entries, err)
}

func (s *Server) agents(w http.ResponseWriter, r *http.Request) {
	agents, err := s.auth.Agents(r.Context())
	s.result(w, r, agents, err)
}

func (s *Server) removeAgent(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.auth.RemoveAgent(r.Context(), r.PathValue("id")))
}
