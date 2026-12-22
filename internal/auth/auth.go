// Package auth logs in the store's one user with passkeys.
package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	SessionLifetime   = 30 * 24 * time.Hour
	enrolmentLifetime = 15 * time.Minute
	ceremonyLifetime  = 5 * time.Minute
	maxCeremonies     = 1000
	// Extending a session on every request would write to the database each time.
	sessionTouchInterval = time.Hour
	maxLabelLength       = 100
)

var (
	ErrDenied      = errors.New("not allowed")
	ErrNotFound    = errors.New("not found")
	ErrLastPasskey = errors.New("last passkey")
)

type Passkey struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	Current    bool       `json:"current"`
}

type Session struct {
	ID         string    `json:"id"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Current    bool      `json:"current"`

	passkeyID []byte
}

type Auth struct {
	db       *pgxpool.Pool
	webauthn *webauthn.WebAuthn
	origin   string

	mu         sync.Mutex
	ceremonies map[string]ceremony
}

type ceremony struct {
	data    webauthn.SessionData
	expires time.Time
}

func New(db *pgxpool.Pool, origin string) (*Auth, error) {
	parsed, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	relyingParty, err := webauthn.New(&webauthn.Config{
		RPID:          parsed.Hostname(),
		RPDisplayName: "Homecloud",
		RPOrigins:     []string{origin},
	})
	if err != nil {
		return nil, fmt.Errorf("configure passkeys: %w", err)
	}
	return &Auth{db: db, webauthn: relyingParty, origin: origin, ceremonies: map[string]ceremony{}}, nil
}

// Enrol creates a one-time link that can register a passkey without logging
// in. It replaces any earlier link.
func (a *Auth) Enrol(ctx context.Context) (string, error) {
	token := newSecret()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM enrolments`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO enrolments (token_hash, expires_at) VALUES ($1, $2)`,
			hash(token), time.Now().Add(enrolmentLifetime))
		return err
	})
	if err != nil {
		return "", fmt.Errorf("create enrolment link: %w", err)
	}
	// In the fragment, the token never reaches a server log.
	return a.origin + "/enrol#" + token, nil
}

func (a *Auth) BeginLogin() (*protocol.CredentialAssertion, string, error) {
	options, data, err := a.webauthn.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", fmt.Errorf("start login: %w", err)
	}
	return options, a.remember(data), nil
}

// FinishLogin returns the token for a new session.
func (a *Auth) FinishLogin(ctx context.Context, ceremonyID string, response []byte, userAgent string) (string, error) {
	data, ok := a.recall(ceremonyID)
	if !ok {
		return "", ErrDenied
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(bytes.NewReader(response))
	if err != nil {
		return "", denied("parse login", err)
	}
	owner, err := a.owner(ctx)
	if err != nil {
		return "", err
	}
	_, credential, err := a.webauthn.ValidatePasskeyLogin(func(_, userHandle []byte) (webauthn.User, error) {
		if !bytes.Equal(userHandle, owner.WebAuthnID()) {
			return nil, ErrDenied
		}
		return owner, nil
	}, data, parsed)
	if err != nil {
		return "", denied("check login", err)
	}
	if credential.Authenticator.CloneWarning {
		return "", denied("check login", errors.New("the passkey's use counter went backwards"))
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return "", err
	}
	var token string
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE passkeys SET credential = $2, last_used_at = now() WHERE id = $1`, credential.ID, encoded)
		if err != nil {
			return fmt.Errorf("update passkey: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrDenied
		}
		token, err = startSession(ctx, tx, credential.ID, userAgent)
		return err
	})
	return token, err
}

// BeginEnrolment starts registering a passkey for whoever holds the link.
func (a *Auth) BeginEnrolment(ctx context.Context, token string) (*protocol.CredentialCreation, string, error) {
	var valid bool
	err := a.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM enrolments WHERE token_hash = $1 AND expires_at > now())`,
		hash(token)).Scan(&valid)
	if err != nil {
		return nil, "", fmt.Errorf("check enrolment link: %w", err)
	}
	if !valid {
		return nil, "", ErrDenied
	}
	return a.BeginRegistration(ctx)
}

// FinishEnrolment uses up the link, stores the passkey and logs in.
func (a *Auth) FinishEnrolment(ctx context.Context, token, ceremonyID, label string, response []byte, userAgent string) (string, error) {
	credential, err := a.register(ctx, ceremonyID, response)
	if err != nil {
		return "", err
	}
	var session string
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM enrolments WHERE token_hash = $1 AND expires_at > now()`, hash(token))
		if err != nil {
			return fmt.Errorf("use enrolment link: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrDenied
		}
		if err := storePasskey(ctx, tx, credential, label); err != nil {
			return err
		}
		session, err = startSession(ctx, tx, credential.ID, userAgent)
		return err
	})
	return session, err
}

