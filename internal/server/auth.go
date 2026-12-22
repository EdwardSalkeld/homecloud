package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/auth"
)

const ceremonyCookieLifetime = 5 * time.Minute

type registration struct {
	Token      string          `json:"token"`
	Label      string          `json:"label"`
	Credential json.RawMessage `json:"credential"`
}

func (s *Server) beginLogin(w http.ResponseWriter, r *http.Request) {
	options, ceremony, err := s.auth.BeginLogin()
	if err != nil {
		s.error(w, r, err)
		return
	}
	setCookie(w, ceremonyCookie, ceremony, ceremonyCookieLifetime)
	reply(w, http.StatusOK, options.Response)
}

func (s *Server) finishLogin(w http.ResponseWriter, r *http.Request) {
	var credential json.RawMessage
	if !read(w, r, &credential) {
		return
	}
	token, err := s.auth.FinishLogin(r.Context(), takeCeremony(w, r), credential, r.UserAgent())
	if errors.Is(err, auth.ErrDenied) {
		fail(w, http.StatusForbidden, "That passkey wasn't accepted.")
		return
	}
	if err != nil {
		s.error(w, r, err)
		return
	}
	setCookie(w, sessionCookie, token, auth.SessionLifetime)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) beginEnrolment(w http.ResponseWriter, r *http.Request) {
	var request registration
	if !read(w, r, &request) {
		return
	}
	options, ceremony, err := s.auth.BeginEnrolment(r.Context(), request.Token)
	if errors.Is(err, auth.ErrDenied) {
		fail(w, http.StatusForbidden, "This link has expired or has already been used.")
		return
	}
	if err != nil {
		s.error(w, r, err)
		return
	}
	setCookie(w, ceremonyCookie, ceremony, ceremonyCookieLifetime)
	reply(w, http.StatusOK, options.Response)
}

func (s *Server) finishEnrolment(w http.ResponseWriter, r *http.Request) {
	var request registration
	if !read(w, r, &request) {
		return
	}
	token, err := s.auth.FinishEnrolment(r.Context(), request.Token, takeCeremony(w, r), request.Label, request.Credential, r.UserAgent())
	if err != nil {
		s.error(w, r, err)
		return
	}
	setCookie(w, sessionCookie, token, auth.SessionLifetime)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) beginRegistration(w http.ResponseWriter, r *http.Request) {
	options, ceremony, err := s.auth.BeginRegistration(r.Context())
	if err != nil {
		s.error(w, r, err)
		return
	}
	setCookie(w, ceremonyCookie, ceremony, ceremonyCookieLifetime)
	reply(w, http.StatusOK, options.Response)
}

func (s *Server) finishRegistration(w http.ResponseWriter, r *http.Request) {
	var request registration
	if !read(w, r, &request) {
		return
	}
	if err := s.auth.FinishRegistration(r.Context(), takeCeremony(w, r), request.Label, request.Credential); err != nil {
		s.error(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) session(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]any{
		"max_file_bytes": s.cfg.MaxFileBytes,
		"share_origin":   s.cfg.ShareOrigin,
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.auth.EndSession(r.Context(), current(r).ID); err != nil && !errors.Is(err, auth.ErrNotFound) {
		s.error(w, r, err)
		return
	}
	clearCookie(w, sessionCookie)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) passkeys(w http.ResponseWriter, r *http.Request) {
	passkeys, err := s.auth.Passkeys(r.Context(), current(r))
	s.result(w, r, passkeys, err)
}

func (s *Server) removePasskey(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.auth.RemovePasskey(r.Context(), r.PathValue("id")))
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := s.auth.Sessions(r.Context(), current(r))
	s.result(w, r, sessions, err)
}

func (s *Server) endSession(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.auth.EndSession(r.Context(), r.PathValue("id")))
}

func takeCeremony(w http.ResponseWriter, r *http.Request) string {
	cookie, err := r.Cookie(ceremonyCookie)
	if err != nil {
		return ""
	}
	clearCookie(w, ceremonyCookie)
	return cookie.Value
}
