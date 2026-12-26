// Package server is homecloud's HTTP API and web UI.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/auth"
	"github.com/EdwardSalkeld/homecloud/internal/config"
	"github.com/EdwardSalkeld/homecloud/internal/library"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// The __Host- prefix makes browsers insist on HTTPS and on no other
	// subdomain being able to set the cookie.
	sessionCookie  = "__Host-homecloud-session"
	ceremonyCookie = "__Host-homecloud-ceremony"
	maxBodyBytes   = 64 << 10
)

type Server struct {
	cfg     config.Config
	db      *pgxpool.Pool
	auth    *auth.Auth
	library *library.Library
	limiter limiter
	ui      fs.FS
}

func New(cfg config.Config, db *pgxpool.Pool, auth *auth.Auth, library *library.Library, ui fs.FS) http.Handler {
	s := &Server{cfg: cfg, db: db, auth: auth, library: library, ui: ui}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /api/auth/login/begin", s.limited(s.beginLogin))
	mux.HandleFunc("POST /api/auth/login/finish", s.limited(s.finishLogin))
	mux.HandleFunc("POST /api/auth/enrol/begin", s.limited(s.beginEnrolment))
	mux.HandleFunc("POST /api/auth/enrol/finish", s.limited(s.finishEnrolment))

	private := func(pattern string, handler http.HandlerFunc) { mux.HandleFunc(pattern, s.private(handler)) }
	private("GET /api/session", s.session)
	private("POST /api/auth/logout", s.logout)
	private("GET /api/passkeys", s.passkeys)
	private("POST /api/passkeys/begin", s.beginRegistration)
	private("POST /api/passkeys/finish", s.finishRegistration)
	private("DELETE /api/passkeys/{id}", s.removePasskey)
	private("GET /api/sessions", s.sessions)
	private("DELETE /api/sessions/{id}", s.endSession)

	private("GET /api/files", s.listFiles)
	private("GET /api/search", s.search)
	private("GET /api/trash", s.trash)
	private("GET /api/folders", s.folders)
	private("GET /api/folders/recent", s.recentFolders)
	private("POST /api/folders/move", s.moveFolder)
	private("POST /api/folders/delete", s.deleteFolder)
	private("POST /api/uploads", s.startUpload)
	private("POST /api/uploads/{id}/finish", s.finishUpload)
	private("POST /api/files/move", s.moveFiles)
	private("GET /api/files/{id}", s.file)
	private("GET /api/files/{id}/text", s.fileText)
	private("GET /api/files/{id}/download", s.download)
	private("GET /api/files/{id}/view", s.view)
	private("PATCH /api/files/{id}", s.updateFile)
	private("DELETE /api/files/{id}", s.deleteFile)
	private("POST /api/files/{id}/restore", s.restoreFile)
	private("DELETE /api/trash/{id}", s.purgeFile)
	private("POST /api/files/{id}/shares", s.createShare)
	private("GET /api/shares", s.shares)
	private("DELETE /api/shares/{token}", s.revokeShare)
	private("GET /api/share-log", s.shareLog)

	private("GET /api/requests", s.requests)
	private("GET /api/requests/{id}", s.request)
	private("POST /api/requests/{id}/approve", s.approveRequest)
	private("POST /api/requests/{id}/dismiss", s.dismissRequest)
	private("GET /api/reads", s.readRequests)
	private("GET /api/reads/{id}", s.readRequest)
	private("POST /api/reads/{id}/approve", s.approveRead)
	private("POST /api/reads/{id}/dismiss", s.dismissRead)
	private("POST /api/reads/{id}/end", s.endRead)
	private("GET /api/read-log", s.readLog)
	private("GET /api/hidden-folders", s.hiddenFolders)
	private("POST /api/hidden-folders", s.hideFolder)
	private("GET /api/suggestions", s.suggestions)

	private("GET /api/devices", s.devices)
	private("POST /api/devices", s.addDevice)
	private("DELETE /api/devices/{id}", s.removeDevice)
	private("GET /api/agents", s.agents)
	private("DELETE /api/agents/{id}", s.removeAgent)

	// Everything an agent's token can do. It is not accepted anywhere else.
	agent := func(pattern string, handler agentHandler) { mux.HandleFunc(pattern, s.forAgent(handler)) }
	agent("POST /api/agent/uploads", s.startAgentUpload)
	agent("POST /api/agent/uploads/{id}/finish", s.finishAgentUpload)
	agent("POST /api/agent/files/{id}/requests", s.requestShare)
	agent("POST /api/agent/pastes", s.startAgentPaste)
	agent("GET /api/agent/pastes/{id}", s.readPaste)
	agent("GET /api/agent/files", s.agentFiles)
	agent("PUT /api/agent/files/{id}/suggestion", s.suggest)
	agent("POST /api/agent/reads", s.askToRead)
	agent("GET /api/agent/reads", s.agentReads)
	agent("GET /api/agent/reads/{id}", s.agentRead)
	agent("DELETE /api/agent/reads/{id}", s.withdrawRead)
	agent("GET /api/agent/reads/{id}/files/{file}", s.contents)
	agent("GET /api/agent/requests", s.agentRequests)
	agent("GET /api/agent/requests/{id}", s.agentRequest)
	agent("DELETE /api/agent/requests/{id}", s.withdrawRequest)

	// All that a device's token can do.
	mux.HandleFunc("POST "+inboxPath, s.addToInbox)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusNotFound, "Not found.") })
	mux.HandleFunc("/", s.app)

	// Refuses changes requested by another site, whatever cookies come along.
	protection := http.NewCrossOriginProtection()
	return s.headers(protection.Handler(mux))
}

