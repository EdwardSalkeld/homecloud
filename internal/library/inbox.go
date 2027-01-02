package library

import (
	"context"
	"fmt"
	"io"
	"mime"
	"path"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	// InboxFolder holds files waiting to be sorted. The UI has to match.
	InboxFolder = "Inbox"

	maxMove       = 1000
	recentFolders = 6
)

// MaxBytes is the largest file that can be stored.
func (l *Library) MaxBytes() int64 { return l.maxBytes }

// AddToInbox stores contents that came through the app. Other uploads go
// straight to storage, which takes more steps than a simple client can manage.
func (l *Library) AddToInbox(ctx context.Context, name, contentType string, size int64, contents io.ReadSeeker) (File, error) {
	if kind := cleanContentType(contentType); kind == "application/octet-stream" {
		// Phones do not always say what they are sending.
		contentType = mime.TypeByExtension(strings.ToLower(path.Ext(name)))
	}
	id, contentType, err := l.recordUpload(ctx, NewUpload{
		Folder: InboxFolder, Name: name, Size: size, ContentType: contentType, OnConflict: "keep_both",
	}, nil)
	if err != nil {
		return File{}, err
	}
	if err := l.store.Write(ctx, id, contentType, size, contents); err != nil {
		return File{}, err
	}
	return l.FinishUpload(ctx, id)
}

// MoveFiles moves all the files or, if a name is taken, none of them.
func (l *Library) MoveFiles(ctx context.Context, ids []string, folder string) error {
	folder, err := cleanFolder(folder)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return invalid("Choose some files to move.")
	}
	if len(ids) > maxMove {
		return invalid(fmt.Sprintf("Up to %d files can be moved at once.", maxMove))
	}
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT f.name FROM files f WHERE `+live+` AND f.id = ANY ($1::uuid[]) ORDER BY f.id FOR UPDATE`, ids)
		if err != nil {
			return notFound(err)
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return notFound(err)
		}
		if len(names) == 0 {
			return ErrNotFound
		}
		seen := make(map[string]bool, len(names))
		for _, name := range names {
			if seen[name] {
				return invalid(fmt.Sprintf("Two of these files are called “%s”. Nothing was moved.", name))
			}
			seen[name] = true
		}
		rows, err = tx.Query(ctx, `SELECT f.name FROM files f WHERE `+live+` AND f.folder = $1
			AND f.name = ANY ($2) AND f.id <> ALL ($3::uuid[]) ORDER BY f.name LIMIT 1`, folder, names, ids)
		if err != nil {
			return fmt.Errorf("check names: %w", err)
		}
		taken, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("check names: %w", err)
		}
		if len(taken) > 0 {
			return invalid(fmt.Sprintf("That folder already has a file called “%s”. Nothing was moved.", taken[0]))
		}
		_, err = tx.Exec(ctx, `UPDATE files f SET folder = $1, moved_at = now()
			WHERE `+live+` AND f.id = ANY ($2::uuid[]) AND f.folder <> $1`, folder, ids)
		return err
	})
	if isUniqueViolation(err) {
		return ErrConflict
	}
	return err
}

// RecentFolders are those files were last moved into, latest first.
func (l *Library) RecentFolders(ctx context.Context) ([]string, error) {
	rows, err := l.db.Query(ctx, `SELECT f.folder FROM files f
		WHERE `+live+` AND f.moved_at IS NOT NULL AND f.folder NOT IN ('', $1, $2)
		GROUP BY f.folder ORDER BY max(f.moved_at) DESC, f.folder LIMIT $3`, InboxFolder, PastesFolder, recentFolders)
	if err != nil {
		return nil, fmt.Errorf("list recent folders: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ViewURL opens a PDF in the browser instead of downloading it. Other types are
// refused, as some could run as a page. Web pages are shown with Page.
func (l *Library) ViewURL(ctx context.Context, id string) (string, error) {
	file, err := l.File(ctx, id)
	if err != nil {
		return "", err
	}
	if file.ContentType != "application/pdf" {
		return "", invalid("This type of file can't be shown.")
	}
	return l.store.ViewURL(ctx, id, file.Name, file.ContentType)
}
