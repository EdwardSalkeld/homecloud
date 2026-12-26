// Package library keeps the records of files, folders and public links, and
// the stored contents in step with them.
package library

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	TrashLifetime = 30 * 24 * time.Hour
	// MaxShareLifetime must stay below the 90 days after which the bucket's
	// lifecycle rule deletes a copy.
	MaxShareLifetime = 30 * 24 * time.Hour
	minShareLifetime = time.Minute

	abandonedUploadAge = 24 * time.Hour
	searchLimit        = 200
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("name already in use")

	errAlreadyThere = errors.New("the same file is already there")
)

// InvalidError carries a message written for the user.
type InvalidError struct{ Message string }

func (e InvalidError) Error() string { return e.Message }

func invalid(message string) error { return InvalidError{message} }

type File struct {
	ID          string     `json:"id"`
	Folder      string     `json:"folder"`
	Name        string     `json:"name"`
	Size        int64      `json:"size"`
	ContentType string     `json:"content_type"`
	Note        string     `json:"note"`
	CreatedAt   time.Time  `json:"created_at"`
	DeletedAt   *time.Time `json:"deleted_at"`
	Links       int        `json:"links"`
	// Agent is who added it, or nil for the user.
	Agent *string `json:"agent"`
	// ModifiedAt is when it last changed where it came from, or nil if not known.
	ModifiedAt *time.Time `json:"modified_at"`
}

type Folder struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Files int    `json:"files"`
	Size  int64  `json:"size"`
}

type Share struct {
	Token  string  `json:"token"`
	FileID *string `json:"file_id"`
	Name   string  `json:"name"`
	// Title is shown for the link in a chat. If empty, the name is.
	Title     string     `json:"title"`
	Size      int64      `json:"size"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"`
}

type Store interface {
	UploadURL(ctx context.Context, id, contentType string, size int64) (string, error)
	DownloadURL(ctx context.Context, id, name string) (string, error)
	ViewURL(ctx context.Context, id, name, contentType string) (string, error)
	Write(ctx context.Context, id, contentType string, size int64, contents io.ReadSeeker) error
	FileSize(ctx context.Context, id string) (int64, error)
	Read(ctx context.Context, id string) ([]byte, error)
	DeleteFile(ctx context.Context, id string) error
	Share(ctx context.Context, id, token, name, title, contentType string, expires *time.Time) error
	Unshare(ctx context.Context, token string, expires *time.Time) error
}

type Library struct {
	db       *pgxpool.Pool
	store    Store
	maxBytes int64
}

func New(db *pgxpool.Pool, store Store, maxBytes int64) *Library {
	return &Library{db: db, store: store, maxBytes: maxBytes}
}

const fileColumns = `f.id::text, f.folder, f.name, f.size, f.content_type, f.note, f.created_at, f.deleted_at,
	(SELECT count(*) FROM shares s WHERE s.file_id = f.id AND (s.expires_at IS NULL OR s.expires_at > now()))::int,
	(SELECT a.label FROM agents a WHERE a.id = f.agent_id), f.modified_at`

const live = `f.status = 'ready' AND f.deleted_at IS NULL`

func (l *Library) List(ctx context.Context, folder string) ([]Folder, []File, error) {
	folder, err := cleanFolder(folder)
	if err != nil {
		return nil, nil, err
	}
	prefix := ""
	if folder != "" {
		prefix = folder + "/"
	}
	rows, err := l.db.Query(ctx, `
		SELECT child, $1 || child, count(*)::int, sum(size)::bigint FROM (
			SELECT split_part(substr(f.folder, length($1) + 1), '/', 1) AS child, f.size
			FROM files f WHERE `+live+` AND starts_with(f.folder, $1) AND f.folder <> ''
		) children GROUP BY child ORDER BY lower(child), child`, prefix)
	if err != nil {
		return nil, nil, fmt.Errorf("list folders: %w", err)
	}
	folders, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Folder])
	if err != nil {
		return nil, nil, fmt.Errorf("list folders: %w", err)
	}
	files, err := l.files(ctx, `WHERE `+live+` AND f.folder = $1 ORDER BY lower(f.name), f.name`, folder)
	return folders, files, err
}

