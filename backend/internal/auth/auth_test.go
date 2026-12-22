package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/auth"
	"github.com/yexca/dltree/backend/internal/tokens"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

func TestCheckPassword(t *testing.T) {
	s := auth.NewSessions(nil, "example-password")
	if !s.Required() || !s.CheckPassword("example-password") || s.CheckPassword("example") || s.CheckPassword("") {
		t.Fatal("password check is wrong")
	}
	open := auth.NewSessions(nil, "")
	if open.Required() || open.CheckPassword("") {
		t.Fatal("an empty password must never match")
	}
}

func TestSessionLifecycle(t *testing.T) {
	db := workstest.OpenDB(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := auth.NewSessions(db, "pw")
	s.SetClock(func() time.Time { return now })

	id, exp, err := s.Create(ctx)
	if err != nil || id == "" || !exp.Equal(now.Add(auth.SessionTTL)) {
		t.Fatalf("create = %q, %v, %v", id, exp, err)
	}
	var stored string
	db.Read.QueryRow(`SELECT id_hash FROM admin_sessions`).Scan(&stored)
	if stored == id || len(stored) != 64 {
		t.Fatalf("session id stored in clear or not hashed: %q", stored)
	}

	v, err := s.Validate(ctx, id)
	if err != nil || !v.Valid || v.Refreshed {
		t.Fatalf("fresh session = %+v, %v", v, err)
	}
	if v, _ := s.Validate(ctx, "unknown"); v.Valid {
		t.Fatal("unknown id accepted")
	}
	if v, _ := s.Validate(ctx, ""); v.Valid {
		t.Fatal("empty id accepted")
	}

	// After an hour the session slides forward, written in the background.
	now = now.Add(2 * time.Hour)
	v, err = s.Validate(ctx, id)
	if err != nil || !v.Valid || !v.Refreshed || !v.Expires.Equal(now.Add(auth.SessionTTL)) {
		t.Fatalf("refresh = %+v, %v", v, err)
	}
	s.Wait()
	var lastSeen, expires string
	db.Read.QueryRow(`SELECT last_seen_at, expires_at FROM admin_sessions`).Scan(&lastSeen, &expires)
	if lastSeen != "2026-01-01T02:00:00Z" || expires != "2026-01-31T02:00:00Z" {
		t.Fatalf("after refresh: last_seen_at %s, expires_at %s", lastSeen, expires)
	}
	if v, _ := s.Validate(ctx, id); v.Refreshed {
		t.Fatal("refreshed twice within the hour")
	}

	// Expired sessions are invalid and DeleteExpired removes them.
	now = now.Add(auth.SessionTTL + time.Second)
	if v, _ := s.Validate(ctx, id); v.Valid {
		t.Fatal("expired session accepted")
	}
	if n, err := s.DeleteExpired(ctx); err != nil || n != 1 {
		t.Fatalf("delete expired = %d, %v", n, err)
	}

	id2, _, _ := s.Create(ctx)
	if err := s.Delete(ctx, id2); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Validate(ctx, id2); v.Valid {
		t.Fatal("deleted session accepted")
	}
}

func TestPasswordChangeEndsSessions(t *testing.T) {
	db := workstest.OpenDB(t)
	ctx := context.Background()
	id, _, err := auth.NewSessions(db, "example-old").Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := auth.NewSessions(db, "example-new").Validate(ctx, id); err != nil || v.Valid {
		t.Fatalf("session after a password change = %+v, %v", v, err)
	}
	// A restart with the same password keeps it.
	if v, err := auth.NewSessions(db, "example-old").Validate(ctx, id); err != nil || !v.Valid {
		t.Fatalf("session after a restart = %+v, %v", v, err)
	}
}

func TestSessionRefreshGivesUpWhileWriterIsBusy(t *testing.T) {
	db := workstest.OpenDB(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := auth.NewSessions(db, "pw")
	s.SetClock(func() time.Time { return now })
	id, _, _ := s.Create(ctx)

	// Hold the single writer connection, as an import does.
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	start := time.Now()
	v, err := s.Validate(ctx, id)
	if err != nil || !v.Valid {
		t.Fatalf("validate while busy = %+v, %v", v, err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("validate waited for the writer")
	}
	s.Wait()
	if waited := time.Since(start); waited > auth.BestEffortTimeout+time.Second {
		t.Fatalf("refresh waited %v", waited)
	}
	tx.Rollback()
}

func TestThrottle(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	th := auth.NewThrottle()
	th.SetClock(func() time.Time { return now })
	for i := 0; i < 5; i++ {
		if ok, _ := th.Allow("192.0.2.1"); !ok {
			t.Fatalf("attempt %d refused", i+1)
		}
		th.Fail("192.0.2.1")
		now = now.Add(time.Second)
	}
	ok, retry := th.Allow("192.0.2.1")
	if ok || retry != 55*time.Second {
		t.Fatalf("sixth attempt = %v, retry %v", ok, retry)
	}
	if ok, _ := th.Allow("192.0.2.2"); !ok {
		t.Fatal("another address refused")
	}
	now = now.Add(55 * time.Second)
	if ok, _ := th.Allow("192.0.2.1"); !ok {
		t.Fatal("still refused after the oldest failure aged out")
	}
	th.Fail("192.0.2.1")
	th.Reset("192.0.2.1")
	if ok, _ := th.Allow("192.0.2.1"); !ok {
		t.Fatal("refused after reset")
	}

	// Attempt checks and records failures atomically.
	for i := 0; i < 5; i++ {
		allowed, passed, _ := th.Attempt("192.0.2.3", func() bool { return false })
		if !allowed || passed {
			t.Fatalf("attempt %d = %v, %v", i+1, allowed, passed)
		}
	}
	if allowed, _, retry := th.Attempt("192.0.2.3", func() bool { return true }); allowed || retry <= 0 {
		t.Fatalf("sixth attempt = %v, retry %v", allowed, retry)
	}
}

func TestAPITokens(t *testing.T) {
	db := workstest.OpenDB(t)
	ctx := context.Background()
	token, item, err := auth.CreateAPIToken(ctx, db, "Kikoto")
	if err != nil {
		t.Fatal(err)
	}
	if item.Name != "Kikoto" || item.Hint != tokens.Hint(token) || item.LastUsedAt != nil || item.ID == 0 {
		t.Fatalf("item = %+v", item)
	}
	var hash string
	db.Read.QueryRow(`SELECT token_hash FROM api_tokens`).Scan(&hash)
	if hash != tokens.Hash(token) {
		t.Fatal("stored hash does not match the token")
	}
	list, err := auth.ListAPITokens(ctx, db)
	if err != nil || len(list) != 1 || list[0] != item {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if n, _ := auth.CountAPITokens(ctx, db); n != 1 {
		t.Fatalf("count = %d", n)
	}
	if ok, err := auth.RevokeAPIToken(ctx, db, item.ID); !ok || err != nil {
		t.Fatalf("revoke = %v, %v", ok, err)
	}
	if ok, _ := auth.RevokeAPIToken(ctx, db, item.ID); ok {
		t.Fatal("revoked twice")
	}
}
