package library_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/EdwardSalkeld/homecloud/internal/library"
)

func TestText(t *testing.T) {
	f := setup(t)
	text, err := f.Text(t.Context(), f.upload("", "note.txt", "héllo\n", "").ID)
	if err != nil || text != "héllo\n" {
		t.Errorf("got %q, %v", text, err)
	}
	refused := func(name, id string) {
		t.Helper()
		var invalid library.InvalidError
		if _, err := f.Text(t.Context(), id); !errors.As(err, &invalid) {
			t.Errorf("%s gave %v", name, err)
		}
	}
	refused("another encoding", f.upload("", "latin1.txt", "h\xe9llo", "").ID)
	refused("a null byte", f.upload("", "null.txt", "a\x00b", "").ID)
	long := f.upload("", "long.txt", "x", "").ID
	_, err = f.db.Exec(t.Context(), `UPDATE files SET size = 1000001 WHERE id = $1`, long)
	f.must(err)
	refused("a long file", long)
}

func TestAgentPastes(t *testing.T) {
	f := setup(t)
	mine := f.upload(library.PastesFolder, "a.txt", "mine", "")
	billy := f.agent("Billy")
	upload, err := f.StartAgentPaste(t.Context(), billy, "a.txt", 5)
	f.must(err)
	status, err := put(upload.URL, upload.ContentType, "hello")
	f.must(err)
	if status != http.StatusOK || upload.ContentType != "text/plain" {
		t.Fatalf("upload of %s gave %d", upload.ContentType, status)
	}
	paste, err := f.FinishAgentUpload(t.Context(), billy, upload.ID)
	f.must(err)
	if paste.Agent == nil || *paste.Agent != "Billy" || mine.Agent != nil {
		t.Errorf("added by %v and %v", paste.Agent, mine.Agent)
	}
	if got := f.names(library.PastesFolder); got != "a (2).txt a.txt" && got != "a.txt a (2).txt" {
		t.Errorf("folder holds %q", got)
	}
	if text, err := f.Paste(t.Context(), paste.ID); err != nil || text != "hello" {
		t.Errorf("got %q, %v", text, err)
	}
	var invalid library.InvalidError
	if _, err := f.StartAgentPaste(t.Context(), billy, "b.txt", 1_000_001); !errors.As(err, &invalid) {
		t.Errorf("a long paste gave %v", err)
	}
}

func TestAgentsReadOnlyPastes(t *testing.T) {
	f := setup(t)
	refused := func(what, id string) {
		t.Helper()
		if _, err := f.Paste(t.Context(), id); !errors.Is(err, library.ErrNotFound) {
			t.Errorf("%s gave %v", what, err)
		}
	}
	paste := f.upload(library.PastesFolder, "a.txt", "hello", "")
	if text, err := f.Paste(t.Context(), paste.ID); err != nil || text != "hello" {
		t.Errorf("got %q, %v", text, err)
	}
	refused("a file elsewhere", f.upload("", "a.txt", "private", "").ID)
	refused("a file in a folder below", f.upload(library.PastesFolder+"/x", "a.txt", "private", "").ID)
	refused("a bad ID", "x")

	f.must(f.Delete(t.Context(), paste.ID))
	refused("a deleted paste", paste.ID)
	_, err := f.Restore(t.Context(), paste.ID)
	f.must(err)
	folder := "Private"
	_, err = f.Update(t.Context(), paste.ID, library.Change{Folder: &folder})
	f.must(err)
	refused("a paste that was moved", paste.ID)
}

func TestOnlyWebPagesAreShownAsPages(t *testing.T) {
	f := setup(t)
	page, err := f.AddToInbox(t.Context(), "a.html", "text/html; charset=utf-8", 8, strings.NewReader("<p>Hi</p"))
	f.must(err)
	contents, err := f.Page(t.Context(), page)
	f.must(err)
	if string(contents) != "<p>Hi</p" {
		t.Errorf("page is %q", contents)
	}
	page.Size = 20_000_001
	_, err = f.Page(t.Context(), page)
	f.expectInvalid(err)
	_, err = f.Page(t.Context(), f.upload("", "a.txt", "x", ""))
	f.expectInvalid(err)
}
