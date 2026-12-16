package importer

import (
	"database/sql"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/xuri/excelize/v2"
)

// normalizeText trims s; an empty result or "null" in any case is NULL.
func normalizeText(s string) sql.NullString {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "null") {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// splitVoiceActors splits raw voice actor text on runs of two or more
// whitespace characters, then on 、，and ",", then on slashes (splitSlashes).
// Parts are trimmed; empty parts and later duplicates are dropped.
func splitVoiceActors(raw sql.NullString) []string {
	if !raw.Valid {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	for _, chunk := range splitOnWhitespaceRuns(raw.String) {
		for _, part := range strings.FieldsFunc(chunk, func(r rune) bool {
			return r == '、' || r == '，' || r == ','
		}) {
			name := normalizeText(part)
			if !name.Valid {
				continue
			}
			for _, person := range splitSlashes(name.String) {
				if !seen[person] {
					seen[person] = true
					names = append(names, person)
				}
			}
		}
	}
	return names
}

func isSlash(r rune) bool { return r == '/' || r == '／' }

// splitSlashes returns the people a name such as "A／B" joins. The name comes
// back whole when it may not be a list: a known single credit, or a part
// without a letter (a date), with a "cv:" label (character and performer), or
// with an unmatched bracket. Slashes with nothing between them name nobody.
func splitSlashes(name string) []string {
	if !strings.ContainsFunc(name, isSlash) {
		return []string{name}
	}
	var parts []string
	for _, p := range strings.FieldsFunc(name, isSlash) {
		if part := normalizeText(p); part.Valid {
			parts = append(parts, part.String)
		}
	}
	if len(parts) < 2 {
		return parts
	}
	if isSlashCredit(parts) {
		return []string{name}
	}
	for _, p := range parts {
		if !strings.ContainsFunc(p, unicode.IsLetter) || isCVLabeled(p) || !bracketsMatch(p) {
			return []string{name}
		}
	}
	return parts
}

func isCVLabeled(s string) bool {
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "cv:") || strings.HasPrefix(lower, "cv：") || strings.HasPrefix(lower, "cv.")
}

func bracketsMatch(s string) bool {
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '（', '[', '【':
			depth++
		case ')', '）', ']', '】':
			depth--
		}
		if depth < 0 {
			return false
		}
	}
	return depth == 0
}

// splitOnWhitespaceRuns splits s on every run of two or more whitespace
// characters. A single whitespace character stays inside its part.
func splitOnWhitespaceRuns(s string) []string {
	var parts []string
	runes := []rune(s)
	start := 0
	for i := 0; i < len(runes); {
		if !unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		j := i
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		if j-i >= 2 {
			parts = append(parts, string(runes[start:i]))
			start = j
		}
		i = j
	}
	return append(parts, string(runes[start:]))
}

var sizeUnits = map[string]int64{
	"B":  1,
	"KB": 1 << 10,
	"MB": 1 << 20,
	"GB": 1 << 30,
	"TB": 1 << 40,
}

// parseSize parses "<number> <unit>" with 1024-based units B to TB, case
// insensitive, truncated to whole bytes. ok is false when the text does not
// match or the result does not fit in an int64.
func parseSize(text string) (int64, bool) {
	s := strings.TrimSpace(text)
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, false
	}
	if i < len(s) && s[i] == '.' {
		j := i + 1
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j == i+1 {
			return 0, false
		}
		i = j
	}
	number := s[:i]
	unit := strings.TrimLeftFunc(s[i:], unicode.IsSpace)
	factor, ok := sizeUnits[strings.ToUpper(unit)]
	if !ok || !isASCII(unit) {
		return 0, false
	}
	// Trim leading zeros and cap fractional precision at 40 digits: since the
	// largest factor is 2^40, every K/2^40 has an exact terminating decimal of
	// at most 40 fractional digits, so truncating further digits preserves the
	// exact floor while preventing unbounded big.Rat work.
	intPart, fracPart, hasDot := strings.Cut(number, ".")
	intPart = strings.TrimLeft(intPart, "0")
	if intPart == "" {
		intPart = "0"
	}
	if len(intPart) > 20 {
		return 0, false
	}
	if hasDot {
		if len(fracPart) > 40 {
			fracPart = fracPart[:40]
		}
		number = intPart + "." + fracPart
	} else {
		number = intPart
	}
	r, ok := new(big.Rat).SetString(number)
	if !ok {
		return 0, false
	}
	r.Mul(r, new(big.Rat).SetInt64(factor))
	n := new(big.Int).Quo(r.Num(), r.Denom())
	if !n.IsInt64() {
		return 0, false
	}
	return n.Int64(), true
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// maxDateSerial is 9999-12-31 in the 1900 date system.
const maxDateSerial = 2958465

