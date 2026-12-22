package importer

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// rowError is one import_errors row.
type rowError struct {
	Row      int
	Code     sql.NullString
	Type     string
	Message  string
	RawValue string
}

// workFields are the stored fields a source row sets. The struct is
// comparable, so == tells whether anything changed.
type workFields struct {
	Title            sql.NullString
	Circle           sql.NullString
	VoiceActorsRaw   sql.NullString
	TagsRaw          sql.NullString
	SaleDate         sql.NullString
	WorkType         sql.NullString // canonical spelling
	WorkTypeRaw      sql.NullString // the source's spelling
	Note             sql.NullString
	ArchiveSizeRaw   sql.NullString
	ArchiveSizeBytes sql.NullInt64
	MP3SizeRaw       sql.NullString
	MP3SizeBytes     sql.NullInt64
}

// sourceRow is one non-empty data row, already normalized. It passes through
// a rowSpool, which keeps only exported fields, here and in what it holds.
type sourceRow struct {
	// Row is the number used in row errors (worksheet row, or legacy works.id).
	Row int
	// SourceRow is stored in works.source_row.
	SourceRow sql.NullInt64
	// Code is NULL when the row has no work code.
	Code    sql.NullString
	CodeRaw string
	Fields  workFields
	Links   linkParse
	Errors  []rowError
	// DownloadedAt is set by the legacy source when the legacy database
	// records a completed download of the work (RFC 3339 UTC).
	DownloadedAt sql.NullString
}

// source yields the data rows of a workbook or a legacy database.
type source interface {
	// Total is the expected row count, or 0 when unknown.
	Total() int
	// Next returns the next non-empty row; ok is false at the end.
	Next() (row sourceRow, ok bool, err error)
	Close() error
}

// importFailure ends an import as failed with Code and a client-safe
// Message. Err holds detail for the log only.
type importFailure struct {
	Code    string
	Message string
	Err     error
}

func (e *importFailure) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *importFailure) Unwrap() error { return e.Err }

func unreadable(msg string, err error) error {
	return &importFailure{Code: codeUnreadableFile, Message: msg, Err: err}
}

func asFailure(err error) (*importFailure, bool) {
	var se *importFailure
	ok := errors.As(err, &se)
	return se, ok
}

// rawFields holds the cell text of one row before normalization.
type rawFields struct {
	Code, Tags, Links, SaleDate, VoiceActors, Title, Note, WorkType, Circle, ArchiveSize, MP3Size string
}

// normalizeRow applies the normalization rules to one row. serialDates
// allows numeric sale dates to be read as Excel serials.
func normalizeRow(row int, raw rawFields, serialDates, date1904 bool) sourceRow {
	out := sourceRow{Row: row, CodeRaw: raw.Code, Code: normalizeText(raw.Code)}
	if !out.Code.Valid {
		out.Errors = append(out.Errors, rowError{
			Row:      row,
			Type:     "missing_work_code",
			Message:  "Work code is required.",
			RawValue: raw.Code,
		})
		return out
	}
	addErr := func(typ, msg, value string) {
		out.Errors = append(out.Errors, rowError{Row: row, Code: out.Code, Type: typ, Message: msg, RawValue: value})
	}

	f := &out.Fields
	f.Title = normalizeText(raw.Title)
	f.Circle = normalizeText(raw.Circle)
	f.VoiceActorsRaw = normalizeText(raw.VoiceActors)
	f.TagsRaw = normalizeText(raw.Tags)
	f.WorkType = normalizeText(raw.WorkType)
	f.Note = normalizeText(raw.Note)

	var dateOK bool
	f.SaleDate, dateOK = normalizeSaleDate(raw.SaleDate, serialDates, date1904)
	if !dateOK {
		addErr("invalid_sale_date_format", "Sale date is not in YYYY-MM-DD or YYYY年MM月DD日 format.", raw.SaleDate)
	}

	f.ArchiveSizeRaw, f.ArchiveSizeBytes = sizeField(raw.ArchiveSize)
	if f.ArchiveSizeRaw.Valid && !f.ArchiveSizeBytes.Valid {
		addErr("invalid_size", "Archive size could not be parsed.", f.ArchiveSizeRaw.String)
	}
	f.MP3SizeRaw, f.MP3SizeBytes = sizeField(raw.MP3Size)
	if f.MP3SizeRaw.Valid && !f.MP3SizeBytes.Valid {
		addErr("invalid_size", "MP3 size could not be parsed.", f.MP3SizeRaw.String)
	}

	out.Links = parseLinks(raw.Links)
	for _, e := range out.Links.Errors {
		addErr(e.Type, e.Message, e.RawValue)
	}
	return out
}

func sizeField(text string) (sql.NullString, sql.NullInt64) {
	raw := normalizeText(text)
	if !raw.Valid {
		return raw, sql.NullInt64{}
	}
	n, ok := parseSize(raw.String)
	return raw, sql.NullInt64{Int64: n, Valid: ok}
}

// Workbook headers, in the order a missing-columns message lists them.
const (
	colCode        = "DLsite_RJcode"
	colLinks       = "Links_mega"
	colSaleDate    = "DLsite_saledate"
	colVoiceActors = "DLsite_CV"
	colTitle       = "DLsite_title"
	colNote        = "DLsite_Remark"
	colWorkType    = "DLsite_Type"
	colCircle      = "DLsite_Club"
	colTags        = "DLsite_TAG"
	colArchiveSize = "File_SourceSize"
	colMP3Size     = "File_MP3Size"
)

var requiredHeaders = []string{
	colCode, colLinks, colSaleDate, colVoiceActors, colTitle, colNote,
	colWorkType, colCircle, colTags, colArchiveSize, colMP3Size,
}

func missingColumns(missing []string) error {
	return &importFailure{
		Code:    codeMissingColumns,
		Message: fmt.Sprintf("missing required columns: %s", strings.Join(missing, ", ")),
	}
}
