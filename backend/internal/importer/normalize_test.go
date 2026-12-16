package importer

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeText(t *testing.T) {
	for in, want := range map[string]sql.NullString{
		"  Example title \t": {String: "Example title", Valid: true},
		"":                   {},
		"   ":                {},
		"null":               {},
		"NULL":               {},
		" Null ":             {},
		"nullable":           {String: "nullable", Valid: true},
		"RJ01000001":         {String: "RJ01000001", Valid: true},
		"rj01000001":         {String: "rj01000001", Valid: true}, // case kept
		"　全角　":               {String: "全角", Valid: true},
	} {
		if got := normalizeText(in); got != want {
			t.Errorf("normalizeText(%q) = %+v, want %+v", in, got, want)
		}
	}
}

func TestSplitVoiceActors(t *testing.T) {
	for in, want := range map[string][]string{
		"Example A  Example B":          {"Example A", "Example B"},
		"Example A、Example B，Example C": {"Example A", "Example B", "Example C"},
		"Example A,Example B":           {"Example A", "Example B"},
		"Example A \t Example B":        {"Example A", "Example B"},
		"Example A 、 Example A":         {"Example A"},
		"Example A, , Example B,":       {"Example A", "Example B"},
		"Example A　　Example B":          {"Example A", "Example B"},
		"Single Name":                   {"Single Name"},
		"   ":                           nil,
		"null":                          nil,
	} {
		got := splitVoiceActors(normalizeText(in))
		if !reflect.DeepEqual(got, want) {
			t.Errorf("splitVoiceActors(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSize(t *testing.T) {
	ok := map[string]int64{
		"0B":         0,
		"512 B":      512,
		"1KB":        1024,
		"1.5 KB":     1536,
		"1.5kb":      1536,
		"2 MB":       2 << 20,
		"1.25 GB":    1342177280,
		"1 TB":       1 << 40,
		"1.0000001B": 1,       // truncated
		"0.9 KB":     921,     // 921.6 truncated
		"3   gb":     3 << 30, // spaces between
		"3　GB":       3 << 30,
	}
	for in, want := range ok {
		got, valid := parseSize(in)
		if !valid || got != want {
			t.Errorf("parseSize(%q) = %d, %v; want %d", in, got, valid, want)
		}
	}
	if got, valid := parseSize("0." + strings.Repeat("9", 100000) + " GB"); !valid || got != (1<<30)-1 {
		t.Errorf("long decimal parseSize = %d, %v; want %d", got, valid, (1<<30)-1)
	}
	for _, in := range []string{"", "GB", "1", "1.GB", ".5 GB", "-1 GB", "1 PB", "about 1GB", "1 GB approx", "1,5 GB", "99999999999 TB"} {
		if got, valid := parseSize(in); valid {
			t.Errorf("parseSize(%q) = %d, want invalid", in, got)
		}
	}
}

func TestNormalizeSaleDate(t *testing.T) {
	type want struct {
		value string
		valid bool
		ok    bool
	}
	cases := []struct {
		in       string
		serial   bool
		date1904 bool
		want     want
	}{
		{"2024-01-02", true, false, want{"2024-01-02", true, true}},
		{" 2024-01-02 03:04:05 ", true, false, want{"2024-01-02", true, true}},
		{"2024-01-02T03:04:05", true, false, want{"2024-01-02", true, true}},
		{"2024-01-02T03:04:05.123", true, false, want{"2024-01-02", true, true}},
		{"45293", true, false, want{"2024-01-02", true, true}},
		{"45293.75", true, false, want{"2024-01-02", true, true}},
		{"43831", true, true, want{"2024-01-02", true, true}},
		{"45293", false, false, want{"45293", true, false}}, // legacy text is never a serial
		{"2024年01月02日", true, false, want{"2024-01-02", true, true}},
		{"2024年01月02日", false, false, want{"2024-01-02", true, true}},
		{"2024年1月2日", true, false, want{"2024年1月2日", true, false}},
		{"2024年01月02日 03:04", true, false, want{"2024年01月02日 03:04", true, false}},
		{"100-01-01", true, false, want{"100-01-01", true, false}},
		{"2024/01/02", true, false, want{"2024/01/02", true, false}},
		{"2024-01-02 03:04", true, false, want{"2024-01-02 03:04", true, false}},
		{"2024-02-31", true, false, want{"2024-02-31", true, false}},
		{"2024-13-01", true, false, want{"2024-13-01", true, false}},
		{"2024-01-02 99:99:99", true, false, want{"2024-01-02 99:99:99", true, false}},
		{"2024年99月99日", true, false, want{"2024年99月99日", true, false}},
		{"2958465", true, true, want{"2958465", true, false}}, // past 9999-12-31 in 1904 system
		{"0", true, false, want{"0", true, false}},
		{"", true, false, want{"", false, true}},
		{"null", true, false, want{"", false, true}},
	}
	for _, c := range cases {
		got, ok := normalizeSaleDate(c.in, c.serial, c.date1904)
		if got.String != c.want.value || got.Valid != c.want.valid || ok != c.want.ok {
			t.Errorf("normalizeSaleDate(%q, %v, %v) = %+v, %v; want %+v", c.in, c.serial, c.date1904, got, ok, c.want)
		}
	}
}

func TestParseLinksKeepsGroupAndItemOrder(t *testing.T) {
	raw := `{"Z":[{"FileNames":"z.zip","MEGALinks":"https://mega.example/z","Size":1}],
	         "A":[{"FileNames":"a0.zip","MEGALinks":"https://mega.example/a0","Size":"20"}, 5, {"FileNames":"a2.zip","MEGALinks":"https://mega.example/a2","Size":30}],
	         "C":[]}`
	p := parseLinks(raw)
	if !p.RootValid {
		t.Fatalf("root invalid: %+v", p.Errors)
	}
	want := []link{
		{Group: "Z", Order: 0, FileName: "z.zip", URL: "https://mega.example/z", Size: 1},
		{Group: "A", Order: 0, FileName: "a0.zip", URL: "https://mega.example/a0", Size: 20},
		{Group: "A", Order: 2, FileName: "a2.zip", URL: "https://mega.example/a2", Size: 30},
	}
	if !reflect.DeepEqual(p.Links, want) {
		t.Fatalf("links = %+v\nwant %+v", p.Links, want)
	}
	if len(p.Errors) != 1 || p.Errors[0].Type != "invalid_mega_link_item" || p.Errors[0].RawValue != "5" {
		t.Fatalf("errors = %+v", p.Errors)
	}
}

func TestParseLinksErrors(t *testing.T) {
	cases := []struct {
		raw       string
		rootValid bool
		links     int
		types     []string
	}{
		{"", true, 0, nil},
		{"  null ", true, 0, nil},
		{`{}`, true, 0, nil},
		{`not json`, false, 0, []string{"invalid_mega_json"}},
		{`{"C":[{"FileNames":"a","MEGALinks":"b","Size":1}]`, false, 0, []string{"invalid_mega_json"}},
		{`{"C":[]} {}`, false, 0, []string{"invalid_mega_json"}},
		{`{"C":"x", "D":[{"FileNames":"a","MEGALinks":"b","Size":1}], "E":[1,]}`, false, 0, []string{"invalid_mega_json"}},
		{`[{"FileNames":"a","MEGALinks":"b","Size":1}]`, false, 0, []string{"invalid_mega_json"}},
		{`"text"`, false, 0, []string{"invalid_mega_json"}},
		{`{"C":{"FileNames":"a"},"D":[{"FileNames":"a","MEGALinks":"b","Size":1}]}`, true, 1, []string{"invalid_mega_group"}},
		{`{"C":[
			"string",
			{"MEGALinks":"https://mega.example/x","Size":1},
			{"FileNames":"  ","MEGALinks":"https://mega.example/x","Size":1},
			{"FileNames":"a.zip","Size":1},
			{"FileNames":"a.zip","MEGALinks":"https://mega.example/x"},
			{"FileNames":"a.zip","MEGALinks":"https://mega.example/x","Size":-1},
			{"FileNames":"a.zip","MEGALinks":"https://mega.example/x","Size":1.5},
			{"FileNames":"a.zip","MEGALinks":"https://mega.example/x","Size":"1.5"},
			{"FileNames":"a.zip","MEGALinks":"https://mega.example/x","Size":true},
			{"FileNames":"a.zip","MEGALinks":"https://mega.example/x","Size":" 7 "}
		]}`, true, 1, []string{
			"invalid_mega_link_item", "invalid_mega_link_item", "invalid_mega_link_item", "invalid_mega_link_item",
			"invalid_mega_link_item", "invalid_mega_link_item", "invalid_mega_link_item", "invalid_mega_link_item",
			"invalid_mega_link_item",
		}},
	}
	for _, c := range cases {
		p := parseLinks(c.raw)
		var types []string
		for _, e := range p.Errors {
			types = append(types, e.Type)
		}
		if p.RootValid != c.rootValid || len(p.Links) != c.links || !reflect.DeepEqual(types, c.types) {
			t.Errorf("parseLinks(%q) = valid %v, %d links, errors %v; want %v, %d, %v",
				c.raw, p.RootValid, len(p.Links), types, c.rootValid, c.links, c.types)
		}
	}
	if p := parseLinks(`{"C":[{"FileNames":"a","MEGALinks":"b","Size":" 7 "}]}`); len(p.Links) != 1 || p.Links[0].Size != 7 || p.Links[0].Order != 0 {
		t.Errorf("digit string size: %+v", p)
	}
	// Error raw values must never leak MEGA URLs or keys.
	for _, raw := range []string{
		`{"C":[{"FileNames":"a.zip","MEGALinks":"https://mega.example/file/AAA#SECRETKEY","Size":-1}]}`,
		`{"C":"https://mega.example/file/AAA#SECRETKEY"}`,
		`{"C":[{"MEGALinks":"https://mega.example/file/AAA#SECRETKEY"`,
	} {
		p := parseLinks(raw)
		if len(p.Errors) == 0 {
			t.Fatalf("expected error for %q", raw)
		}
		for _, e := range p.Errors {
			if strings.Contains(e.RawValue, "SECRETKEY") || strings.Contains(e.RawValue, "mega.example") {
				t.Errorf("raw_value leaked URL: %q", e.RawValue)
			}
		}
	}
}

func TestLinkSetHash(t *testing.T) {
	links := []link{
		{Group: "C", Order: 0, FileName: "a.zip", URL: "https://mega.example/a", Size: 10},
		{Group: "C", Order: 2, FileName: "b.zip", URL: "https://mega.example/b", Size: 0},
	}
	payload := "C\x1f0\x1fa.zip\x1fhttps://mega.example/a\x1f10\x1e" +
		"C\x1f2\x1fb.zip\x1fhttps://mega.example/b\x1f0\x1e"
	sum := sha256.Sum256([]byte(payload))
	if got, want := linkSetHash(links), hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("hash = %s, want %s", got, want)
	}
	empty := sha256.Sum256(nil)
	if got := linkSetHash(nil); got != hex.EncodeToString(empty[:]) {
		t.Fatalf("empty hash = %s", got)
	}
	swapped := []link{links[1], links[0]}
	if linkSetHash(swapped) == linkSetHash(links) {
		t.Fatal("order does not change the hash")
	}
}

func TestCutRawValue(t *testing.T) {
	long := strings.Repeat("字", 2500)
	got := cut(long)
	if n := len([]rune(got)); n != 2000 {
		t.Fatalf("cut kept %d characters", n)
	}
	if cut("short") != "short" {
		t.Fatal("cut changed a short value")
	}
}
