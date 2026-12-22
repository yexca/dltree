package works_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/works"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

func seedCatalog(t *testing.T) *store.DB {
	t.Helper()
	db := workstest.OpenDB(t)
	imp1 := workstest.AddImport(t, db, workstest.Import{StartedAt: "2026-01-01T00:00:00Z"})
	imp2 := workstest.AddImport(t, db, workstest.Import{StartedAt: "2026-01-02T00:00:00Z", FinishedAt: "2026-01-02T00:00:30Z"})
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000003", Title: "Beta", Circle: "Example circle", Type: "Voice",
		VoiceActors: []string{"Example VA 2", "Example VA 1"}, SaleDate: "2026-01-03", SizeBytes: workstest.Size(300),
		ImportID: imp1, UpdatedAt: "2026-01-03T00:00:00Z"})
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000001", Title: "Alpha 100%", Circle: "Other circle", Type: "Voice",
		VoiceActors: []string{"Example VA 1"}, SizeBytes: workstest.Size(100), ImportID: imp1, UpdatedAt: "2026-01-01T00:00:00Z",
		ArchiveSizeRaw: "100 B", Tags: "tag1 tag2",
		Links: []workstest.Link{
			{Order: 1, FileName: "b.zip", URL: "https://mega.example/file/b", Size: 60},
			{Order: 0, FileName: "a.zip", URL: "https://mega.example/file/a", Size: 40},
			{Order: 0, FileName: "old.zip", URL: "https://mega.example/file/old", Size: 1, Deleted: true},
		}})
	workstest.AddWork(t, db, workstest.Work{Code: "RJ01000002", Circle: "Example circle", Type: "Game",
		SaleDate: "2026-01-02", ImportID: imp1, ChangedRevision: imp2, UpdatedAt: "2026-01-02T00:00:00Z"})
	workstest.AddWork(t, db, workstest.Work{Code: "VJ01000004", Title: "Removed", Type: "Voice", Deleted: true,
		ImportID: imp2, SizeBytes: workstest.Size(50), UpdatedAt: "2026-01-04T00:00:00Z"})
	return db
}

func codes(p works.Page[works.ListItem]) []string {
	out := []string{}
	for _, it := range p.Items {
		out = append(out, it.Code)
	}
	return out
}