// BeginRegistration is for a user who is already logged in.
func (a *Auth) BeginRegistration(ctx context.Context) (*protocol.CredentialCreation, string, error) {
	owner, err := a.owner(ctx)
	if err != nil {
		return nil, "", err
	}
	exclusions := make([]protocol.CredentialDescriptor, len(owner.credentials))
	for i, credential := range owner.credentials {
		exclusions[i] = credential.Descriptor()
	}
	options, data, err := a.webauthn.BeginRegistration(owner,
		webauthn.WithExclusions(exclusions),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		}))
	if err != nil {
		return nil, "", fmt.Errorf("start registration: %w", err)
	}
	return options, a.remember(data), nil
}

func (a *Auth) FinishRegistration(ctx context.Context, ceremonyID, label string, response []byte) error {
	credential, err := a.register(ctx, ceremonyID, response)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error { return storePasskey(ctx, tx, credential, label) })
}

func (a *Auth) register(ctx context.Context, ceremonyID string, response []byte) (*webauthn.Credential, error) {
	data, ok := a.recall(ceremonyID)
	if !ok {
		return nil, ErrDenied
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(bytes.NewReader(response))
	if err != nil {
		return nil, denied("parse registration", err)
	}
	owner, err := a.owner(ctx)
	if err != nil {
		return nil, err
	}
	credential, err := a.webauthn.CreateCredential(owner, data, parsed)
	if err != nil {
		return nil, denied("check registration", err)
	}
	return credential, nil
}

func (a *Auth) Session(ctx context.Context, token string) (Session, error) {
	if token == "" {
		return Session{}, ErrDenied
	}
	var session Session
	err := a.db.QueryRow(ctx, `SELECT id::text, user_agent, created_at, last_used_at, expires_at, passkey_id
		FROM sessions WHERE token_hash = $1 AND expires_at > now()`, hash(token)).
		Scan(&session.ID, &session.UserAgent, &session.CreatedAt, &session.LastUsedAt, &session.ExpiresAt, &session.passkeyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrDenied
	}
	if err != nil {
		return Session{}, fmt.Errorf("check session: %w", err)
	}
	return session, nil
}

// Touch extends a session in use and reports whether it did, in which case the
// cookie needs extending too.
func (a *Auth) Touch(ctx context.Context, session Session) (bool, error) {
	if time.Since(session.LastUsedAt) < sessionTouchInterval {
		return false, nil
	}
	_, err := a.db.Exec(ctx, `UPDATE sessions SET last_used_at = now(), expires_at = $2 WHERE id = $1`,
		session.ID, time.Now().Add(SessionLifetime))
	return err == nil, err
}

func (a *Auth) Sessions(ctx context.Context, current Session) ([]Session, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text, user_agent, created_at, last_used_at, expires_at
		FROM sessions WHERE expires_at > now() ORDER BY last_used_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Session, error) {
		var session Session
		err := row.Scan(&session.ID, &session.UserAgent, &session.CreatedAt, &session.LastUsedAt, &session.ExpiresAt)
		session.Current = session.ID == current.ID
		return session, err
	})
}

func (a *Auth) EndSession(ctx context.Context, id string) error {
	tag, err := a.db.Exec(ctx, `DELETE FROM sessions WHERE id::text = $1`, id)
	if err != nil {
		return fmt.Errorf("end session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (a *Auth) Passkeys(ctx context.Context, current Session) ([]Passkey, error) {
	rows, err := a.db.Query(ctx, `SELECT id, label, created_at, last_used_at FROM passkeys ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Passkey, error) {
		var id []byte
		var passkey Passkey
		err := row.Scan(&id, &passkey.Label, &passkey.CreatedAt, &passkey.LastUsedAt)
		passkey.ID = base64.RawURLEncoding.EncodeToString(id)
		passkey.Current = bytes.Equal(id, current.passkeyID)
		return passkey, err
	})
}

// RemovePasskey also ends the sessions the passkey started.
func (a *Auth) RemovePasskey(ctx context.Context, encodedID string) error {
	id, err := base64.RawURLEncoding.DecodeString(encodedID)
	if err != nil {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		// Two removals at once could otherwise each see the other's passkey.
		if _, err := tx.Exec(ctx, `LOCK TABLE passkeys IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return fmt.Errorf("lock passkeys: %w", err)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM passkeys WHERE id = $1`, id)
		if err != nil {
			return fmt.Errorf("remove passkey: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		var remaining int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM passkeys`).Scan(&remaining); err != nil {
			return fmt.Errorf("count passkeys: %w", err)
		}
		if remaining == 0 {
			return ErrLastPasskey
		}
		return nil
	})
}

