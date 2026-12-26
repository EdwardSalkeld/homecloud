package library_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/library"
	"github.com/EdwardSalkeld/homecloud/internal/storage"
	"github.com/EdwardSalkeld/homecloud/internal/testenv"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fixture struct {
	*library.Library
	t      *testing.T
	db     *pgxpool.Pool
	store  *storage.Storage
	s3     *s3.Client
	shared string
}

func setup(t *testing.T) fixture {
	cfg, db, store := testenv.New(t)
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(cfg.S3.Endpoint),
		Region:       cfg.S3.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.S3.AccessKeyID, cfg.S3.SecretAccessKey, ""),
		UsePathStyle: true,
	})
	return fixture{library.New(db, store, 1_000_000), t, db, store, client, cfg.S3.SharedBucket}
}

func (f fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func put(url, contentType, body string) (int, error) {
	request, err := http.NewRequest(http.MethodPut, url, strings.NewReader(body))
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("If-None-Match", "*")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, err
	}
	response.Body.Close()
	return response.StatusCode, nil
}

func (f fixture) upload(folder, name, body, onConflict string) library.File {
	f.t.Helper()
	upload, err := f.StartUpload(f.t.Context(), library.NewUpload{
		Folder: folder, Name: name, Size: int64(len(body)), ContentType: "text/plain", OnConflict: onConflict,
	})
	f.must(err)
	status, err := put(upload.URL, upload.ContentType, body)
	f.must(err)
	if status != http.StatusOK {
		f.t.Fatalf("upload gave %d", status)
	}
	return f.finish(upload.ID)
}

func (f fixture) finish(id string) library.File {
	f.t.Helper()
	file, err := f.FinishUpload(f.t.Context(), id)
	f.must(err)
	return file
}

func (f fixture) contents(id string) (string, http.Header) {
	f.t.Helper()
	url, err := f.DownloadURL(f.t.Context(), id)
	f.must(err)
	response, err := http.Get(url)
	f.must(err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	f.must(err)
	return string(body), response.Header
}

func (f fixture) names(folder string) string {
	f.t.Helper()
	folders, files, err := f.List(f.t.Context(), folder)
	f.must(err)
	var names []string
	for _, folder := range folders {
		names = append(names, folder.Name+"/")
	}
	for _, file := range files {
		names = append(names, file.Name)
	}
	return strings.Join(names, " ")
}

func (f fixture) copyExists(token string) bool {
	_, err := f.s3.HeadObject(f.t.Context(), &s3.HeadObjectInput{Bucket: aws.String(f.shared), Key: aws.String("temp/" + token)})
	return err == nil
}

func (f fixture) expectInvalid(err error) {
	f.t.Helper()
	var invalid library.InvalidError
	if !errors.As(err, &invalid) {
		f.t.Fatalf("got %v, want an invalid input error", err)
	}
}

func (f fixture) expectError(err, want error) {
	f.t.Helper()
	if !errors.Is(err, want) {
		f.t.Fatalf("got %v, want %v", err, want)
	}
}

func TestUploadAndDownload(t *testing.T) {
	f := setup(t)
	for _, name := range []string{"résumé \"final\".txt", "plain.txt"} {
		file := f.upload("Work/2026", name, "hello", "")
		body, header := f.contents(file.ID)
		if body != "hello" || !strings.HasPrefix(header.Get("Content-Disposition"), "attachment") {
			t.Errorf("got %q with %v", body, header)
		}
	}
	f.upload("", "empty.txt", "", "")
	if got := f.names(""); got != "Work/ empty.txt" {
		t.Errorf("top folder holds %q", got)
	}
	if got := f.names("Work"); got != "2026/" {
		t.Errorf("Work holds %q", got)
	}
}

func TestUnfinishedAndWrongUploadsStayHidden(t *testing.T) {
	f := setup(t)
	upload, err := f.StartUpload(t.Context(), library.NewUpload{Name: "a.txt", Size: 5, ContentType: "text/plain"})
	f.must(err)
	_, err = f.FinishUpload(t.Context(), upload.ID)
	f.expectInvalid(err)

	status, err := put(upload.URL, upload.ContentType, "far more than five bytes")
	f.must(err)
	if status == http.StatusOK {
		t.Log("this S3 server ignores the signed length, so the size check below matters")
		_, err = f.FinishUpload(t.Context(), upload.ID)
		f.expectInvalid(err)
	}
	if got := f.names(""); got != "" {
		t.Errorf("listed %q", got)
	}
	if _, err := f.DownloadURL(t.Context(), upload.ID); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("download of an unfinished upload gave %v", err)
	}
}

