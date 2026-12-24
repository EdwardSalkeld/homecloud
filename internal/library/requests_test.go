package library_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/library"
)

func (f fixture) agent(label string) string {
	f.t.Helper()
	var id string
	f.must(f.db.QueryRow(f.t.Context(), `INSERT INTO agents (label, token_hash) VALUES ($1, sha256(convert_to($1, 'UTF8'))) RETURNING id::text`, label).Scan(&id))
	return id
}

func (f fixture) agentUpload(agent, label, name string) library.File {
	f.t.Helper()
	upload, err := f.StartAgentUpload(f.t.Context(), agent, label, library.NewUpload{
		Folder: "Elsewhere", Name: name, Size: 5, ContentType: "text/plain", OnConflict: "replace",
	})
	f.must(err)
	status, err := put(upload.URL, upload.ContentType, "hello")
	f.must(err)
	if status != http.StatusOK {
		f.t.Fatalf("upload gave %d", status)
	}
	file, err := f.FinishAgentUpload(f.t.Context(), agent, upload.ID)
	f.must(err)
	return file
}

func (f fixture) events() string {
	f.t.Helper()
	entries, err := f.Log(f.t.Context(), 0)
	f.must(err)
	var events []string
	for _, entry := range slices.Backward(entries) {
		events = append(events, entry.Event)
	}
	return strings.Join(events, " ")
}

func (f fixture) expectEvents(want string) {
	f.t.Helper()
	if got := f.events(); got != want {
		f.t.Errorf("log holds %q, want %q", got, want)
	}
}

func TestAgentUploadsStayInTheirFolder(t *testing.T) {
	f := setup(t)
	billy := f.agent("Billy")
	f.agentUpload(billy, "Billy", "a.txt")
	f.agentUpload(billy, "Billy", "a.txt")
	if got := f.names(""); got != "Billy/" {
		t.Errorf("top level holds %q", got)
	}
	if got := f.names("Billy"); got != "a (2).txt a.txt" {
		t.Errorf("Billy's folder holds %q", got)
	}
}

func TestAgentsOnlyReachTheirOwnFiles(t *testing.T) {
	f := setup(t)
	billy, other := f.agent("Billy"), f.agent("Other")
	mine := f.upload("Billy", "mine.txt", "hello", "")
	theirs := f.agentUpload(other, "Other", "theirs.txt")
	for _, id := range []string{mine.ID, theirs.ID, "nonsense"} {
		_, err := f.RequestShare(t.Context(), billy, id, time.Hour, "", "")
		f.expectError(err, library.ErrNotFound)
		_, err = f.FinishAgentUpload(t.Context(), billy, id)
		f.expectError(err, library.ErrNotFound)
	}
	request, err := f.RequestShare(t.Context(), other, theirs.ID, time.Hour, "", "")
	f.must(err)
	for _, id := range []string{request.ID, "nonsense"} {
		_, err = f.AgentRequest(t.Context(), billy, id)
		f.expectError(err, library.ErrNotFound)
		f.expectError(f.Withdraw(t.Context(), billy, id), library.ErrNotFound)
	}
	if requests, err := f.AgentRequests(t.Context(), billy); err != nil || len(requests) != 0 {
		t.Errorf("Billy sees %v, %v", requests, err)
	}
}

