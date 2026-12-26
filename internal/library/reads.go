package library

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	maxReadFiles    = 100
	maxReadLifetime = 7 * 24 * time.Hour
)

// ReadRequest is an agent asking to read some files.
type ReadRequest struct {
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`
	Reason    string    `json:"reason"`
	Seconds   int64     `json:"seconds"`
	CreatedAt time.Time `json:"created_at"`
	// Status is pending, approved, dismissed or withdrawn, or else "ended" once
	// the time allowed is over.
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at"`
	Files     []ReadFile `json:"files"`
}

type ReadFile struct {
	ID          string `json:"id"`
	Folder      string `json:"folder"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
	Allowed     bool   `json:"allowed"`
	// Available is false if it is in the trash or has been hidden since.
	Available bool `json:"available"`
}

// Contents is where an agent can fetch a file it may read.
type Contents struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
	URL         string `json:"url"`
}

func checkReadLifetime(lifetime time.Duration) error {
	if lifetime < minShareLifetime || lifetime > maxReadLifetime {
		return invalid("Access can last from a minute to 7 days.")
	}
	return nil
}

// AskToRead asks the user to let an agent read files. If it may not know about
// one of them, that one does not exist as far as it is told.
func (l *Library) AskToRead(ctx context.Context, agentID string, fileIDs []string, lifetime time.Duration, reason string) (ReadRequest, error) {
	if err := checkReadLifetime(lifetime); err != nil {
		return ReadRequest{}, err
	}
	reason, err := cleanNote(reason)
	if err != nil {
		return ReadRequest{}, err
	}
	if reason == "" {
		return ReadRequest{}, invalid("Give a reason for reading the files.")
	}
	if len(fileIDs) == 0 || len(fileIDs) > maxReadFiles {
		return ReadRequest{}, invalid(fmt.Sprintf("Ask for between 1 and %d files.", maxReadFiles))
	}
	var id string
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO read_requests (agent_id, seconds, reason) VALUES ($1, $2, $3) RETURNING id::text`,
			agentID, int64(lifetime/time.Second), reason).Scan(&id); err != nil {
			return fmt.Errorf("record read request: %w", err)
		}
		var found, wanted int
		err := tx.QueryRow(ctx, `
			WITH wanted AS (SELECT DISTINCT unnest($2::uuid[]) AS id),
			added AS (INSERT INTO read_request_files (request_id, file_id)
				SELECT $1, f.id FROM files f JOIN wanted USING (id) WHERE `+visible+` RETURNING 1)
			SELECT (SELECT count(*) FROM added), (SELECT count(*) FROM wanted)`, id, fileIDs).Scan(&found, &wanted)
		if err != nil {
			return notFound(err)
		}
		if found != wanted {
			return ErrNotFound
		}
		return logRead(ctx, tx, "requested", id, nil)
	})
	if err != nil {
		return ReadRequest{}, err
	}
	return l.ReadRequest(ctx, id)
}

func (l *Library) ReadRequest(ctx context.Context, id string) (ReadRequest, error) {
	return oneRead(l.readRequests(ctx, `r.id = $1`, id))
}

func (l *Library) AgentReadRequest(ctx context.Context, agentID, id string) (ReadRequest, error) {
	return oneRead(l.readRequests(ctx, `r.id = $1 AND r.agent_id = $2`, id, agentID))
}

func (l *Library) AgentReadRequests(ctx context.Context, agentID string) ([]ReadRequest, error) {
	return l.readRequests(ctx, `r.agent_id = $1`, agentID)
}

// OpenReadRequests are those waiting for an answer or giving access now.
func (l *Library) OpenReadRequests(ctx context.Context) ([]ReadRequest, error) {
	return l.readRequests(ctx, `(r.status = 'pending' OR r.expires_at > now())`)
}

func oneRead(requests []ReadRequest, err error) (ReadRequest, error) {
	if err != nil {
		return ReadRequest{}, notFound(err)
	}
	if len(requests) == 0 {
		return ReadRequest{}, ErrNotFound
	}
	return requests[0], nil
}

func (l *Library) readRequests(ctx context.Context, condition string, args ...any) ([]ReadRequest, error) {
	rows, err := l.db.Query(ctx, `
		SELECT r.id::text, a.label, r.reason, r.seconds, r.created_at,
			CASE WHEN r.expires_at <= now() THEN 'ended' ELSE r.status END, r.expires_at,
			coalesce((SELECT json_agg(json_build_object('id', f.id, 'folder', f.folder, 'name', f.name, 'size', f.size,
					'content_type', f.content_type, 'allowed', rf.allowed, 'available', (`+visible+`))
					ORDER BY lower(f.folder), f.folder, lower(f.name), f.name)
				FROM read_request_files rf JOIN files f ON f.id = rf.file_id WHERE rf.request_id = r.id), '[]')
		FROM read_requests r JOIN agents a ON a.id = r.agent_id
		WHERE `+condition+` ORDER BY r.created_at DESC LIMIT `+fmt.Sprint(logLimit), args...)
	if err != nil {
		return nil, fmt.Errorf("list read requests: %w", err)
	}
	requests, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ReadRequest])
	if err != nil {
		return nil, fmt.Errorf("list read requests: %w", err)
	}
	return requests, nil
}

