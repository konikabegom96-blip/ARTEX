package corpus

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type cveSeed struct {
	id, vendor, products, published, desc, refs string
	year                                        int
}

type pocSeed struct {
	id                                                        int64
	code, title, kind, category, cve, component, versions     string
	severity, language, source, sourceURL, description, usage string
	content, path, tags, createdAt, updatedAt                 string
	verifiedNote, usedOn, engagementName, assetTarget         string
	foundByAgent, createdBy                                   string
	verified, engagementID, hitCount                          int
}

func seedCVEs(t *testing.T, db *sql.DB) {
	t.Helper()
	rows := []cveSeed{
		{
			id: "CVE-2022-0001", year: 2022, vendor: "Intel", products: "Intel Processors",
			published: "2022-01-01", desc: `A race condition in Intel Processors may allow local privilege escalation.`,
			refs: `["https://example.test/advisory/1","http://example.test/second","javascript:alert(1)","https://example.test/advisory/1","not-a-url"]`,
		},
		{
			id: "CVE-2025-63888", year: 2025, vendor: "thinkphp", products: "ThinkPHP Framework",
			published: "2025-11-01", desc: `ThinkPHP contains a file inclusion issue allowing remote code execution.`,
			refs: `["https://example.test/thinkphp"]`,
		},
		{
			id: "CVE-2025-63889", year: 2025, vendor: "thinkphp", products: "ThinkPHP Framework",
			published: "2025-11-02", desc: `ThinkPHP template injection.`, refs: `[]`,
		},
		{
			id: "CVE-2024-12345", year: 2024, vendor: "Acme", products: "Widget",
			published: "2024-06-01", desc: "A memory leak in Acme Widget.", refs: "",
		},
		{
			id: "CVE-2023-99999", year: 2023, vendor: "示例厂商", products: "远程管理平台",
			published: "2023-09-01", desc: "存在文件包含漏洞，可读取任意文件。", refs: "",
		},
		{
			id: "CVE-2021-0002", year: 2021, vendor: "Apache", products: "Example Server",
			published: "2021-02-01", desc: "SQL injection in a legacy endpoint.", refs: "",
		},
	}
	for _, row := range rows {
		if _, err := db.Exec(
			`INSERT INTO cve (id, year, vendor, products, published, desc, refs) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			row.id, row.year, row.vendor, row.products, row.published, row.desc, row.refs,
		); err != nil {
			t.Fatalf("insert CVE %s: %v", row.id, err)
		}
	}
	if _, err := db.Exec(`INSERT INTO cve_fts(cve_fts) VALUES('rebuild')`); err != nil {
		t.Fatalf("rebuild cve FTS: %v", err)
	}
}

func seedPOCs(t *testing.T, db *sql.DB) {
	t.Helper()
	rows := []pocSeed{
		{
			id: 1, code: "thinkphp-version-enum", title: "ThinkPHP 精确版本与绝对路径识别",
			kind: "script", category: "info-leak", component: "ThinkPHP 3.1.3", severity: "medium",
			language: "bash", source: "self", description: "通过异常页零风险识别 ThinkPHP 版本。",
			usage: "替换目标后执行，不要并发。", content: "## 识别方法\n\n```bash\ncurl -k -i https://<target>/\n```",
			path: "pocs/thinkphp/poc.sh", tags: "thinkphp,fingerprint,info-leak,路径泄露",
			verified: 1, verifiedNote: "在靶标 example.com 实测；历史客户 A。", hitCount: 7,
			usedOn: "2026-09-26", engagementID: 42, engagementName: "客户历史评估",
			assetTarget: "example.com", foundByAgent: "agent-a", createdBy: "operator",
			createdAt: "2026-09-26T08:51:07.003Z", updatedAt: "2026-11-09T15:13:17.606Z",
		},
		{
			id: 2, code: "unauth-api", title: "未鉴权接口回显完整 SQL",
			kind: "poc", category: "unauthorized", cve: "CVE-2024-12345", component: "Acme Widget",
			versions: "1.x", severity: "high", language: "http", source: "manual",
			sourceURL: "https://example.test/source", description: "未鉴权接口泄露表结构。",
			usage: "低并发验证。", content: "接口返回表结构，不执行任意 SQL。",
			path: "pocs/unauth", tags: "unauth,api,数据",
			verified: 0, verifiedNote: "在靶标 203.0.113.9 未复现。", usedOn: "2026-10-01",
			engagementID: 43, engagementName: "另一历史项目", assetTarget: "203.0.113.9",
			foundByAgent: "agent-b", createdBy: "operator",
			createdAt: "2026-09-27T14:34:57.158Z", updatedAt: "2026-09-27T14:34:57.158Z",
		},
		{
			id: 3, code: "rce-demo", title: "ThinkPHP 远程代码执行",
			kind: "exp", category: "rce", cve: "CVE-2025-63888", component: "ThinkPHP",
			versions: "5.x", severity: "critical", language: "python", source: "self",
			description: "ThinkPHP RCE 复现思路。", usage: "仅限授权范围。",
			content: "远程代码执行验证。", path: "pocs/rce", tags: "thinkphp,rce,远程代码执行",
			verified: 1, engagementID: 44, engagementName: "不展示", assetTarget: "target.invalid",
			createdAt: "2026-09-28T10:00:00.000Z", updatedAt: "2026-10-02T10:00:00.000Z",
		},
		{
			id: 4, code: "file-inclusion", title: "文件包含与路径遍历方法",
			kind: "markdown", category: "path-traversal", component: "PHP", severity: "high",
			language: "markdown", source: "web", description: "文件包含的验证方法。", usage: "先确认基线。",
			content: "文件包含与路径遍历的通用检查步骤。", path: "pocs/file-inclusion",
			tags: "文件包含,路径遍历", verified: 1,
			createdAt: "2026-09-29T10:00:00.000Z", updatedAt: "2026-10-03T10:00:00.000Z",
		},
	}
	for _, row := range rows {
		if _, err := db.Exec(`
INSERT INTO poc (
  id, code, title, kind, category, cve, component, versions, severity, language,
  source, source_url, description, usage, content, path, verified, verified_note,
  hit_count, used_on, engagement_id, engagement_name, asset_target, found_by_agent,
  tags, created_by, created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			row.id, row.code, row.title, row.kind, row.category, nullable(row.cve), row.component,
			nullable(row.versions), nullable(row.severity), row.language, row.source,
			nullable(row.sourceURL), row.description, row.usage, row.content, row.path,
			row.verified, row.verifiedNote, row.hitCount, row.usedOn, row.engagementID,
			row.engagementName, row.assetTarget, row.foundByAgent, row.tags, row.createdBy,
			row.createdAt, row.updatedAt,
		); err != nil {
			t.Fatalf("insert POC %d: %v", row.id, err)
		}
		if _, err := db.Exec(
			`INSERT INTO poc_fts (poc_id, title, cve, component, versions, tags, description, content) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			fmt.Sprint(row.id), row.title, row.cve, row.component, row.versions, row.tags, row.description, row.content,
		); err != nil {
			t.Fatalf("insert POC FTS %d: %v", row.id, err)
		}
	}
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func createCorpus(t *testing.T) string {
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
		`CREATE INDEX idx_cve_vendor ON cve(vendor)`,
		`CREATE INDEX idx_cve_year ON cve(year)`,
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
	seedCVEs(t, cveDB)
	if err := cveDB.Close(); err != nil {
		t.Fatal(err)
	}

	pocDB, err := sql.Open("sqlite", filepath.Join(dir, "knowledge.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE poc (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL, title TEXT NOT NULL, kind TEXT, category TEXT,
			cve TEXT, component TEXT, versions TEXT, severity TEXT, language TEXT,
			source TEXT, source_url TEXT, description TEXT, usage TEXT, content TEXT,
			path TEXT, verified INTEGER DEFAULT 0, verified_note TEXT, hit_count INTEGER,
			used_on TEXT, engagement_id INTEGER, engagement_name TEXT, asset_target TEXT,
			found_by_agent TEXT, tags TEXT, created_by TEXT, created_at TEXT, updated_at TEXT
		)`,
		`CREATE INDEX ix_poc_category ON poc(category)`,
		`CREATE INDEX ix_poc_kind ON poc(kind, verified)`,
		`CREATE VIRTUAL TABLE poc_fts USING fts5(
			poc_id UNINDEXED, title, cve, component, versions, tags, description, content
		)`,
	} {
		if _, err := pocDB.Exec(statement); err != nil {
			t.Fatalf("create knowledge schema: %v", err)
		}
	}
	seedPOCs(t, pocDB)
	if err := pocDB.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func openFixtureStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(createCorpus(t))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return store
}

func boolPtr(value bool) *bool { return &value }
func intPtr(value int) *int    { return &value }

func TestSearchCVEs(t *testing.T) {
	store := openFixtureStore(t)
	ctx := t.Context()

	all, err := store.SearchCVEs(ctx, CVEQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 6 || all.DatasetTotal != 6 || all.YearMin != 2021 || all.YearMax != 2025 {
		t.Fatalf("unexpected dataset metadata: %+v", all)
	}
	if len(all.Items) != 6 || all.Items[0].ID != "CVE-2025-63889" || all.Items[0].Year != 2025 {
		t.Fatalf("unexpected default ordering: %+v", all.Items)
	}

	search, err := store.SearchCVEs(ctx, CVEQuery{Query: "thinkphp", Limit: 1, Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if search.Total != 2 || len(search.Items) != 1 || search.Limit != 1 || search.Offset != 1 {
		t.Fatalf("unexpected FTS page: %+v", search)
	}
	if search.Items[0].ID != "CVE-2025-63888" {
		t.Fatalf("unexpected ranked item: %+v", search.Items[0])
	}

	byID, err := store.SearchCVEs(ctx, CVEQuery{Query: "CVE-2022-0001"})
	if err != nil {
		t.Fatal(err)
	}
	if byID.Total != 1 || byID.Items[0].ID != "CVE-2022-0001" {
		t.Fatalf("CVE identifier search: %+v", byID)
	}

	cjk, err := store.SearchCVEs(ctx, CVEQuery{Query: "文件包含"})
	if err != nil {
		t.Fatal(err)
	}
	if cjk.Total != 1 || cjk.Items[0].ID != "CVE-2023-99999" {
		t.Fatalf("CJK fallback search: %+v", cjk)
	}

	filtered, err := store.SearchCVEs(ctx, CVEQuery{Year: intPtr(2024), Vendor: "acm"})
	if err != nil {
		t.Fatal(err)
	}
	if filtered.Total != 1 || filtered.Items[0].ID != "CVE-2024-12345" {
		t.Fatalf("year/vendor filter: %+v", filtered)
	}

	noMatch, err := store.SearchCVEs(ctx, CVEQuery{Query: "thinkphp", Year: intPtr(2024)})
	if err != nil {
		t.Fatal(err)
	}
	if noMatch.Total != 0 || len(noMatch.Items) != 0 {
		t.Fatalf("combined filter should be empty: %+v", noMatch)
	}
}

func TestSearchCVEsRejectsMalformedInput(t *testing.T) {
	store := openFixtureStore(t)
	ctx := t.Context()

	injection, err := store.SearchCVEs(ctx, CVEQuery{Query: `thinkphp" OR 1=1 --`})
	if err != nil {
		t.Fatalf("operator-like input must be quoted: %v", err)
	}
	if injection.Total != 0 {
		t.Fatalf("operator-like input expanded to %d rows", injection.Total)
	}

	for name, query := range map[string]CVEQuery{
		"punctuation only": {Query: `"'()*--`},
		"limit too large":  {Limit: MaxLimit + 1},
		"negative offset":  {Offset: -1},
		"old year":         {Year: intPtr(1800)},
		"long vendor":      {Vendor: strings.Repeat("v", maxVendorRunes+1)},
		"long query":       {Query: strings.Repeat("q", maxSearchRunes+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := store.SearchCVEs(ctx, query); !errors.Is(err, ErrInvalidQuery) {
				t.Fatalf("SearchCVEs error = %v, want ErrInvalidQuery", err)
			}
		})
	}
}

func TestGetCVE(t *testing.T) {
	store := openFixtureStore(t)
	entry, err := store.GetCVE(t.Context(), " cve-2022-0001 ")
	if err != nil {
		t.Fatal(err)
	}
	if entry.ID != "CVE-2022-0001" || entry.Year != 2022 || entry.Vendor != "Intel" {
		t.Fatalf("unexpected detail: %+v", entry)
	}
	if len(entry.References) != 2 || entry.References[0] != "https://example.test/advisory/1" || entry.References[1] != "http://example.test/second" {
		t.Fatalf("references were not filtered/deduplicated: %#v", entry.References)
	}
	if _, err := store.GetCVE(t.Context(), "CVE-1999-9999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown CVE error = %v, want ErrNotFound", err)
	}
	if _, err := store.GetCVE(t.Context(), ""); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("empty CVE error = %v, want ErrInvalidQuery", err)
	}
}

