package works_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/works"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

func mustExec(t testing.TB, db *store.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Write.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// addDownload queues (or records) a download of every active link of code.
func addDownload(t testing.TB, db *store.DB, code, status string) (downloadID, itemID int64) {
	t.Helper()
	res, err := db.Write.Exec(`INSERT INTO downloads(work_id, folder, status, total_bytes, created_at)
		SELECT id, code, ?, 0, '2026-01-01T00:00:00Z' FROM works WHERE code = ?`, status, code)
	if err != nil {
		t.Fatal(err)
	}
	downloadID, _ = res.LastInsertId()
	res, err = db.Write.Exec(`INSERT INTO download_items(download_id, link_id, position, file_name, size_bytes, status)
		SELECT ?, l.id, l.link_order, l.file_name, l.size_bytes, ? FROM download_links l JOIN works w ON w.id = l.work_id
		WHERE w.code = ? AND l.is_deleted = 0 ORDER BY l.link_order LIMIT 1`, downloadID, status, code)
	if err != nil {
		t.Fatal(err)
	}
	itemID, _ = res.LastInsertId()
	return downloadID, itemID
}

func seedDownloadStates(t *testing.T) *store.DB {
	t.Helper()
	db := workstest.OpenDB(t)
	imp := workstest.AddImport(t, db, workstest.Import{})
	two := func(code string) []workstest.Link {
		return []workstest.Link{
			{Order: 0, FileName: "a.zip", URL: "https://mega.example/file/" + code + "-a", Size: 10},
			{Order: 1, FileName: "b.zip", URL: "https://mega.example/file/" + code + "-b", Size: 10},
		}
	}
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000001", ImportID: imp, Links: two("1")}) // none
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000002", ImportID: imp, Links: two("2")}) // partial
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000003", ImportID: imp, Links: two("3")}) // complete
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000004", ImportID: imp})                  // no links
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000005", ImportID: imp, Links: two("5")}) // none, queued
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000006", ImportID: imp, Links: two("6")}) // none, failed download
	mustExec(t, db, `UPDATE download_links SET downloaded_at = '2026-01-02T00:00:00Z'
		WHERE url IN ('https://mega.example/file/2-a', 'https://mega.example/file/3-a', 'https://mega.example/file/3-b')`)
	mustExec(t, db, `UPDATE works SET downloaded_link_count = CASE code WHEN 'RJ01000002' THEN 1 WHEN 'RJ01000003' THEN 2 ELSE 0 END`)
	addDownload(t, db, "RJ01000005", "running")
	addDownload(t, db, "RJ01000002", "queued")
	addDownload(t, db, "RJ01000006", "failed")
	return db
}

func TestDownloadFilter(t *testing.T) {
	db := seedDownloadStates(t)
	ctx := context.Background()
	cases := map[string][]string{
		"":                     {"RJ01000001", "RJ01000002", "RJ01000003", "RJ01000004", "RJ01000005", "RJ01000006"},
		works.DownloadNone:     {"RJ01000001", "RJ01000005", "RJ01000006"},
		works.DownloadPartial:  {"RJ01000002"},
		works.DownloadComplete: {"RJ01000003"},
		works.DownloadActive:   {"RJ01000002", "RJ01000005"},
	}
	for filter, want := range cases {
		res, err := works.List(ctx, db, works.ListParams{Download: filter, Page: 1, PageSize: 50})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(codes(res), want) || res.Total != len(want) {
			t.Errorf("download=%q: %v (total %d), want %v", filter, codes(res), res.Total, want)
		}
	}
	for _, v := range []string{"", "none", "partial", "complete", "active"} {
		if !works.ValidDownload(v) {
			t.Errorf("%q is not valid", v)
		}
	}
	if works.ValidDownload("queued") {
		t.Error("queued is valid")
	}

	res, _ := works.List(ctx, db, works.ListParams{Page: 1, PageSize: 50})
	got := map[string][2]any{}
	for _, it := range res.Items {
		got[it.Code] = [2]any{it.DownloadedLinkCount, it.DownloadActive}
	}
	want := map[string][2]any{
		"RJ01000001": {int64(0), false}, "RJ01000002": {int64(1), true}, "RJ01000003": {int64(2), false},
		"RJ01000004": {int64(0), false}, "RJ01000005": {int64(0), true}, "RJ01000006": {int64(0), false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list download fields = %v", got)
	}
}

func TestDetailDownloadFields(t *testing.T) {
	db := seedDownloadStates(t)
	ctx := context.Background()
	d, err := works.Get(ctx, db, "RJ01000002")
	if err != nil {
		t.Fatal(err)
	}
	if d.DownloadedLinkCount != 1 || len(d.Links) != 2 {
		t.Fatalf("detail = %+v", d)
	}
	a, b := d.Links[0], d.Links[1]
	if a.DownloadedAt == nil || *a.DownloadedAt != "2026-01-02T00:00:00Z" || b.DownloadedAt != nil {
		t.Fatalf("downloadedAt = %v %v", a.DownloadedAt, b.DownloadedAt)
	}
	if a.ActiveDownload == nil || a.ActiveDownload.Status != "queued" || a.ActiveDownload.ItemID == 0 || b.ActiveDownload != nil {
		t.Fatalf("activeDownload = %+v %+v", a.ActiveDownload, b.ActiveDownload)
	}
	d, _ = works.Get(ctx, db, "RJ01000006")
	if d.Links[0].ActiveDownload != nil {
		t.Fatalf("a failed item is not active: %+v", d.Links[0].ActiveDownload)
	}

	o, err := works.GetOverview(ctx, db)
	if err != nil || o.Links.Downloaded != 3 || o.Links.Active != 10 || o.Links.Par2 != 0 {
		t.Fatalf("overview links = %+v, %v", o.Links, err)
	}
}

// .par2 files do not count toward a work's download state.
func TestPar2Links(t *testing.T) {
	db := workstest.OpenDB(t)
	ctx := context.Background()
	imp := workstest.AddImport(t, db, workstest.Import{})
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000001", ImportID: imp, Links: []workstest.Link{
		{Order: 0, FileName: "a.zip", URL: "https://mega.example/file/1-a", Size: 10},
		{Order: 1, FileName: "a.vol00+01.PAR2", URL: "https://mega.example/file/1-p", Size: 1},
	}}) // complete
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000002", ImportID: imp, Links: []workstest.Link{
		{Order: 0, FileName: "b.par2", URL: "https://mega.example/file/2-p", Size: 1},
	}}) // only a .par2 file: no download state
	mustExec(t, db, `UPDATE download_links SET downloaded_at = '2026-01-02T00:00:00Z' WHERE url = 'https://mega.example/file/1-a'`)
	mustExec(t, db, `UPDATE works SET downloaded_link_count = 1 WHERE code = 'RJ01000001'`)

	for filter, want := range map[string][]string{
		works.DownloadNone: {}, works.DownloadPartial: {}, works.DownloadComplete: {"RJ01000001"},
	} {
		res, err := works.List(ctx, db, works.ListParams{Download: filter, Page: 1, PageSize: 50})
		if err != nil {
			t.Fatal(err)
		}
		if got := codes(res); !reflect.DeepEqual(got, want) {
			t.Errorf("download=%q: %v, want %v", filter, got, want)
		}
	}
	res, _ := works.List(ctx, db, works.ListParams{Page: 1, PageSize: 50})
	if it := res.Items[0]; it.LinkCount != 2 || it.Par2LinkCount != 1 || it.DownloadedLinkCount != 1 {
		t.Fatalf("list item = %+v", it)
	}
	d, err := works.Get(ctx, db, "RJ01000001")
	if err != nil || d.Par2LinkCount != 1 || d.Links[0].Par2 || !d.Links[1].Par2 {
		t.Fatalf("detail = %+v, %v", d, err)
	}
	o, err := works.GetOverview(ctx, db)
	if err != nil || o.Links.Active != 3 || o.Links.Par2 != 2 || o.Links.Downloaded != 1 {
		t.Fatalf("overview links = %+v, %v", o.Links, err)
	}
}