func (l *Library) Folders(ctx context.Context) ([]string, error) {
	rows, err := l.db.Query(ctx, `SELECT DISTINCT f.folder FROM files f WHERE `+live+` AND f.folder <> '' ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("list folder paths: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Search finds files containing every word, plus near misses on the name. The
// library is small enough that this needs no index.
func (l *Library) Search(ctx context.Context, query string) ([]File, error) {
	words, patterns := searchWords(query)
	if words == "" {
		return []File{}, nil
	}
	return l.files(ctx, `
		WHERE `+live+` AND (
			(f.folder || '/' || f.name || ' ' || f.note) ILIKE ALL ($1)
			OR word_similarity($2, f.name) > 0.5)
		ORDER BY f.name ILIKE ALL ($1) DESC, word_similarity($2, f.name) DESC, f.created_at DESC
		LIMIT $3`, patterns, words, searchLimit)
}

// searchWords gives the words of a query, tidied, and a pattern to match each.
func searchWords(query string) (string, []string) {
	words := strings.Fields(strings.ToValidUTF8(strings.ReplaceAll(query, "\x00", ""), ""))
	escape := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	patterns := make([]string, len(words))
	for i, word := range words {
		patterns[i] = "%" + escape.Replace(word) + "%"
	}
	return strings.Join(words, " "), patterns
}

func (l *Library) Trash(ctx context.Context) ([]File, error) {
	return l.files(ctx, `WHERE f.status = 'ready' AND f.deleted_at IS NOT NULL ORDER BY f.deleted_at DESC`)
}

func (l *Library) files(ctx context.Context, clause string, args ...any) ([]File, error) {
	rows, err := l.db.Query(ctx, `SELECT `+fileColumns+` FROM files f `+clause, args...)
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	files, err := pgx.CollectRows(rows, pgx.RowToStructByPos[File])
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	return files, nil
}

type NewUpload struct {
	Folder      string `json:"folder"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
	// OnConflict is empty to refuse a name already in use, or "keep_both" or
	// "replace".
	OnConflict string     `json:"on_conflict"`
	ModifiedAt *time.Time `json:"modified_at"`
}

// Upload says where to send the contents, unless AlreadyThere is set.
type Upload struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	// AlreadyThere means the same file is in the folder, so nothing is needed.
	AlreadyThere bool `json:"already_there"`
}

func (l *Library) StartUpload(ctx context.Context, request NewUpload) (Upload, error) {
	return l.startUpload(ctx, request, nil)
}

func (l *Library) startUpload(ctx context.Context, request NewUpload, agentID *string) (Upload, error) {
	id, contentType, err := l.recordUpload(ctx, request, agentID)
	if errors.Is(err, errAlreadyThere) {
		return Upload{AlreadyThere: true}, nil
	}
	if err != nil {
		return Upload{}, err
	}
	url, err := l.store.UploadURL(ctx, id, contentType, request.Size)
	return Upload{ID: id, URL: url, ContentType: contentType}, err
}

