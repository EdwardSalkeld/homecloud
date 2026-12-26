package server

import (
	"net/http"
	"time"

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

func (s *Server) view(w http.ResponseWriter, r *http.Request) {
	url, err := s.library.ViewURL(r.Context(), r.PathValue("id"))
	if err != nil {
		s.error(w, r, err)
		return
	}
	http.Redirect(w, r, url, http.StatusFound)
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
