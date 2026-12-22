package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/yexca/dltree/backend/internal/store"
)

// storedWork is the state of a works row when the import starts.
type storedWork struct {
	id        int64
	fields    workFields
	linkCount int64
	linkBytes int64
	sizeBytes sql.NullInt64
	deleted   bool
	setHash   string
}

// syncer applies source rows inside the import's write transaction.
type syncer struct {
	ctx   context.Context
	tx    *sql.Tx
	id    int64
	now   string
	stats Stats

	works  map[string]*storedWork
	seen   map[string]int // code -> first row in this source
	actors map[string]int64
	types  map[string]string // work type alias -> canonical spelling

	insertWork, updateWork, touchWork   *sql.Stmt
	insertError                         *sql.Stmt
	deleteLinks, insertLink             *sql.Stmt
	insertLinkCarry, countLinks         *sql.Stmt
	markLegacyDownloads                 *sql.Stmt
	clearActors, insertActor, linkActor *sql.Stmt
	stmts                               []*sql.Stmt
}

func (r *importRun) apply(ctx context.Context, src source) (Stats, error) {
	tx, err := r.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return Stats{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	s := &syncer{ctx: ctx, tx: tx, id: r.id, now: store.Now(), seen: map[string]int{}}
	defer s.closeStmts()
	if err := s.prepare(); err != nil {
		return Stats{}, err
	}
	var activeBefore int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE is_deleted = 0`).Scan(&activeBefore); err != nil {
		return Stats{}, fmt.Errorf("count active works: %w", err)
	}
	if err := s.load(); err != nil {
		return Stats{}, err
	}

	total := src.Total()
	done := 0
	r.progress(Progress{ImportID: r.id, Phase: PhaseApplying, Total: total})
	for {
		row, ok, err := src.Next()
		if err != nil {
			return Stats{}, err
		}
		if !ok {
			break
		}
		if err := s.applyRow(row); err != nil {
			return Stats{}, err
		}
		done++
		if done%progressEvery == 0 {
			if err := ctx.Err(); err != nil {
				return Stats{}, err
			}
			p := Progress{ImportID: r.id, Phase: PhaseApplying, Done: done}
			if total > 0 { // an unknown total stays 0 until the rows run out
				p.Total = max(total, done)
			}
			r.progress(p)
		}
	}
	if err := ctx.Err(); err != nil {
		return Stats{}, err
	}
	r.progress(Progress{ImportID: r.id, Phase: PhaseApplying, Done: done, Total: done})

	if r.opts.FullSync {
		if s.stats.TotalRows == 0 {
			return Stats{}, &importFailure{Code: codeEmptySource, Message: "the source has no data rows"}
		}
		r.progress(Progress{ImportID: r.id, Phase: PhaseRemoving})
		if err := s.removeUnlisted(activeBefore, r.threshold, r.opts.AllowLargeRemoval); err != nil {
			return Stats{}, err
		}
	}

	r.progress(Progress{ImportID: r.id, Phase: PhaseFinishing})
	st := &s.stats
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE changed_revision = ?`, r.id).Scan(&st.IndexChanged); err != nil {
		return Stats{}, fmt.Errorf("count index changes: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE imports SET status = 'completed', finished_at = ?, total_rows = ?,
		       inserted_works = ?, updated_works = ?, unchanged_works = ?, restored_works = ?,
		       removed_works = ?, link_sets_changed = ?, error_count = ?, index_changed = ?
		WHERE id = ? AND status = 'running'`,
		store.Now(), st.TotalRows, st.Inserted, st.Updated, st.Unchanged, st.Restored,
		st.Removed, st.LinkSetsChanged, st.Errors, st.IndexChanged, r.id)
	if err != nil {
		return Stats{}, fmt.Errorf("finish import: %w", err)
	}
	// Never the case while importLock holds. If it did not (someone deleted
	// its file), another import may have taken a higher revision, and clients
	// past it would never see these changes.
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return Stats{}, fmt.Errorf("finish import: its row is no longer running (%d rows, %v)", n, err)
	}
	if err := tx.Commit(); err != nil {
		return Stats{}, fmt.Errorf("commit: %w", err)
	}
	r.stampFinished(ctx)
	return *st, nil
}

func (s *syncer) prepare() error {
	prep := func(dst **sql.Stmt, query string) error {
		st, err := s.tx.PrepareContext(s.ctx, query)
		if err != nil {
			return fmt.Errorf("prepare: %w", err)
		}
		*dst = st
		s.stmts = append(s.stmts, st)
		return nil
	}
	for _, p := range []struct {
		dst   **sql.Stmt
		query string
	}{
		{&s.insertWork, `INSERT INTO works(code, title, circle, voice_actors_raw, tags_raw, sale_date,
			work_type, work_type_raw, note, archive_size_raw, archive_size_bytes, mp3_size_raw, mp3_size_bytes,
			link_count, link_bytes, size_bytes, source_row, first_import_id, last_import_id,
			changed_revision, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`},
		{&s.updateWork, `UPDATE works SET title = ?, circle = ?, voice_actors_raw = ?, tags_raw = ?,
			sale_date = ?, work_type = ?, work_type_raw = ?, note = ?, archive_size_raw = ?, archive_size_bytes = ?,
			mp3_size_raw = ?, mp3_size_bytes = ?, link_count = ?, link_bytes = ?, size_bytes = ?,
			source_row = ?, last_import_id = ?, is_deleted = 0, deleted_at = NULL,
			changed_revision = CASE WHEN ? THEN ? ELSE changed_revision END, updated_at = ?
			WHERE id = ?`},
		{&s.touchWork, `UPDATE works SET source_row = ?, last_import_id = ? WHERE id = ?`},
		{&s.insertError, `INSERT INTO import_errors(import_id, row_number, work_code, error_type,
			message, raw_value, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`},
		{&s.deleteLinks, `UPDATE download_links SET is_deleted = 1, deleted_import_id = ?, deleted_at = ?
			WHERE work_id = ? AND is_deleted = 0`},
		{&s.insertLink, `INSERT INTO download_links(work_id, link_group, link_order, file_name, url,
			size_bytes, set_hash, first_import_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`},
		// A changed link set: each new row takes downloaded_at from the newest
		// row of the work with the same URL, active or not.
		{&s.insertLinkCarry, `INSERT INTO download_links(work_id, link_group, link_order, file_name, url,
			size_bytes, set_hash, first_import_id, created_at, downloaded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?,
			(SELECT p.downloaded_at FROM download_links p WHERE p.work_id = ?1 AND p.url = ?5 ORDER BY p.id DESC LIMIT 1))`},
		// The work's active .par2 links, and its other active links that
		// are downloaded.
		{&s.countLinks, `UPDATE works SET
			par2_link_count = (SELECT COUNT(*) FROM download_links
				WHERE work_id = ?1 AND is_deleted = 0 AND is_par2),
			downloaded_link_count = (SELECT COUNT(*) FROM download_links
				WHERE work_id = ?1 AND is_deleted = 0 AND NOT is_par2 AND downloaded_at IS NOT NULL)
			WHERE id = ?1`},
		{&s.markLegacyDownloads, `UPDATE download_links SET downloaded_at = ?
			WHERE work_id = ? AND is_deleted = 0 AND downloaded_at IS NULL`},
		{&s.clearActors, `DELETE FROM work_voice_actors WHERE work_id = ?`},
		{&s.insertActor, `INSERT INTO voice_actors(name) VALUES (?)`},
		{&s.linkActor, `INSERT INTO work_voice_actors(work_id, voice_actor_id, position) VALUES (?, ?, ?)`},
	} {
		if err := prep(p.dst, p.query); err != nil {
			return err
		}
	}
	return nil
}

func (s *syncer) closeStmts() {
	for _, st := range s.stmts {
		st.Close()
	}
}

// load reads every work, its active link set hash, and the voice actor names.
func (s *syncer) load() error {
	rows, err := s.tx.QueryContext(s.ctx, `
		SELECT id, code, title, circle, voice_actors_raw, tags_raw, sale_date, work_type, work_type_raw, note,
		       archive_size_raw, archive_size_bytes, mp3_size_raw, mp3_size_bytes,
		       link_count, link_bytes, size_bytes, is_deleted
		FROM works`)
	if err != nil {
		return fmt.Errorf("load works: %w", err)
	}
	s.works = map[string]*storedWork{}
	byID := map[int64]*storedWork{}
	for rows.Next() {
		w := &storedWork{setHash: emptyLinkSetHash}
		var code string
		f := &w.fields
		if err := rows.Scan(&w.id, &code, &f.Title, &f.Circle, &f.VoiceActorsRaw, &f.TagsRaw,
			&f.SaleDate, &f.WorkType, &f.WorkTypeRaw, &f.Note, &f.ArchiveSizeRaw, &f.ArchiveSizeBytes,
			&f.MP3SizeRaw, &f.MP3SizeBytes, &w.linkCount, &w.linkBytes, &w.sizeBytes, &w.deleted); err != nil {
			rows.Close()
			return fmt.Errorf("load works: %w", err)
		}
		s.works[code] = w
		byID[w.id] = w
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("load works: %w", err)
	}

	rows, err = s.tx.QueryContext(s.ctx, `SELECT DISTINCT work_id, set_hash FROM download_links WHERE is_deleted = 0`)
	if err != nil {
		return fmt.Errorf("load link sets: %w", err)
	}
	for rows.Next() {
		var id int64
		var hash string
		if err := rows.Scan(&id, &hash); err != nil {
			rows.Close()
			return fmt.Errorf("load link sets: %w", err)
		}
		if w := byID[id]; w != nil {
			w.setHash = hash
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("load link sets: %w", err)
	}

	rows, err = s.tx.QueryContext(s.ctx, `SELECT alias, canonical FROM work_type_aliases`)
	if err != nil {
		return fmt.Errorf("load work types: %w", err)
	}
	s.types = map[string]string{}
	for rows.Next() {
		var alias, canonical string
		if err := rows.Scan(&alias, &canonical); err != nil {
			rows.Close()
			return fmt.Errorf("load work types: %w", err)
		}
		s.types[alias] = canonical
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("load work types: %w", err)
	}

	rows, err = s.tx.QueryContext(s.ctx, `SELECT id, name FROM voice_actors`)
	if err != nil {
		return fmt.Errorf("load voice actors: %w", err)
	}
	s.actors = map[string]int64{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return fmt.Errorf("load voice actors: %w", err)
		}
		s.actors[name] = id
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("load voice actors: %w", err)
	}
	return nil
}

func (s *syncer) recordError(e rowError) error {
	s.stats.Errors++
	if s.stats.Errors > maxStoredErrors {
		return nil
	}
	raw := sql.NullString{String: cut(e.RawValue), Valid: e.RawValue != ""}
	if _, err := s.insertError.ExecContext(s.ctx, s.id, e.Row, e.Code, e.Type, e.Message, raw, s.now); err != nil {
		return fmt.Errorf("record row error: %w", err)
	}
	return nil
}

func (s *syncer) applyRow(row sourceRow) error {
	s.stats.TotalRows++
	if !row.Code.Valid {
		for _, e := range row.Errors {
			if err := s.recordError(e); err != nil {
				return err
			}
		}
		return nil
	}
	code := row.Code.String
	if first, dup := s.seen[code]; dup {
		return s.recordError(rowError{
			Row:      row.Row,
			Code:     row.Code,
			Type:     "duplicate_work_code",
			Message:  fmt.Sprintf("Work code already appeared in row %d; this row is skipped.", first),
			RawValue: row.CodeRaw,
		})
	}
	s.seen[code] = row.Row
	row.Fields.WorkTypeRaw = row.Fields.WorkType
	if canonical, ok := s.types[row.Fields.WorkType.String]; ok {
		row.Fields.WorkType.String = canonical
	}
	for _, e := range row.Errors {
		if err := s.recordError(e); err != nil {
			return err
		}
	}
	if w := s.works[code]; w != nil {
		return s.updateRow(w, row)
	}
	return s.insertRow(code, row)
}

func (s *syncer) insertRow(code string, row sourceRow) error {
	var links []link
	if row.Links.RootValid {
		links = row.Links.Links
	}
	count, sum := linkTotals(links)
	f := row.Fields
	size := displaySize(f.ArchiveSizeBytes, f.MP3SizeBytes, sum)
	res, err := s.insertWork.ExecContext(s.ctx, code, f.Title, f.Circle, f.VoiceActorsRaw, f.TagsRaw,
		f.SaleDate, f.WorkType, f.WorkTypeRaw, f.Note, f.ArchiveSizeRaw, f.ArchiveSizeBytes, f.MP3SizeRaw, f.MP3SizeBytes,
		count, sum, size, row.SourceRow, s.id, s.id, s.id, s.now, s.now)
	if err != nil {
		return fmt.Errorf("insert work: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("insert work: %w", err)
	}
	if err := s.writeActors(id, f.VoiceActorsRaw, false); err != nil {
		return err
	}
	if len(links) > 0 {
		if err := s.writeLinks(id, links, linkSetHash(links), false); err != nil {
			return err
		}
		if _, err := s.countLinks.ExecContext(s.ctx, id); err != nil {
			return fmt.Errorf("count links: %w", err)
		}
		s.stats.LinkSetsChanged++
	}
	if err := s.markLegacy(id, row.DownloadedAt); err != nil {
		return err
	}
	s.stats.Inserted++
	return nil
}

func (s *syncer) updateRow(w *storedWork, row sourceRow) error {
	f := row.Fields
	count, sum := w.linkCount, w.linkBytes
	linksChanged := false
	if row.Links.RootValid {
		if hash := linkSetHash(row.Links.Links); hash != w.setHash {
			linksChanged = true
			if _, err := s.deleteLinks.ExecContext(s.ctx, s.id, s.now, w.id); err != nil {
				return fmt.Errorf("delete links: %w", err)
			}
			if err := s.writeLinks(w.id, row.Links.Links, hash, true); err != nil {
				return err
			}
			if _, err := s.countLinks.ExecContext(s.ctx, w.id); err != nil {
				return fmt.Errorf("count links: %w", err)
			}
			count, sum = linkTotals(row.Links.Links)
			s.stats.LinkSetsChanged++
		}
	}
	size := displaySize(f.ArchiveSizeBytes, f.MP3SizeBytes, sum)
	fieldsChanged := f != w.fields || count != w.linkCount || sum != w.linkBytes || size != w.sizeBytes
	// The index-visible fields: what the Work Index API serves, bar
	// listedRevision, which never changes.
	indexChanged := w.deleted || f.Title != w.fields.Title || f.Circle != w.fields.Circle || size != w.sizeBytes ||
		actorsChanged(w.fields.VoiceActorsRaw, f.VoiceActorsRaw) || f.SaleDate != w.fields.SaleDate || f.WorkType != w.fields.WorkType

	switch {
	case w.deleted || fieldsChanged || linksChanged:
		if _, err := s.updateWork.ExecContext(s.ctx, f.Title, f.Circle, f.VoiceActorsRaw, f.TagsRaw,
			f.SaleDate, f.WorkType, f.WorkTypeRaw, f.Note, f.ArchiveSizeRaw, f.ArchiveSizeBytes, f.MP3SizeRaw, f.MP3SizeBytes,
			count, sum, size, row.SourceRow, s.id, indexChanged, s.id, s.now, w.id); err != nil {
			return fmt.Errorf("update work: %w", err)
		}
	default:
		if _, err := s.touchWork.ExecContext(s.ctx, row.SourceRow, s.id, w.id); err != nil {
			return fmt.Errorf("update work: %w", err)
		}
	}
	if f.VoiceActorsRaw != w.fields.VoiceActorsRaw {
		if err := s.writeActors(w.id, f.VoiceActorsRaw, true); err != nil {
			return err
		}
	}

	if err := s.markLegacy(w.id, row.DownloadedAt); err != nil {
		return err
	}

	switch {
	case w.deleted:
		s.stats.Restored++
	case fieldsChanged || linksChanged:
		s.stats.Updated++
	default:
		s.stats.Unchanged++
	}
	return nil
}

// actorsChanged reports whether two raw texts name different voice actors, or
// the same ones in another order.
func actorsChanged(before, after sql.NullString) bool {
	return before != after && !slices.Equal(splitVoiceActors(before), splitVoiceActors(after))
}

// writeActors replaces the work's voice actor rows with the names split from raw.
func (s *syncer) writeActors(workID int64, raw sql.NullString, clear bool) error {
	if clear {
		if _, err := s.clearActors.ExecContext(s.ctx, workID); err != nil {
			return fmt.Errorf("clear voice actors: %w", err)
		}
	}
	for pos, name := range splitVoiceActors(raw) {
		actorID, ok := s.actors[name]
		if !ok {
			res, err := s.insertActor.ExecContext(s.ctx, name)
			if err != nil {
				return fmt.Errorf("insert voice actor: %w", err)
			}
			if actorID, err = res.LastInsertId(); err != nil {
				return fmt.Errorf("insert voice actor: %w", err)
			}
			s.actors[name] = actorID
		}
		if _, err := s.linkActor.ExecContext(s.ctx, workID, actorID, pos); err != nil {
			return fmt.Errorf("link voice actor: %w", err)
		}
	}
	return nil
}

// writeLinks inserts a link set. carry copies downloaded_at from the work's
// earlier rows with the same URL.
func (s *syncer) writeLinks(workID int64, links []link, hash string, carry bool) error {
	stmt := s.insertLink
	if carry {
		stmt = s.insertLinkCarry
	}
	for _, l := range links {
		if _, err := stmt.ExecContext(s.ctx, workID, l.Group, l.Order, l.FileName, l.URL,
			l.Size, hash, s.id, s.now); err != nil {
			return fmt.Errorf("insert link: %w", err)
		}
	}
	return nil
}

// removeUnlisted soft-deletes the active works this import did not list,
// unless the large-removal guard stops it.
func (s *syncer) removeUnlisted(activeBefore, threshold int, allowLarge bool) error {
	var removed int
	if err := s.tx.QueryRowContext(s.ctx,
		`SELECT COUNT(*) FROM works WHERE is_deleted = 0 AND last_import_id != ?`, s.id).Scan(&removed); err != nil {
		return fmt.Errorf("count removals: %w", err)
	}
	if removed == 0 {
		return nil
	}
	if !allowLarge && removed*100 > threshold*activeBefore {
		return &importFailure{
			Code:    codeLargeRemoval,
			Message: fmt.Sprintf("would remove %d of %d works (%d%%)", removed, activeBefore, removed*100/activeBefore),
		}
	}
	if _, err := s.tx.ExecContext(s.ctx, `
		UPDATE works SET is_deleted = 1, deleted_at = ?, changed_revision = ?, updated_at = ?
		WHERE is_deleted = 0 AND last_import_id != ?`, s.now, s.id, s.now, s.id); err != nil {
		return fmt.Errorf("remove works: %w", err)
	}
	s.stats.Removed = removed
	return nil
}

func linkTotals(links []link) (count, sum int64) {
	for _, l := range links {
		if l.Size > math.MaxInt64-sum {
			sum = math.MaxInt64
		} else {
			sum += l.Size
		}
	}
	return int64(len(links)), sum
}

// displaySize is the first value above zero of the archive size, the MP3
// size, and the link byte sum; else NULL.
func displaySize(archive, mp3 sql.NullInt64, linkBytes int64) sql.NullInt64 {
	for _, v := range []sql.NullInt64{archive, mp3} {
		if v.Valid && v.Int64 > 0 {
			return v
		}
	}
	if linkBytes > 0 {
		return sql.NullInt64{Int64: linkBytes, Valid: true}
	}
	return sql.NullInt64{}
}

// markLegacy applies a legacy database's completed download of the whole
// work: every active link without downloaded_at gets at, and the work's
// downloaded links are counted again. Neither moves updated_at.
func (s *syncer) markLegacy(workID int64, at sql.NullString) error {
	if !at.Valid {
		return nil
	}
	res, err := s.markLegacyDownloads.ExecContext(s.ctx, at.String, workID)
	if err != nil {
		return fmt.Errorf("mark legacy downloads: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if _, err := s.countLinks.ExecContext(s.ctx, workID); err != nil {
		return fmt.Errorf("count links: %w", err)
	}
	return nil
}