// recordUpload checks the details and gives the ID to store the contents under.
func (l *Library) recordUpload(ctx context.Context, request NewUpload, agentID *string) (id, contentType string, err error) {
	name, err := cleanName(request.Name)
	if err != nil {
		return "", "", err
	}
	folder, err := cleanFolder(request.Folder)
	if err != nil {
		return "", "", err
	}
	if request.Size < 0 {
		return "", "", invalid("The file size isn't valid.")
	}
	if request.Size > l.maxBytes {
		return "", "", invalid(fmt.Sprintf("Files can be up to %d MB.", l.maxBytes/1_000_000))
	}
	modified := cleanModified(request.ModifiedAt)
	switch request.OnConflict {
	case "keep_both", "replace":
	case "":
		var same bool
		err := l.db.QueryRow(ctx, `SELECT f.size = $3 AND f.modified_at IS NOT DISTINCT FROM $4 AND f.modified_at IS NOT NULL
			FROM files f WHERE `+live+` AND f.folder = $1 AND f.name = $2`, folder, name, request.Size, modified).Scan(&same)
		if err == nil && same {
			return "", "", errAlreadyThere
		}
		if err == nil {
			return "", "", ErrConflict
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", "", fmt.Errorf("check name: %w", err)
		}
	default:
		return "", "", invalid("Unknown choice for a name already in use.")
	}

	contentType = cleanContentType(request.ContentType)
	err = l.db.QueryRow(ctx, `
		INSERT INTO files (folder, name, size, content_type, replace_existing, agent_id, modified_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id::text`,
		folder, name, request.Size, contentType, request.OnConflict == "replace", agentID, modified).Scan(&id)
	if err != nil {
		return "", "", fmt.Errorf("record upload: %w", err)
	}
	return id, contentType, nil
}

// FinishUpload lists a file once its contents have arrived. Calling it again
// for a finished upload does nothing, so a client can safely retry.
func (l *Library) FinishUpload(ctx context.Context, id string) (File, error) {
	var status string
	var expected int64
	err := l.db.QueryRow(ctx, `SELECT status, size FROM files WHERE id = $1`, id).Scan(&status, &expected)
	if err != nil {
		return File{}, notFound(err)
	}
	if status == "uploading" {
		size, err := l.store.FileSize(ctx, id)
		if errors.Is(err, storage.ErrNotFound) {
			return File{}, invalid("The file didn't finish uploading.")
		}
		if err != nil {
			return File{}, err
		}
		if size != expected || size > l.maxBytes {
			return File{}, invalid("The uploaded file isn't the expected size.")
		}
		if err := retryOnConflict(func() error { return l.publish(ctx, id) }); err != nil {
			return File{}, err
		}
	}
	return l.file(ctx, id)
}

