package pocpack

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeCustomEntry(t *testing.T) {
	in, err := NormalizeCustomEntry(CustomEntryInput{
		Title:    "  My   internal POC  ",
		Category: " Web ",
		Tags:     []string{"JWT, Auth", "auth", " 中文标签 ", ""},
		Content:  "## Steps\n\nUse a canary.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if in.Title != "My internal POC" || in.Category != "web" {
		t.Fatalf("normalized title/category = %q / %q", in.Title, in.Category)
	}
	if len(in.Tags) != 3 || in.Tags[0] != "jwt" || in.Tags[1] != "auth" || in.Tags[2] != "中文标签" {
		t.Fatalf("normalized tags = %v", in.Tags)
	}
	if in.Source != "manual" || in.Summary == "" {
		t.Fatalf("source=%q summary=%q", in.Source, in.Summary)
	}
	for _, tc := range []CustomEntryInput{
		{Title: "", Category: "web", Content: "body"},
		{Title: "x", Category: "Not A Slug", Content: "body"},
		{Title: "x", Category: "web", Content: "   "},
		{Title: "x", Category: "web", Content: "body", Tags: []string{strings.Repeat("a", MaxCustomTagRunes+1)}},
	} {
		if _, err := NormalizeCustomEntry(tc); !errors.Is(err, ErrPocEntryInvalid) {
			t.Errorf("NormalizeCustomEntry(%+v) error = %v, want ErrPocEntryInvalid", tc, err)
		}
	}
}

func TestRankMergesBuiltinAndCustomEntries(t *testing.T) {
	entries := []Entry{
		{ID: "poc-builtin", Title: "Built-in JWT notes", Category: "web", Tags: []string{"jwt"}, Summary: "builtin", Content: "builtin jwt body", Origin: "builtin"},
		{ID: "custom-7", Title: "Internal JWT note", Category: "web", Tags: []string{"jwt"}, Summary: "custom", Content: "custom jwt body", Origin: "custom", Editable: true},
	}
	hits := Rank(entries, "jwt", "")
	if len(hits) != 2 {
		t.Fatalf("hits=%d, want 2", len(hits))
	}
	byID := map[string]Match{}
	for _, h := range hits {
		byID[h.ID] = h
	}
	if byID["poc-builtin"].Origin != "builtin" || byID["poc-builtin"].Editable {
		t.Fatalf("builtin origin/editable = %q/%v", byID["poc-builtin"].Origin, byID["poc-builtin"].Editable)
	}
	if byID["custom-7"].Origin != "custom" || !byID["custom-7"].Editable {
		t.Fatalf("custom origin/editable = %q/%v", byID["custom-7"].Origin, byID["custom-7"].Editable)
	}
	if all := Rank(entries, "", ""); len(all) != 2 {
		t.Fatalf("blank Rank len=%d, want all entries", len(all))
	}
}

func TestEmbeddedEntriesAreBuiltin(t *testing.T) {
	p, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Entries {
		if e.Origin != "builtin" || e.Editable {
			t.Fatalf("embedded entry %s origin=%q editable=%v", e.ID, e.Origin, e.Editable)
		}
	}
}