func TestUploadURLCannotOverwrite(t *testing.T) {
	f := setup(t)
	upload, err := f.StartUpload(t.Context(), library.NewUpload{Name: "a.txt", Size: 5, ContentType: "text/plain"})
	f.must(err)
	for _, attempt := range []struct {
		body string
		want int
	}{{"first", http.StatusOK}, {"other", http.StatusPreconditionFailed}} {
		status, err := put(upload.URL, upload.ContentType, attempt.body)
		f.must(err)
		if status != attempt.want {
			t.Errorf("uploading %q gave %d, want %d", attempt.body, status, attempt.want)
		}
	}
	if body, _ := f.contents(f.finish(upload.ID).ID); body != "first" {
		t.Errorf("file holds %q", body)
	}
}

func TestUploadLimits(t *testing.T) {
	f := setup(t)
	for _, size := range []int64{-1, 1_000_001} {
		_, err := f.StartUpload(t.Context(), library.NewUpload{Name: "a", Size: size})
		f.expectInvalid(err)
	}
	_, err := f.StartUpload(t.Context(), library.NewUpload{Name: "a", Size: 1_000_000})
	f.must(err)
}

func TestNameConflicts(t *testing.T) {
	f := setup(t)
	first := f.upload("", "a.txt", "one", "")
	_, err := f.StartUpload(t.Context(), library.NewUpload{Name: "a.txt", Size: 1})
	f.expectError(err, library.ErrConflict)

	if second := f.upload("", "a.txt", "two", "keep_both"); second.Name != "a (2).txt" {
		t.Errorf("kept both as %q", second.Name)
	}

	share, err := f.CreateShare(t.Context(), first.ID, time.Hour, "")
	f.must(err)
	replacement := f.upload("", "a.txt", "three", "replace")
	if body, _ := f.contents(replacement.ID); body != "three" {
		t.Errorf("replacement holds %q", body)
	}
	if !f.copyExists(share.Token) {
		t.Error("replacing a file broke its link")
	}
	trash, err := f.Trash(t.Context())
	f.must(err)
	if len(trash) != 1 || trash[0].ID != first.ID {
		t.Errorf("trash holds %v", trash)
	}

	restored, err := f.Restore(t.Context(), first.ID)
	f.must(err)
	if restored.Name != "a (3).txt" {
		t.Errorf("restored as %q", restored.Name)
	}
	if body, _ := f.contents(first.ID); body != "one" {
		t.Errorf("restored file holds %q", body)
	}
}

func TestUpdate(t *testing.T) {
	f := setup(t)
	file := f.upload("", "a.txt", "one", "")
	f.upload("Docs", "b.txt", "two", "")
	ptr := func(value string) *string { return &value }

	updated, err := f.Update(t.Context(), file.ID, library.Change{Folder: ptr("Docs"), Note: ptr("tax")})
	f.must(err)
	if updated.Folder != "Docs" || updated.Name != "a.txt" || updated.Note != "tax" {
		t.Errorf("got %+v", updated)
	}
	_, err = f.Update(t.Context(), file.ID, library.Change{Name: ptr("b.txt")})
	f.expectError(err, library.ErrConflict)
	_, err = f.Update(t.Context(), file.ID, library.Change{Name: ptr("../b.txt")})
	f.expectInvalid(err)
	for _, id := range []string{"not-a-uuid", "\x00"} {
		_, err = f.Update(t.Context(), id, library.Change{Name: ptr("c.txt")})
		f.expectError(err, library.ErrNotFound)
	}
}

func TestFolders(t *testing.T) {
	f := setup(t)
	f.upload("Work", "a.txt", "1", "")
	f.upload("Work/Old", "b.txt", "2", "")
	f.upload("Workshop", "c.txt", "3", "")

	f.must(f.MoveFolder(t.Context(), "Work", "Archive/Work"))
	if got := f.names("Archive/Work"); got != "Old/ a.txt" {
		t.Errorf("moved folder holds %q", got)
	}
	if got := f.names(""); got != "Archive/ Workshop/" {
		t.Errorf("top folder holds %q", got)
	}
	f.expectInvalid(f.MoveFolder(t.Context(), "Archive", "Archive/Deeper"))
	f.expectError(f.MoveFolder(t.Context(), "Missing", "Other"), library.ErrNotFound)

	f.must(f.DeleteFolder(t.Context(), "Archive"))
	if got := f.names(""); got != "Workshop/" {
		t.Errorf("after deleting, top folder holds %q", got)
	}
	f.expectInvalid(f.DeleteFolder(t.Context(), "/"))
}

