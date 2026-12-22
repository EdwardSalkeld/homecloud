package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrAgentLabel = errors.New("an agent's name can be up to 50 letters, digits, spaces, hyphens and underscores")

	agentLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9 _-]{0,48}[A-Za-z0-9])?$`)
)

type Agent struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// CreateAgent returns the token for an agent. An agent that already exists
// keeps its files and requests, and its old token stops working.
func (a *Auth) CreateAgent(ctx context.Context, label string) (string, error) {
	if !agentLabel.MatchString(label) {
		return "", ErrAgentLabel
	}
	token := newSecret()
	_, err := a.db.Exec(ctx, `INSERT INTO agents (label, token_hash) VALUES ($1, $2)
		ON CONFLICT (label) DO UPDATE SET token_hash = excluded.token_hash`, label, hash(token))
	if err != nil {
		return "", fmt.Errorf("create agent: %w", err)
	}
	return token, nil
}

// Agent finds whose token this is and notes that it was used.
func (a *Auth) Agent(ctx context.Context, token string) (Agent, error) {
	var agent Agent
	err := a.db.QueryRow(ctx, `UPDATE agents SET last_used_at = now() WHERE token_hash = $1
		RETURNING id::text, label, created_at, last_used_at`, hash(token)).
		Scan(&agent.ID, &agent.Label, &agent.CreatedAt, &agent.LastUsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Agent{}, ErrDenied
	}
	if err != nil {
		return Agent{}, fmt.Errorf("check agent: %w", err)
	}
	return agent, nil
}

func (a *Auth) Agents(ctx context.Context) ([]Agent, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text, label, created_at, last_used_at FROM agents ORDER BY label`)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Agent])
}

// RemoveAgent also drops its requests. Its files stay, as do links the user
// has approved.
func (a *Auth) RemoveAgent(ctx context.Context, id string) error {
	tag, err := a.db.Exec(ctx, `DELETE FROM agents WHERE id::text = $1`, id)
	if err != nil {
		return fmt.Errorf("remove agent: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
