package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Device is something that can add files to the inbox, and nothing else.
type Device struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// AddDevice returns the device's token, which cannot be shown again.
func (a *Auth) AddDevice(ctx context.Context, label string) (string, error) {
	token := newSecret()
	_, err := a.db.Exec(ctx, `INSERT INTO inbox_devices (label, token_hash) VALUES ($1, $2)`, cleanLabel(label), hash(token))
	if err != nil {
		return "", fmt.Errorf("add device: %w", err)
	}
	return token, nil
}

// CheckDevice notes that the token was used, and refuses one it does not know.
func (a *Auth) CheckDevice(ctx context.Context, token string) error {
	var id string
	err := a.db.QueryRow(ctx, `UPDATE inbox_devices SET last_used_at = now() WHERE token_hash = $1
		RETURNING id::text`, hash(token)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrDenied
	}
	if err != nil {
		return fmt.Errorf("check device: %w", err)
	}
	return nil
}

func (a *Auth) Devices(ctx context.Context) ([]Device, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text, label, created_at, last_used_at FROM inbox_devices ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Device])
}

func (a *Auth) RemoveDevice(ctx context.Context, id string) error {
	tag, err := a.db.Exec(ctx, `DELETE FROM inbox_devices WHERE id::text = $1`, id)
	if err != nil {
		return fmt.Errorf("remove device: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
