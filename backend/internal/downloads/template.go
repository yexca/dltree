package downloads

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TemplateWork holds the values a folder template can use.
type TemplateWork struct {
	Code       string
	Title      string
	Circle     string
	VoiceActor string // first voice actor
	WorkType   string
	SaleDate   string
}

// ExampleWork is rendered by the folder preview when no work is named.
var ExampleWork = TemplateWork{
	Code:       "RJ01000001",
	Title:      "Example title",
	Circle:     "Example circle",
	VoiceActor: "Example VA",
	WorkType:   "Voice",
	SaleDate:   "2026-01-01",
}

var templateVars = map[string]func(TemplateWork) string{
	"code": func(w TemplateWork) string { return w.Code },
	"title": func(w TemplateWork) string {
		if strings.TrimSpace(w.Title) == "" {
			return w.Code
		}
		return w.Title
	},
	"circle":      func(w TemplateWork) string { return w.Circle },
	"voice_actor": func(w TemplateWork) string { return w.VoiceActor },
	"work_type":   func(w TemplateWork) string { return w.WorkType },
	"sale_date":   func(w TemplateWork) string { return w.SaleDate },
	"sale_year": func(w TemplateWork) string {
		if len(w.SaleDate) >= 4 {
			y := w.SaleDate[:4]
			for _, c := range y {
				if c < '0' || c > '9' {
					return ""
				}
			}
			return y
		}
		return ""
	},
}

const (
	maxTemplateChars = 200
	maxSegmentBytes  = 200
	unknownSegment   = "unknown"
)

// token is literal text or a variable name.
type token struct {
	text  string
	isVar bool
}

// parseTemplate validates tmpl and splits it into segments of tokens.
func parseTemplate(tmpl string) ([][]token, error) {
	n := utf8.RuneCountInString(tmpl)
	if !utf8.ValidString(tmpl) {
		return nil, errors.New("the folder template is not valid UTF-8")
	}
	if n < 1 || n > maxTemplateChars {
		return nil, fmt.Errorf("the folder template must be 1 to %d characters", maxTemplateChars)
	}
	t := strings.ReplaceAll(tmpl, `\`, "/")
	if strings.HasPrefix(t, "/") {
		return nil, errors.New("the folder template must be a relative path (no leading /)")
	}
	if len(t) >= 2 && t[1] == ':' && isASCIILetter(t[0]) {
		return nil, errors.New("the folder template must be a relative path (no drive letter)")
	}
	var out [][]token
	for _, seg := range strings.Split(t, "/") {
		if seg == "" {
			return nil, errors.New("the folder template has an empty folder name (// or a trailing /)")
		}
		if seg == "." || seg == ".." {
			return nil, fmt.Errorf("the folder template may not use %q as a folder name", seg)
		}
		var toks []token
		rest := seg
		for rest != "" {
			open := strings.IndexAny(rest, "{}")
			if open < 0 {
				toks = append(toks, token{text: rest})
				break
			}
			if rest[open] == '}' {
				return nil, errors.New("the folder template has a } without a {")
			}
			if open > 0 {
				toks = append(toks, token{text: rest[:open]})
			}
			end := strings.IndexAny(rest[open+1:], "{}")
			if end < 0 || rest[open+1+end] == '{' {
				return nil, errors.New("the folder template has a { without a }")
			}
			name := rest[open+1 : open+1+end]
			if _, ok := templateVars[name]; !ok {
				return nil, fmt.Errorf("the folder template uses an unknown variable {%s}", name)
			}
			toks = append(toks, token{text: name, isVar: true})
			rest = rest[open+1+end+1:]
		}
		out = append(out, toks)
	}
	return out, nil
}

func isASCIILetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

// ValidateTemplate checks a folder template against the rules in
// docs/design/downloads.md#folder-template.
func ValidateTemplate(tmpl string) error {
	_, err := parseTemplate(tmpl)
	return err
}

// RenderFolder renders tmpl for w. The result is relative, /-separated, and
// never leaves the downloads directory.
func RenderFolder(tmpl string, w TemplateWork) (string, error) {
	segs, err := parseTemplate(tmpl)
	if err != nil {
		return "", err
	}
	out := make([]string, len(segs))
	for i, toks := range segs {
		var b strings.Builder
		for _, t := range toks {
			if !t.isVar {
				b.WriteString(t.text)
				continue
			}
			v := strings.NewReplacer("/", " ", `\`, " ").Replace(templateVars[t.text](w))
			if strings.TrimSpace(v) == "" {
				v = unknownSegment
			}
			b.WriteString(v)
		}
		out[i] = cleanSegment(b.String())
	}
	return strings.Join(out, "/"), nil
}

// cleanSegment applies rendering steps 2 to 5 to one folder name.
func cleanSegment(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		// White space (tabs and line breaks too) collapses; other control
		// characters become "_".
		switch {
		case unicode.IsSpace(r):
			if !space {
				b.WriteRune(' ')
			}
			space = true
			continue
		case r == utf8.RuneError || unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r):
			r = '_'
		}
		space = false
		b.WriteRune(r)
	}
	s = trimSegment(b.String())
	if s == "" {
		return unknownSegment
	}
	s = avoidReserved(s)
	if len(s) > maxSegmentBytes {
		cut := maxSegmentBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = trimSegment(s[:cut])
		if s == "" {
			return unknownSegment
		}
	}
	return s
}

func trimSegment(s string) string { return strings.Trim(s, " .") }

var reservedNames = func() map[string]bool {
	m := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}
	for i := 1; i <= 9; i++ {
		m[fmt.Sprintf("COM%d", i)] = true
		m[fmt.Sprintf("LPT%d", i)] = true
	}
	return m
}()

// avoidReserved puts "_" after a Windows device name (CON, COM1, ...), before
// any extension: "con" -> "con_", "NUL.txt" -> "NUL_.txt".
func avoidReserved(s string) string {
	name, ext, hasExt := strings.Cut(s, ".")
	if !reservedNames[strings.ToUpper(strings.TrimRight(name, " "))] {
		return s
	}
	if !hasExt {
		return s + "_"
	}
	return name + "_." + ext
}
