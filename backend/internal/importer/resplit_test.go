package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yexca/dltree/backend/internal/store"
)

// withSlashCredits makes names the listed credits for the test.
func withSlashCredits(t *testing.T, names ...string) {
	t.Helper()
	setSlashCredits(names)
	t.Cleanup(func() { setSlashCredits(nil) })
}

func TestSplitVoiceActorsOnSlashes(t *testing.T) {
	withSlashCredits(t, "Name K / Reading K", "ib/Name L@example")
	for raw, want := range map[string]string{
		"Name A／Name B":                 "Name A|Name B",
		"Name A/Name B / Name C":        "Name A|Name B|Name C",
		"Name A  /  Name B":             "Name A|Name B",
		"Name A／Name B    Name C":       "Name A|Name B|Name C",
		"Name A／Name A、Name B／Name A":   "Name A|Name B",
		"/ Name A":                      "Name A",
		"Name A/":                       "Name A",
		"Name A／／Name B":                "Name A|Name B",
		"/":                             "",
		"2024/01/02 00:00":              "2024/01/02 00:00",
		"Example character/cv:Name A":   "Example character/cv:Name A",
		"Example character／CV：Name A":   "Example character／CV：Name A",
		"Name A（alias／other）":           "Name A（alias／other）",
		"Name A (x)／Name B":             "Name A (x)|Name B",
		"Name K/Reading K":              "Name K/Reading K",
		"name k ／ reading k":            "name k ／ reading k",
		"IB/Name L@example":             "IB/Name L@example",
		"N/A":                           "N/A",
		"Name K/Reading K/Name A":       "Name K|Reading K|Name A",
		"Name A／Name B,Name C，Name D／/": "Name A|Name B|Name C|Name D",
	} {
		got := strings.Join(splitVoiceActors(sql.NullString{String: raw, Valid: true}), "|")
		if got != want {
			t.Errorf("%q: %q, want %q", raw, got, want)
		}
	}
}

func actorNames(t *testing.T, db *store.DB, code string) []string {
	t.Helper()
	rows, err := db.Read.Query(`SELECT v.name FROM work_voice_actors a JOIN voice_actors v ON v.id = a.voice_actor_id
		JOIN works w ON w.id = a.work_id WHERE w.code = ? ORDER BY a.position`, code)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

// joinActors stores names for code the way an import without the slash rule
// did.
func joinActors(t *testing.T, db *store.DB, code string, names ...string) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Write.Exec(query, args...); err != nil {
			t.Fatalf("exec %q: %v", query, err)
		}
	}
	exec(`DELETE FROM work_voice_actors WHERE work_id = (SELECT id FROM works WHERE code = ?)`, code)
	for pos, name := range names {
		exec(`INSERT INTO voice_actors (name) VALUES (?) ON CONFLICT (name) DO NOTHING`, name)
		exec(`INSERT INTO work_voice_actors (work_id, voice_actor_id, position)
			SELECT w.id, v.id, ? FROM works w, voice_actors v WHERE w.code = ? AND v.name = ?`, pos, code, name)
	}
}