func TestSearchPOCs(t *testing.T) {
	store := openFixtureStore(t)
	ctx := t.Context()

	all, err := store.SearchPOCs(ctx, POCQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 4 || all.DatasetTotal != 4 || all.VerifiedTotal != 3 {
		t.Fatalf("unexpected dataset metadata: %+v", all)
	}
	if len(all.Items) != 4 {
		t.Fatalf("items = %d, want 4", len(all.Items))
	}
	if len(all.Categories) == 0 || len(all.Kinds) == 0 {
		t.Fatalf("facets missing: categories=%v kinds=%v", all.Categories, all.Kinds)
	}

	search, err := store.SearchPOCs(ctx, POCQuery{Query: "ThinkPHP", Limit: 1, Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if search.Total != 2 || len(search.Items) != 1 {
		t.Fatalf("FTS page: %+v", search)
	}

	cjk, err := store.SearchPOCs(ctx, POCQuery{Query: "文件包含"})
	if err != nil {
		t.Fatal(err)
	}
	if cjk.Total != 1 || cjk.Items[0].ID != 4 {
		t.Fatalf("CJK fallback: %+v", cjk)
	}

	filtered, err := store.SearchPOCs(ctx, POCQuery{Query: "ThinkPHP", Category: "rce", Kind: "exp", Verified: boolPtr(true)})
	if err != nil {
		t.Fatal(err)
	}
	if filtered.Total != 1 || filtered.Items[0].ID != 3 {
		t.Fatalf("combined filter: %+v", filtered)
	}

	unverified, err := store.SearchPOCs(ctx, POCQuery{Verified: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if unverified.Total != 1 || unverified.Items[0].ID != 2 || unverified.Items[0].Verified {
		t.Fatalf("unverified filter: %+v", unverified)
	}
}

func TestSearchPOCsRejectsMalformedInputAndLiteralFilters(t *testing.T) {
	store := openFixtureStore(t)
	ctx := t.Context()

	injection, err := store.SearchPOCs(ctx, POCQuery{Query: `ThinkPHP" OR 1=1 --`})
	if err != nil {
		t.Fatalf("operator-like FTS input must be quoted: %v", err)
	}
	if injection.Total != 0 {
		t.Fatalf("operator-like input expanded to %d rows", injection.Total)
	}
	literalCategory, err := store.SearchPOCs(ctx, POCQuery{Category: `' OR 1=1 --`})
	if err != nil {
		t.Fatal(err)
	}
	if literalCategory.Total != 0 {
		t.Fatalf("category filter was not literal: %+v", literalCategory)
	}
	for name, query := range map[string]POCQuery{
		"punctuation only": {Query: `"';`},
		"long category":    {Category: strings.Repeat("c", maxFilterRunes+1)},
		"long kind":        {Kind: strings.Repeat("k", maxFilterRunes+1)},
		"negative offset":  {Offset: -1},
		"negative limit":   {Limit: -1},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := store.SearchPOCs(ctx, query); !errors.Is(err, ErrInvalidQuery) {
				t.Fatalf("SearchPOCs error = %v, want ErrInvalidQuery", err)
			}
		})
	}
}

func TestGetPOCAndPrivacyProjection(t *testing.T) {
	store := openFixtureStore(t)
	ctx := t.Context()

	byID, err := store.GetPOC(ctx, "1")
	if err != nil {
		t.Fatal(err)
	}
	if byID.ID != 1 || byID.Code != "thinkphp-version-enum" || len(byID.Tags) != 4 || byID.Tags[3] != "路径泄露" {
		t.Fatalf("unexpected detail: %+v", byID)
	}
	if byID.SourceURL != "" || byID.Path == "" || byID.Content == "" {
		t.Fatalf("detail fields missing: %+v", byID)
	}
	byCode, err := store.GetPOC(ctx, byID.Code)
	if err != nil {
		t.Fatal(err)
	}
	if byCode.ID != byID.ID {
		t.Fatalf("code lookup returned id %d, want %d", byCode.ID, byID.ID)
	}
	if _, err := store.GetPOC(ctx, "999999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id error = %v, want ErrNotFound", err)
	}
	if _, err := store.GetPOC(ctx, ""); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("empty reference error = %v, want ErrInvalidQuery", err)
	}
}

func TestSearchDoesNotModifyCorpus(t *testing.T) {
	dir := createCorpus(t)
	hash := func(name string) [32]byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(data)
	}
	beforeCVE := hash("cve.db")
	beforePOC := hash("knowledge.db")

	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SearchCVEs(t.Context(), CVEQuery{Query: "verify"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SearchPOCs(t.Context(), POCQuery{Query: "verify"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetCVE(t.Context(), "CVE-2022-0001"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetPOC(t.Context(), "1"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if after := hash("cve.db"); after != beforeCVE {
		t.Fatal("cve.db changed after read-only access")
	}
	if after := hash("knowledge.db"); after != beforePOC {
		t.Fatal("knowledge.db changed after read-only access")
	}
}

func TestOpenFailures(t *testing.T) {
	if _, err := Open(""); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty directory error = %v, want ErrNotConfigured", err)
	}
	if _, err := Open(t.TempDir()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing files error = %v, want ErrUnavailable", err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cve.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "knowledge.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("corrupt files error = %v, want ErrUnavailable", err)
	}
}
