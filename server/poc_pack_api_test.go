package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/pocpack"
)

func getPocPackJSON(t *testing.T, h http.HandlerFunc, target string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	h(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s returned non-JSON (status %d): %s", target, rec.Code, rec.Body.String())
	}
	return rec.Code, body
}

func TestPocPackListAPI(t *testing.T) {
	s := &Server{}
	count, err := pocpack.Count()
	if err != nil {
		t.Fatal(err)
	}
	code, body := getPocPackJSON(t, s.listPocPack, "/api/poc-pack?limit=5")
	if code != 200 {
		t.Fatalf("status=%d body=%v", code, body)
	}
	entries, ok := body["entries"].([]any)
	if !ok || len(entries) != 5 {
		t.Fatalf("entries=%T len=%d, want 5", body["entries"], len(entries))
	}
	if got := int(body["total"].(float64)); got != count {
		t.Fatalf("total=%d, want %d", got, count)
	}
	if got := int(body["document_count"].(float64)); got != count {
		t.Fatalf("document_count=%d, want %d", got, count)
	}
	if got := int(body["embedded_count"].(float64)); got != count {
		t.Fatalf("embedded_count=%d, want %d", got, count)
	}
	if got := int(body["custom_count"].(float64)); got != 0 {
		t.Fatalf("custom_count=%d, want 0 without a store", got)
	}
	if cats, ok := body["categories"].([]any); !ok || len(cats) == 0 {
		t.Fatalf("categories missing: %v", body["categories"])
	}
	if _, leaked := entries[0].(map[string]any)["content"]; leaked {
		t.Fatal("list response must not embed full document bodies")
	}
}

func TestPocPackListFilterAndPagination(t *testing.T) {
	s := &Server{}
	q := url.Values{}
	q.Set("q", "1panel")
	q.Set("limit", "3")
	code, body := getPocPackJSON(t, s.listPocPack, "/api/poc-pack?"+q.Encode())
	if code != 200 {
		t.Fatalf("status=%d body=%v", code, body)
	}
	entries := body["entries"].([]any)
	if len(entries) == 0 || len(entries) > 3 {
		t.Fatalf("filtered entries=%d, want 1..3", len(entries))
	}
	if int(body["total"].(float64)) == 0 {
		t.Fatal("filtered total=0")
	}
	code, body = getPocPackJSON(t, s.listPocPack, "/api/poc-pack?limit=5&offset=99999")
	if code != 200 {
		t.Fatalf("out-of-range status=%d", code)
	}
	if entries := body["entries"].([]any); len(entries) != 0 {
		t.Fatalf("out-of-range entries=%d, want 0", len(entries))
	}
	code, body = getPocPackJSON(t, s.listPocPack, "/api/poc-pack?limit=0")
	if code != 400 {
		t.Fatalf("invalid limit status=%d, want 400 (body=%v)", code, body)
	}
	long := strings.Repeat("a", pocPackMaxQueryLen+1)
	q = url.Values{}
	q.Set("q", long)
	code, _ = getPocPackJSON(t, s.listPocPack, "/api/poc-pack?"+q.Encode())
	if code != 400 {
		t.Fatalf("long query status=%d, want 400", code)
	}
}