func (s *Server) headers(next http.Handler) http.Handler {
	policy := strings.Join([]string{
		"default-src 'none'",
		"script-src 'self'",
		"style-src 'self'",
		"img-src 'self' " + s.cfg.S3.Endpoint,
		"frame-src 'self' " + s.cfg.S3.Endpoint,
		"font-src 'self'",
		"manifest-src 'self'",
		"connect-src 'self' " + s.cfg.S3.Endpoint,
		"base-uri 'none'",
		"form-action 'none'",
		"frame-ancestors 'none'",
	}, "; ")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", policy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cache-Control", "no-store")
		if strings.HasPrefix(s.cfg.Origin, "https://") {
			header.Set("Strict-Transport-Security", "max-age=31536000")
		}
		limit := int64(maxBodyBytes)
		if r.URL.Path == inboxPath {
			limit = s.library.MaxBytes() + maxBodyBytes
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

type sessionKey struct{}

func (s *Server) private(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil {
			fail(w, http.StatusUnauthorized, "Log in to continue.")
			return
		}
		session, err := s.auth.Session(r.Context(), cookie.Value)
		if errors.Is(err, auth.ErrDenied) {
			fail(w, http.StatusUnauthorized, "Log in to continue.")
			return
		}
		if err != nil {
			s.error(w, r, err)
			return
		}
		if extended, err := s.auth.Touch(r.Context(), session); err != nil {
			slog.Error("could not extend session", "error", err)
		} else if extended {
			setCookie(w, sessionCookie, cookie.Value, auth.SessionLifetime)
		}
		next(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, session)))
	}
}

func current(r *http.Request) auth.Session {
	return r.Context().Value(sessionKey{}).(auth.Session)
}

func (s *Server) limited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.allow(r) {
			w.Header().Set("Retry-After", "10")
			fail(w, http.StatusTooManyRequests, "Too many attempts. Wait a moment and try again.")
			return
		}
		next(w, r)
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		slog.Error("health check failed", "error", err)
		fail(w, http.StatusServiceUnavailable, "The database isn't available.")
		return
	}
	reply(w, http.StatusOK, map[string]string{"status": "ok"})
}

// app serves the built UI, and its page for any path the UI routes itself.
func (s *Server) app(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if strings.HasPrefix(name, "assets/") {
		if _, err := fs.Stat(s.ui, name); err != nil {
			http.NotFound(w, r)
			return
		}
		// Built asset names contain a hash of their contents.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if info, err := fs.Stat(s.ui, name); name == "" || err != nil || info.IsDir() {
		name = "index.html"
	}
	page, err := fs.ReadFile(s.ui, name)
	if err != nil {
		http.Error(w, "The web UI hasn't been built.", http.StatusNotFound)
		return
	}
	http.ServeContent(w, r, name, time.Time{}, strings.NewReader(string(page)))
}

// error reports a failure, in the user's terms where it was their input.
func (s *Server) error(w http.ResponseWriter, r *http.Request, err error) {
	var invalid library.InvalidError
	switch {
	case errors.As(err, &invalid):
		fail(w, http.StatusBadRequest, invalid.Message)
	case errors.Is(err, library.ErrNotFound), errors.Is(err, auth.ErrNotFound):
		fail(w, http.StatusNotFound, "That no longer exists.")
	case errors.Is(err, library.ErrConflict):
		fail(w, http.StatusConflict, "Something with that name is already there.")
	case errors.Is(err, library.ErrDecided):
		fail(w, http.StatusConflict, "That request has already been dealt with.")
	case errors.Is(err, auth.ErrLastPasskey):
		fail(w, http.StatusConflict, "This is your only passkey. Add another before removing it.")
	case errors.Is(err, auth.ErrDenied):
		fail(w, http.StatusForbidden, "That didn't work.")
	case r.Context().Err() != nil:
		// The browser has gone, so nobody will read a reply.
	default:
		// The pattern, not the path, because a path can hold a link's token.
		slog.Error("request failed", "route", r.Pattern, "error", err)
		fail(w, http.StatusInternalServerError, "Something went wrong.")
	}
}

func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("could not send reply", "error", err)
	}
}

func read(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		fail(w, http.StatusBadRequest, "The request wasn't valid.")
		return false
	}
	return true
}

func setCookie(w http.ResponseWriter, name, value string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   int(lifetime.Seconds()),
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearCookie(w http.ResponseWriter, name string) { setCookie(w, name, "", -time.Second) }
