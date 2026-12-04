package downloads_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yexca/dltree/backend/internal/downloads"
)

func TestValidateTemplate(t *testing.T) {
	valid := []string{
		"{code}",
		"{circle}/{code} {title}",
		`{sale_year}\{code}`,
		"Library/{work_type}/{voice_actor}/{sale_date}",
		"plain folder",
		"{code}.d",
		strings.Repeat("a", 200),
		strings.Repeat("あ", 200), // characters, not bytes
	}
	for _, tmpl := range valid {
		if err := downloads.ValidateTemplate(tmpl); err != nil {
			t.Errorf("ValidateTemplate(%q) = %v, want nil", tmpl, err)
		}
	}
	invalid := map[string]string{
		"empty":                   "",
		"201 characters":          strings.Repeat("a", 201),
		"leading slash":           "/{code}",
		"leading backslash":       `\{code}`,
		"drive letter":            "C:{code}",
		"drive letter with slash": "d:/{code}",
		"empty segment":           "{circle}//{code}",
		"trailing slash":          "{code}/",
		"dot segment":             "./{code}",
		"dot dot segment":         "{circle}/../{code}",
		"dot dot backslash":       `..\{code}`,
		"unknown variable":        "{author}",
		"empty braces":            "{}",
		"unclosed brace":          "{code",
		"stray close brace":       "code}",
		"nested brace":            "{co{de}}",
		"case matters":            "{CODE}",
	}
	for name, tmpl := range invalid {
		if err := downloads.ValidateTemplate(tmpl); err == nil {
			t.Errorf("%s: ValidateTemplate(%q) = nil, want an error", name, tmpl)
		}
	}
}

func TestRenderFolder(t *testing.T) {
	w := downloads.TemplateWork{Code: "RJ01000001", Title: "Example title", Circle: "Example circle",
		VoiceActor: "Example VA", WorkType: "Voice", SaleDate: "2026-01-02"}
	cases := []struct {
		name, tmpl string
		w          downloads.TemplateWork
		want       string
	}{
		{"default", "{code}", w, "RJ01000001"},
		{"every variable", "{circle}/{sale_year}/{sale_date} {work_type} {voice_actor}/{code} {title}", w,
			"Example circle/2026/2026-01-02 Voice Example VA/RJ01000001 Example title"},
		{"backslash separates", `{circle}\{code}`, w, "Example circle/RJ01000001"},
		{"title falls back to the code", "{title}", downloads.TemplateWork{Code: "RJ01000002"}, "RJ01000002"},
		{"empty value is unknown", "{circle}/{code}", downloads.TemplateWork{Code: "RJ01000002"}, "unknown/RJ01000002"},
		{"blank value is unknown", "{circle}", downloads.TemplateWork{Circle: "   "}, "unknown"},
		{"sale year needs digits", "{sale_year}", downloads.TemplateWork{SaleDate: "Spring 2026"}, "unknown"},
		{"sale date kept as stored", "{sale_date}", downloads.TemplateWork{SaleDate: "2026/1/2"}, "2026 1 2"},
		{"slash in a value never adds a segment", "{circle}", downloads.TemplateWork{Circle: "A/B\\C"}, "A B C"},
		{"forbidden characters", "{title}", downloads.TemplateWork{Title: `a<b>c:d"e|f?g*h`}, "a_b_c_d_e_f_g_h"},
		{"control characters", "{title}", downloads.TemplateWork{Title: "a\x00b\x1fc\x7fd"}, "a_b_c_d"},
		{"white space collapses", "{title}", downloads.TemplateWork{Title: "a \t\n  b\u3000c"}, "a b c"},
		{"trims spaces and dots", "{title}", downloads.TemplateWork{Title: " .. a b. . "}, "a b"},
		{"segment that ends empty", "x{title}x/{code}", downloads.TemplateWork{Code: "C", Title: "x"}, "xxx/C"},
		{"dots only", "{title}", downloads.TemplateWork{Title: "..."}, "unknown"},
		{"literal dots trimmed", "{code}.", downloads.TemplateWork{Code: "C"}, "C"},
		{"reserved name", "{title}", downloads.TemplateWork{Title: "con"}, "con_"},
		{"reserved name with extension", "{title}", downloads.TemplateWork{Title: "NUL.txt"}, "NUL_.txt"},
		{"reserved COM and LPT", "{title}/{circle}", downloads.TemplateWork{Title: "COM1", Circle: "lpt9.a.b"}, "COM1_/lpt9_.a.b"},
		{"not reserved", "{title}", downloads.TemplateWork{Title: "CONSOLE"}, "CONSOLE"},
		{"COM0 not reserved", "{title}", downloads.TemplateWork{Title: "COM0"}, "COM0"},
	}
	for _, c := range cases {
		got, err := downloads.RenderFolder(c.tmpl, c.w)
		if err != nil || got != c.want {
			t.Errorf("%s: RenderFolder(%q) = %q, %v; want %q", c.name, c.tmpl, got, err, c.want)
		}
	}

	// Cut to 200 bytes at a UTF-8 boundary, then trimmed again.
	long := strings.Repeat("あ", 70) // 210 bytes
	got, _ := downloads.RenderFolder("{title}", downloads.TemplateWork{Title: long})
	if got != strings.Repeat("あ", 66) {
		t.Errorf("long title = %d bytes %q", len(got), got)
	}
	got, _ = downloads.RenderFolder("{title}", downloads.TemplateWork{Title: strings.Repeat("a", 199) + " .b"})
	if got != strings.Repeat("a", 199) {
		t.Errorf("cut then trim = %q", got)
	}

	if _, err := downloads.RenderFolder("../{code}", w); err == nil {
		t.Error("an invalid template rendered")
	}
}

