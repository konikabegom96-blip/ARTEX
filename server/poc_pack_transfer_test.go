package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/pocpack"
)

func pocTransferRequest(entries []pocEntryRequest) pocPackTransfer {
	return pocPackTransfer{
		Format:     pocPackTransferFormat,
		Version:    pocPackTransferVersion,
		ExportedAt: "2026-12-31T00:00:00Z",
		Entries:    entries,
	}
}

func pocTransferBody(t *testing.T, request pocPackTransfer) string {
	t.Helper()
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func pocCount(t *testing.T, body map[string]any, field string) int {
	t.Helper()
	value, ok := body[field].(float64)
	if !ok {
		t.Fatalf("response field %q is missing or not a number: %v", field, body)
	}
	return int(value)
}

func TestPocPackExportAPI(t *testing.T) {
	fake := newFakePocStore()
	if _, err := fake.CreatePocEntry(t.Context(), pocpack.CustomEntryInput{
		Title: "Export me", Category: "web", Tags: []string{"JWT", "Auth", "jwt"}, Content: "## Export body\n\ncontent", Source: "notes",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fake.CreatePocEntry(t.Context(), pocpack.CustomEntryInput{
		Title: "Second entry", Category: "rce", Content: "second body",
	}); err != nil {
		t.Fatal(err)
	}
	s := &Server{pocCustomStore: fake}
	req := httptest.NewRequest(http.MethodGet, "/api/poc-pack/export", nil)
	rec := httptest.NewRecorder()
	s.exportPocPack(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("export Cache-Control=%q, want no-store", got)
	}
	var payload pocPackTransfer
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("export is not JSON: %v", err)
	}
	if payload.Format != pocPackTransferFormat || payload.Version != pocPackTransferVersion || len(payload.Entries) != 2 {
		t.Fatalf("unexpected export envelope: %+v", payload)
	}
	if _, err := time.Parse(time.RFC3339, payload.ExportedAt); err != nil {
		t.Fatalf("exported_at=%q is not RFC3339: %v", payload.ExportedAt, err)
	}
	var exported *pocEntryRequest
	for index := range payload.Entries {
		if payload.Entries[index].Title == "Export me" {
			exported = &payload.Entries[index]
		}
	}
	if exported == nil {
		t.Fatalf("exported custom entry missing: %+v", payload.Entries)
	}
	if exported.Category != "web" || exported.Content != "## Export body\n\ncontent" || exported.Source != "notes" ||
		len(exported.Tags) != 2 || exported.Tags[0] != "jwt" || exported.Tags[1] != "auth" {
		t.Fatalf("exported entry was not normalized: %+v", *exported)
	}
	if exported.Tags == nil {
		t.Fatal("exported tags must be an array, not null")
	}
}

func TestPocPackImportAPI(t *testing.T) {
	fake := newFakePocStore()
	if _, err := fake.CreatePocEntry(t.Context(), pocpack.CustomEntryInput{
		Title: "existing", Category: "web", Content: "existing body",
	}); err != nil {
		t.Fatal(err)
	}
	s := &Server{pocCustomStore: fake}
	entries := []pocEntryRequest{
		{Title: " existing ", Category: "WEB", Content: " existing body "},
		{Title: "Fresh one", Category: "web", Tags: []string{"Auth", "jwt"}, Content: "fresh body"},
		{Title: "Fresh one", Category: "web", Tags: []string{"different"}, Summary: "different metadata", Content: "fresh body"},
		{Title: "Fresh two", Category: "rce", Content: "second fresh body"},
	}
	code, body := callPocHandler(t, s.importPocPack, http.MethodPost, "/api/poc-pack/import", pocTransferBody(t, pocTransferRequest(entries)), "")
	if code != http.StatusOK {
		t.Fatalf("import status=%d body=%v", code, body)
	}
	if got := pocCount(t, body, "received"); got != 4 {
		t.Fatalf("received=%d, want 4", got)
	}
	if got := pocCount(t, body, "imported"); got != 2 {
		t.Fatalf("imported=%d, want 2", got)
	}
	if got := pocCount(t, body, "skipped_duplicates"); got != 2 {
		t.Fatalf("skipped_duplicates=%d, want 2", got)
	}

	list, err := fake.ListPocEntries(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("store has %d entries, want 3: %+v", len(list), list)
	}
	var (
		freshFound                                             bool
		freshCategory, freshSummary, freshSource, freshContent string
		freshTags                                              []string
	)
	for _, entry := range list {
		if entry.Title == "Fresh one" {
			freshFound = true
			freshCategory, freshSummary, freshSource, freshContent = entry.Category, entry.Summary, entry.Source, entry.Content
			freshTags = entry.Tags
		}
	}
	if !freshFound {
		t.Fatal("imported entry missing from the store")
	}
	if freshCategory != "web" || freshSource != "manual" || freshSummary != "fresh body" || freshContent != "fresh body" ||
		len(freshTags) != 2 || freshTags[0] != "auth" || freshTags[1] != "jwt" {
		t.Fatalf("imported entry was not normalized: %+v", list)
	}

	// A second import of only the existing entry is a no-op with a clear count.
	code, body = callPocHandler(t, s.importPocPack, http.MethodPost, "/api/poc-pack/import",
		pocTransferBody(t, pocTransferRequest([]pocEntryRequest{{Title: "existing", Category: "web", Content: "existing body"}})), "")
	if code != http.StatusOK || pocCount(t, body, "imported") != 0 || pocCount(t, body, "skipped_duplicates") != 1 {
		t.Fatalf("duplicate-only import status=%d body=%v", code, body)
	}
}

func TestPocPackImportValidationIsAtomic(t *testing.T) {
	fake := newFakePocStore()
	if _, err := fake.CreatePocEntry(t.Context(), pocpack.CustomEntryInput{
		Title: "keep", Category: "web", Content: "keep body",
	}); err != nil {
		t.Fatal(err)
	}
	s := &Server{pocCustomStore: fake}
	valid := []pocEntryRequest{{Title: "new", Category: "web", Content: "new body"}}
	tooMany := make([]pocEntryRequest, 0, pocPackImportMaxEntries+1)
	for index := range pocPackImportMaxEntries + 1 {
		tooMany = append(tooMany, pocEntryRequest{
			Title: fmt.Sprintf("entry-%d", index), Category: "web", Content: fmt.Sprintf("body-%d", index),
		})
	}
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "malformed json", body: "{", want: "bad json"},
		{
			name: "wrong format",
			body: pocTransferBody(t, pocPackTransfer{Format: "other", Version: pocPackTransferVersion, Entries: valid}),
			want: "unsupported POC pack format",
		},
		{
			name: "wrong version",
			body: pocTransferBody(t, pocPackTransfer{Format: pocPackTransferFormat, Version: pocPackTransferVersion + 1, Entries: valid}),
			want: "unsupported POC pack version",
		},
		{
			name: "no entries",
			body: pocTransferBody(t, pocPackTransfer{Format: pocPackTransferFormat, Version: pocPackTransferVersion}),
			want: "no entries",
		},
		{
			name: "too many entries",
			body: pocTransferBody(t, pocPackTransfer{Format: pocPackTransferFormat, Version: pocPackTransferVersion, Entries: tooMany}),
			want: "too many entries",
		},
		{
			name: "invalid entry",
			body: pocTransferBody(t, pocPackTransfer{Format: pocPackTransferFormat, Version: pocPackTransferVersion, Entries: []pocEntryRequest{
				{Title: "valid", Category: "web", Content: "valid body"},
				{Title: "", Category: "web", Content: "missing title"},
			}}),
			want: "entry 2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := callPocHandler(t, s.importPocPack, http.MethodPost, "/api/poc-pack/import", tc.body, "")
			if code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%v, want 400", code, body)
			}
			message, _ := body["error"].(string)
			if !strings.Contains(message, tc.want) {
				t.Fatalf("error=%q, want it to contain %q", message, tc.want)
			}
		})
	}
	list, err := fake.ListPocEntries(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Title != "keep" {
		t.Fatalf("rejected imports changed the store: %+v", list)
	}
}

func TestPocPackImportSerializesDuplicateKeyFields(t *testing.T) {
	// The key must distinguish field boundaries; otherwise "ab"+"c" and "a"+"bc"
	// would describe the same entry.
	first := pocPackEntryKey("ab", "c", "d")
	second := pocPackEntryKey("a", "bc", "d")
	if first == second {
		t.Fatal("duplicate key ignores field boundaries")
	}
}