func TestListFiltersSortsAndPages(t *testing.T) {
	db := seedCatalog(t)
	ctx := context.Background()
	list := func(p works.ListParams) works.Page[works.ListItem] {
		t.Helper()
		if p.Page == 0 {
			p.Page, p.PageSize = 1, 50
		}
		res, err := works.List(ctx, db, p)
		if err != nil {
			t.Fatalf("list %+v: %v", p, err)
		}
		return res
	}
	cases := []struct {
		name string
		p    works.ListParams
		want []string
	}{
		{"default active by code", works.ListParams{}, []string{"RJ01000001", "RJ01000002", "RJ01000003"}},
		{"removed", works.ListParams{Status: works.StatusRemoved}, []string{"VJ01000004"}},
		{"all", works.ListParams{Status: works.StatusAll}, []string{"RJ01000001", "RJ01000002", "RJ01000003", "VJ01000004"}},
		{"code desc", works.ListParams{Desc: true}, []string{"RJ01000003", "RJ01000002", "RJ01000001"}},
		{"title asc nulls last", works.ListParams{Sort: "title"}, []string{"RJ01000001", "RJ01000003", "RJ01000002"}},
		{"title desc nulls last", works.ListParams{Sort: "title", Desc: true}, []string{"RJ01000003", "RJ01000001", "RJ01000002"}},
		{"circle ties by code", works.ListParams{Sort: "circle"}, []string{"RJ01000002", "RJ01000003", "RJ01000001"}},
		{"sale date nulls last", works.ListParams{Sort: "saleDate"}, []string{"RJ01000002", "RJ01000003", "RJ01000001"}},
		{"size desc nulls last", works.ListParams{Sort: "size", Desc: true}, []string{"RJ01000003", "RJ01000001", "RJ01000002"}},
		{"updated desc", works.ListParams{Sort: "updated", Desc: true}, []string{"RJ01000003", "RJ01000002", "RJ01000001"}},
		{"q matches title case-insensitively", works.ListParams{Query: "alpha"}, []string{"RJ01000001"}},
		{"q matches code", works.ListParams{Query: "rj01000002"}, []string{"RJ01000002"}},
		{"q matches circle", works.ListParams{Query: "example CIRCLE"}, []string{"RJ01000002", "RJ01000003"}},
		{"q matches voice actors", works.ListParams{Query: "va 2"}, []string{"RJ01000003"}},
		{"q percent is literal", works.ListParams{Query: "100%"}, []string{"RJ01000001"}},
		{"q underscore is literal", works.ListParams{Query: "RJ_"}, []string{}},
		{"type", works.ListParams{Type: "Game"}, []string{"RJ01000002"}},
		{"circle exact", works.ListParams{Circle: "Example circle"}, []string{"RJ01000002", "RJ01000003"}},
		{"circle exact only", works.ListParams{Circle: "Example"}, []string{}},
		{"voice actor", works.ListParams{VoiceActor: "Example VA 1"}, []string{"RJ01000001", "RJ01000003"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := list(c.p)
			if !reflect.DeepEqual(codes(got), c.want) {
				t.Fatalf("codes = %v, want %v", codes(got), c.want)
			}
			if got.Total != len(c.want) {
				t.Fatalf("total = %d, want %d", got.Total, len(c.want))
			}
		})
	}

	page2 := list(works.ListParams{Page: 2, PageSize: 2})
	if !reflect.DeepEqual(codes(page2), []string{"RJ01000003"}) || page2.Total != 3 || page2.Page != 2 || page2.PageSize != 2 {
		t.Fatalf("page 2 = %+v", page2)
	}
	past := list(works.ListParams{Page: 9, PageSize: 2})
	if len(past.Items) != 0 || past.Total != 3 {
		t.Fatalf("past end = %+v", past)
	}

	first := list(works.ListParams{}).Items[0]
	if first.Title == nil || *first.Title != "Alpha 100%" || first.LinkCount != 2 || first.LinkBytes != 100 ||
		!reflect.DeepEqual(first.VoiceActors, []string{"Example VA 1"}) || first.SaleDate != nil {
		t.Fatalf("item = %+v", first)
	}
	third := list(works.ListParams{}).Items[2]
	if !reflect.DeepEqual(third.VoiceActors, []string{"Example VA 2", "Example VA 1"}) {
		t.Fatalf("voice actors out of order: %v", third.VoiceActors)
	}
}