func (l *Library) publish(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		var folder, name, status string
		var replace bool
		err := tx.QueryRow(ctx, `SELECT folder, name, status, replace_existing FROM files WHERE id = $1 FOR UPDATE`, id).
			Scan(&folder, &name, &status, &replace)
		if err != nil {
			return notFound(err)
		}
		if status == "ready" {
			return nil
		}
		if replace {
			// Links to the old file are snapshots, so they carry on.
			if _, err := tx.Exec(ctx, `UPDATE files f SET deleted_at = now() WHERE `+live+` AND folder = $1 AND name = $2`,
				folder, name); err != nil {
				return fmt.Errorf("replace file: %w", err)
			}
		} else if name, err = freeName(ctx, tx, folder, name); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE files SET status = 'ready', name = $2 WHERE id = $1`, id, name); err != nil {
			return fmt.Errorf("finish upload: %w", err)
		}
		return nil
	})
}

// File finds one file, which may be in the trash.
func (l *Library) File(ctx context.Context, id string) (File, error) {
	files, err := l.files(ctx, `WHERE f.id = $1 AND f.status = 'ready'`, id)
	if err != nil {
		return File{}, notFound(err)
	}
	if len(files) == 0 {
		return File{}, ErrNotFound
	}
	return files[0], nil
}

func (l *Library) DownloadURL(ctx context.Context, id string) (string, error) {
	var name string
	err := l.db.QueryRow(ctx, `SELECT f.name FROM files f WHERE f.id = $1 AND f.status = 'ready'`, id).Scan(&name)
	if err != nil {
		return "", notFound(err)
	}
	return l.store.DownloadURL(ctx, id, name)
}

type Change struct {
	Name   *string `json:"name"`
	Folder *string `json:"folder"`
	Note   *string `json:"note"`
}

func (l *Library) Update(ctx context.Context, id string, change Change) (File, error) {
	clean := func(value *string, with func(string) (string, error)) error {
		if value == nil {
			return nil
		}
		cleaned, err := with(*value)
		*value = cleaned
		return err
	}
	if err := errors.Join(clean(change.Name, cleanName), clean(change.Folder, cleanFolder), clean(change.Note, cleanNote)); err != nil {
		return File{}, err
	}
	tag, err := l.db.Exec(ctx, `UPDATE files f SET name = coalesce($2, name), folder = coalesce($3, folder),
		note = coalesce($4, note), moved_at = CASE WHEN $3 <> folder THEN now() ELSE moved_at END WHERE f.id = $1 AND `+live, id, change.Name, change.Folder, change.Note)
	if isUniqueViolation(err) {
		return File{}, ErrConflict
	}
	if err != nil {
		return File{}, notFound(fmt.Errorf("update file: %w", err))
	}
	if tag.RowsAffected() == 0 {
		return File{}, ErrNotFound
	}
	return l.file(ctx, id)
}

func (l *Library) MoveFolder(ctx context.Context, from, to string) error {
	from, err := cleanFolder(from)
	if err != nil {
		return err
	}
	if to, err = cleanFolder(to); err != nil {
		return err
	}
	if from == "" || to == "" {
		return invalid("Choose a folder name.")
	}
	if strings.HasPrefix(to, from+"/") {
		return invalid("A folder can't be moved inside itself.")
	}
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE files f SET folder = $2 || substr(f.folder, length($1) + 1)
			WHERE `+live+` AND (f.folder = $1 OR starts_with(f.folder, $1 || '/'))`, from, to)
		if err != nil {
			return fmt.Errorf("move folder: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return moveHidden(ctx, tx, from, to)
	})
	if isUniqueViolation(err) {
		return ErrConflict
	}
	return err
}

// Delete moves a file to the trash and revokes its links. The links go first,
// so a failure leaves the file where the user can see it and try again.
func (l *Library) Delete(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		if err := lockLive(ctx, tx, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT token, expires_at FROM shares WHERE file_id = $1`, id)
		if err != nil {
			return fmt.Errorf("find links: %w", err)
		}
		shares, err := pgx.CollectRows(rows, pgx.RowToStructByPos[shareCopy])
		if err != nil {
			return fmt.Errorf("find links: %w", err)
		}
		for _, share := range shares {
			if err := l.store.Unshare(ctx, share.Token, share.ExpiresAt); err != nil {
				return err
			}
			if err := logShare(ctx, tx, "revoked", nil, share.Token); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM shares WHERE file_id = $1`, id); err != nil {
			return fmt.Errorf("remove links: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE files SET deleted_at = now() WHERE id = $1`, id); err != nil {
			return fmt.Errorf("move to trash: %w", err)
		}
		return nil
	})
}

