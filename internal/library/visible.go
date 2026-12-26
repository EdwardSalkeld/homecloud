package library

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// visible picks the files agents may know about. Pastes are left out because
// knowing the ID of one is enough to read it.
const visible = live + ` AND f.folder <> '` + PastesFolder + `' AND NOT starts_with(f.folder, '` + PastesFolder + `/')
	AND NOT EXISTS (SELECT 1 FROM hidden_folders h WHERE f.folder = h.folder OR starts_with(f.folder, h.folder || '/'))`

// AgentFile is all an agent can see of a file without asking. It leaves out
// the note, which can say anything.
type AgentFile struct {
	ID          string     `json:"id"`
	Folder      string     `json:"folder"`
	Name        string     `json:"name"`
	Size        int64      `json:"size"`
	ContentType string     `json:"content_type"`
	CreatedAt   time.Time  `json:"created_at"`
	ModifiedAt  *time.Time `json:"modified_at"`
}

// AgentFiles lists files in a folder and those inside it, or everywhere for the
// empty string. A query narrows them down without revealing what notes say.
func (l *Library) AgentFiles(ctx context.Context, folder, query string) ([]AgentFile, error) {
	folder, err := cleanFolder(folder)
	if err != nil {
		return nil, err
	}
	words, patterns := searchWords(query)
	rows, err := l.db.Query(ctx, `
		SELECT f.id::text, f.folder, f.name, f.size, f.content_type, f.created_at, f.modified_at
		FROM files f WHERE `+visible+`
			AND ($1 = '' OR f.folder = $1 OR starts_with(f.folder, $1 || '/'))
			AND ((f.folder || '/' || f.name) ILIKE ALL ($2) OR word_similarity($3, f.name) > 0.5)
		ORDER BY lower(f.folder), f.folder, lower(f.name), f.name`, folder, patterns, words)
	if err != nil {
		return nil, fmt.Errorf("list files for agent: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[AgentFile])
}

func (l *Library) HiddenFolders(ctx context.Context) ([]string, error) {
	rows, err := l.db.Query(ctx, `SELECT folder FROM hidden_folders ORDER BY lower(folder), folder`)
	if err != nil {
		return nil, fmt.Errorf("list hidden folders: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// HideFolder keeps a folder and everything in it from agents, or stops doing
// so. The folder may not exist yet.
func (l *Library) HideFolder(ctx context.Context, folder string, hide bool) error {
	folder, err := cleanFolder(folder)
	if err != nil {
		return err
	}
	if folder == "" {
		return invalid("Choose a folder.")
	}
	statement := `DELETE FROM hidden_folders WHERE folder = $1`
	if hide {
		statement = `INSERT INTO hidden_folders (folder) VALUES ($1) ON CONFLICT DO NOTHING`
	}
	if _, err := l.db.Exec(ctx, statement, folder); err != nil {
		return fmt.Errorf("change hidden folders: %w", err)
	}
	return nil
}

// moveHidden keeps a renamed folder hidden, along with those inside it.
func moveHidden(ctx context.Context, tx pgx.Tx, from, to string) error {
	if from == to {
		return nil
	}
	_, err := tx.Exec(ctx, `
		WITH moved AS (DELETE FROM hidden_folders WHERE folder = $1 OR starts_with(folder, $1 || '/') RETURNING folder)
		INSERT INTO hidden_folders (folder) SELECT $2 || substr(folder, length($1) + 1) FROM moved
		ON CONFLICT DO NOTHING`, from, to)
	if err != nil {
		return fmt.Errorf("move hidden folders: %w", err)
	}
	return nil
}

// Suggestion is where an agent thinks a file in the inbox belongs.
type Suggestion struct {
	FileID string `json:"file_id"`
	Agent  string `json:"agent"`
	Folder string `json:"folder"`
	Name   string `json:"name"`
}

// Suggest changes nothing about the file. The user decides when sorting it.
func (l *Library) Suggest(ctx context.Context, agentID, fileID, folder, name string) error {
	folder, err := cleanFolder(folder)
	if err != nil {
		return err
	}
	if name, err = cleanName(name); err != nil {
		return err
	}
	if folder == "" || folder == InboxFolder {
		return invalid("Suggest a folder to move the file to.")
	}
	tag, err := l.db.Exec(ctx, `INSERT INTO filing_suggestions (file_id, agent_id, folder, name)
		SELECT f.id, $2, $3, $4 FROM files f WHERE f.id = $1 AND f.folder = $5 AND `+visible+`
		ON CONFLICT (file_id) DO UPDATE SET agent_id = excluded.agent_id, folder = excluded.folder, name = excluded.name`,
		fileID, agentID, folder, name, InboxFolder)
	if err != nil {
		return notFound(fmt.Errorf("suggest folder: %w", err))
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (l *Library) Suggestions(ctx context.Context) ([]Suggestion, error) {
	rows, err := l.db.Query(ctx, `SELECT s.file_id::text, a.label, s.folder, s.name FROM filing_suggestions s
		JOIN agents a ON a.id = s.agent_id JOIN files f ON f.id = s.file_id
		WHERE f.folder = $1 AND `+live, InboxFolder)
	if err != nil {
		return nil, fmt.Errorf("list suggestions: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Suggestion])
}
