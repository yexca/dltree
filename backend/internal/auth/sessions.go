// Package auth holds the admin password sessions, the sign-in throttle, and
// the Work Index token records (api_tokens). docs/design/overview.md#security-model
// is the specification.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/yexca/dltree/backend/internal/store"
)

const (
	// CookieName is the admin session cookie.
	CookieName = "dltree_session"
	// SessionTTL is the sliding session lifetime.
	SessionTTL = 30 * 24 * time.Hour
	// RefreshEvery bounds how often a session's last_seen_at is written.
	RefreshEvery = time.Hour
	// BestEffortTimeout bounds writes that a request does not wait for. An
	// import can hold the writer for a minute, so they give up quickly.
	BestEffortTimeout = 2 * time.Second
)

// ErrWrongPassword means the password did not match.
var ErrWrongPassword = errors.New("auth: wrong password")

// Sessions manages admin sessions in admin_sessions. A session id is stored
// only as a hash that also covers the password (hashID).
type Sessions struct {
	db       *store.DB
	password string
	now      func() time.Time

	mu         sync.Mutex
	refreshing map[string]bool
	wg         sync.WaitGroup
}

// NewSessions returns a session manager. An empty password means no sign-in
// is required.
func NewSessions(db *store.DB, password string) *Sessions {
	return &Sessions{db: db, password: password, now: time.Now, refreshing: map[string]bool{}}
}

// SetClock replaces the clock; tests use it.
func (s *Sessions) SetClock(now func() time.Time) { s.now = now }

// Required reports whether a password is configured.
func (s *Sessions) Required() bool { return s.password != "" }

// CheckPassword compares password with the configured one in constant time
// (both sides are hashed first, so their lengths do not leak).
func (s *Sessions) CheckPassword(password string) bool {
	want := sha256.Sum256([]byte(s.password))
	got := sha256.Sum256([]byte(password))
	return subtle.ConstantTimeCompare(want[:], got[:]) == 1 && s.password != ""
}

// Create stores a new session and returns its id (the cookie value) and its
// expiry.
func (s *Sessions) Create(ctx context.Context) (id string, expires time.Time, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", time.Time{}, fmt.Errorf("auth: session id: %w", err)
	}
	id = base64.RawURLEncoding.EncodeToString(b[:])
	now := s.now()
	expires = now.Add(SessionTTL)
	_, err = s.db.Write.ExecContext(ctx,
		`INSERT INTO admin_sessions(id_hash, created_at, last_seen_at, expires_at) VALUES (?, ?, ?, ?)`,
		s.hashID(id), store.Timestamp(now), store.Timestamp(now), store.Timestamp(expires))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("auth: create session: %w", err)
	}
	return id, expires, nil
}

// Validation is the result of Validate.
type Validation struct {
	Valid bool
	// Refreshed is set when this call extended the session; the caller sends
	// the cookie again with the new expiry.
	Refreshed bool
	Expires   time.Time
}

// Validate reports whether id names a live session. It reads only. When the
// session was last seen more than RefreshEvery ago, it extends the session in
// the background (best effort, BestEffortTimeout) and reports Refreshed.
func (s *Sessions) Validate(ctx context.Context, id string) (Validation, error) {
	if id == "" {
		return Validation{}, nil
	}
	h := s.hashID(id)
	var lastSeen, expires string
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT last_seen_at, expires_at FROM admin_sessions WHERE id_hash = ?`, h).Scan(&lastSeen, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Validation{}, nil
	}
	if err != nil {
		return Validation{}, fmt.Errorf("auth: read session: %w", err)
	}
	now := s.now()
	exp, err := store.ParseTimestamp(expires)
	if err != nil || !now.Before(exp) {
		return Validation{}, nil
	}
	seen, err := store.ParseTimestamp(lastSeen)
	if err == nil && now.Sub(seen) < RefreshEvery {
		return Validation{Valid: true, Expires: exp}, nil
	}
	newExp := now.Add(SessionTTL)
	s.refresh(h, now, newExp)
	return Validation{Valid: true, Refreshed: true, Expires: newExp}, nil
}

// refresh writes last_seen_at and the new expiry off the request path. At
// most one refresh per session runs at a time.
func (s *Sessions) refresh(h string, now, expires time.Time) {
	s.mu.Lock()
	if s.refreshing[h] {
		s.mu.Unlock()
		return
	}
	s.refreshing[h] = true
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.refreshing, h)
			s.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), BestEffortTimeout)
		defer cancel()
		if _, err := s.db.Write.ExecContext(ctx,
			`UPDATE admin_sessions SET last_seen_at = ?, expires_at = ? WHERE id_hash = ?`,
			store.Timestamp(now), store.Timestamp(expires), h); err != nil {
			slog.Debug("session refresh skipped", "err", err)
		}
	}()
}

// Wait waits for background refreshes; tests and shutdown use it.
func (s *Sessions) Wait() { s.wg.Wait() }

// Delete removes the session named by id. An unknown id is not an error.
func (s *Sessions) Delete(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	if _, err := s.db.Write.ExecContext(ctx, `DELETE FROM admin_sessions WHERE id_hash = ?`, s.hashID(id)); err != nil {
		return fmt.Errorf("auth: delete session: %w", err)
	}
	return nil
}

// DeleteExpired removes expired sessions and returns how many it removed.
func (s *Sessions) DeleteExpired(ctx context.Context) (int64, error) {
	res, err := s.db.Write.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at <= ?`, store.Timestamp(s.now()))
	if err != nil {
		return 0, fmt.Errorf("auth: delete expired sessions: %w", err)
	}
	return res.RowsAffected()
}

// hashID is the lowercase hex HMAC-SHA-256 of the password, keyed with the
// session id. A session made under another password has another hash, so
// changing the password ends every session. The key is 32 random bytes that
// are stored nowhere, so a row gives no way to guess the password.
func (s *Sessions) hashID(id string) string {
	mac := hmac.New(sha256.New, []byte(id))
	mac.Write([]byte(s.password))
	return hex.EncodeToString(mac.Sum(nil))
}