func (l *Library) DeleteFolder(ctx context.Context, folder string) error {
	folder, err := cleanFolder(folder)
	if err != nil {
		return err
	}
	if folder == "" {
		return invalid("Choose a folder.")
	}
	rows, err := l.db.Query(ctx, `SELECT f.id::text FROM files f
		WHERE `+live+` AND (f.folder = $1 OR starts_with(f.folder, $1 || '/'))`, folder)
	if err != nil {
		return fmt.Errorf("list folder: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("list folder: %w", err)
	}
	if len(ids) == 0 {
		return ErrNotFound
	}
	for _, id := range ids {
		if err := l.Delete(ctx, id); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

func (l *Library) Restore(ctx context.Context, id string) (File, error) {
	err := retryOnConflict(func() error {
		return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
			var folder, name string
			err := tx.QueryRow(ctx, `SELECT folder, name FROM files
				WHERE id = $1 AND status = 'ready' AND deleted_at IS NOT NULL FOR UPDATE`, id).Scan(&folder, &name)
			if err != nil {
				return notFound(err)
			}
			if name, err = freeName(ctx, tx, folder, name); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE files SET deleted_at = NULL, name = $2 WHERE id = $1`, id, name); err != nil {
				return fmt.Errorf("restore file: %w", err)
			}
			return nil
		})
	})
	if err != nil {
		return File{}, err
	}
	return l.file(ctx, id)
}

// Purge removes a file in the trash for good.
func (l *Library) Purge(ctx context.Context, id string) error {
	return l.erase(ctx, id, `status = 'ready' AND deleted_at IS NOT NULL`)
}

// erase deletes the contents before the record, so contents are never left
// with nothing pointing at them. Once started it ignores a cancelled request,
// which would leave a record whose contents have gone.
func (l *Library) erase(ctx context.Context, id, condition string) error {
	ctx = context.WithoutCancel(ctx)
	return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		var found string
		err := tx.QueryRow(ctx, `SELECT id::text FROM files WHERE id = $1 AND `+condition+` FOR UPDATE`, id).Scan(&found)
		if err != nil {
			return notFound(err)
		}
		if err := l.store.DeleteFile(ctx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM files WHERE id = $1`, id); err != nil {
			return fmt.Errorf("remove file: %w", err)
		}
		return nil
	})
}

func checkLifetime(lifetime time.Duration) error {
	if lifetime < minShareLifetime || lifetime > MaxShareLifetime {
		return invalid("Links can last from a minute to 30 days.")
	}
	return nil
}

func (l *Library) CreateShare(ctx context.Context, id string, lifetime time.Duration, title string) (Share, error) {
	return l.createShare(ctx, id, lifetime, title, func(tx pgx.Tx, share Share) error {
		return logShare(ctx, tx, "created", nil, share.Token)
	})
}

// createShare runs record after recording the link and before making it work,
// so an error there means nothing was shared.
func (l *Library) createShare(ctx context.Context, id string, lifetime time.Duration, title string, record func(pgx.Tx, Share) error) (Share, error) {
	if err := checkLifetime(lifetime); err != nil {
		return Share{}, err
	}
	title, err := cleanTitle(title)
	if err != nil {
		return Share{}, err
	}
	expires := time.Now().Add(lifetime).Truncate(time.Second)
	share := Share{Token: newToken(), FileID: &id, Title: title, ExpiresAt: &expires}
	copied := false
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		// Holds off a delete until the link is recorded, so it is revoked too.
		if err := lockLive(ctx, tx, id); err != nil {
			return err
		}
		var contentType string
		err := tx.QueryRow(ctx, `
			WITH file AS (SELECT id, name, size, content_type FROM files WHERE id = $2),
			share AS (INSERT INTO shares (token, file_id, name, title, size, expires_at)
				SELECT $1, id, name, $4, size, $3 FROM file RETURNING created_at)
			SELECT file.name, file.size, file.content_type, share.created_at FROM file, share`,
			share.Token, id, expires, title).Scan(&share.Name, &share.Size, &contentType, &share.CreatedAt)
		if err != nil {
			return fmt.Errorf("record link: %w", err)
		}
		if err := record(tx, share); err != nil {
			return err
		}
		copied = true
		return l.store.Share(ctx, id, share.Token, share.Name, share.Title, contentType, share.ExpiresAt)
	})
	if err != nil {
		if copied {
			if err := l.store.Unshare(context.WithoutCancel(ctx), share.Token, share.ExpiresAt); err != nil {
				slog.Error("could not remove the copy for a failed link", "error", err)
			}
		}
		return Share{}, err
	}
	return share, nil
}

