package httpapi

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/importer"
	"github.com/yexca/dltree/backend/internal/jobs"
	"github.com/yexca/dltree/backend/internal/works"
)

// multipartOverhead is the room allowed beyond the file for the multipart
// framing and the small option fields.
const multipartOverhead = 1 << 20

var errImportRunning = httpx.NewError(http.StatusConflict, "import_running", "Another import is running.")

func (s *server) errTooLarge() *httpx.Error {
	return httpx.NewError(http.StatusRequestEntityTooLarge, "payload_too_large",
		fmt.Sprintf("The file is larger than the %d MB upload limit.", s.UploadMaxBytes>>20))
}

// createImport streams the uploaded file to the uploads directory, sniffs it,
// and starts an import job.
func (s *server) createImport(w http.ResponseWriter, r *http.Request) {
	if s.Jobs.Busy() {
		httpx.WriteError(w, r, errImportRunning)
		return
	}
	if running, err := works.ImportRunning(r.Context(), s.DB); err != nil {
		httpx.WriteError(w, r, err)
		return
	} else if running {
		httpx.WriteError(w, r, errImportRunning)
		return
	}
	if r.ContentLength > s.UploadMaxBytes+multipartOverhead {
		httpx.WriteError(w, r, s.errTooLarge())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.UploadMaxBytes+multipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("The request must be multipart/form-data."))
		return
	}

	opts := importer.Options{Trigger: importer.TriggerWeb, FullSync: true}
	var tmpPath string
	handedOff := false
	defer func() {
		if tmpPath != "" && !handedOff {
			os.Remove(tmpPath)
		}
	}()

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			httpx.WriteError(w, r, s.bodyError(err))
			return
		}
		switch part.FormName() {
		case "file":
			if tmpPath != "" {
				httpx.WriteError(w, r, httpx.BadRequest("Send one file."))
				return
			}
			opts.SourceName = baseName(part.FileName())
			tmpPath, err = s.saveUpload(part)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
		case "fullSync":
			if opts.FullSync, err = boolField(part, "fullSync"); err != nil {
				httpx.WriteError(w, r, s.bodyError(err))
				return
			}
		case "allowLargeRemoval":
			if opts.AllowLargeRemoval, err = boolField(part, "allowLargeRemoval"); err != nil {
				httpx.WriteError(w, r, s.bodyError(err))
				return
			}
		}
		part.Close()
	}
	if tmpPath == "" {
		httpx.WriteError(w, r, httpx.BadRequest("The file field is required."))
		return
	}

	if _, err := s.Jobs.DetectKind(tmpPath); err != nil {
		if errors.Is(err, importer.ErrUnsupportedFile) {
			httpx.WriteError(w, r, httpx.NewError(http.StatusUnsupportedMediaType, "unsupported_file",
				"The file is not a workbook (.xlsx) or a DLTreeDownloader database."))
			return
		}
		httpx.WriteError(w, r, fmt.Errorf("sniff upload: %w", err))
		return
	}

	handedOff = true // StartImport owns the file from here, even when it fails.
	job, err := s.Jobs.StartImport(tmpPath, opts)
	switch {
	case errors.Is(err, jobs.ErrBusy):
		httpx.WriteError(w, r, errImportRunning)
	case errors.Is(err, jobs.ErrClosed):
		httpx.WriteError(w, r, httpx.NewError(http.StatusServiceUnavailable, "unavailable", "The server is shutting down."))
	case err != nil:
		httpx.WriteError(w, r, err)
	default:
		httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"job": job})
	}
}

// saveUpload copies the file part to a new file in the uploads directory and
// returns its path. It removes the file itself on failure.
func (s *server) saveUpload(part *multipart.Part) (string, error) {
	f, err := os.CreateTemp(s.UploadsDir, "upload-*")
	if err != nil {
		return "", fmt.Errorf("create upload file: %w", err)
	}
	path := f.Name()
	n, err := io.Copy(f, io.LimitReader(part, s.UploadMaxBytes+1))
	if cerr := f.Close(); err == nil && cerr != nil {
		err = fmt.Errorf("close upload file: %w", cerr)
	}
	if err == nil && n > s.UploadMaxBytes {
		err = s.errTooLarge()
	}
	if err != nil {
		os.Remove(path)
		return "", s.bodyError(err)
	}
	return path, nil
}

// bodyError maps an error from reading the request body.
func (s *server) bodyError(err error) error {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return s.errTooLarge()
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return err // a disk problem: logged, sent as 500
	}
	return httpx.BadRequest("The upload could not be read.")
}

func boolField(part *multipart.Part, name string) (bool, error) {
	b, err := io.ReadAll(io.LimitReader(part, 17))
	if err != nil {
		return false, err
	}
	if len(b) > 16 {
		return false, httpx.BadRequest(name + " must be true or false.")
	}
	switch strings.ToLower(strings.TrimSpace(string(b))) {
	case "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	default:
		return false, httpx.BadRequest(name + " must be true or false.")
	}
}

// baseName keeps only the last element of a client file name, whichever
// separator the client used.
func baseName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if len(name) > 255 {
		name = strings.ToValidUTF8(name[:255], "")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "upload"
	}
	return name
}

func (s *server) listImports(w http.ResponseWriter, r *http.Request) {
	page, pageSize, err := paging(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := works.ListImports(r.Context(), s.DB, page, pageSize)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

var errNoImport = httpx.NotFound("No import has this id.")

func (s *server) getImport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.WriteError(w, r, errNoImport)
		return
	}
	res, err := works.GetImport(r.Context(), s.DB, id)
	if errors.Is(err, works.ErrNotFound) {
		httpx.WriteError(w, r, errNoImport)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (s *server) listImportErrors(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.WriteError(w, r, errNoImport)
		return
	}
	page, pageSize, err := paging(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := works.ListImportErrors(r.Context(), s.DB, id, r.URL.Query().Get("type"), page, pageSize)
	if errors.Is(err, works.ErrNotFound) {
		httpx.WriteError(w, r, errNoImport)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (s *server) exportImportErrors(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.WriteError(w, r, errNoImport)
		return
	}
	if _, err := works.GetImport(r.Context(), s.DB, id); errors.Is(err, works.ErrNotFound) {
		httpx.WriteError(w, r, errNoImport)
		return
	} else if err != nil {
		httpx.WriteError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="import-%d-errors.csv"`, id))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	io.WriteString(w, "\xef\xbb\xbf") // UTF-8 BOM for spreadsheet apps
	cw := csv.NewWriter(w)
	cw.Write([]string{"row_number", "work_code", "error_type", "message", "raw_value"})
	err := works.EachImportError(r.Context(), s.DB, id, func(e works.ImportError) error {
		row := ""
		if e.RowNumber != nil {
			row = strconv.FormatInt(*e.RowNumber, 10)
		}
		return cw.Write([]string{row, csvText(deref(e.WorkCode)), e.ErrorType, e.Message, csvText(deref(e.RawValue))})
	})
	cw.Flush()
	if err == nil {
		err = cw.Error()
	}
	if err != nil {
		slog.Warn("import errors export stopped", "import_id", id, "err", err)
	}
}

// csvText puts an apostrophe before workbook text that a spreadsheet app would
// run as a formula.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
