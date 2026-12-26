package library_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/EdwardSalkeld/homecloud/internal/library"
)

func TestAddToInbox(t *testing.T) {
	f := setup(t)
	add := func(name, contentType string) library.File {
		file, err := f.AddToInbox(t.Context(), name, contentType, 5, strings.NewReader("hello"))
		f.must(err)
		return file
	}
	first := add("Statement.PDF", "application/octet-stream")
	add("Statement.PDF", "")
	if got := f.names("Inbox"); got != "Statement (2).PDF Statement.PDF" {
		t.Errorf("inbox holds %q", got)
	}
	if first.ContentType != "application/pdf" {
		t.Errorf("type is %q", first.ContentType)
	}
	if body, _ := f.contents(first.ID); body != "hello" {
		t.Errorf("contents are %q", body)
	}
	if page := add("page", "text/html"); page.ContentType != "text/html" {
		t.Errorf("the type given was changed to %q", page.ContentType)
	}
	_, err := f.AddToInbox(t.Context(), "big", "", 1_000_001, strings.NewReader("x"))
	f.expectInvalid(err)
}

func TestOnlyPDFsAreShown(t *testing.T) {
	f := setup(t)
	pdf, err := f.AddToInbox(t.Context(), "a.pdf", "application/pdf", 1, strings.NewReader("x"))
	f.must(err)
	if _, err := f.ViewURL(t.Context(), pdf.ID); err != nil {
		t.Error(err)
	}
	page, err := f.AddToInbox(t.Context(), "a.html", "text/html", 1, strings.NewReader("x"))
	f.must(err)
	_, err = f.ViewURL(t.Context(), page.ID)
	f.expectInvalid(err)
}

func TestMoveFiles(t *testing.T) {
	f := setup(t)
	a, b := f.upload("", "a", "x", ""), f.upload("One", "b", "x", "")
	other := f.upload("Two", "a", "x", "")
	taken := f.upload("Three", "b", "x", "")

	f.must(f.MoveFiles(t.Context(), []string{a.ID, b.ID}, "/New/Place/"))
	if got := f.names("New/Place"); got != "a b" {
		t.Errorf("folder holds %q", got)
	}
	// A clash with a file already there, or between those moved, moves nothing.
	f.expectInvalid(f.MoveFiles(t.Context(), []string{a.ID, b.ID}, "Three"))
	f.expectInvalid(f.MoveFiles(t.Context(), []string{a.ID, other.ID}, "Four"))
	if got := f.names("New/Place") + " " + f.names("Two"); got != "a b a" {
		t.Errorf("a refused move left %q", got)
	}
	f.expectInvalid(f.MoveFiles(t.Context(), nil, "Four"))
	f.expectError(f.MoveFiles(t.Context(), []string{"nonsense"}, "Four"), library.ErrNotFound)
	f.must(f.Delete(t.Context(), taken.ID))
	f.expectError(f.MoveFiles(t.Context(), []string{taken.ID}, "Four"), library.ErrNotFound)

	folder := "Five"
	_, err := f.Update(t.Context(), other.ID, library.Change{Folder: &folder})
	f.must(err)
	f.must(f.MoveFiles(t.Context(), []string{a.ID}, "Inbox"))
	recent, err := f.RecentFolders(t.Context())
	f.must(err)
	if !slices.Equal(recent, []string{"Five", "New/Place"}) {
		t.Errorf("recent folders are %q", recent)
	}
}
