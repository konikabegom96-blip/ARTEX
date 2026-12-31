package pocpack

import (
	"strings"
	"testing"
)

func TestEmbeddedPackIsValid(t *testing.T) {
	p, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if p.Format != Format {
		t.Fatalf("format=%q, want %q", p.Format, Format)
	}
	if p.Count != len(p.Entries) || p.Count < 100 {
		t.Fatalf("count=%d entries=%d, want at least 100 consistent entries", p.Count, len(p.Entries))
	}
	ids := map[string]bool{}
	hashes := map[string]bool{}
	for _, e := range p.Entries {
		if ids[e.ID] {
			t.Fatalf("duplicate id %q", e.ID)
		}
		ids[e.ID] = true
		if hashes[e.ContentSHA256] {
			t.Fatalf("duplicate content hash %q", e.ContentSHA256)
		}
		hashes[e.ContentSHA256] = true
		if !strings.HasSuffix(strings.ToLower(e.Source), ".md") {
			t.Fatalf("entry %s source %q is not a Markdown document", e.ID, e.Source)
		}
		if len(e.ContentSHA256) != 64 || len(e.ID) != 16 || !strings.HasPrefix(e.ID, "poc-") {
			t.Fatalf("entry %s has malformed id/hash", e.ID)
		}
	}
}

func TestSearchAndGet(t *testing.T) {
	hits, err := Search("1panel 验证码", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("expected 1panel hits")
	}
	found := false
	for _, h := range hits {
		if strings.Contains(strings.ToLower(h.Title+" "+h.Summary), "1panel") {
			found = true
		}
	}
	if !found {
		t.Fatalf("hits do not mention 1panel: %+v", hits)
	}
	e, ok, err := Get(hits[0].ID)
	if err != nil || !ok {
		t.Fatalf("Get(%q): ok=%v err=%v", hits[0].ID, ok, err)
	}
	if strings.TrimSpace(e.Content) == "" || e.Title != hits[0].Title {
		t.Fatalf("Get returned an unexpected entry for %q", hits[0].ID)
	}
	if _, ok, err := Get("poc-does-not-exist"); err != nil || ok {
		t.Fatalf("missing id: ok=%v err=%v", ok, err)
	}
}

func TestSearchCategoryAndLimits(t *testing.T) {
	hits, err := Search("", "rce", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || len(hits) > MaxSearch {
		t.Fatalf("category search returned %d hits, want 1..%d", len(hits), MaxSearch)
	}
	for _, h := range hits {
		if h.Category != "rce" {
			t.Fatalf("category filter leaked %q", h.Category)
		}
	}
	if empty, err := Search("", "", 5); err != nil || len(empty) != 0 {
		t.Fatalf("blank search = %v, %v; want no hits", empty, err)
	}
}

func TestCategoriesAreSorted(t *testing.T) {
	cats, err := Categories()
	if err != nil {
		t.Fatal(err)
	}
	if len(cats) < 5 {
		t.Fatalf("categories=%v, want at least five", cats)
	}
	for i := 1; i < len(cats); i++ {
		if cats[i-1] >= cats[i] {
			t.Fatalf("categories not sorted: %v", cats)
		}
	}
}

func TestBrowsePaginatesAndListsEverything(t *testing.T) {
	all, total, err := Browse("", "", 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	count, err := Count()
	if err != nil {
		t.Fatal(err)
	}
	if total != count || len(all) != count {
		t.Fatalf("browse all: total=%d len=%d count=%d", total, len(all), count)
	}
	if len(all) > MaxBrowse {
		t.Fatalf("browse exceeded cap: %d", len(all))
	}
	page, total, err := Browse("", "", 5, 3)
	if err != nil {
		t.Fatal(err)
	}
	if total != count || len(page) != 5 {
		t.Fatalf("paged browse: total=%d len=%d", total, len(page))
	}
	empty, total, err := Browse("", "", 5, count+10)
	if err != nil || total != count || len(empty) != 0 {
		t.Fatalf("out-of-range browse: len=%d total=%d err=%v", len(empty), total, err)
	}
	filtered, total, err := Browse("1panel", "", 10, 0)
	if err != nil || len(filtered) == 0 || total == 0 {
		t.Fatalf("filtered browse: len=%d total=%d err=%v", len(filtered), total, err)
	}
}

func TestCategoryCountsMatchPack(t *testing.T) {
	counts, err := CategoryCounts()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for i, c := range counts {
		total += c.Count
		if i > 0 && counts[i-1].Category >= c.Category {
			t.Fatalf("category counts not sorted: %v", counts)
		}
	}
	if total != p.Count {
		t.Fatalf("category counts sum=%d, want %d", total, p.Count)
	}
}
