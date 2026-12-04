package workindex

import (
	"errors"
	"net/http"

	"github.com/yexca/dltree/backend/internal/httpx"
)

const (
	maxLookupCodes     = 200
	maxLookupBodyBytes = 64 << 10
)

type lookupRequest struct {
	Codes []string `json:"codes"`
}

type lookupBody struct {
	Revision int64    `json:"revision"`
	Found    []entry  `json:"found"`
	Missing  []string `json:"missing"`
}

// foldASCII lowercases ASCII letters only, matching SQLite's NOCASE.
func foldASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func (h *handler) lookup(w http.ResponseWriter, r *http.Request) error {
	var req lookupRequest
	if err := httpx.DecodeJSON(w, r, &req, maxLookupBodyBytes); err != nil {
		// The contract answers an unreadable or oversized body with 400.
		var he *httpx.Error
		if errors.As(err, &he) && he.Code != "invalid_request" {
			return httpx.BadRequest(he.Message)
		}
		return err
	}
	if len(req.Codes) == 0 || len(req.Codes) > maxLookupCodes {
		return httpx.BadRequest("codes must hold 1 to 200 codes")
	}

	// Duplicates, compared without case, are answered once under the
	// spelling first sent.
	seen := make(map[string]bool, len(req.Codes))
	codes := make([]string, 0, len(req.Codes))
	for _, code := range req.Codes {
		key := foldASCII(code)
		if !seen[key] {
			seen[key] = true
			codes = append(codes, code)
		}
	}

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
	// A removed work is missing. When several stored codes match without
	// case, the active one with the highest changed_revision wins.
	stmt, err := tx.PrepareContext(ctx, `
		SELECT code, title, circle, size_bytes, changed_revision, is_deleted FROM works
		WHERE code = ? COLLATE NOCASE AND is_deleted = 0
		ORDER BY changed_revision DESC, code LIMIT 1`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	body := lookupBody{Revision: revision, Found: []entry{}, Missing: []string{}}
	for _, code := range codes {
		rows, err := stmt.QueryContext(ctx, code)
		if err != nil {
			return err
		}
		var found *entry
		if rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				rows.Close()
				return err
			}
			found = &e
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		if found != nil {
			body.Found = append(body.Found, *found)
		} else {
			body.Missing = append(body.Missing, code)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, body)
	return nil
}