func TestResplitRewritesJoinedNamesAtANewRevision(t *testing.T) {
	withSlashCredits(t, "Name K/Reading K")
	db := openTestDB(t)
	row := func(code, actors string) testRow {
		r := work(code)
		r.VoiceActors = actors
		return r
	}
	rows := []testRow{
		row("RJ01000001", "Name A／Name B"),
		row("RJ01000002", "Name K/Reading K"),
		row("RJ01000003", "Name A"),
		row("RJ01000004", "Name C/Name D"),
	}
	first := mustImport(t, db, writeWorkbook(t, rows), fullSync())
	// The fourth work is removed.
	removed := mustImport(t, db, writeWorkbook(t, rows[:3]), Options{
		SourceName: "Example workbook.xlsx", Trigger: TriggerWeb, FullSync: true, AllowLargeRemoval: true,
	})

	resplit := func(want int) {
		t.Helper()
		n, err := ResplitVoiceActors(context.Background(), db)
		if err != nil || n != want {
			t.Fatalf("resplit = %d, %v; want %d", n, err, want)
		}
	}
	// What an import stores already agrees with the rule.
	resplit(0)

	joinActors(t, db, "RJ01000001", "Name A／Name B")
	joinActors(t, db, "RJ01000004", "Name C/Name D")
	resplit(1)

	for code, want := range map[string]string{
		"RJ01000001": "Name A|Name B",
		"RJ01000002": "Name K/Reading K",
		"RJ01000003": "Name A",
		"RJ01000004": "Name C|Name D",
	} {
		if got := strings.Join(actorNames(t, db, code), "|"); got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
	next := removed.ImportID + 1
	for code, want := range map[string]int64{
		"RJ01000001": next,
		"RJ01000002": first.ImportID,
		"RJ01000003": first.ImportID,
		// Removed: rewritten, not moved.
		"RJ01000004": removed.ImportID,
	} {
		if got := getWork(t, db, code).ChangedRevision; got != want {
			t.Errorf("%s: changed_revision %d, want %d", code, got, want)
		}
	}
	var changed int
	if err := db.Read.QueryRow(`SELECT index_changed FROM imports WHERE id = ?`, next).Scan(&changed); err != nil || changed != 1 {
		t.Fatalf("recorded cleanup: %d changed, %v", changed, err)
	}
	var joined int
	if err := db.Read.QueryRow(`SELECT COUNT(*) FROM voice_actors WHERE name IN ('Name A／Name B', 'Name C/Name D')`).Scan(&joined); err != nil || joined != 0 {
		t.Fatalf("joined names left: %d, %v", joined, err)
	}

	// A second start finds nothing, and the same workbook changes nothing.
	resplit(0)
	res := mustImport(t, db, writeWorkbook(t, rows[:3]), fullSync())
	if res.Stats.Unchanged != 3 || res.Stats.IndexChanged != 0 {
		t.Fatalf("reimport = %+v", res.Stats)
	}

	// A credit listed later joins the names again on the next start.
	withSlashCredits(t, "Name K/Reading K", "Name A/Name B")
	resplit(1)
	if got := strings.Join(actorNames(t, db, "RJ01000001"), "|"); got != "Name A／Name B" {
		t.Fatalf("listed credit: %q", got)
	}
}

// An import takes its revision before it reads the file. A re-split that took
// a higher one meanwhile would hide the import's changes from a client that
// had already synced to it.
func TestResplitWaitsForARunningImport(t *testing.T) {
	db := openTestDB(t)
	joined, changed := work("RJ01000001"), work("RJ01000002")
	joined.VoiceActors = "Name A/Name B"
	mustImport(t, db, writeWorkbook(t, []testRow{joined, changed}), fullSync())
	joinActors(t, db, "RJ01000001", "Name A/Name B") // stored before the slash rule

	changed.Title = "Example title, changed"
	var cursor int64 // where a client that syncs during the import gets to
	res, err := Run(context.Background(), db, writeWorkbook(t, []testRow{joined, changed}), fullSync(), func(p Progress) {
		if p.Phase != PhaseReading || cursor != 0 {
			return
		}
		if n, err := ResplitVoiceActors(context.Background(), db); err != nil || n != 0 {
			t.Errorf("resplit during an import = %d, %v; want 0", n, err)
		}
		cursor = revision(t, db)
	})
	if err != nil || res.Status != "completed" || res.Stats.IndexChanged != 1 {
		t.Fatalf("run: %v %+v", err, res)
	}
	if got := getWork(t, db, "RJ01000002").ChangedRevision; got <= cursor {
		t.Fatalf("the import's change is at revision %d; a client at %d never sees it", got, cursor)
	}

	// The next start catches up.
	if n, err := ResplitVoiceActors(context.Background(), db); err != nil || n != 1 {
		t.Fatalf("resplit after the import = %d, %v; want 1", n, err)
	}
	if got := getWork(t, db, "RJ01000001").ChangedRevision; got <= res.ImportID {
		t.Fatalf("resplit revision %d, want above %d", got, res.ImportID)
	}
}

func TestLoadVoiceActorCredits(t *testing.T) {
	t.Cleanup(func() { setSlashCredits(nil) })
	path := filepath.Join(t.TempDir(), "voice-actor-credits.txt")
	list := "\ufeff# one performer each\n\nName K / Reading K\r\nName M\nib/Name L@example\n"
	if err := os.WriteFile(path, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := LoadVoiceActorCredits(path)
	if err != nil || n != 2 {
		t.Fatalf("load = %d, %v; want 2", n, err)
	}
	split := func(raw string) string {
		return strings.Join(splitVoiceActors(sql.NullString{String: raw, Valid: true}), "|")
	}
	for raw, want := range map[string]string{
		"Name K／Reading K":    "Name K／Reading K",
		"IB / Name L@example": "IB / Name L@example",
		"N/A":                 "N/A",
		"Name A/Name B":       "Name A|Name B",
	} {
		if got := split(raw); got != want {
			t.Errorf("%q: %q, want %q", raw, got, want)
		}
	}

	// Without the file only the built-in credits stay whole.
	if n, err := LoadVoiceActorCredits(filepath.Join(t.TempDir(), "missing.txt")); err != nil || n != 0 {
		t.Fatalf("missing file = %d, %v", n, err)
	}
	if got := split("Name K/Reading K"); got != "Name K|Reading K" {
		t.Fatalf("after missing file: %q", got)
	}
}