func TestTypes(t *testing.T) {
	db := seedCatalog(t)
	got, err := works.Types(context.Background(), db, works.StatusActive)
	if err != nil {
		t.Fatal(err)
	}
	want := []works.TypeCount{{Value: "Voice", Count: 2}, {Value: "Game", Count: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("types = %+v", got)
	}
	got, _ = works.Types(context.Background(), db, works.StatusAll)
	if got[0].Count != 3 {
		t.Fatalf("all types = %+v", got)
	}
}

func TestGetExactThenCaseInsensitive(t *testing.T) {
	db := seedCatalog(t)
	ctx := context.Background()
	workstest.AddWork(t, db, workstest.Work{Code: "rj01000001", Title: "Lower"})

	d, err := works.Get(ctx, db, "rj01000001")
	if err != nil || d.Code != "rj01000001" {
		t.Fatalf("exact lower = %v, %v", d.Code, err)
	}
	d, err = works.Get(ctx, db, "RJ01000001")
	if err != nil || d.Code != "RJ01000001" {
		t.Fatalf("exact upper = %v, %v", d.Code, err)
	}
	if len(d.Links) != 2 || d.Links[0].FileName != "a.zip" || d.Links[1].FileName != "b.zip" {
		t.Fatalf("links = %+v", d.Links)
	}
	if d.ArchiveSize.Raw == nil || *d.ArchiveSize.Raw != "100 B" || d.MP3Size.Raw != nil || d.Tags == nil {
		t.Fatalf("detail = %+v", d)
	}
	d, err = works.Get(ctx, db, "rj01000003")
	if err != nil || d.Code != "RJ01000003" {
		t.Fatalf("nocase = %v, %v", d.Code, err)
	}
	d, err = works.Get(ctx, db, "vj01000004")
	if err != nil || !d.Deleted || d.DeletedAt == nil {
		t.Fatalf("removed work = %+v, %v", d, err)
	}
	if _, err := works.Get(ctx, db, "RJ09999999"); !errors.Is(err, works.ErrNotFound) {
		t.Fatalf("missing = %v", err)
	}
}

func TestOverview(t *testing.T) {
	ctx := context.Background()
	empty := workstest.OpenDB(t)
	o, err := works.GetOverview(ctx, empty)
	if err != nil || o.Index.Revision != 0 || o.Index.UpdatedAt != nil || o.Works.Active != 0 {
		t.Fatalf("empty overview = %+v, %v", o, err)
	}

	db := seedCatalog(t)
	o, err = works.GetOverview(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if o.Works.Active != 3 || o.Works.Removed != 1 || o.Links.Active != 2 || o.Links.ActiveBytes != 100 {
		t.Fatalf("counts = %+v", o)
	}
	if o.Index.Revision != 2 || o.Index.EntryCount != 3 || o.Index.UpdatedAt == nil || *o.Index.UpdatedAt != "2026-01-02T00:00:30Z" {
		t.Fatalf("index = %+v", o.Index)
	}
}

// Link sizes come from the workbook unchecked, so their sum may not fit.
func TestOverviewHugeSizes(t *testing.T) {
	db := workstest.OpenDB(t)
	imp := workstest.AddImport(t, db, workstest.Import{})
	for _, code := range []string{"RJ01000001", "RJ01000002"} {
		workstest.AddWork(t, db, workstest.Work{Code: code, ImportID: imp, Links: []workstest.Link{
			{FileName: "a.zip", URL: "https://mega.example/file/" + code, Size: math.MaxInt64}}})
	}
	o, err := works.GetOverview(context.Background(), db)
	if err != nil || o.Links.Active != 2 || o.Links.ActiveBytes != math.MaxInt64 {
		t.Fatalf("overview links = %+v, %v", o.Links, err)
	}
}

func TestImportsAndErrors(t *testing.T) {
	db := workstest.OpenDB(t)
	ctx := context.Background()
	if last, err := works.LastImport(ctx, db); err != nil || last != nil {
		t.Fatalf("last import on empty db = %v, %v", last, err)
	}
	a := workstest.AddImport(t, db, workstest.Import{})
	b := workstest.AddImport(t, db, workstest.Import{Status: "failed", ErrorCode: "large_removal", Message: "would remove 5 of 10 works (50%)"})
	workstest.AddImportError(t, db, a, 12, "RJ01000001", "invalid_size", "Archive size could not be parsed.", "about 1GB")
	workstest.AddImportError(t, db, a, 3, "", "missing_work_code", "Work code is empty.", "")
	workstest.AddImportError(t, db, a, 20, "RJ01000002", "invalid_size", "Archive size could not be parsed.", "x")

	page, err := works.ListImports(ctx, db, 1, 50)
	if err != nil || page.Total != 2 || page.Items[0].ID != b || page.Items[1].ID != a {
		t.Fatalf("imports = %+v, %v", page, err)
	}
	if page.Items[0].ErrorCode == nil || *page.Items[0].ErrorCode != "large_removal" || page.Items[1].ErrorCode != nil {
		t.Fatalf("error codes = %+v", page.Items)
	}
	last, _ := works.LastImport(ctx, db)
	if last == nil || last.ID != b {
		t.Fatalf("last = %+v", last)
	}
	if _, err := works.GetImport(ctx, db, 99); !errors.Is(err, works.ErrNotFound) {
		t.Fatalf("missing import = %v", err)
	}

	errs, err := works.ListImportErrors(ctx, db, a, "", 1, 50)
	if err != nil || errs.Total != 3 || *errs.Items[0].RowNumber != 3 || *errs.Items[2].RowNumber != 20 {
		t.Fatalf("errors = %+v, %v", errs, err)
	}
	if !reflect.DeepEqual(errs.Types, []works.TypeCount{{Value: "invalid_size", Count: 2}, {Value: "missing_work_code", Count: 1}}) {
		t.Fatalf("types = %+v", errs.Types)
	}
	filtered, _ := works.ListImportErrors(ctx, db, a, "invalid_size", 2, 1)
	if filtered.Total != 2 || len(filtered.Items) != 1 || *filtered.Items[0].RowNumber != 20 || len(filtered.Types) != 2 {
		t.Fatalf("filtered = %+v", filtered)
	}
	if _, err := works.ListImportErrors(ctx, db, 99, "", 1, 50); !errors.Is(err, works.ErrNotFound) {
		t.Fatalf("missing import errors = %v", err)
	}
	if running, _ := works.ImportRunning(ctx, db); running {
		t.Fatal("no import is running")
	}
	workstest.AddImport(t, db, workstest.Import{Status: "running"})
	if running, _ := works.ImportRunning(ctx, db); !running {
		t.Fatal("running import not seen")
	}
}

// TestListPerformance checks the list answers in under 150 ms on 100,000
// works for every sort and order, on the first page and a deep one.
func TestListPerformance(t *testing.T) {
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
	types := []string{"Voice", "Game", "Comic", ""}
	for i := 0; i < n; i++ {
		w := workstest.Work{
			Code:        fmt.Sprintf("RJ%08d", 1000000+i*7%n),
			Title:       fmt.Sprintf("Example title %d", (i*7919)%n),
			Circle:      fmt.Sprintf("Example circle %d", i%3000),
			VoiceActors: []string{fmt.Sprintf("Example VA %d", i%800), fmt.Sprintf("Example VA %d", (i+1)%800)},
			Type:        types[i%len(types)],
			ImportID:    imp,
			Deleted:     i%100 == 0,
			UpdatedAt:   store.Timestamp(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i*13%n) * time.Minute)),
			Links: []workstest.Link{
				{Order: 0, FileName: "a.zip", URL: "https://mega.example/file/a", Size: int64(i)},
				{Order: 1, FileName: "b.zip", URL: "https://mega.example/file/b", Size: 10},
			},
		}
		if i%10 != 0 {
			w.SaleDate = fmt.Sprintf("20%02d-%02d-%02d", 10+i%16, 1+i%12, 1+i%28)
			w.SizeBytes = workstest.Size(int64((i * 104729) % 5000000000))
		}
		workstest.InsertWork(t, tx, w)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded %d works in %v", n, time.Since(start).Round(time.Millisecond))

	ctx := context.Background()
	var worst time.Duration
	check := func(name string, p works.ListParams) {
		t.Helper()
		works.List(ctx, db, p) // warm the page cache
		var best time.Duration
		for range 3 {
			s := time.Now()
			res, err := works.List(ctx, db, p)
			d := time.Since(s)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if res.Total == 0 {
				t.Fatalf("%s: no results", name)
			}
			if best == 0 || d < best {
				best = d
			}
		}
		worst = max(worst, best)
		t.Logf("%-28s %v", name, best.Round(100*time.Microsecond))
		if best >= 150*time.Millisecond {
			t.Errorf("%s took %v, want under 150ms", name, best)
		}
	}
	for _, sort := range []string{"code", "title", "circle", "saleDate", "size", "updated"} {
		for _, desc := range []bool{false, true} {
			order := "asc"
			if desc {
				order = "desc"
			}
			check(sort+" "+order, works.ListParams{Sort: sort, Desc: desc, Page: 1, PageSize: 50})
			check(sort+" "+order+" page 700", works.ListParams{Sort: sort, Desc: desc, Page: 700, PageSize: 100})
		}
	}
	check("all, title, pageSize 200", works.ListParams{Status: works.StatusAll, Sort: "title", Page: 1, PageSize: 200})
	check("q search, size desc", works.ListParams{Query: "title 12", Sort: "size", Desc: true, Page: 1, PageSize: 50})
	check("voice actor filter", works.ListParams{VoiceActor: "Example VA 7", Sort: "title", Page: 1, PageSize: 50})
	check("type filter, updated", works.ListParams{Type: "Voice", Sort: "updated", Desc: true, Page: 1, PageSize: 50})
	t.Logf("slowest list: %v", worst.Round(100*time.Microsecond))
}