// TestRenderFolderTraversal tries to leave the downloads directory through
// every variable.
func TestRenderFolderTraversal(t *testing.T) {
	attacks := []string{"..", "../..", "../../etc/passwd", `..\..\Windows`, "/etc", `C:\Windows`, "a/../../b",
		". .", "..\x00..", "~/x"}
	vars := map[string]func(downloads.TemplateWork, string) downloads.TemplateWork{
		"code":        func(w downloads.TemplateWork, v string) downloads.TemplateWork { w.Code = v; return w },
		"title":       func(w downloads.TemplateWork, v string) downloads.TemplateWork { w.Title = v; return w },
		"circle":      func(w downloads.TemplateWork, v string) downloads.TemplateWork { w.Circle = v; return w },
		"voice_actor": func(w downloads.TemplateWork, v string) downloads.TemplateWork { w.VoiceActor = v; return w },
		"work_type":   func(w downloads.TemplateWork, v string) downloads.TemplateWork { w.WorkType = v; return w },
		"sale_date":   func(w downloads.TemplateWork, v string) downloads.TemplateWork { w.SaleDate = v; return w },
		"sale_year":   func(w downloads.TemplateWork, v string) downloads.TemplateWork { w.SaleDate = v; return w },
	}
	base := filepath.Join(t.TempDir(), "downloads")
	for name, set := range vars {
		for _, tmpl := range []string{"{" + name + "}", "x/{" + name + "}/y", "{" + name + "}{" + name + "}"} {
			for _, v := range attacks {
				folder, err := downloads.RenderFolder(tmpl, set(downloads.TemplateWork{Code: "RJ01000001"}, v))
				if err != nil {
					t.Fatalf("%s %q: %v", tmpl, v, err)
				}
				for _, seg := range strings.Split(folder, "/") {
					if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `\:`) {
						t.Errorf("%s with %q rendered the segment %q (folder %q)", tmpl, v, seg, folder)
					}
				}
				full := filepath.Join(base, filepath.FromSlash(folder))
				if rel, err := filepath.Rel(base, full); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
					t.Errorf("%s with %q leaves the downloads directory: %q", tmpl, v, folder)
				}
			}
		}
	}
}