// TestDownloadFilterPerformance checks every download filter answers in under
// 150 ms on 100,000 works.
func TestDownloadFilterPerformance(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("performance test; run without -short and without -race")
	}
	const n = 100000
	db := workstest.OpenDB(t)
	imp := workstest.AddImport(t, db, workstest.Import{})
	start := time.Now()
	tx, err := db.Write.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		w := workstest.Work{
			Code:      fmt.Sprintf("RJ%08d", 1000000+i*7%n),
			Title:     fmt.Sprintf("Example title %d", (i*7919)%n),
			Circle:    fmt.Sprintf("Example circle %d", i%3000),
			ImportID:  imp,
			Deleted:   i%100 == 0,
			SizeBytes: workstest.Size(int64((i * 104729) % 5000000000)),
			UpdatedAt: store.Timestamp(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i*13%n) * time.Minute)),
		}
		if i%10 != 0 {
			w.Links = []workstest.Link{
				{Order: 0, FileName: "a.zip", URL: "https://mega.example/file/a", Size: int64(i)},
				{Order: 1, FileName: "b.zip", URL: "https://mega.example/file/b", Size: 10},
			}
		}
		id := workstest.InsertWork(t, tx, w)
		if i%10 != 0 && i%3 != 0 {
			if _, err := tx.Exec(`UPDATE works SET downloaded_link_count = ? WHERE id = ?`, 1+i%2, id); err != nil {
				t.Fatal(err)
			}
		}
		if i%50 == 1 {
			if _, err := tx.Exec(`INSERT INTO downloads(work_id, folder, status, total_bytes, created_at)
				VALUES (?, 'x', ?, 0, '2026-01-01T00:00:00Z')`, id, []string{"queued", "running", "completed", "failed"}[i%4]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded %d works in %v", n, time.Since(start).Round(time.Millisecond))

	ctx := context.Background()
	var worst time.Duration
	for _, filter := range []string{works.DownloadNone, works.DownloadPartial, works.DownloadComplete, works.DownloadActive} {
		for _, sort := range []string{"code", "title", "size", "updated"} {
			for _, page := range []int{1, 20} {
				p := works.ListParams{Download: filter, Sort: sort, Desc: sort == "updated", Page: page, PageSize: 50}
				works.List(ctx, db, p) // warm the page cache
				var best time.Duration
				for range 3 {
					s := time.Now()
					res, err := works.List(ctx, db, p)
					d := time.Since(s)
					if err != nil {
						t.Fatal(err)
					}
					if res.Total == 0 {
						t.Fatalf("%s %s: no results", filter, sort)
					}
					if best == 0 || d < best {
						best = d
					}
				}
				worst = max(worst, best)
				name := fmt.Sprintf("download=%s sort=%s page %d", filter, sort, page)
				t.Logf("%-42s %v", name, best.Round(100*time.Microsecond))
				if best >= 150*time.Millisecond {
					t.Errorf("%s took %v, want under 150ms", name, best)
				}
			}
		}
	}
	t.Logf("slowest download filter: %v", worst.Round(100*time.Microsecond))
}
