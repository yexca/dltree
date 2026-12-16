package importer

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const (
	maxWorkbookUnzipBytes   = 2 << 30  // 2 GiB total uncompressed XML limit
	maxWorkbookAuxEntrySize = 64 << 20 // 64 MiB cap on non-streaming ZIP entries
	maxDimensionScanBytes   = 2 << 20  // 2 MiB cap when scanning for <dimension>
)

var rawOpts = excelize.Options{
	RawCellValue:   true,
	UnzipSizeLimit: maxWorkbookUnzipBytes,
}

// workbookSource streams the first worksheet of an .xlsx file.
type workbookSource struct {
	ctx      context.Context
	file     *excelize.File
	rows     *excelize.Rows
	tmpDir   string
	cols     map[string]int
	date1904 bool
	total    int
	rowNum   int
}

func openWorkbook(ctx context.Context, filePath string) (*workbookSource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := checkZipLimits(filePath); err != nil {
		return nil, unreadable("the file is not a readable workbook", err)
	}
	tmpDir, err := os.MkdirTemp("", "dltree-xlsx-*")
	if err != nil {
		return nil, unreadable("the file is not a readable workbook", err)
	}
	opts := rawOpts
	opts.TmpDir = tmpDir
	f, err := excelize.OpenFile(filePath, opts)
	if err != nil {
		if f != nil {
			_ = f.Close()
		}
		_ = os.RemoveAll(tmpDir)
		return nil, unreadable("the file is not a readable workbook", err)
	}
	ws := &workbookSource{ctx: ctx, file: f, tmpDir: tmpDir}
	ok := false
	defer func() {
		if !ok {
			ws.Close()
		}
	}()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, unreadable("the workbook has no worksheet", nil)
	}
	if props, err := f.GetWorkbookProps(); err == nil && props.Date1904 != nil {
		ws.date1904 = *props.Date1904
	}
	ws.rows, err = f.Rows(sheets[0])
	if err != nil {
		return nil, unreadable("the first worksheet could not be read", err)
	}

	var header []string
	if ws.rows.Next() {
		ws.rowNum = 1
		if header, err = ws.rows.Columns(rawOpts); err != nil {
			return nil, unreadable("the header row could not be read", err)
		}
	} else if err := ws.rows.Error(); err != nil {
		return nil, unreadable("the first worksheet could not be read", err)
	}
	ws.cols = map[string]int{}
	for i, h := range header {
		name := normalizeText(h)
		if _, seen := ws.cols[name.String]; name.Valid && !seen {
			ws.cols[name.String] = i
		}
	}
	var missing []string
	for _, h := range requiredHeaders {
		if _, found := ws.cols[h]; !found {
			missing = append(missing, h)
		}
	}
	if len(missing) > 0 {
		return nil, missingColumns(missing)
	}
	if last := worksheetLastRow(filePath); last > 1 {
		ws.total = last - 1
	}
	ok = true
	return ws, nil
}

// checkZipLimits rejects archives whose declared uncompressed sizes exceed
// the workbook limits or whose in-memory auxiliary entries are oversized.
func checkZipLimits(filePath string) error {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return err
	}
	defer zr.Close()
	var total uint64
	for _, f := range zr.File {
		sz := f.UncompressedSize64
		if total > maxWorkbookUnzipBytes || sz > maxWorkbookUnzipBytes-total {
			return errors.New("workbook uncompressed size exceeds limit")
		}
		total += sz
		streaming := f.Name == "xl/sharedStrings.xml" || strings.HasPrefix(f.Name, "xl/worksheets/sheet")
		if !streaming && sz > maxWorkbookAuxEntrySize {
			return errors.New("workbook entry exceeds size limit")
		}
	}
	return nil
}

func (ws *workbookSource) Total() int { return ws.total }

