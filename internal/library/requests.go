package library

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrDecided is for a request that is no longer waiting for an answer.
var ErrDecided = errors.New("request already decided")

const logLimit = 500

// Request is an agent asking for one of its files to be shared.
type Request struct {
	ID          string    `json:"id"`
	Agent       string    `json:"agent"`
	FileID      string    `json:"file_id"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	ContentType string    `json:"content_type"`
	Seconds     int64     `json:"seconds"`
	Reason      string    `json:"reason"`
	Title       string    `json:"title"`
	CreatedAt   time.Time `json:"created_at"`
	// Status is pending, approved, dismissed or withdrawn, or else "ended" once
	// an approved link has gone, or "deleted" if the file went first.
	Status string `json:"status"`
	// Share is set while an approved link works.
	Share *Share `json:"share"`
}

// StartAgentUpload puts the file in the agent's own folder and never replaces
// anything there.
func (l *Library) StartAgentUpload(ctx context.Context, agentID, label string, request NewUpload) (Upload, error) {
	request.Folder = label
	request.OnConflict = "keep_both"
	return l.startUpload(ctx, request, &agentID)
}

func (l *Library) FinishAgentUpload(ctx context.Context, agentID, id string) (File, error) {
	if err := l.checkAgentFile(ctx, agentID, id); err != nil {
		return File{}, err
	}
	return l.FinishUpload(ctx, id)
}

func (l *Library) checkAgentFile(ctx context.Context, agentID, id string) error {
	var found string
	return notFound(l.db.QueryRow(ctx, `SELECT id::text FROM files WHERE id = $1 AND agent_id = $2`, id, agentID).Scan(&found))
}

// RequestShare asks the user to approve a link. Asking again about a file that
// is still waiting gives the same request.
func (l *Library) RequestShare(ctx context.Context, agentID, fileID string, lifetime time.Duration, reason, title string) (Request, error) {
	if err := checkLifetime(lifetime); err != nil {
		return Request{}, err
	}
	reason, err := cleanNote(reason)
	if err != nil {
		return Request{}, err
	}
	title, err = cleanTitle(title)
	if err != nil {
		return Request{}, err
	}
	if err := l.checkAgentFile(ctx, agentID, fileID); err != nil {
		return Request{}, err
	}
	var id string
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		// Also keeps two requests for the same file from both being recorded.
		if err := lockLive(ctx, tx, fileID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT id::text FROM share_requests WHERE file_id = $1 AND status = 'pending'`, fileID).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO share_requests (agent_id, file_id, seconds, reason, title)
			VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
			agentID, fileID, int64(lifetime/time.Second), reason, title).Scan(&id); err != nil {
			return fmt.Errorf("record request: %w", err)
		}
		return logRequest(ctx, tx, "requested", id)
	})
	if err != nil {
		return Request{}, err
	}
	return l.Request(ctx, id)
}

func (l *Library) Request(ctx context.Context, id string) (Request, error) {
	return one(l.requests(ctx, `WHERE r.id = $1`, id))
}

func (l *Library) AgentRequest(ctx context.Context, agentID, id string) (Request, error) {
	return one(l.requests(ctx, `WHERE r.id = $1 AND r.agent_id = $2`, id, agentID))
}

func (l *Library) AgentRequests(ctx context.Context, agentID string) ([]Request, error) {
	return l.requests(ctx, `WHERE r.agent_id = $1 ORDER BY r.created_at DESC LIMIT $2`, agentID, logLimit)
}

// PendingRequests are those the user can still approve.
func (l *Library) PendingRequests(ctx context.Context) ([]Request, error) {
	return l.requests(ctx, `WHERE r.status = 'pending' AND `+live+` ORDER BY r.created_at DESC`)
}

func one(requests []Request, err error) (Request, error) {
	if err != nil {
		return Request{}, notFound(err)
	}
	if len(requests) == 0 {
		return Request{}, ErrNotFound
	}
	return requests[0], nil
}