func TestSearch(t *testing.T) {
	f := setup(t)
	file := f.upload("Household", "Boiler manual.pdf", "x", "")
	f.upload("", "100%.txt", "x", "")
	note := "serviced by Aoife"
	_, err := f.Update(t.Context(), file.ID, library.Change{Note: &note})
	f.must(err)

	for query, want := range map[string]string{
		"boiler":           "Boiler manual.pdf",
		"manual household": "Boiler manual.pdf",
		"AOIFE":            "Boiler manual.pdf",
		"boilr":            "Boiler manual.pdf",
		"%":                "100%.txt",
		"passport":         "",
		"  ":               "",
		"a\x00b\xff":       "",
	} {
		files, err := f.Search(t.Context(), query)
		f.must(err)
		var names []string
		for _, file := range files {
			names = append(names, file.Name)
		}
		if got := strings.Join(names, ","); got != want {
			t.Errorf("search for %q found %q, want %q", query, got, want)
		}
	}
}

func TestShares(t *testing.T) {
	f := setup(t)
	file := f.upload("", "a.txt", "hello", "")
	for _, lifetime := range []time.Duration{0, -time.Hour, 31 * 24 * time.Hour} {
		_, err := f.CreateShare(t.Context(), file.ID, lifetime, "")
		f.expectInvalid(err)
	}
	_, err := f.CreateShare(t.Context(), file.ID, time.Hour, strings.Repeat("é", 101))
	f.expectInvalid(err)
	share, err := f.CreateShare(t.Context(), file.ID, time.Hour, "Café quiz")
	f.must(err)
	head, err := f.s3.HeadObject(t.Context(), &s3.HeadObjectInput{Bucket: aws.String(f.shared), Key: aws.String("temp/" + share.Token)})
	f.must(err)
	if head.Metadata[storage.ExpiryMetadata] == "" || !strings.HasPrefix(aws.ToString(head.ContentDisposition), "attachment") {
		t.Errorf("copy has metadata %v and disposition %v", head.Metadata, aws.ToString(head.ContentDisposition))
	}

	if got := head.Metadata[storage.TitleMetadata]; got != "Caf%C3%A9%20quiz" {
		t.Errorf("copy has title %q", got)
	}

	f.must(f.RevokeShare(t.Context(), share.Token))
	if f.copyExists(share.Token) {
		t.Error("the copy outlived its link")
	}
	f.expectError(f.RevokeShare(t.Context(), share.Token), library.ErrNotFound)
}

func TestDeleteRevokesLinks(t *testing.T) {
	f := setup(t)
	file := f.upload("", "a.txt", "hello", "")
	share, err := f.CreateShare(t.Context(), file.ID, time.Hour, "")
	f.must(err)
	f.must(f.Delete(t.Context(), file.ID))
	if f.copyExists(share.Token) {
		t.Error("the link still works")
	}
	_, err = f.CreateShare(t.Context(), file.ID, time.Hour, "")
	f.expectError(err, library.ErrNotFound)
	f.expectError(f.Delete(t.Context(), file.ID), library.ErrNotFound)
}

type brokenStore struct{ *storage.Storage }

var errBroken = errors.New("storage is down")

func (brokenStore) Unshare(context.Context, string, *time.Time) error { return errBroken }
func (brokenStore) DeleteFile(context.Context, string) error          { return errBroken }

func TestStorageFailureKeepsRecords(t *testing.T) {
	f := setup(t)
	file := f.upload("", "a.txt", "hello", "")
	share, err := f.CreateShare(t.Context(), file.ID, time.Hour, "")
	f.must(err)

	broken := library.New(f.db, brokenStore{f.store}, 1_000_000)
	f.expectError(broken.Delete(t.Context(), file.ID), errBroken)
	f.expectError(broken.RevokeShare(t.Context(), share.Token), errBroken)
	shares, err := f.Shares(t.Context())
	f.must(err)
	if f.names("") != "a.txt" || len(shares) != 1 {
		t.Error("a failed delete hid a live file or link")
	}

	f.must(f.Delete(t.Context(), file.ID))
	f.expectError(broken.Purge(t.Context(), file.ID), errBroken)
	if trash, err := f.Trash(t.Context()); err != nil || len(trash) != 1 {
		t.Errorf("a failed purge lost the record: %v, %v", trash, err)
	}
}