func (ws *workbookSource) Next() (sourceRow, bool, error) {
	for ws.rows.Next() {
		if ws.ctx != nil {
			if err := ws.ctx.Err(); err != nil {
				return sourceRow{}, false, err
			}
		}
		ws.rowNum++
		cells, err := ws.rows.Columns(rawOpts)
		if err != nil {
			return sourceRow{}, false, unreadable("a worksheet row could not be read", err)
		}
		if emptyCells(cells) {
			continue
		}
		get := func(name string) string {
			if i := ws.cols[name]; i < len(cells) {
				return cells[i]
			}
			return ""
		}
		row := normalizeRow(ws.rowNum, rawFields{
			Code:        get(colCode),
			Tags:        get(colTags),
			Links:       get(colLinks),
			SaleDate:    get(colSaleDate),
			VoiceActors: get(colVoiceActors),
			Title:       get(colTitle),
			Note:        get(colNote),
			WorkType:    get(colWorkType),
			Circle:      get(colCircle),
			ArchiveSize: get(colArchiveSize),
			MP3Size:     get(colMP3Size),
		}, true, ws.date1904)
		row.SourceRow.Int64, row.SourceRow.Valid = int64(ws.rowNum), true
		return row, true, nil
	}
	if err := ws.rows.Error(); err != nil {
		return sourceRow{}, false, unreadable("a worksheet row could not be read", err)
	}
	return sourceRow{}, false, nil
}

func (ws *workbookSource) Close() error {
	var errs []error
	if ws.rows != nil {
		errs = append(errs, ws.rows.Close())
		ws.rows = nil
	}
	if ws.file != nil {
		errs = append(errs, ws.file.Close())
		ws.file = nil
	}
	if ws.tmpDir != "" {
		errs = append(errs, os.RemoveAll(ws.tmpDir))
		ws.tmpDir = ""
	}
	return errors.Join(errs...)
}

// emptyCells reports whether every cell normalizes to NULL.
func emptyCells(cells []string) bool {
	for _, c := range cells {
		if normalizeText(c).Valid {
			return false
		}
	}
	return true
}

// worksheetLastRow reads the <dimension> element of the first worksheet to
// estimate its last row number without parsing the sheet. It returns 0 when
// the element is missing or anything fails; the value only feeds progress.
func worksheetLastRow(filePath string) int {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return 0
	}
	defer zr.Close()
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}

	var wb struct {
		Sheets []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if decodeZipXML(files["xl/workbook.xml"], &wb) != nil || len(wb.Sheets) == 0 ||
		decodeZipXML(files["xl/_rels/workbook.xml.rels"], &rels) != nil {
		return 0
	}
	var target string
	for _, r := range rels.Rels {
		if r.ID == wb.Sheets[0].ID {
			target = r.Target
		}
	}
	if target == "" {
		return 0
	}
	if strings.HasPrefix(target, "/") {
		target = strings.TrimPrefix(target, "/")
	} else {
		target = path.Join("xl", target)
	}
	sheet := files[target]
	if sheet == nil {
		return 0
	}
	rc, err := sheet.Open()
	if err != nil {
		return 0
	}
	defer rc.Close()
	dec := xml.NewDecoder(io.LimitReader(rc, maxDimensionScanBytes))
	for {
		tok, err := dec.Token()
		if err != nil {
			return 0
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "sheetData":
			return 0
		case "dimension":
			for _, a := range se.Attr {
				if a.Name.Local == "ref" {
					return lastRowOfRef(a.Value)
				}
			}
			return 0
		}
	}
}

// lastRowOfRef returns the row of the last cell in a range such as "A1:K75001".
func lastRowOfRef(ref string) int {
	if i := strings.LastIndexByte(ref, ':'); i >= 0 {
		ref = ref[i+1:]
	}
	ref = strings.TrimLeft(ref, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz$")
	n, err := strconv.Atoi(ref)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func decodeZipXML(f *zip.File, v any) error {
	if f == nil {
		return io.ErrUnexpectedEOF
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return xml.NewDecoder(io.LimitReader(rc, 8<<20)).Decode(v)
}