// normalizeSaleDate returns the stored sale date and whether it is a valid
// YYYY-MM-DD value. serialOK allows a numeric value to be read as an Excel
// date serial (workbooks only).
func normalizeSaleDate(raw string, serialOK, date1904 bool) (sql.NullString, bool) {
	text := normalizeText(raw)
	if !text.Valid {
		return text, true
	}
	s := text.String
	if serialOK && isDecimal(s) {
		if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 1 && f <= maxDateSerial {
			if t, err := excelize.ExcelDateToTime(f, date1904); err == nil && t.Year() >= 1 && t.Year() <= 9999 {
				return sql.NullString{String: t.Format(time.DateOnly), Valid: true}, true
			}
		}
	}
	if d, ok := datePrefix(s); ok {
		return sql.NullString{String: d, Valid: true}, true
	}
	if d, ok := cjkDate(s); ok {
		return sql.NullString{String: d, Valid: true}, true
	}
	return text, false
}

// cjkDate accepts YYYY年MM月DD日 (zero-padded) and returns YYYY-MM-DD.
func cjkDate(s string) (string, bool) {
	y, rest, ok := strings.Cut(s, "年")
	if !ok || len(y) != 4 || !allDigits(y) {
		return "", false
	}
	m, rest, ok := strings.Cut(rest, "月")
	if !ok || len(m) != 2 || !allDigits(m) {
		return "", false
	}
	d, rest, ok := strings.Cut(rest, "日")
	if !ok || rest != "" || len(d) != 2 || !allDigits(d) {
		return "", false
	}
	out := y + "-" + m + "-" + d
	if _, err := time.Parse(time.DateOnly, out); err != nil {
		return "", false
	}
	return out, true
}

// isDecimal reports whether s is digits with an optional fraction.
func isDecimal(s string) bool {
	dot := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
		case c == '.' && !dot && i > 0 && i < len(s)-1:
			dot = true
		default:
			return false
		}
	}
	return s != ""
}

// datePrefix accepts YYYY-MM-DD, optionally followed by " HH:MM:SS" or
// "THH:MM:SS" with an optional fraction, and returns the date part.
func datePrefix(s string) (string, bool) {
	if !matchDigits(s, "dddd-dd-dd") {
		return "", false
	}
	if _, err := time.Parse(time.DateOnly, s[:10]); err != nil {
		return "", false
	}
	if len(s) == 10 {
		return s, true
	}
	rest := s[10:]
	if len(rest) < 9 || (rest[0] != ' ' && rest[0] != 'T') || !matchDigits(rest[1:9], "dd:dd:dd") {
		return "", false
	}
	if _, err := time.Parse(time.TimeOnly, rest[1:9]); err != nil {
		return "", false
	}
	frac := rest[9:]
	if frac == "" {
		return s[:10], true
	}
	if len(frac) < 2 || frac[0] != '.' || !allDigits(frac[1:]) {
		return "", false
	}
	return s[:10], true
}

// matchDigits reports whether s has the shape of pattern, where 'd' is an
// ASCII digit and any other byte must match exactly.
func matchDigits(s, pattern string) bool {
	if len(s) < len(pattern) {
		return false
	}
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == 'd' {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		} else if s[i] != pattern[i] {
			return false
		}
	}
	return true
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// parseNonNegativeInt parses an unsigned decimal integer that fits in int64.
func parseNonNegativeInt(s string) (int64, bool) {
	if !allDigits(s) {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 || n > math.MaxInt64 {
		return 0, false
	}
	return n, true
}

// cut shortens s to at most maxRawValue characters.
func cut(s string) string {
	if len(s) <= maxRawValue {
		return s
	}
	n := 0
	for i := range s {
		if n == maxRawValue {
			return s[:i]
		}
		n++
	}
	return s
}

const maxRawValue = 2000
