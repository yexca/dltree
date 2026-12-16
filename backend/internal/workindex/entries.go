package workindex

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/yexca/dltree/backend/internal/httpx"
)

const (
	defaultLimit = 1000
	maxLimit     = 5000
	// maxPageBytes stops a page early so no body nears the 8 MiB a client
	// may refuse.
	maxPageBytes = 4 << 20
	// pageEnvelopeBytes covers {"revision":N,"entries":[...],"nextCursor":""}.
	pageEnvelopeBytes = 96
)

// optionalFields names the optional entry fields this server sends, in the
// order /health reports them in fields.
var optionalFields = []string{"voiceActors", "saleDate", "workType", "listedRevision"}

// entry is one listed code or tombstone on the wire. A tombstone sends null
// for every nullable field and [] for voiceActors; listedRevision stays.
type entry struct {
	Code            string   `json:"code"`
	Title           *string  `json:"title"`
	Circle          *string  `json:"circle"`
	SizeBytes       *int64   `json:"sizeBytes"`
	VoiceActors     []string `json:"voiceActors"`
	SaleDate        *string  `json:"saleDate"`
	WorkType        *string  `json:"workType"`
	ListedRevision  int64    `json:"listedRevision"`
	ChangedRevision int64    `json:"changedRevision"`
	Deleted         bool     `json:"deleted"`
}

// entryColumns is the select list scanEntry reads, over a works row aliased
// w. The voice actor names come from one aggregate in position order, so a
// page needs no second query; an empty set aggregates to [].
const entryColumns = `w.code, w.title, w.circle, w.size_bytes, w.changed_revision, w.is_deleted,
	w.sale_date, w.work_type, w.first_import_id,
	(SELECT json_group_array(v.name ORDER BY a.position)
		FROM work_voice_actors a JOIN voice_actors v ON v.id = a.voice_actor_id
		WHERE a.work_id = w.id)`

type pageBody struct {
	Revision   int64   `json:"revision"`
	Entries    []entry `json:"entries"`
	NextCursor *string `json:"nextCursor"`
}

// cursor pins a listing: the revision it describes, its since (-1 for a
// snapshot), and the last code already sent.
type cursor struct {
	Revision *int64  `json:"r"`
	Since    *int64  `json:"s"`
	After    *string `json:"a"`
}

func encodeCursor(revision, since int64, after string) string {
	raw, _ := json.Marshal(cursor{Revision: &revision, Since: &since, After: &after})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(value string) (revision, since int64, after string, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return 0, 0, "", false
	}
	var c cursor
	if err := json.Unmarshal(raw, &c); err != nil || c.Revision == nil || c.Since == nil || c.After == nil {
		return 0, 0, "", false
	}
	if *c.Revision < 0 || *c.Since < -1 {
		return 0, 0, "", false
	}
	return *c.Revision, *c.Since, *c.After, true
}

// cursorReserve bounds the bytes a nextCursor naming code adds to a page,
// assuming the worst JSON escaping of the code.
func cursorReserve(code string) int {
	return base64.RawURLEncoding.EncodedLen(64+6*len(code)) + 2
}

func (h *handler) entries(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()

	limit := defaultLimit
	if raw := query.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxLimit {
			return httpx.BadRequest("limit must be between 1 and 5000")
		}
		limit = n
	}
	since := int64(-1) // -1: snapshot
	if raw := query.Get("since"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return httpx.BadRequest("since must be a non-negative integer")
		}
		since = n
	}
	var (
		hasCursor      bool
		cursorRevision int64
		after          string
	)
	if raw := query.Get("cursor"); raw != "" {
		rev, cursorSince, a, ok := decodeCursor(raw)
		if !ok {
			return httpx.BadRequest("cursor is not valid")
		}
		if cursorSince != since {
			return httpx.BadRequest("cursor does not belong to this listing")
		}
		hasCursor, cursorRevision, after = true, rev, a
	}

	// The revision and the page come from one read transaction, so they
	// describe the same snapshot even while an import commits.
	ctx := r.Context()
	tx, err := h.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	revision, err := currentRevision(ctx, tx)
	if err != nil {
		return err
	}
	if since > revision {
		return httpx.NewError(http.StatusGone, "since_expired", "since is above the current revision; take a snapshot")
	}
	if hasCursor && cursorRevision != revision {
		return httpx.NewError(http.StatusConflict, "revision_changed", "the list changed during paging; start again")
	}

	// The inner select picks the page; the voice actor aggregate runs only for
	// the rows it keeps.
	sqlText := `SELECT ` + entryColumns + ` FROM (
		SELECT id, code, title, circle, size_bytes, changed_revision, is_deleted, sale_date, work_type, first_import_id
		FROM works WHERE `
	var args []any
	if since < 0 {
		sqlText += `is_deleted = 0`
	} else {
		sqlText += `changed_revision > ?`
		args = append(args, since)
	}
	if hasCursor {
		sqlText += ` AND code > ?`
		args = append(args, after)
	}
	sqlText += ` ORDER BY code LIMIT ?) w ORDER BY w.code`
	args = append(args, limit+1)

	rows, err := tx.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	page := pageBody{Revision: revision, Entries: []entry{}}
	used := pageEnvelopeBytes
	more := false
	for rows.Next() {
		if len(page.Entries) == limit {
			more = true
			break
		}
		e, err := scanEntry(rows)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(e)
		if err != nil {
			return err
		}
		size := len(encoded) + 1 // the comma
		if len(page.Entries) > 0 && used+size+cursorReserve(e.Code) > maxPageBytes {
			more = true
			break
		}
		used += size
		page.Entries = append(page.Entries, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if more {
		next := encodeCursor(revision, since, page.Entries[len(page.Entries)-1].Code)
		page.NextCursor = &next
	}
	httpx.WriteJSON(w, http.StatusOK, page)
	return nil
}

func scanEntry(rows *sql.Rows) (entry, error) {
	var (
		e       entry
		title   sql.NullString
		circle  sql.NullString
		size    sql.NullInt64
		date    sql.NullString
		kind    sql.NullString
		actors  sql.NullString
		deleted int
	)
	if err := rows.Scan(&e.Code, &title, &circle, &size, &e.ChangedRevision, &deleted,
		&date, &kind, &e.ListedRevision, &actors); err != nil {
		return entry{}, err
	}
	e.Deleted = deleted != 0
	e.VoiceActors = []string{}
	if e.Deleted {
		// A tombstone carries no display fields.
		return e, nil
	}
	if title.Valid {
		e.Title = &title.String
	}
	if circle.Valid {
		e.Circle = &circle.String
	}
	if size.Valid {
		e.SizeBytes = &size.Int64
	}
	if date.Valid && validSaleDate(date.String) {
		e.SaleDate = &date.String
	}
	if kind.Valid {
		e.WorkType = &kind.String
	}
	if actors.Valid {
		if err := json.Unmarshal([]byte(actors.String), &e.VoiceActors); err != nil {
			return entry{}, err
		}
	}
	return e, nil
}

// validSaleDate reports whether s is a real calendar date written
// YYYY-MM-DD. works.sale_date also holds unparsed workbook text, which the
// API never sends.
func validSaleDate(s string) bool {
	if len(s) != len("2006-01-02") {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}
