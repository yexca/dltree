package migrations

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"testing"
)

// merged pins every migration by its SHA-256 (with LF line ends). A database
// that applied a file never runs it again, so an edit would leave old and new
// databases with different schemas.
var merged = map[string]string{
	"0001_init.sql":       "ab67c69dfbd33e0108890ed5b3a48e995eccdecbd3afd844507e23fcc9ce4600",
	"0002_downloads.sql":  "51934fb28ca1a23704dbc09c372e6cfcefde83220a52c95def3f0c46b9388f35",
	"0003_par2.sql":       "eb753e86d59231420ac3d2402de35bd16d82d4ce3e805e1f972a5b5b1f7f3586",
	"0004_work_types.sql": "e19bcd945fa8276c84d208ce8d67b545f58399b5a23fa2b058d40bba2beb535e",
}

func TestMergedMigrationsStayUnchanged(t *testing.T) {
	names, err := fs.Glob(FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, name := range names {
		found[name] = true
		body, err := fs.ReadFile(FS, name)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n")))
		got := hex.EncodeToString(sum[:])
		switch want, ok := merged[name]; {
		case !ok:
			t.Errorf("%s is new: add it to merged as %q", name, got)
		case got != want:
			t.Errorf("%s changed: restore it and put the change in a new migration. Only a file that is not on main yet may change its pin, to %q", name, got)
		}
	}
	for name := range merged {
		if !found[name] {
			t.Errorf("%s is gone: restore it, because databases record it as applied", name)
		}
	}
}
