package server

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/auth"
	"github.com/EdwardSalkeld/homecloud/internal/library"
)

const (
	inboxPath    = "/api/inbox"
	inboxTimeout = 15 * time.Minute
)

// addToInbox takes a form with a file in it, which is the most an iPhone
// shortcut can easily send. It answers in plain text, for the shortcut to show.
func (s *Server) addToInbox(w http.ResponseWriter, r *http.Request) {
	say := func(status int, text string) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		say(http.StatusUnauthorized, "Not added: this needs a device token from Homecloud's settings.")
		return
	}
	err := s.auth.CheckDevice(r.Context(), strings.TrimSpace(token))
	if errors.Is(err, auth.ErrDenied) {
		say(http.StatusUnauthorized, "Not added: the device token isn't valid. Add this device again in Homecloud's settings.")
		return
	}
	var names []string
	if err == nil {
		// The server's own limits suit small requests.
		control := http.NewResponseController(w)
		deadline := time.Now().Add(inboxTimeout)
		_ = control.SetReadDeadline(deadline)
		_ = control.SetWriteDeadline(deadline)
		names, err = s.storeForm(r)
	}

	added := ""
	switch len(names) {
	case 0:
	case 1:
		added = fmt.Sprintf("Added to Inbox: %s", names[0])
	default:
		added = fmt.Sprintf("Added %d files to Inbox", len(names))
	}
	if err == nil {
		say(http.StatusOK, added)
		return
	}
	status, problem := http.StatusInternalServerError, "Something went wrong."
	var invalid library.InvalidError
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &invalid):
		status, problem = http.StatusBadRequest, invalid.Message
	case errors.As(err, &tooBig):
		status, problem = http.StatusRequestEntityTooLarge, "That's too big."
	case r.Context().Err() != nil:
		return
	default:
		slog.Error("request failed", "route", r.Pattern, "error", err)
	}
	if added != "" {
		say(status, added+". Another wasn't: "+problem)
		return
	}
	say(status, "Not added: "+problem)
}

// storeForm adds each file in the form, and gives the names of those added
// even if a later one fails.
func (s *Server) storeForm(r *http.Request) ([]string, error) {
	form, err := r.MultipartReader()
	if err != nil {
		return nil, library.InvalidError{Message: "The request has to be a form with a file in it."}
	}
	var names []string
	for {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return names, formError(err)
		}
		name := part.FileName()
		if name == "" {
			continue
		}
		file, err := s.storePart(r, part, name)
		if err != nil {
			return names, err
		}
		names = append(names, file.Name)
	}
	if len(names) == 0 {
		return nil, library.InvalidError{Message: "There was no file in the request."}
	}
	return names, nil
}

// storePart keeps the file on disk meanwhile, as storage needs its size first.
func (s *Server) storePart(r *http.Request, part *multipart.Part, name string) (library.File, error) {
	spool, err := os.CreateTemp("", "homecloud-inbox-")
	if err != nil {
		return library.File{}, fmt.Errorf("hold upload: %w", err)
	}
	defer spool.Close()
	// Gone from disk as soon as it is closed, even after a crash.
	if err := os.Remove(spool.Name()); err != nil {
		return library.File{}, fmt.Errorf("hold upload: %w", err)
	}
	size, err := io.Copy(spool, part)
	if err != nil {
		return library.File{}, formError(err)
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return library.File{}, fmt.Errorf("hold upload: %w", err)
	}
	if decoded, err := new(mime.WordDecoder).DecodeHeader(name); err == nil {
		name = decoded
	}
	return s.library.AddToInbox(r.Context(), name, part.Header.Get("Content-Type"), size, spool)
}

// formError blames the sender for a form that stops short, but not for one
// that is over the limit, which has its own message.
func formError(err error) error {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return err
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || strings.HasPrefix(err.Error(), "multipart:") {
		return library.InvalidError{Message: "The file didn't arrive in full."}
	}
	return fmt.Errorf("receive upload: %w", err)
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.auth.Devices(r.Context())
	s.result(w, r, devices, err)
}

func (s *Server) addDevice(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Label string `json:"label"`
	}
	if read(w, r, &request) {
		token, err := s.auth.AddDevice(r.Context(), request.Label)
		s.result(w, r, map[string]string{"token": token, "url": s.cfg.Origin + inboxPath}, err)
	}
}

func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, s.auth.RemoveDevice(r.Context(), r.PathValue("id")))
}
