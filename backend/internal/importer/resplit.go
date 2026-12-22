package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/yexca/dltree/backend/internal/store"
)

// staleActors is a work whose stored voice actors differ from what the split
// rule makes of its raw text.
type staleActors struct {
	id      int64
	deleted bool
	names   []string
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// findStaleActors reads the works whose raw text holds a slash, the only
// rule stored rows can predate.
func findStaleActors(ctx context.Context, q querier) ([]staleActors, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT w.id, w.is_deleted, w.voice_actors_raw,
			(SELECT json_group_array(v.name ORDER BY a.position)
				FROM work_voice_actors a JOIN voice_actors v ON v.id = a.voice_actor_id
				WHERE a.work_id = w.id)
		FROM works w
		WHERE instr(w.voice_actors_raw, '/') > 0 OR instr(w.voice_actors_raw, '／') > 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var stale []staleActors
	for rows.Next() {
		var (
			w      staleActors
			raw    sql.NullString
			stored string
			have   []string
		)
		if err := rows.Scan(&w.id, &w.deleted, &raw, &stored); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(stored), &have); err != nil {
			return nil, err
		}
		if w.names = splitVoiceActors(raw); !slices.Equal(have, w.names) {
			stale = append(stale, w)
		}
	}
	return stale, rows.Err()
}

// actorsToResplit is findStaleActors, or nothing while an import runs. That
// import commits at the id it already has, so a re-split recorded meanwhile
// would take a higher revision, and a client that synced to it would never
// see what the import changed.
func actorsToResplit(ctx context.Context, q querier) ([]staleActors, error) {
	if running, err := countRunning(ctx, q); err != nil || running > 0 {
		return nil, err
	}
	return findStaleActors(ctx, q)
}

func resplitVoiceActors(ctx context.Context, db *store.DB) (int, error) {
	fail := func(err error) (int, error) { return 0, fmt.Errorf("importer: resplit voice actors: %w", err) }

	// Looking first on the read pool keeps the usual start from waiting on
	// the writer. Only the look inside the transaction decides: no import can
	// start until it ends.
	stale, err := actorsToResplit(ctx, db.Read)
	if err != nil {
		return fail(err)
	}
	if len(stale) == 0 {
		return 0, nil
	}
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback()
	if stale, err = actorsToResplit(ctx, tx); err != nil {
		return fail(err)
	}
	if len(stale) == 0 {
		return 0, nil
	}

	listed := 0
	for _, w := range stale {
		if !w.deleted {
			listed++
		}
	}
	now := store.Now()
	// A revision is an imports id. Removed works serve no voice actors, so
	// they are rewritten without one.
	var revision int64
	if listed > 0 {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO imports (source_kind, source_name, trigger, full_sync, status, started_at, finished_at,
				updated_works, index_changed)
			VALUES ('xlsx', 'Voice actor cleanup', 'cli', 0, 'completed', ?, ?, ?, ?)`, now, now, listed, listed)
		if err != nil {
			return fail(err)
		}
		if revision, err = res.LastInsertId(); err != nil {
			return fail(err)
		}
	}

	for _, w := range stale {
		if _, err := tx.ExecContext(ctx, `DELETE FROM work_voice_actors WHERE work_id = ?`, w.id); err != nil {
			return fail(err)
		}
		for pos, name := range w.names {
			if _, err := tx.ExecContext(ctx, `INSERT INTO voice_actors (name) VALUES (?) ON CONFLICT (name) DO NOTHING`, name); err != nil {
				return fail(err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO work_voice_actors (work_id, voice_actor_id, position)
				SELECT ?, id, ? FROM voice_actors WHERE name = ?`, w.id, pos, name); err != nil {
				return fail(err)
			}
		}
		if !w.deleted {
			if _, err := tx.ExecContext(ctx, `UPDATE works SET changed_revision = ?, updated_at = ? WHERE id = ?`,
				revision, now, w.id); err != nil {
				return fail(err)
			}
		}
	}
	// The joined names no work refers to any more.
	if _, err := tx.ExecContext(ctx, `DELETE FROM voice_actors
		WHERE (instr(name, '/') > 0 OR instr(name, '／') > 0)
			AND id NOT IN (SELECT voice_actor_id FROM work_voice_actors)`); err != nil {
		return fail(err)
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return listed, nil
}
