package importer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

var (
	rawURLRe        = regexp.MustCompile(`https?://[^\s"'<>\]}\\,]+`)
	megaLinkFieldRe = regexp.MustCompile(`("MEGALinks"\s*:\s*)"(?:\\.|[^"\\])*"`)
)

// redactRawLinks removes URLs and MEGALinks field values from raw workbook or
// legacy text before storing it in import_errors.raw_value.
func redactRawLinks(s string) string {
	s = megaLinkFieldRe.ReplaceAllString(s, `$1"[link]"`)
	s = rawURLRe.ReplaceAllString(s, "[link]")
	return s
}

// link is one MEGA link of a work.
type link struct {
	Group    string
	Order    int
	FileName string
	URL      string
	Size     int64
}

// linkParse is the result of parsing one Links_mega cell.
type linkParse struct {
	Links []link
	// RootValid is false when the cell is not JSON or not an object; the
	// work's stored links must then stay as they are.
	RootValid bool
	Errors    []rowError
}

// parseLinks parses the Links_mega JSON. Groups and items keep document order.
func parseLinks(raw string) linkParse {
	text := normalizeText(raw)
	if !text.Valid {
		return linkParse{RootValid: true}
	}
	links, errs, rootErr := decodeLinkGroups(text.String)
	if rootErr != "" {
		return linkParse{Errors: []rowError{{
			Type:     "invalid_mega_json",
			Message:  rootErr,
			RawValue: redactRawLinks(text.String),
		}}}
	}
	return linkParse{Links: links, RootValid: true, Errors: errs}
}

// decodeLinkGroups walks the root object with a token decoder so the group
// order of the document is kept. rootErr is set when the text is not valid
// JSON or its root is not an object.
func decodeLinkGroups(text string) (links []link, errs []rowError, rootErr string) {
	const notJSON = "MEGA links must be valid JSON."
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, notJSON
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		// Make sure the rest is valid JSON before calling it a wrong root.
		if !json.Valid([]byte(text)) {
			return nil, nil, notJSON
		}
		return nil, nil, "MEGA links JSON root must be an object."
	}
	groupOrder := map[string]int{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, nil, notJSON
		}
		group, _ := keyTok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, nil, notJSON
		}
		var items []json.RawMessage
		if firstByte(value) != '[' || json.Unmarshal(value, &items) != nil {
			errs = append(errs, rowError{
				Type:     "invalid_mega_group",
				Message:  fmt.Sprintf("MEGA link group %q must be an array.", group),
				RawValue: redactRawLinks(string(value)),
			})
			continue
		}
		base := groupOrder[group]
		for offset, item := range items {
			order := base + offset
			l, msg := parseLinkItem(item)
			if msg != "" {
				errs = append(errs, rowError{Type: "invalid_mega_link_item", Message: msg, RawValue: redactRawLinks(string(item))})
				continue
			}
			l.Group, l.Order = group, order
			links = append(links, l)
		}
		groupOrder[group] = base + len(items)
	}
	if _, err := dec.Token(); err != nil { // closing '}'
		return nil, nil, notJSON
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, nil, notJSON
	}
	return links, errs, ""
}

func firstByte(b []byte) byte {
	b = bytes.TrimLeft(b, " \t\r\n")
	if len(b) == 0 {
		return 0
	}
	return b[0]
}

// Messages of an invalid_mega_link_item, shared with the legacy source.
const (
	msgLinkNoFileName = "MEGA link item is missing the FileNames file name."
	msgLinkNoURL      = "MEGA link item is missing the MEGALinks URL."
	msgLinkBadSize    = "MEGA link item Size must be a non-negative integer."
)

// parseLinkItem reads one {"FileNames", "MEGALinks", "Size"} item. msg is
// set when it is invalid.
func parseLinkItem(raw json.RawMessage) (link, string) {
	var fields map[string]json.RawMessage
	if firstByte(raw) != '{' || json.Unmarshal(raw, &fields) != nil {
		return link{}, "MEGA link item must be an object."
	}
	name, ok := jsonText(fields["FileNames"])
	if !ok {
		return link{}, msgLinkNoFileName
	}
	url, ok := jsonText(fields["MEGALinks"])
	if !ok {
		return link{}, msgLinkNoURL
	}
	size, ok := jsonSize(fields["Size"])
	if !ok {
		return link{}, msgLinkBadSize
	}
	return link{FileName: name, URL: url, Size: size}, ""
}

// jsonText accepts a JSON string or number and normalizes it as text.
func jsonText(raw json.RawMessage) (string, bool) {
	if raw == nil {
		return "", false
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return "", false
	}
	var s string
	switch t := v.(type) {
	case string:
		s = t
	case json.Number:
		s = t.String()
	default:
		return "", false
	}
	n := normalizeText(s)
	return n.String, n.Valid
}

// jsonSize accepts a non-negative JSON integer or a string of digits.
func jsonSize(raw json.RawMessage) (int64, bool) {
	if raw == nil {
		return 0, false
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return 0, false
	}
	switch t := v.(type) {
	case json.Number:
		return parseNonNegativeInt(t.String())
	case string:
		return parseNonNegativeInt(strings.TrimSpace(t))
	}
	return 0, false
}

// linkSetHash is the lowercase hex SHA-256 of the link set in order, each
// link written as group \x1f order \x1f file_name \x1f url \x1f size \x1e.
func linkSetHash(links []link) string {
	h := sha256.New()
	var buf []byte
	for _, l := range links {
		buf = buf[:0]
		buf = append(buf, l.Group...)
		buf = append(buf, 0x1f)
		buf = strconv.AppendInt(buf, int64(l.Order), 10)
		buf = append(buf, 0x1f)
		buf = append(buf, l.FileName...)
		buf = append(buf, 0x1f)
		buf = append(buf, l.URL...)
		buf = append(buf, 0x1f)
		buf = strconv.AppendInt(buf, l.Size, 10)
		buf = append(buf, 0x1e)
		h.Write(buf)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// emptyLinkSetHash is the hash of a work with no links.
var emptyLinkSetHash = linkSetHash(nil)
