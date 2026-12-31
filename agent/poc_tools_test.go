package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/pocpack"
	actool "github.com/Autumn-27/norma/tool"
)

func TestPOCSearchAndGetTools(t *testing.T) {
	ts := NewToolSet(nil, "worker")
	res, err := ts.pocSearch().Call(t.Context(), json.RawMessage(`{"query":"1panel"}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Flatten()
	if !strings.Contains(text, "poc-") || !strings.Contains(text, "poc_search") {
		t.Fatalf("poc_search result did not contain an entry and envelope: %s", text)
	}
	// Extract the first id from the JSON body inside the data envelope.
	const idPrefix = `"id":"`
	start := strings.Index(text, idPrefix)
	if start < 0 {
		t.Fatalf("no id in poc_search result: %s", text)
	}
	start += len(idPrefix)
	end := start + 16
	if end > len(text) || !strings.HasPrefix(text[start:end], "poc-") {
		t.Fatalf("malformed id in poc_search result: %s", text)
	}
	id := text[start:end]
	res, err = ts.pocGet().Call(t.Context(), json.RawMessage(`{"id":"`+id+`"}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Flatten(); !strings.Contains(got, "poc_get") || !strings.Contains(got, "source:") {
		t.Fatalf("poc_get did not return a framed document: %s", got)
	}
}

func TestPOCSearchRequiresAQueryOrCategory(t *testing.T) {
	res, err := NewToolSet(nil, "worker").pocSearch().Call(t.Context(), json.RawMessage(`{}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(res.Flatten()), "query or a category") && !res.IsError {
		t.Fatalf("expected an input error, got: %s", res.Flatten())
	}
}

func TestNewToolsAreInBuiltinCatalog(t *testing.T) {
	seeds := BuiltinToolSeeds()
	found := map[string]bool{}
	for _, s := range seeds {
		found[s.Key] = true
		if s.Key == "poc_search" || s.Key == "poc_get" {
			if len(s.Agents) == 0 {
				t.Fatalf("%s has no default agent binding", s.Key)
			}
		}
	}
	for _, key := range []string{"poc_search", "poc_get"} {
		if !found[key] {
			t.Fatalf("%s missing from builtin tool seeds", key)
		}
	}
}

type fakePocExtraProvider struct {
	entries []pocpack.Entry
}

func (f fakePocExtraProvider) ListPocEntries(context.Context) ([]pocpack.Entry, error) {
	return f.entries, nil
}

func (f fakePocExtraProvider) GetPocEntry(_ context.Context, id string) (pocpack.Entry, bool, error) {
	for _, e := range f.entries {
		if e.ID == id {
			return e, true, nil
		}
	}
	return pocpack.Entry{}, false, nil
}

func TestPOCSearchMergesOperatorEntries(t *testing.T) {
	id := "custom-4242"
	SetPocExtraProvider(fakePocExtraProvider{entries: []pocpack.Entry{{
		ID:       id,
		Title:    "Operator-only zebra methodology",
		Category: "web",
		Tags:     []string{"zebra"},
		Summary:  "custom summary",
		Content:  "custom zebra body with a unique canary",
		Source:   "manual",
		Origin:   "custom",
		Editable: true,
	}}})
	t.Cleanup(func() { SetPocExtraProvider(nil) })

	ts := NewToolSet(nil, "worker")
	res, err := ts.pocSearch().Call(t.Context(), json.RawMessage(`{"query":"zebra"}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Flatten()
	if !strings.Contains(text, id) || !strings.Contains(text, `"origin":"custom"`) {
		t.Fatalf("custom entry missing from search result: %s", text)
	}
	res, err = ts.pocGet().Call(t.Context(), json.RawMessage(`{"id":"`+id+`"}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Flatten(); !strings.Contains(got, "unique canary") || !strings.Contains(got, "source: manual") {
		t.Fatalf("poc_get did not return custom document: %s", got)
	}

	// A built-in id still wins; the provider is only a fallback for unknown ids.
	SetPocExtraProvider(nil)
	hits, err := searchPocEntries(t.Context(), "1panel", "", 3)
	if err != nil || len(hits) == 0 {
		t.Fatalf("built-in search after clearing provider = %v, %v", hits, err)
	}
	if _, ok, err := getPocEntry(t.Context(), "poc-does-not-exist"); err != nil || ok {
		t.Fatalf("unknown id with no provider = ok=%v err=%v", ok, err)
	}
}