func TestApprove(t *testing.T) {
	f := setup(t)
	billy := f.agent("Billy")
	file := f.agentUpload(billy, "Billy", "graph.png")
	_, err := f.RequestShare(t.Context(), billy, file.ID, 31*24*time.Hour, "", "")
	f.expectInvalid(err)
	request, err := f.RequestShare(t.Context(), billy, file.ID, time.Hour, "You asked for a graph", "A graph")
	f.must(err)
	again, err := f.RequestShare(t.Context(), billy, file.ID, 2*time.Hour, "", "")
	f.must(err)
	if request.Title != "A graph" || request.Status != "pending" || request.Share != nil || again.ID != request.ID {
		t.Errorf("requests are %+v and %+v", request, again)
	}
	if shares, err := f.Shares(t.Context()); err != nil || len(shares) != 0 {
		t.Errorf("asking shared the file: %v, %v", shares, err)
	}

	_, err = f.Approve(t.Context(), request.ID, 0, "")
	f.expectInvalid(err)
	approved, err := f.Approve(t.Context(), request.ID, 24*time.Hour, " Café\n energy ")
	f.must(err)
	if approved.Status != "approved" || approved.Share == nil || !f.copyExists(approved.Share.Token) {
		t.Fatalf("approved request is %+v", approved)
	}
	if approved.Share.Title != "Café energy" {
		t.Errorf("title is %q, want the one the user chose", approved.Share.Title)
	}
	if left := time.Until(*approved.Share.ExpiresAt); left < 23*time.Hour || left > 24*time.Hour {
		t.Errorf("link lasts %v, want the time the user chose", left)
	}
	_, err = f.Approve(t.Context(), request.ID, time.Hour, "")
	f.expectError(err, library.ErrDecided)
	f.expectError(f.Dismiss(t.Context(), request.ID), library.ErrDecided)
	if shares, err := f.Shares(t.Context()); err != nil || len(shares) != 1 {
		t.Errorf("approving twice left %v, %v", shares, err)
	}

	f.must(f.Withdraw(t.Context(), billy, request.ID))
	ended, err := f.AgentRequest(t.Context(), billy, request.ID)
	f.must(err)
	if ended.Status != "ended" || ended.Share != nil || f.copyExists(approved.Share.Token) {
		t.Errorf("withdrawn request is %+v", ended)
	}
	f.expectEvents("requested approved withdrawn")
}

func TestClosedRequestsCannotBeApproved(t *testing.T) {
	f := setup(t)
	billy := f.agent("Billy")
	ask := func(name string) (library.File, library.Request) {
		file := f.agentUpload(billy, "Billy", name)
		request, err := f.RequestShare(t.Context(), billy, file.ID, time.Hour, "", "")
		f.must(err)
		return file, request
	}
	_, dismissed := ask("dismissed")
	_, withdrawn := ask("withdrawn")
	file, deleted := ask("deleted")
	f.must(f.Dismiss(t.Context(), dismissed.ID))
	f.must(f.Withdraw(t.Context(), billy, withdrawn.ID))
	f.must(f.Delete(t.Context(), file.ID))
	for id, want := range map[string]error{
		dismissed.ID: library.ErrDecided, withdrawn.ID: library.ErrDecided,
		deleted.ID: library.ErrNotFound, "nonsense": library.ErrNotFound,
	} {
		_, err := f.Approve(t.Context(), id, time.Hour, "")
		f.expectError(err, want)
	}
	if request, err := f.Request(t.Context(), deleted.ID); err != nil || request.Status != "deleted" {
		t.Errorf("request for a deleted file is %+v, %v", request, err)
	}
	if pending, err := f.PendingRequests(t.Context()); err != nil || len(pending) != 0 {
		t.Errorf("still waiting: %v, %v", pending, err)
	}
	f.must(f.Purge(t.Context(), file.ID))
	f.expectEvents("requested requested requested dismissed withdrawn")
}

func TestShareLog(t *testing.T) {
	f := setup(t)
	file := f.upload("", "a.txt", "hello", "")
	share := func() library.Share {
		share, err := f.CreateShare(t.Context(), file.ID, time.Hour, "")
		f.must(err)
		return share
	}
	f.must(f.RevokeShare(t.Context(), share().Token))
	expired := share()
	_, err := f.db.Exec(t.Context(), `UPDATE shares SET expires_at = now() WHERE token = $1`, expired.Token)
	f.must(err)
	f.must(f.Tidy(t.Context()))
	share()
	f.must(f.Delete(t.Context(), file.ID))
	f.must(f.Purge(t.Context(), file.ID))
	const want = "created revoked created expired created revoked"
	f.expectEvents(want)

	for _, statement := range []string{`UPDATE share_log SET name = 'x'`, `DELETE FROM share_log`, `TRUNCATE share_log`} {
		if _, err := f.db.Exec(t.Context(), statement); err == nil {
			t.Errorf("%s was allowed", statement)
		}
	}
	f.expectEvents(want)
	entries, err := f.Log(t.Context(), 3)
	f.must(err)
	if len(entries) != 2 || entries[0].ID != 2 {
		t.Errorf("entries before the third are %+v", entries)
	}
}