func TestPocPackEntryAPI(t *testing.T) {
	s := &Server{}
	hits, err := pocpack.Search("1panel", "", 1)
	if err != nil || len(hits) == 0 {
		t.Fatalf("seed search failed: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/poc-pack/"+hits[0].ID, nil)
	req.SetPathValue("id", hits[0].ID)
	rec := httptest.NewRecorder()
	s.getPocPackEntry(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Entry struct {
			ID      string `json:"id"`
			Content string `json:"content"`
			Source  string `json:"source"`
		} `json:"entry"`
		ReadOnly bool `json:"read_only"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Entry.ID != hits[0].ID || strings.TrimSpace(body.Entry.Content) == "" || !body.ReadOnly {
		t.Fatalf("unexpected entry response: %+v", body)
	}
	if !strings.HasSuffix(strings.ToLower(body.Entry.Source), ".md") {
		t.Fatalf("entry source=%q, want Markdown document", body.Entry.Source)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/poc-pack/poc-does-not-exist", nil)
	req.SetPathValue("id", "poc-does-not-exist")
	rec = httptest.NewRecorder()
	s.getPocPackEntry(rec, req)
	if rec.Code != 404 {
		t.Fatalf("unknown id status=%d, want 404", rec.Code)
	}
}

func TestPocPackRoutesRequireAuth(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	mux := s.apiRoutes()
	for _, pattern := range []string{
		"GET /api/poc-pack", "GET /api/poc-pack/{id}",
		"POST /api/poc-pack", "PUT /api/poc-pack/{id}", "DELETE /api/poc-pack/{id}",
		"GET /api/poc-pack/export", "POST /api/poc-pack/import",
	} {
		if _, ok := mux.perms[pattern]; !ok {
			t.Errorf("route %q is not registered with a permission", pattern)
		}
	}
}

type fakePocStore struct {
	mu      sync.Mutex
	nextID  int64
	entries map[int64]db.PocEntry
}

func newFakePocStore() *fakePocStore {
	return &fakePocStore{entries: map[int64]db.PocEntry{}}
}

func (f *fakePocStore) ListPocEntries(context.Context) ([]db.PocEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]db.PocEntry, 0, len(f.entries))
	for _, e := range f.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

func (f *fakePocStore) GetPocEntry(_ context.Context, id int64) (*db.PocEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.entries[id]
	if !ok {
		return nil, nil
	}
	return &e, nil
}

func (f *fakePocStore) CreatePocEntry(_ context.Context, in pocpack.CustomEntryInput) (*db.PocEntry, error) {
	in, err := pocpack.NormalizeCustomEntry(in)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	now := time.Now()
	e := db.PocEntry{ID: f.nextID, Title: in.Title, Category: in.Category, Tags: in.Tags, Summary: in.Summary, Content: in.Content, Source: in.Source, CreatedAt: now, UpdatedAt: now}
	f.entries[e.ID] = e
	return &e, nil
}

func (f *fakePocStore) CreatePocEntries(_ context.Context, inputs []pocpack.CustomEntryInput) ([]db.PocEntry, error) {
	normalized := make([]pocpack.CustomEntryInput, 0, len(inputs))
	for _, in := range inputs {
		entry, err := pocpack.NormalizeCustomEntry(in)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, entry)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	out := make([]db.PocEntry, 0, len(normalized))
	for _, in := range normalized {
		f.nextID++
		entry := db.PocEntry{ID: f.nextID, Title: in.Title, Category: in.Category, Tags: in.Tags, Summary: in.Summary, Content: in.Content, Source: in.Source, CreatedAt: now, UpdatedAt: now}
		f.entries[entry.ID] = entry
		out = append(out, entry)
	}
	return out, nil
}

func (f *fakePocStore) UpdatePocEntry(_ context.Context, id int64, in pocpack.CustomEntryInput) (*db.PocEntry, error) {
	in, err := pocpack.NormalizeCustomEntry(in)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.entries[id]
	if !ok {
		return nil, nil
	}
	e.Title, e.Category, e.Tags, e.Summary, e.Content, e.Source = in.Title, in.Category, in.Tags, in.Summary, in.Content, in.Source
	e.UpdatedAt = time.Now()
	f.entries[id] = e
	return &e, nil
}

func (f *fakePocStore) DeletePocEntry(_ context.Context, id int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.entries[id]; !ok {
		return false, nil
	}
	delete(f.entries, id)
	return true, nil
}

func callPocHandler(t *testing.T, h http.HandlerFunc, method, target, body, pathID string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if pathID != "" {
		req.SetPathValue("id", pathID)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	var parsed map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("%s %s returned non-JSON (status %d): %s", method, target, rec.Code, rec.Body.String())
	}
	return rec.Code, parsed
}

func TestPocCustomCRUDAndMergedBrowse(t *testing.T) {
	fake := newFakePocStore()
	s := &Server{pocCustomStore: fake}
	builtinCount, err := pocpack.Count()
	if err != nil {
		t.Fatal(err)
	}
	createdBody := `{"title":"Zebra-unicorn internal note","category":"web","tags":["JWT, Auth","jwt"],"summary":"a custom note","content":"## Steps\n\nA unique custom zebra canary."}`
	code, body := callPocHandler(t, s.createPocEntry, http.MethodPost, "/api/poc-pack", createdBody, "")
	if code != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", code, body)
	}
	entry, _ := body["entry"].(map[string]any)
	if entry["id"] != "custom-1" || entry["origin"] != "custom" || entry["editable"] != true || body["read_only"] != false {
		t.Fatalf("unexpected create response: %v", body)
	}
	tags, _ := entry["tags"].([]any)
	if len(tags) != 2 || tags[0] != "jwt" || tags[1] != "auth" {
		t.Fatalf("created tags=%v", tags)
	}

	code, body = callPocHandler(t, s.listPocPack, http.MethodGet, "/api/poc-pack", "", "")
	if code != 200 || int(body["total"].(float64)) != builtinCount+1 ||
		int(body["embedded_count"].(float64)) != builtinCount || int(body["custom_count"].(float64)) != 1 {
		t.Fatalf("merged list code=%d body=%v", code, body)
	}
	q := url.Values{"q": {"zebra-unicorn"}}
	code, body = callPocHandler(t, s.listPocPack, http.MethodGet, "/api/poc-pack?"+q.Encode(), "", "")
	if code != 200 || int(body["total"].(float64)) != 1 {
		t.Fatalf("custom search code=%d body=%v", code, body)
	}
	hits := body["entries"].([]any)
	if hits[0].(map[string]any)["id"] != "custom-1" {
		t.Fatalf("custom search hit=%v", hits[0])
	}

	code, body = callPocHandler(t, s.getPocPackEntry, http.MethodGet, "/api/poc-pack/custom-1", "", "custom-1")
	if code != 200 || body["read_only"] != false {
		t.Fatalf("get custom code=%d body=%v", code, body)
	}
	if got := body["entry"].(map[string]any); got["content"] != "## Steps\n\nA unique custom zebra canary." || got["origin"] != "custom" {
		t.Fatalf("get custom entry=%v", got)
	}

	updatedBody := `{"title":"Zebra updated","category":"rce","tags":"x"}`
	code, _ = callPocHandler(t, s.updatePocEntry, http.MethodPut, "/api/poc-pack/custom-1", updatedBody, "custom-1")
	if code != http.StatusBadRequest {
		t.Fatalf("update with string tags status=%d, want 400", code)
	}
	updatedBody = `{"title":"Zebra updated","category":"rce","tags":["canary"],"content":"updated custom body"}`
	code, body = callPocHandler(t, s.updatePocEntry, http.MethodPut, "/api/poc-pack/custom-1", updatedBody, "custom-1")
	if code != 200 {
		t.Fatalf("update status=%d body=%v", code, body)
	}
	updated := body["entry"].(map[string]any)
	if updated["title"] != "Zebra updated" || updated["category"] != "rce" || updated["source"] != "manual" {
		t.Fatalf("updated entry=%v", updated)
	}

	code, _ = callPocHandler(t, s.deletePocEntry, http.MethodDelete, "/api/poc-pack/custom-1", "", "custom-1")
	if code != 200 {
		t.Fatalf("delete status=%d", code)
	}
	code, _ = callPocHandler(t, s.getPocPackEntry, http.MethodGet, "/api/poc-pack/custom-1", "", "custom-1")
	if code != http.StatusNotFound {
		t.Fatalf("get after delete status=%d, want 404", code)
	}
	code, _ = callPocHandler(t, s.deletePocEntry, http.MethodDelete, "/api/poc-pack/custom-1", "", "custom-1")
	if code != http.StatusNotFound {
		t.Fatalf("second delete status=%d, want 404", code)
	}
}

func TestPocEmbeddedEntriesCannotBeEdited(t *testing.T) {
	s := &Server{pocCustomStore: newFakePocStore()}
	hits, err := pocpack.Search("1panel", "", 1)
	if err != nil || len(hits) == 0 {
		t.Fatalf("seed search failed: %v", err)
	}
	body := `{"title":"x","category":"web","content":"y"}`
	if code, _ := callPocHandler(t, s.updatePocEntry, http.MethodPut, "/api/poc-pack/"+hits[0].ID, body, hits[0].ID); code != http.StatusConflict {
		t.Fatalf("update embedded status=%d, want 409", code)
	}
	if code, _ := callPocHandler(t, s.deletePocEntry, http.MethodDelete, "/api/poc-pack/"+hits[0].ID, "", hits[0].ID); code != http.StatusConflict {
		t.Fatalf("delete embedded status=%d, want 409", code)
	}
}

func TestPocExtraAdapterAndIDParsing(t *testing.T) {
	fake := newFakePocStore()
	created, err := fake.CreatePocEntry(t.Context(), pocpack.CustomEntryInput{Title: "Adapter note", Category: "web", Content: "adapter body"})
	if err != nil {
		t.Fatal(err)
	}
	adapter := pocExtraAdapter{store: fake}
	entries, err := adapter.ListPocEntries(t.Context())
	if err != nil || len(entries) != 1 || entries[0].ID != customPocID(created.ID) || !entries[0].Editable || entries[0].Origin != "custom" {
		t.Fatalf("adapter list = %+v, %v", entries, err)
	}
	got, ok, err := adapter.GetPocEntry(t.Context(), customPocID(created.ID))
	if err != nil || !ok || got.ID != customPocID(created.ID) || got.Content != "adapter body" {
		t.Fatalf("adapter get = %+v, %v, %v", got, ok, err)
	}
	if _, ok, err := adapter.GetPocEntry(t.Context(), "custom-not-a-number"); err != nil || ok {
		t.Fatalf("adapter invalid id ok=%v err=%v", ok, err)
	}
	if id, ok := parseCustomPocID("custom-42"); !ok || id != 42 {
		t.Fatalf("parseCustomPocID(custom-42) = %d, %v", id, ok)
	}
	for _, bad := range []string{"42", "custom-0", "custom--1", "poc-abc", "custom-1x"} {
		if _, ok := parseCustomPocID(bad); ok {
			t.Errorf("parseCustomPocID(%q) unexpectedly succeeded", bad)
		}
	}
}
