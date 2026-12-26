package library_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/library"
)

func (f fixture) agentSees(folder, query string) string {
	f.t.Helper()
	files, err := f.AgentFiles(f.t.Context(), folder, query)
	f.must(err)
	var paths []string
	for _, file := range files {
		paths = append(paths, strings.TrimPrefix(file.Folder+"/"+file.Name, "/"))
	}
	return strings.Join(paths, " ")
}

func (f fixture) expectSees(want string) {
	f.t.Helper()
	if got := f.agentSees("", ""); got != want {
		f.t.Errorf("agents see %q, want %q", got, want)
	}
}

func TestWhatAgentsSee(t *testing.T) {
	f := setup(t)
	f.upload("", "top", "x", "")
	noted := f.upload("Finance/Tax", "p60", "x", "")
	f.upload("Finances", "other", "x", "")
	f.upload("Pastes", "secret", "x", "")
	f.upload("Pastes/Old", "older", "x", "")
	trashed := f.upload("Finance", "gone", "x", "")
	f.must(f.Delete(t.Context(), trashed.ID))
	note := "salary 12345"
	_, err := f.Update(t.Context(), noted.ID, library.Change{Note: &note})
	f.must(err)

	f.expectSees("top Finance/Tax/p60 Finances/other")
	for _, test := range []struct{ folder, query, want string }{
		{"Finance", "", "Finance/Tax/p60"},
		{"", "tax P60", "Finance/Tax/p60"},
		{"", "12345", ""},
		{"Pastes", "", ""},
		{"", "secret", ""},
	} {
		if got := f.agentSees(test.folder, test.query); got != test.want {
			t.Errorf("%q in %q shows %q, want %q", test.query, test.folder, got, test.want)
		}
	}

	f.must(f.HideFolder(t.Context(), "/Finance/", true))
	f.must(f.HideFolder(t.Context(), "Finance", true))
	f.expectSees("top Finances/other")
	// Renaming a folder must not reveal it, nor reveal a hidden one inside it.
	f.must(f.MoveFolder(t.Context(), "Finance", "Money/Mine"))
	f.expectSees("top Finances/other")
	f.must(f.MoveFolder(t.Context(), "Money", "Cash"))
	f.expectSees("top Finances/other")
	f.must(f.MoveFolder(t.Context(), "Cash/Mine", "Cash/Mine"))
	f.expectSees("top Finances/other")
	hidden, err := f.HiddenFolders(t.Context())
	f.must(err)
	if !slices.Equal(hidden, []string{"Cash/Mine"}) {
		t.Errorf("hidden folders are %q", hidden)
	}
	f.must(f.HideFolder(t.Context(), "Cash/Mine", false))
	f.expectSees("top Cash/Mine/Tax/p60 Finances/other")
	f.expectInvalid(f.HideFolder(t.Context(), "/", true))
}

func TestReadingNeedsApproval(t *testing.T) {
	f := setup(t)
	billy, other := f.agent("Billy"), f.agent("Other")
	a, b := f.upload("Payslips", "a", "x", ""), f.upload("Payslips", "b", "x", "")
	c := f.upload("Payslips", "c", "x", "")

	request, err := f.AskToRead(t.Context(), billy, []string{a.ID, b.ID, a.ID}, 24*time.Hour, "To add them up")
	f.must(err)
	if request.Status != "pending" || len(request.Files) != 2 || request.Agent != "Billy" {
		t.Fatalf("request is %+v", request)
	}
	refused := func(agent, request, file string) {
		t.Helper()
		_, err := f.Contents(t.Context(), agent, request, file)
		f.expectError(err, library.ErrNotFound)
	}
	refused(billy, request.ID, a.ID)

	_, err = f.ApproveRead(t.Context(), request.ID, []string{a.ID}, 8*24*time.Hour)
	f.expectInvalid(err)
	// Approving nothing, or only a file that was not asked for, is no approval.
	for _, ids := range [][]string{nil, {c.ID}} {
		_, err = f.ApproveRead(t.Context(), request.ID, ids, time.Hour)
		f.expectInvalid(err)
	}
	refused(billy, request.ID, a.ID)
	approved, err := f.ApproveRead(t.Context(), request.ID, []string{a.ID, c.ID}, time.Hour)
	f.must(err)
	if approved.Status != "approved" || approved.ExpiresAt == nil || !approved.Files[0].Allowed || approved.Files[1].Allowed {
		t.Fatalf("approved request is %+v", approved)
	}
	contents, err := f.Contents(t.Context(), billy, request.ID, a.ID)
	if err != nil || contents.Name != "a" || contents.URL == "" {
		t.Fatalf("contents are %+v, %v", contents, err)
	}
	refused(billy, request.ID, b.ID)
	refused(billy, request.ID, c.ID)
	refused(other, request.ID, a.ID)
	refused(billy, "nonsense", a.ID)
	refused(billy, request.ID, "nonsense")
	_, err = f.AgentReadRequest(t.Context(), other, request.ID)
	f.expectError(err, library.ErrNotFound)
	f.expectError(f.WithdrawRead(t.Context(), other, request.ID), library.ErrNotFound)
	f.expectError(f.DismissRead(t.Context(), request.ID), library.ErrDecided)
	_, err = f.ApproveRead(t.Context(), request.ID, []string{b.ID}, time.Hour)
	f.expectError(err, library.ErrDecided)

	// Hiding or deleting the file stops it, whatever was approved.
	f.must(f.HideFolder(t.Context(), "Payslips", true))
	refused(billy, request.ID, a.ID)
	f.must(f.HideFolder(t.Context(), "Payslips", false))
	f.must(f.Delete(t.Context(), a.ID))
	refused(billy, request.ID, a.ID)
	_, err = f.Restore(t.Context(), a.ID)
	f.must(err)

	f.must(f.EndRead(t.Context(), request.ID))
	refused(billy, request.ID, a.ID)
	f.expectError(f.EndRead(t.Context(), request.ID), library.ErrNotFound)
	if ended, err := f.ReadRequest(t.Context(), request.ID); err != nil || ended.Status != "ended" {
		t.Errorf("ended request is %+v, %v", ended, err)
	}
	if open, err := f.OpenReadRequests(t.Context()); err != nil || len(open) != 0 {
		t.Errorf("still open: %v, %v", open, err)
	}

	entries, err := f.ReadLog(t.Context(), 0)
	f.must(err)
	var log []string
	for _, entry := range slices.Backward(entries) {
		log = append(log, entry.Event+" "+strings.Join(entry.Files, ","))
	}
	want := []string{"requested Payslips/a,Payslips/b", "approved Payslips/a", "read Payslips/a", "ended Payslips/a"}
	if !slices.Equal(log, want) {
		t.Errorf("log holds %q, want %q", log, want)
	}
	for _, statement := range []string{`UPDATE read_log SET agent = 'x'`, `DELETE FROM read_log`, `TRUNCATE read_log`} {
		if _, err := f.db.Exec(t.Context(), statement); err == nil {
			t.Errorf("%s was allowed", statement)
		}
	}
}