func (l *Library) Shares(ctx context.Context) ([]Share, error) {
	rows, err := l.db.Query(ctx, `SELECT token, file_id::text, name, title, size, created_at, expires_at FROM shares
		WHERE expires_at IS NULL OR expires_at > now() ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list links: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Share])
}

func (l *Library) RevokeShare(ctx context.Context, token string) error {
	return l.removeShare(ctx, token, "revoked", nil)
}

func (l *Library) removeShare(ctx context.Context, token, event string, agent *string) error {
	return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		var expires *time.Time
		if err := tx.QueryRow(ctx, `SELECT expires_at FROM shares WHERE token = $1 FOR UPDATE`, token).Scan(&expires); err != nil {
			return notFound(err)
		}
		if err := l.store.Unshare(ctx, token, expires); err != nil {
			return err
		}
		if err := logShare(ctx, tx, event, agent, token); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM shares WHERE token = $1`, token); err != nil {
			return fmt.Errorf("remove link: %w", err)
		}
		return nil
	})
}

// Tidy removes expired links, abandoned uploads and files past their time in
// the trash. It carries on past a failure so one bad object cannot block it.
func (l *Library) Tidy(ctx context.Context) error {
	var problems []error
	each := func(query string, argument any, remove func(string) error) {
		rows, err := l.db.Query(ctx, query, argument)
		if err != nil {
			problems = append(problems, err)
			return
		}
		keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			problems = append(problems, err)
			return
		}
		for _, key := range keys {
			if err := remove(key); err != nil && !errors.Is(err, ErrNotFound) {
				problems = append(problems, err)
			}
		}
	}
	now := time.Now()
	each(`SELECT token FROM shares WHERE expires_at <= $1`, now,
		func(token string) error { return l.removeShare(ctx, token, "expired", nil) })
	each(`SELECT id::text FROM files WHERE status = 'uploading' AND created_at < $1`, now.Add(-abandonedUploadAge),
		func(id string) error { return l.erase(ctx, id, `status = 'uploading'`) })
	each(`SELECT id::text FROM files WHERE status = 'ready' AND deleted_at < $1`, now.Add(-TrashLifetime),
		func(id string) error { return l.Purge(ctx, id) })
	return errors.Join(problems...)
}

func (l *Library) file(ctx context.Context, id string) (File, error) {
	files, err := l.files(ctx, `WHERE f.id = $1`, id)
	if err != nil {
		return File{}, err
	}
	if len(files) == 0 {
		return File{}, ErrNotFound
	}
	return files[0], nil
}

type shareCopy struct {
	Token     string
	ExpiresAt *time.Time
}

func lockLive(ctx context.Context, tx pgx.Tx, id string) error {
	var found string
	return notFound(tx.QueryRow(ctx, `SELECT f.id::text FROM files f WHERE f.id = $1 AND `+live+` FOR UPDATE`, id).Scan(&found))
}

func freeName(ctx context.Context, tx pgx.Tx, folder, name string) (string, error) {
	// Only read the folder's names if the requested name is already taken.
	// The existing live-name index can answer that check in the same query.
	rows, err := tx.Query(ctx, `SELECT f.name FROM files f WHERE `+live+` AND f.folder = $1
		AND EXISTS (SELECT 1 FROM files f WHERE `+live+` AND f.folder = $1 AND f.name = $2)`, folder, name)
	if err != nil {
		return "", fmt.Errorf("check names: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("check names: %w", err)
	}
	taken := make(map[string]bool, len(names))
	for _, existing := range names {
		taken[existing] = true
	}
	candidate := name
	for number := 2; taken[candidate]; number++ {
		candidate = numbered(name, number)
	}
	return candidate, nil
}

// retryOnConflict repeats work that chose a free name just as something else
// took it.
func retryOnConflict(work func() error) error {
	var err error
	for range 5 {
		if err = work(); !isUniqueViolation(err) {
			return err
		}
	}
	return ErrConflict
}

func newToken() string {
	raw := make([]byte, 16)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// notFound also covers an ID that is not a UUID, or not even valid text.
func notFound(err error) error {
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &pgErr) && (pgErr.Code == "22P02" || pgErr.Code == "22021") {
		return ErrNotFound
	}
	return err
}
