package library

import (
	"bytes"
	"context"
	"unicode/utf8"
)

const (
	// PastesFolder holds pasted text. Agents can add to it and read what is in
	// it, so the server decides on the name and the UI has to match.
	PastesFolder = "Pastes"
	maxTextBytes = 1_000_000
	// Pages often have their pictures embedded, so they can be longer. The UI
	// knows both limits.
	maxPageBytes = 20_000_000
	pageType     = "text/html"
)

// Text reads a file to show on screen.
func (l *Library) Text(ctx context.Context, id string) (string, error) {
	file, err := l.File(ctx, id)
	if err != nil {
		return "", err
	}
	return l.text(ctx, file)
}

// IsPage reports whether a file is a web page, which is shown with Page.
func (f File) IsPage() bool { return f.ContentType == pageType }

// Page reads a web page to show on screen. It could contain any code, so it has
// to be sent with a policy that isolates it.
func (l *Library) Page(ctx context.Context, file File) ([]byte, error) {
	if !file.IsPage() {
		return nil, invalid("This file isn't a web page.")
	}
	if file.Size > maxPageBytes {
		return nil, invalid("This page is too big to show.")
	}
	return l.store.Read(ctx, file.ID)
}

// StartAgentPaste begins an upload like any other, but to the pastes folder.
func (l *Library) StartAgentPaste(ctx context.Context, agentID, name string, size int64) (Upload, error) {
	if size > maxTextBytes {
		return Upload{}, invalid("Pastes can be up to 1 MB.")
	}
	return l.startUpload(ctx, NewUpload{
		Folder: PastesFolder, Name: name, Size: size, ContentType: "text/plain", OnConflict: "keep_both",
	}, &agentID)
}

// Paste reads a file for an agent, which has to know its ID. Only pastes can be
// read this way, and only until they are moved or deleted.
func (l *Library) Paste(ctx context.Context, id string) (string, error) {
	file, err := l.File(ctx, id)
	if err != nil {
		return "", err
	}
	if file.Folder != PastesFolder || file.DeletedAt != nil {
		return "", ErrNotFound
	}
	return l.text(ctx, file)
}

func (l *Library) text(ctx context.Context, file File) (string, error) {
	if file.Size > maxTextBytes {
		return "", invalid("This file is too long to show.")
	}
	contents, err := l.store.Read(ctx, file.ID)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(contents) || bytes.IndexByte(contents, 0) >= 0 {
		return "", invalid("This file isn't plain text.")
	}
	return string(contents), nil
}