func (a *Auth) Tidy(ctx context.Context) error {
	_, sessions := a.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	_, enrolments := a.db.Exec(ctx, `DELETE FROM enrolments WHERE expires_at <= now()`)
	return errors.Join(sessions, enrolments)
}

func storePasskey(ctx context.Context, tx pgx.Tx, credential *webauthn.Credential, label string) error {
	encoded, err := json.Marshal(credential)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO passkeys (id, credential, label) VALUES ($1, $2, $3)`,
		credential.ID, encoded, cleanLabel(label))
	if err != nil {
		return fmt.Errorf("store passkey: %w", err)
	}
	return nil
}

func startSession(ctx context.Context, tx pgx.Tx, passkeyID []byte, userAgent string) (string, error) {
	token := newSecret()
	_, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, passkey_id, user_agent, expires_at) VALUES ($1, $2, $3, $4)`,
		hash(token), passkeyID, truncate(userAgent, 500), time.Now().Add(SessionLifetime))
	if err != nil {
		return "", fmt.Errorf("start session: %w", err)
	}
	return token, nil
}

func (a *Auth) remember(data *webauthn.SessionData) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	oldest := ""
	for id, pending := range a.ceremonies {
		if pending.expires.Before(now) {
			delete(a.ceremonies, id)
		} else if oldest == "" || pending.expires.Before(a.ceremonies[oldest].expires) {
			oldest = id
		}
	}
	if len(a.ceremonies) >= maxCeremonies {
		delete(a.ceremonies, oldest)
	}
	id := newSecret()
	a.ceremonies[id] = ceremony{data: *data, expires: now.Add(ceremonyLifetime)}
	return id
}

// recall hands back a ceremony once only, so a response cannot be replayed.
func (a *Auth) recall(id string) (webauthn.SessionData, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	pending, ok := a.ceremonies[id]
	delete(a.ceremonies, id)
	return pending.data, ok && time.Now().Before(pending.expires)
}

func (a *Auth) owner(ctx context.Context) (owner, error) {
	rows, err := a.db.Query(ctx, `SELECT credential FROM passkeys`)
	if err != nil {
		return owner{}, fmt.Errorf("load passkeys: %w", err)
	}
	credentials, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (webauthn.Credential, error) {
		var encoded []byte
		var credential webauthn.Credential
		if err := row.Scan(&encoded); err != nil {
			return credential, err
		}
		return credential, json.Unmarshal(encoded, &credential)
	})
	if err != nil {
		return owner{}, fmt.Errorf("load passkeys: %w", err)
	}
	return owner{credentials: credentials}, nil
}

type owner struct{ credentials []webauthn.Credential }

func (owner) WebAuthnID() []byte                           { return []byte("homecloud-owner") }
func (owner) WebAuthnName() string                         { return "homecloud" }
func (owner) WebAuthnDisplayName() string                  { return "Homecloud" }
func (o owner) WebAuthnCredentials() []webauthn.Credential { return o.credentials }

func denied(step string, err error) error {
	detail := err.Error()
	var protocolErr *protocol.Error
	if errors.As(err, &protocolErr) && protocolErr.DevInfo != "" {
		detail += ": " + protocolErr.DevInfo
	}
	slog.Warn("passkey refused", "step", step, "error", detail)
	return ErrDenied
}

func cleanLabel(label string) string {
	label = truncate(strings.TrimSpace(label), maxLabelLength)
	if label == "" {
		return "Passkey"
	}
	return label
}

// truncate also drops anything Postgres would refuse to store as text.
func truncate(value string, limit int) string {
	runes := []rune(strings.ReplaceAll(strings.ToValidUTF8(value, ""), "\x00", ""))
	return string(runes[:min(len(runes), limit)])
}

func newSecret() string {
	raw := make([]byte, 32)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}