func (l *Library) requests(ctx context.Context, clause string, args ...any) ([]Request, error) {
	rows, err := l.db.Query(ctx, `
		SELECT r.id::text, a.label, f.id::text, f.name, f.size, f.content_type, r.seconds, r.reason, r.title, r.created_at,
			CASE WHEN r.status = 'pending' AND f.deleted_at IS NOT NULL THEN 'deleted'
				WHEN r.status = 'approved' AND s.token IS NULL THEN 'ended'
				ELSE r.status END,
			s.token, s.name, s.title, s.size, s.created_at, s.expires_at
		FROM share_requests r
		JOIN agents a ON a.id = r.agent_id
		JOIN files f ON f.id = r.file_id
		LEFT JOIN shares s ON s.token = r.share_token AND (s.expires_at IS NULL OR s.expires_at > now())
		`+clause, args...)
	if err != nil {
		return nil, fmt.Errorf("list requests: %w", err)
	}
	requests, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Request, error) {
		var request Request
		var token, name, title *string
		var size *int64
		var created, expires *time.Time
		err := row.Scan(&request.ID, &request.Agent, &request.FileID, &request.Name, &request.Size, &request.ContentType,
			&request.Seconds, &request.Reason, &request.Title, &request.CreatedAt, &request.Status, &token, &name, &title, &size, &created, &expires)
		if err == nil && token != nil {
			request.Share = &Share{Token: *token, FileID: &request.FileID, Name: *name, Title: *title, Size: *size, CreatedAt: *created, ExpiresAt: expires}
		}
		return request, err
	})
	if err != nil {
		return nil, fmt.Errorf("list requests: %w", err)
	}
	return requests, nil
}

// Approve creates the link. The user may choose a different lifetime and title
// from those asked for.
func (l *Library) Approve(ctx context.Context, id string, lifetime time.Duration, title string) (Request, error) {
	request, err := l.Request(ctx, id)
	if err != nil {
		return Request{}, err
	}
	_, err = l.createShare(ctx, request.FileID, lifetime, title, func(tx pgx.Tx, share Share) error {
		tag, err := tx.Exec(ctx, `UPDATE share_requests SET status = 'approved', share_token = $2
			WHERE id = $1 AND status = 'pending'`, id, share.Token)
		if err != nil {
			return fmt.Errorf("approve request: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrDecided
		}
		return logRequest(ctx, tx, "approved", id)
	})
	if err != nil {
		return Request{}, err
	}
	return l.Request(ctx, id)
}

func (l *Library) Dismiss(ctx context.Context, id string) error {
	return l.close(ctx, id, "dismissed")
}

// Withdraw cancels an agent's own request, or revokes the link it led to.
func (l *Library) Withdraw(ctx context.Context, agentID, id string) error {
	request, err := l.AgentRequest(ctx, agentID, id)
	if err != nil {
		return err
	}
	if request.Share != nil {
		return l.removeShare(ctx, request.Share.Token, "withdrawn", &request.Agent)
	}
	return l.close(ctx, id, "withdrawn")
}

func (l *Library) close(ctx context.Context, id, status string) error {
	return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		var pending bool
		err := tx.QueryRow(ctx, `SELECT status = 'pending' FROM share_requests WHERE id = $1 FOR UPDATE`, id).Scan(&pending)
		if err != nil {
			return notFound(err)
		}
		if !pending {
			return ErrDecided
		}
		if _, err := tx.Exec(ctx, `UPDATE share_requests SET status = $2 WHERE id = $1`, id, status); err != nil {
			return fmt.Errorf("close request: %w", err)
		}
		return logRequest(ctx, tx, status, id)
	})
}

type LogEntry struct {
	ID        int64      `json:"id"`
	At        time.Time  `json:"at"`
	Event     string     `json:"event"`
	Agent     *string    `json:"agent"`
	Name      string     `json:"name"`
	Size      int64      `json:"size"`
	Reason    string     `json:"reason"`
	Token     *string    `json:"token"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// Log lists the latest entries before the given one, or the latest of all for
// zero.
func (l *Library) Log(ctx context.Context, before int64) ([]LogEntry, error) {
	rows, err := l.db.Query(ctx, `SELECT id, at, event, agent, name, size, reason, token, expires_at FROM share_log
		WHERE $1 = 0 OR id < $1 ORDER BY id DESC LIMIT $2`, before, logLimit)
	if err != nil {
		return nil, fmt.Errorf("read share log: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[LogEntry])
}

// The log is written in the same transaction as the change it describes, so
// neither can happen without the other.

func logRequest(ctx context.Context, tx pgx.Tx, event, id string) error {
	_, err := tx.Exec(ctx, `INSERT INTO share_log (event, agent, file_id, name, size, reason, token, expires_at)
		SELECT $1, a.label, f.id, f.name, f.size, r.reason, s.token, s.expires_at
		FROM share_requests r JOIN agents a ON a.id = r.agent_id JOIN files f ON f.id = r.file_id
		LEFT JOIN shares s ON s.token = r.share_token WHERE r.id = $2`, event, id)
	if err != nil {
		return fmt.Errorf("write share log: %w", err)
	}
	return nil
}

func logShare(ctx context.Context, tx pgx.Tx, event string, agent *string, token string) error {
	_, err := tx.Exec(ctx, `INSERT INTO share_log (event, agent, file_id, name, size, token, expires_at)
		SELECT $1, $2, file_id, name, size, token, expires_at FROM shares WHERE token = $3`, event, agent, token)
	if err != nil {
		return fmt.Errorf("write share log: %w", err)
	}
	return nil
}
