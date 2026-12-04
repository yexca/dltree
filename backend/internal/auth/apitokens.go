package auth

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/tokens"
)

// APIToken is a Work Index token record. The token itself is never stored.
type APIToken struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Hint       string  `json:"hint"`
	CreatedAt  string  `json:"createdAt"`
	LastUsedAt *string `json:"lastUsedAt"`
}

// ListAPITokens returns every Work Index token, oldest first.
func ListAPITokens(ctx context.Context, db *store.DB) ([]APIToken, error) {
	rows, err := db.Read.QueryContext(ctx,
		`SELECT id, name, token_hint, created_at, last_used_at FROM api_tokens ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("auth: list tokens: %w", err)
	}
	defer rows.Close()
	items := []APIToken{}
	for rows.Next() {
		var t APIToken
		var lastUsed sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.Hint, &t.CreatedAt, &lastUsed); err != nil {
			return nil, fmt.Errorf("auth: list tokens: %w", err)
		}
		if lastUsed.Valid {
			t.LastUsedAt = &lastUsed.String
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("auth: list tokens: %w", err)
	}
	return items, nil
}

// CountAPITokens returns how many Work Index tokens exist.
func CountAPITokens(ctx context.Context, db *store.DB) (int, error) {
	var n int
	if err := db.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_tokens`).Scan(&n); err != nil {
		return 0, fmt.Errorf("auth: count tokens: %w", err)
	}
	return n, nil
}

// CreateAPIToken stores a new token named name and returns the token (shown
// once) and its record.
func CreateAPIToken(ctx context.Context, db *store.DB, name string) (string, APIToken, error) {
	token, hash, hint, err := tokens.Generate()
	if err != nil {
		return "", APIToken{}, fmt.Errorf("auth: generate token: %w", err)
	}
	now := store.Now()
	res, err := db.Write.ExecContext(ctx,
		`INSERT INTO api_tokens(name, token_hash, token_hint, created_at) VALUES (?, ?, ?, ?)`,
		name, hash, hint, now)
	if err != nil {
		return "", APIToken{}, fmt.Errorf("auth: create token: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return "", APIToken{}, fmt.Errorf("auth: create token: %w", err)
	}
	return token, APIToken{ID: id, Name: name, Hint: hint, CreatedAt: now}, nil
}

// RevokeAPIToken deletes a token. It reports false when no token has that id.
func RevokeAPIToken(ctx context.Context, db *store.DB, id int64) (bool, error) {
	res, err := db.Write.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("auth: revoke token: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("auth: revoke token: %w", err)
	}
	return n > 0, nil
}