func TestReadAccessRunsOut(t *testing.T) {
	f := setup(t)
	billy := f.agent("Billy")
	file := f.upload("", "a", "x", "")
	request, err := f.AskToRead(t.Context(), billy, []string{file.ID}, time.Hour, "Why")
	f.must(err)
	_, err = f.ApproveRead(t.Context(), request.ID, []string{file.ID}, time.Hour)
	f.must(err)
	_, err = f.db.Exec(t.Context(), `UPDATE read_requests SET expires_at = now()`)
	f.must(err)
	_, err = f.Contents(t.Context(), billy, request.ID, file.ID)
	f.expectError(err, library.ErrNotFound)

	withdrawn, err := f.AskToRead(t.Context(), billy, []string{file.ID}, time.Hour, "Why")
	f.must(err)
	f.must(f.WithdrawRead(t.Context(), billy, withdrawn.ID))
	_, err = f.ApproveRead(t.Context(), withdrawn.ID, []string{file.ID}, time.Hour)
	f.expectError(err, library.ErrDecided)
}

func TestAgentsCannotAskForWhatTheyCannotSee(t *testing.T) {
	f := setup(t)
	billy := f.agent("Billy")
	seen, paste := f.upload("", "a", "x", ""), f.upload("Pastes", "b", "x", "")
	hidden := f.upload("Inbox/Private", "c", "x", "")
	f.must(f.HideFolder(t.Context(), "Inbox/Private", true))
	for _, id := range []string{paste.ID, hidden.ID, "nonsense", "6f0c5a5e-0000-4000-8000-000000000000"} {
		_, err := f.AskToRead(t.Context(), billy, []string{seen.ID, id}, time.Hour, "Why")
		f.expectError(err, library.ErrNotFound)
	}
	for _, ids := range [][]string{nil, make([]string, 101)} {
		_, err := f.AskToRead(t.Context(), billy, ids, time.Hour, "Why")
		f.expectInvalid(err)
	}
	_, err := f.AskToRead(t.Context(), billy, []string{seen.ID}, time.Hour, " ")
	f.expectInvalid(err)
	if open, err := f.OpenReadRequests(t.Context()); err != nil || len(open) != 0 {
		t.Errorf("refused requests were kept: %v, %v", open, err)
	}
}

func TestSuggestions(t *testing.T) {
	f := setup(t)
	billy := f.agent("Billy")
	waiting, filed := f.upload("Inbox", "document(3).pdf", "x", ""), f.upload("Finance", "a", "x", "")
	f.must(f.Suggest(t.Context(), billy, waiting.ID, "Tax", "first.pdf"))
	f.must(f.Suggest(t.Context(), billy, waiting.ID, "/Finance/Tax/", "P60.pdf"))
	f.expectError(f.Suggest(t.Context(), billy, filed.ID, "Tax", "a"), library.ErrNotFound)
	f.expectError(f.Suggest(t.Context(), billy, "nonsense", "Tax", "a"), library.ErrNotFound)
	f.expectInvalid(f.Suggest(t.Context(), billy, waiting.ID, "", "a"))
	f.expectInvalid(f.Suggest(t.Context(), billy, waiting.ID, "Tax", "a/b"))
	suggestions, err := f.Suggestions(t.Context())
	f.must(err)
	want := library.Suggestion{FileID: waiting.ID, Agent: "Billy", Folder: "Finance/Tax", Name: "P60.pdf"}
	if !slices.Equal(suggestions, []library.Suggestion{want}) {
		t.Errorf("suggestions are %+v", suggestions)
	}
	if got := f.names("Inbox"); got != "document(3).pdf" {
		t.Errorf("a suggestion changed the inbox to %q", got)
	}
	f.must(f.HideFolder(t.Context(), "Inbox", true))
	f.expectError(f.Suggest(t.Context(), billy, waiting.ID, "Tax", "a"), library.ErrNotFound)
}
