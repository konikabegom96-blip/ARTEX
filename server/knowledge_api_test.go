package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/corpus"
	"github.com/Autumn-27/artex/server/perm"
	_ "modernc.org/sqlite"
)

func createKnowledgeAPIServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()

	cveDB, err := sql.Open("sqlite", filepath.Join(dir, "cve.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE cve (
			id TEXT PRIMARY KEY, year INTEGER, vendor TEXT, products TEXT,
			published TEXT, desc TEXT, refs TEXT
		)`,
		`CREATE VIRTUAL TABLE cve_fts USING fts5(
			id, vendor, products, desc,
			content='cve', content_rowid='rowid',
			tokenize='unicode61 remove_diacritics 2'
		)`,
	} {
		if _, err := cveDB.Exec(statement); err != nil {
			t.Fatalf("create cve schema: %v", err)
		}
	}
	for _, row := range [][]any{
		{"CVE-2022-0001", 2022, "Intel", "Intel Processors", "2022-01-01", "An Intel processor issue.", `["https://example.test/intel","javascript:alert(1)"]`},
		{"CVE-2025-63888", 2025, "thinkphp", "ThinkPHP Framework", "2025-11-01", "ThinkPHP remote code execution.", `[]`},
	} {
		if _, err := cveDB.Exec(`INSERT INTO cve (id, year, vendor, products, published, desc, refs) VALUES (?, ?, ?, ?, ?, ?, ?)`, row...); err != nil {
			t.Fatalf("insert CVE: %v", err)
		}
	}
	if _, err := cveDB.Exec(`INSERT INTO cve_fts(cve_fts) VALUES('rebuild')`); err != nil {
		t.Fatalf("rebuild cve FTS: %v", err)
	}
	if err := cveDB.Close(); err != nil {
		t.Fatal(err)
	}

	pocDB, err := sql.Open("sqlite", filepath.Join(dir, "knowledge.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE poc (
			id INTEGER PRIMARY KEY AUTOINCREMENT, code TEXT NOT NULL, title TEXT NOT NULL,
			kind TEXT, category TEXT, cve TEXT, component TEXT, versions TEXT, severity TEXT,
			language TEXT, source TEXT, source_url TEXT, description TEXT, usage TEXT,
			content TEXT, path TEXT, verified INTEGER DEFAULT 0, verified_note TEXT,
			engagement_id INTEGER, engagement_name TEXT, asset_target TEXT,
			found_by_agent TEXT, tags TEXT, created_at TEXT, updated_at TEXT
		)`,
		`CREATE VIRTUAL TABLE poc_fts USING fts5(
			poc_id UNINDEXED, title, cve, component, versions, tags, description, content
		)`,
	} {
		if _, err := pocDB.Exec(statement); err != nil {
			t.Fatalf("create knowledge schema: %v", err)
		}
	}
	if _, err := pocDB.Exec(`
INSERT INTO poc (
  id, code, title, kind, category, cve, component, versions, severity, language,
  source, source_url, description, usage, content, path, verified, verified_note,
  engagement_id, engagement_name, asset_target, found_by_agent, tags, created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		1, "thinkphp-version-enum", "ThinkPHP 精确版本识别", "script", "info-leak",
		nil, "ThinkPHP 3.1.3", nil, "medium", "bash", "self", nil,
		"通过异常页识别 ThinkPHP 版本。", "替换 <target> 后逐步验证。",
		"## 识别方法\n\n```bash\ncurl -k -i https://<target>/\n```", "pocs/thinkphp", 1,
		"在历史客户目标 example.com 实测。", 42, "客户历史评估", "example.com", "agent-a",
		"thinkphp,fingerprint", "2026-09-26T08:51:07.003Z", "2026-11-09T15:13:17.606Z",
	); err != nil {
		t.Fatalf("insert knowledge entry: %v", err)
	}
	if _, err := pocDB.Exec(
		`INSERT INTO poc_fts (poc_id, title, cve, component, versions, tags, description, content) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"1", "ThinkPHP 精确版本识别", "", "ThinkPHP 3.1.3", "", "thinkphp,fingerprint",
		"通过异常页识别 ThinkPHP 版本。", "## 识别方法",
	); err != nil {
		t.Fatalf("insert knowledge FTS: %v", err)
	}
	if err := pocDB.Close(); err != nil {
		t.Fatal(err)
	}

	s := &Server{ctx: t.Context()}
	WithKnowledgeDir(dir)(s)
	if s.knowledgeStore == nil {
		t.Fatalf("knowledge store unavailable: %v", s.knowledgeErr)
	}
	t.Cleanup(func() { _ = s.knowledgeStore.Close() })
	return s
}

func knowledgeJSON(t *testing.T, h http.HandlerFunc, target, pathID string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if pathID != "" {
		req.SetPathValue("id", pathID)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func TestKnowledgeCVEListAndDetailAPI(t *testing.T) {
	s := createKnowledgeAPIServer(t)

	code, body := knowledgeJSON(t, s.knowledgeCVEList, "/api/knowledge/cves?q=thinkphp&limit=1", "")
	if code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", code, body)
	}
	var list corpus.CVEList
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != "CVE-2025-63888" ||
		list.DatasetTotal != 2 || list.YearMin != 2022 || list.YearMax != 2025 {
		t.Fatalf("unexpected list: %+v", list)
	}
	if strings.Contains(string(body), `"references"`) {
		t.Fatal("list response must not embed full reference arrays")
	}

	code, body = knowledgeJSON(t, s.knowledgeCVEEntry, "/api/knowledge/cves/CVE-2022-0001", "CVE-2022-0001")
	if code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", code, body)
	}
	var entry corpus.CVEEntry
	if err := json.Unmarshal(body, &entry); err != nil {
		t.Fatal(err)
	}
	if entry.ID != "CVE-2022-0001" || len(entry.References) != 1 || entry.References[0] != "https://example.test/intel" {
		t.Fatalf("unexpected detail: %+v", entry)
	}
	code, _ = knowledgeJSON(t, s.knowledgeCVEEntry, "/api/knowledge/cves/CVE-1999-0001", "CVE-1999-0001")
	if code != http.StatusNotFound {
		t.Fatalf("unknown CVE status=%d, want 404", code)
	}
}

func TestKnowledgePOCListAndDetailAPI(t *testing.T) {
	s := createKnowledgeAPIServer(t)

	code, body := knowledgeJSON(t, s.knowledgePOCList, "/api/knowledge/pocs?q=ThinkPHP&verified=true", "")
	if code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", code, body)
	}
	var list corpus.POCList
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != 1 ||
		list.DatasetTotal != 1 || list.VerifiedTotal != 1 || len(list.Categories) != 1 || len(list.Kinds) != 1 {
		t.Fatalf("unexpected list: %+v", list)
	}
	if strings.Contains(string(body), "内容") || strings.Contains(string(body), "usage") {
		t.Fatal("list response must not embed full content/usage")
	}

	code, body = knowledgeJSON(t, s.knowledgePOCEntry, "/api/knowledge/pocs/1", "1")
	if code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", code, body)
	}
	var entry corpus.POCEntry
	if err := json.Unmarshal(body, &entry); err != nil {
		t.Fatal(err)
	}
	if entry.ID != 1 || entry.Title != "ThinkPHP 精确版本识别" || len(entry.Tags) != 2 ||
		!strings.Contains(entry.Content, "识别方法") || !strings.Contains(entry.Usage, "<target>") {
		t.Fatalf("unexpected detail: %+v", entry)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	for _, privateKey := range []string{
		"verified_note", "engagement_id", "engagement_name", "asset_target",
		"found_by_agent", "used_on", "hit_count", "created_by",
	} {
		if _, leaked := raw[privateKey]; leaked {
			t.Errorf("detail leaked private field %q", privateKey)
		}
	}
	for _, privateValue := range []string{"历史客户目标", "客户历史评估", "example.com", "agent-a"} {
		if strings.Contains(string(body), privateValue) {
			t.Errorf("detail leaked private value %q", privateValue)
		}
	}

	code, body = knowledgeJSON(t, s.knowledgePOCEntry, "/api/knowledge/pocs/thinkphp-version-enum", "thinkphp-version-enum")
	if code != http.StatusOK {
		t.Fatalf("code lookup status=%d body=%s", code, body)
	}
	code, _ = knowledgeJSON(t, s.knowledgePOCEntry, "/api/knowledge/pocs/99999", "99999")
	if code != http.StatusNotFound {
		t.Fatalf("unknown knowledge entry status=%d, want 404", code)
	}
}

func TestKnowledgeAPIRejectsBadParameters(t *testing.T) {
	s := createKnowledgeAPIServer(t)
	for _, target := range []string{
		"/api/knowledge/cves?limit=abc",
		"/api/knowledge/cves?offset=-1",
		"/api/knowledge/cves?limit=101",
		"/api/knowledge/cves?year=abc",
		"/api/knowledge/cves?year=1800",
		"/api/knowledge/pocs?limit=abc",
		"/api/knowledge/pocs?verified=maybe",
		"/api/knowledge/pocs?category=" + strings.Repeat("c", 65),
	} {
		handler := s.knowledgeCVEList
		if strings.Contains(target, "/pocs") {
			handler = s.knowledgePOCList
		}
		code, body := knowledgeJSON(t, handler, target, "")
		if code != http.StatusBadRequest {
			t.Errorf("%s status=%d body=%s, want 400", target, code, body)
		}
	}
}

func TestKnowledgeAPIUnavailable(t *testing.T) {
	s := &Server{}
	code, body := knowledgeJSON(t, s.knowledgeCVEList, "/api/knowledge/cves", "")
	if code != http.StatusServiceUnavailable || !strings.Contains(string(body), "unavailable") {
		t.Fatalf("status=%d body=%s, want explicit 503", code, body)
	}
	missing := &Server{}
	WithKnowledgeDir(t.TempDir())(missing)
	if missing.knowledgeStore != nil {
		t.Fatal("missing corpus should not produce a store")
	}
}

func TestKnowledgeRoutesRequireAuthenticatedSession(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	mux := s.apiRoutes()
	for _, pattern := range []string{
		"GET /api/knowledge/cves", "GET /api/knowledge/cves/{id}",
		"GET /api/knowledge/pocs", "GET /api/knowledge/pocs/{id}",
	} {
		if got := mux.perms[pattern]; got != perm.Authenticated {
			t.Errorf("%s permission=%v, want Authenticated", pattern, got)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/knowledge/cves", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d body=%s, want 401", rec.Code, rec.Body.String())
	}
}