func TestPurgeOnlyTakesTrash(t *testing.T) {
	f := setup(t)
	file := f.upload("", "a.txt", "hello", "")
	f.expectError(f.Purge(t.Context(), file.ID), library.ErrNotFound)
	f.must(f.Delete(t.Context(), file.ID))
	f.must(f.Purge(t.Context(), file.ID))
	if _, err := f.store.FileSize(t.Context(), file.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("contents remain: %v", err)
	}
}

func TestTidy(t *testing.T) {
	f := setup(t)
	kept := f.upload("", "kept.txt", "hello", "")
	recent := f.upload("", "recent.txt", "hello", "")
	old := f.upload("", "old.txt", "hello", "")
	f.must(f.Delete(t.Context(), recent.ID))
	f.must(f.Delete(t.Context(), old.ID))
	expired, err := f.CreateShare(t.Context(), kept.ID, time.Hour, "")
	f.must(err)
	current, err := f.CreateShare(t.Context(), kept.ID, time.Hour, "")
	f.must(err)
	abandoned, err := f.StartUpload(t.Context(), library.NewUpload{Name: "x", Size: 1})
	f.must(err)
	fresh, err := f.StartUpload(t.Context(), library.NewUpload{Name: "y", Size: 1})
	f.must(err)
	for query, key := range map[string]string{
		`UPDATE files SET deleted_at = now() - interval '31 days' WHERE id::text = $1`:  old.ID,
		`UPDATE files SET created_at = now() - interval '25 hours' WHERE id::text = $1`: abandoned.ID,
		`UPDATE shares SET expires_at = now() - interval '1 second' WHERE token = $1`:   expired.Token,
	} {
		_, err := f.db.Exec(t.Context(), query, key)
		f.must(err)
	}

	f.must(f.Tidy(t.Context()))

	if f.copyExists(expired.Token) || !f.copyExists(current.Token) {
		t.Error("tidying removed the wrong copies")
	}
	var ids []string
	f.must(f.db.QueryRow(t.Context(), `SELECT array_agg(id::text) FROM files`).Scan(&ids))
	remaining := strings.Join(ids, " ")
	for _, id := range []string{kept.ID, recent.ID, fresh.ID} {
		if !strings.Contains(remaining, id) {
			t.Errorf("tidying removed %s", id)
		}
	}
	if len(ids) != 3 {
		t.Errorf("%d records remain, want 3", len(ids))
	}
	if _, err := f.store.FileSize(t.Context(), old.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("old contents remain: %v", err)
	}
	if body, _ := f.contents(kept.ID); body != "hello" {
		t.Errorf("kept file holds %q", body)
	}
}

func TestTheSameFileIsNotUploadedAgain(t *testing.T) {
	f := setup(t)
	modified := time.Date(2019, 5, 3, 10, 0, 0, 123_456_789, time.UTC)
	start := func(size int64, modified *time.Time, onConflict string) (library.Upload, error) {
		return f.StartUpload(t.Context(), library.NewUpload{
			Folder: "Payslips", Name: "a.pdf", Size: size, ContentType: "text/plain", ModifiedAt: modified, OnConflict: onConflict,
		})
	}
	upload, err := start(5, &modified, "")
	f.must(err)
	status, err := put(upload.URL, upload.ContentType, "hello")
	if err != nil || status != http.StatusOK || upload.AlreadyThere {
		t.Fatalf("upload gave %+v, %d, %v", upload, status, err)
	}
	file := f.finish(upload.ID)
	if file.ModifiedAt == nil || !file.ModifiedAt.Equal(modified.Truncate(time.Millisecond)) {
		t.Errorf("modified time is %v", file.ModifiedAt)
	}

	again, err := start(5, &modified, "")
	if err != nil || !again.AlreadyThere || again.URL != "" {
		t.Errorf("uploading it again gave %+v, %v", again, err)
	}
	later := modified.Add(time.Hour)
	for _, other := range []struct {
		size     int64
		modified *time.Time
	}{{6, &modified}, {5, &later}, {5, nil}} {
		_, err := start(other.size, other.modified, "")
		f.expectError(err, library.ErrConflict)
	}
	if kept, err := start(5, &modified, "keep_both"); err != nil || kept.AlreadyThere {
		t.Errorf("keeping both gave %+v, %v", kept, err)
	}
	// Two files that both lack a time cannot be told apart.
	f.upload("", "b", "x", "")
	_, err = f.StartUpload(t.Context(), library.NewUpload{Name: "b", Size: 1})
	f.expectError(err, library.ErrConflict)
}