// ApproveRead lets the agent read the files chosen, out of those it asked for.
func (l *Library) ApproveRead(ctx context.Context, id string, fileIDs []string, lifetime time.Duration) (ReadRequest, error) {
	if err := checkReadLifetime(lifetime); err != nil {
		return ReadRequest{}, err
	}
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		if err := lockPendingRead(ctx, tx, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE read_request_files SET allowed = true WHERE request_id = $1 AND file_id = ANY ($2::uuid[])`, id, fileIDs)
		if err != nil {
			return notFound(err)
		}
		if tag.RowsAffected() == 0 {
			return invalid("Choose at least one file, or dismiss the request.")
		}
		if _, err := tx.Exec(ctx, `UPDATE read_requests SET status = 'approved', expires_at = $2 WHERE id = $1`,
			id, time.Now().Add(lifetime)); err != nil {
			return fmt.Errorf("approve read request: %w", err)
		}
		return logRead(ctx, tx, "approved", id, nil)
	})
	if err != nil {
		return ReadRequest{}, err
	}
	return l.ReadRequest(ctx, id)
}

func (l *Library) DismissRead(ctx context.Context, id string) error {
	return l.closeRead(ctx, id, "dismissed")
}

// EndRead stops access before its time is up.
func (l *Library) EndRead(ctx context.Context, id string) error { return l.endRead(ctx, id, "ended") }

// WithdrawRead cancels an agent's own request, or gives up the access it led to.
func (l *Library) WithdrawRead(ctx context.Context, agentID, id string) error {
	request, err := l.AgentReadRequest(ctx, agentID, id)
	if err != nil {
		return err
	}
	if request.Status == "approved" {
		return l.endRead(ctx, id, "withdrawn")
	}
	return l.closeRead(ctx, id, "withdrawn")
}

func (l *Library) closeRead(ctx context.Context, id, status string) error {
	return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		if err := lockPendingRead(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE read_requests SET status = $2 WHERE id = $1`, id, status); err != nil {
			return fmt.Errorf("close read request: %w", err)
		}
		return logRead(ctx, tx, status, id, nil)
	})
}

func (l *Library) endRead(ctx context.Context, id, event string) error {
	return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE read_requests SET expires_at = now() WHERE id = $1 AND expires_at > now()`, id)
		if err != nil {
			return notFound(err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return logRead(ctx, tx, event, id, nil)
	})
}

func lockPendingRead(ctx context.Context, tx pgx.Tx, id string) error {
	var pending bool
	err := tx.QueryRow(ctx, `SELECT status = 'pending' FROM read_requests WHERE id = $1 FOR UPDATE`, id).Scan(&pending)
	if err != nil {
		return notFound(err)
	}
	if !pending {
		return ErrDecided
	}
	return nil
}

// Contents gives an agent a short-lived address for a file it may read, and
// notes that it did.
func (l *Library) Contents(ctx context.Context, agentID, requestID, fileID string) (Contents, error) {
	var contents Contents
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		// The lock means that ending access takes effect before or after this,
		// not halfway through.
		err := tx.QueryRow(ctx, `SELECT f.name, f.size, f.content_type FROM read_requests r
			JOIN read_request_files rf ON rf.request_id = r.id JOIN files f ON f.id = rf.file_id
			WHERE r.id = $1 AND f.id = $2 AND r.agent_id = $3
				AND r.status = 'approved' AND r.expires_at > now() AND rf.allowed AND `+visible+`
			FOR SHARE OF r`, requestID, fileID, agentID).Scan(&contents.Name, &contents.Size, &contents.ContentType)
		if err != nil {
			return notFound(err)
		}
		if contents.URL, err = l.store.DownloadURL(ctx, fileID, contents.Name); err != nil {
			return err
		}
		return logRead(ctx, tx, "read", requestID, &fileID)
	})
	if err != nil {
		return Contents{}, err
	}
	return contents, nil
}

type ReadLogEntry struct {
	ID        int64      `json:"id"`
	At        time.Time  `json:"at"`
	Event     string     `json:"event"`
	Agent     string     `json:"agent"`
	Files     []string   `json:"files"`
	Reason    string     `json:"reason"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// ReadLog works like Log.
func (l *Library) ReadLog(ctx context.Context, before int64) ([]ReadLogEntry, error) {
	rows, err := l.db.Query(ctx, `SELECT id, at, event, agent, files, reason, expires_at FROM read_log
		WHERE $1 = 0 OR id < $1 ORDER BY id DESC LIMIT $2`, before, logLimit)
	if err != nil {
		return nil, fmt.Errorf("read the read log: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ReadLogEntry])
}

// logRead records one file, or else those the event is about: the ones allowed,
// or all of them if none has been.
func logRead(ctx context.Context, tx pgx.Tx, event, requestID string, fileID *string) error {
	tag, err := tx.Exec(ctx, `
		WITH chosen AS (
			SELECT ltrim(f.folder || '/' || f.name, '/') AS path, rf.allowed, bool_or(rf.allowed) OVER () AS any_allowed
			FROM read_request_files rf JOIN files f ON f.id = rf.file_id
			WHERE rf.request_id = $2 AND ($3::uuid IS NULL OR f.id = $3))
		INSERT INTO read_log (event, agent, request_id, files, reason, expires_at)
		SELECT $1, a.label, r.id,
			coalesce((SELECT array_agg(path ORDER BY path) FROM chosen WHERE allowed OR NOT any_allowed), '{}'),
			r.reason, r.expires_at
		FROM read_requests r JOIN agents a ON a.id = r.agent_id WHERE r.id = $2`, event, requestID, fileID)
	if err != nil {
		return fmt.Errorf("write read log: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.New("write read log: the request has gone")
	}
	return nil
}
