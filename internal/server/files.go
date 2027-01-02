package server

import (
	"log/slog"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/EdwardSalkeld/homecloud/internal/library"
)

func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) {
	folders, files, err := s.library.List(r.Context(), r.URL.Query().Get("folder"))
	s.result(w, r, map[string]any{"folders": folders, "files": files}, err)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	files, err := s.library.Search(r.Context(), r.URL.Query().Get("q"))
	s.result(w, r, files, err)
}

func (s *Server) trash(w http.ResponseWriter, r *http.Request) {
	files, err := s.library.Trash(r.Context())
	s.result(w, r, files, err)
}

func (s *Server) folders(w http.ResponseWriter, r *http.Request) {
	folders, err := s.library.Folders(r.Context())
	s.result(w, r, folders, err)
}

func (s *Server) recentFolders(w http.ResponseWriter, r *http.Request) {
	folders, err := s.library.RecentFolders(r.Context())
	s.result(w, r, folders, err)
}

func (s *Server) moveFiles(w http.ResponseWriter, r *http.Request) {
	var request struct {
		IDs    []string `json:"ids"`
		Folder string   `json:"folder"`
	}
	if read(w, r, &request) {
		s.done(w, r, s.library.MoveFiles(r.Context(), request.IDs, request.Folder))
	}
}

func (s *Server) moveFolder(w http.ResponseWriter, r *http.Request) {
	var request struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if read(w, r, &request) {
		s.done(w, r, s.library.MoveFolder(r.Context(), request.From, request.To))
	}
}

func (s *Server) deleteFolder(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Folder string `json:"folder"`
	}
	if read(w, r, &request) {
		s.done(w, r, s.library.DeleteFolder(r.Context(), request.Folder))
	}
}

func (s *Server) startUpload(w http.ResponseWriter, r *http.Request) {
	var request library.NewUpload
	if read(w, r, &request) {
		upload, err := s.library.StartUpload(r.Context(), request)
		s.result(w, r, upload, err)
	}
}

func (s *Server) finishUpload(w http.ResponseWriter, r *http.Request) {
	file, err := s.library.FinishUpload(r.Context(), r.PathValue("id"))
	s.result(w, r, file, err)
}

func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	file, err := s.library.File(r.Context(), r.PathValue("id"))
	s.result(w, r, file, err)
}

func (s *Server) fileText(w http.ResponseWriter, r *http.Request) {
	text, err := s.library.Text(r.Context(), r.PathValue("id"))
	s.result(w, r, map[string]string{"text": text}, err)
}

func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	url, err := s.library.DownloadURL(r.Context(), r.PathValue("id"))
	if err != nil {
		s.error(w, r, err)
		return
	}
	http.Redirect(w, r, url, http.StatusFound)
}

// pagePolicy lets a stored web page run, but as a site of its own: without
// allow-same-origin, it cannot use the login or read anything from the app.
// It can load scripts, styles and pictures from elsewhere, as many pages do.
const pagePolicy = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads; " +
	"default-src https: data: blob: 'unsafe-inline' 'unsafe-eval'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func (s *Server) view(w http.ResponseWriter, r *http.Request) {
	file, err := s.library.File(r.Context(), r.PathValue("id"))
	if err != nil {
		s.error(w, r, err)
		return
	}
	if file.IsPage() {
		s.page(w, r, file)
		return
	}
	url, err := s.library.ViewURL(r.Context(), file.ID)
	if err != nil {
		s.error(w, r, err)
		return
	}
	http.Redirect(w, r, url, http.StatusFound)
}

// page sends a web page through the app, because R2 cannot add the policy.
func (s *Server) page(w http.ResponseWriter, r *http.Request, file library.File) {
	contents, err := s.library.Page(r.Context(), file)
	if err != nil {
		s.error(w, r, err)
		return
	}
	contentType := "text/html"
	// Other encodings are left for the page to declare.
	if utf8.Valid(contents) {
		contentType += "; charset=utf-8"
	}
	w.Header().Set("Content-Security-Policy", pagePolicy)
	w.Header().Set("Content-Type", contentType)
	if _, err := w.Write(contents); err != nil {
		slog.Debug("could not send page", "error", err)
	}
}

func (s *Server) updateFile(w http.ResponseWriter, r *http.Request) {
	var change library.Change
	if read(w, r, &change) {
		file, err := s.library.Update(r.Context(), r.PathValue("id"), change)
		s.result(w, r, file, err)
	}
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.library.Delete(r.Context(), r.PathValue("id")))
}

func (s *Server) restoreFile(w http.ResponseWriter, r *http.Request) {
	file, err := s.library.Restore(r.Context(), r.PathValue("id"))
	s.result(w, r, file, err)
}

func (s *Server) purgeFile(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.library.Purge(r.Context(), r.PathValue("id")))
}

func (s *Server) createShare(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Seconds seconds `json:"seconds"`
		Title   string  `json:"title"`
	}
	if read(w, r, &request) {
		share, err := s.library.CreateShare(r.Context(), r.PathValue("id"), request.Seconds.duration(), request.Title)
		s.result(w, r, share, err)
	}
}

type seconds int64

// duration keeps a huge number from overflowing into a valid one.
func (s seconds) duration() time.Duration {
	if s < 0 || int64(s) > int64(library.MaxShareLifetime/time.Second) {
		return 0
	}
	return time.Duration(s) * time.Second
}

func (s *Server) shares(w http.ResponseWriter, r *http.Request) {
	shares, err := s.library.Shares(r.Context())
	s.result(w, r, shares, err)
}

func (s *Server) revokeShare(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.library.RevokeShare(r.Context(), r.PathValue("token")))
}

func (s *Server) result(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		s.error(w, r, err)
		return
	}
	reply(w, http.StatusOK, body)
}

func (s *Server) done(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		s.error(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
