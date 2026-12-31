package nuclei

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	log4jTemplate = `id: CVE-2021-44228
info:
  name: Apache Log4j2 Remote Code Execution
  author: pdteam, second-author
  severity: critical
  description: |
    Apache Log4j2 JNDI lookup vulnerability allows remote code execution.
  reference:
    - https://logging.apache.org/log4j/2.x/security.html
    - javascript:alert(1)
    - https://example.test/advisory
  classification:
    cvss-score: 10.0
    cwe-id: CWE-502
  tags: cve,log4j,rce
http:
  - raw:
      - |
        GET / HTTP/1.1
        Host: {{Hostname}}
`
	loginTemplate = `id: network-default-login
info:
  name: Network Default Login
  author:
    - alice
    - bob
  severity: high
  description: Default password check on telnet.
  reference:
    - https://example.test/login
  classification:
    cvss-score: 7.5
    cwe-id:
      - CWE-798
  tags:
    - default-login
    - network
http:
  - raw:
      - |
        POST /login HTTP/1.1
        Host: {{Hostname}}
        X-Raw-Only-Marker: only-in-raw-yaml-marker
`
	cjkTemplate = `id: cjk-file-inclusion
info:
  name: 示例 文件包含检测
  author: 张三
  severity: medium
  description: 中文描述：文件包含漏洞可以读取任意文件。
  tags: 文件包含,检测
http:
  - raw:
      - |
        GET /?page=../etc/passwd HTTP/1.1
`
	helperYAML = `profiles:
  - name: not-a-template
    value: true
`
)

func writeTemplate(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func buildFixture(t *testing.T) (templatesDir, indexPath string, stats BuildStats) {
	t.Helper()
	root := t.TempDir()
	for rel, content := range map[string]string{
		"http/cves/2021/CVE-2021-44228.yaml": log4jTemplate,
		"network/default-login.yaml":         loginTemplate,
		"http/misc/cjk.yaml":                 cjkTemplate,
		"profiles/helper.yml":                helperYAML,
		"README.md":                          "# not YAML",
	} {
		writeTemplate(t, root, rel, content)
	}
	dir := t.TempDir()
	indexPath = filepath.Join(dir, IndexFile)
	stats, err := Build(t.Context(), root, indexPath)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return root, indexPath, stats
}

func openFixture(t *testing.T) *Store {
	t.Helper()
	_, indexPath, _ := buildFixture(t)
	store, err := OpenIndex(indexPath)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return store
}

func TestBuildIndexAndFacets(t *testing.T) {
	_, _, stats := buildFixture(t)
	if stats.YAMLFiles != 4 || stats.Templates != 3 || stats.Skipped != 1 || stats.ParseErrors != 0 {
		t.Fatalf("unexpected build stats: %+v", stats)
	}
	if stats.Bytes == 0 || stats.Duration <= 0 {
		t.Fatalf("build did not record size/time: %+v", stats)
	}

	store := openFixture(t)
	if store.total != 3 {
		t.Fatalf("dataset total = %d, want 3", store.total)
	}
	if len(store.severities) != 3 || store.severities[0].Name != "critical" || store.severities[0].Count != 1 {
		t.Fatalf("severity facets = %+v", store.severities)
	}
	if len(store.families) != 2 || store.families[0].Name != "http" || store.families[0].Count != 2 {
		t.Fatalf("family facets = %+v", store.families)
	}

	list, err := store.Search(t.Context(), Query{})
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 3 || list.DatasetTotal != 3 || len(list.Items) != 3 {
		t.Fatalf("unexpected default list: %+v", list)
	}
	if list.Items[0].ID != "CVE-2021-44228" || list.Items[2].ID != "cjk-file-inclusion" {
		t.Fatalf("unexpected severity ordering: %+v", list.Items)
	}
}

func TestSearchTemplates(t *testing.T) {
	store := openFixture(t)
	ctx := t.Context()

	for name, tc := range map[string]struct {
		query Query
		id    string
	}{
		"name":            {Query{Query: "log4j"}, "CVE-2021-44228"},
		"identifier":      {Query{Query: "CVE-2021-44228"}, "CVE-2021-44228"},
		"raw YAML body":   {Query{Query: "only-in-raw-yaml-marker"}, "network-default-login"},
		"CJK fallback":    {Query{Query: "文件包含"}, "cjk-file-inclusion"},
		"severity filter": {Query{Severity: "CRITICAL"}, "CVE-2021-44228"},
		"family filter":   {Query{Family: "NETWORK"}, "network-default-login"},
	} {
		t.Run(name, func(t *testing.T) {
			page, err := store.Search(ctx, tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != tc.id {
				t.Fatalf("page = %+v, want only %s", page, tc.id)
			}
		})
	}

	page, err := store.Search(ctx, Query{Query: "log4j", Limit: 1})
	if err != nil || page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("paged search: %+v, err=%v", page, err)
	}
	httpPage, err := store.Search(ctx, Query{Family: "http", Limit: 1})
	if err != nil || httpPage.Total != 2 || len(httpPage.Items) != 1 {
		t.Fatalf("http page: %+v, err=%v", httpPage, err)
	}
	combined, err := store.Search(ctx, Query{Family: "http", Severity: "medium"})
	if err != nil || combined.Total != 1 || combined.Items[0].ID != "cjk-file-inclusion" {
		t.Fatalf("combined filters: %+v, err=%v", combined, err)
	}
}

func TestSearchRejectsMalformedInput(t *testing.T) {
	store := openFixture(t)
	ctx := t.Context()

	for name, query := range map[string]Query{
		"punctuation only": {Query: `"';`},
		"limit too large":  {Limit: MaxLimit + 1},
		"negative limit":   {Limit: -1},
		"negative offset":  {Offset: -1},
		"long query":       {Query: strings.Repeat("q", maxSearchRunes+1)},
		"long severity":    {Severity: strings.Repeat("s", maxFilterRunes+1)},
		"long family":      {Family: strings.Repeat("f", maxFilterRunes+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := store.Search(ctx, query); !errors.Is(err, ErrInvalidQuery) {
				t.Fatalf("Search error = %v, want ErrInvalidQuery", err)
			}
		})
	}

	injection, err := store.Search(ctx, Query{Query: `Log4j" OR 1=1 --`})
	if err != nil {
		t.Fatalf("operator-like text must be quoted: %v", err)
	}
	if injection.Total == 3 {
		t.Fatalf("FTS injection expanded to all templates: %+v", injection)
	}
	literalSeverity, err := store.Search(ctx, Query{Severity: `' OR 1=1 --`})
	if err != nil {
		t.Fatal(err)
	}
	if literalSeverity.Total != 0 {
		t.Fatalf("severity filter was not literal: %+v", literalSeverity)
	}
}

func TestGetTemplate(t *testing.T) {
	store := openFixture(t)
	detail, err := store.Get(t.Context(), "cve-2021-44228")
	if err != nil {
		t.Fatal(err)
	}
	if detail.ID != "CVE-2021-44228" || detail.Name != "Apache Log4j2 Remote Code Execution" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	if detail.FilePath != "http/cves/2021/CVE-2021-44228.yaml" || len(detail.SHA256) != 64 {
		t.Fatalf("unexpected provenance: %+v", detail)
	}
	if len(detail.Tags) != 3 || detail.Tags[0] != "cve" || len(detail.Authors) != 2 || detail.Authors[1] != "second-author" {
		t.Fatalf("unexpected tags/authors: %#v %#v", detail.Tags, detail.Authors)
	}
	if detail.CVSSScore != "10.0" || len(detail.CWEIDs) != 1 || detail.CWEIDs[0] != "CWE-502" {
		t.Fatalf("unexpected classification: %+v", detail)
	}
	if detail.RawSize != len(log4jTemplate) || detail.Truncated {
		t.Fatalf("small template should be complete: raw_size=%d truncated=%v", detail.RawSize, detail.Truncated)
	}
	if len(detail.References) != 2 || detail.References[0] != "https://logging.apache.org/log4j/2.x/security.html" {
		t.Fatalf("unsafe references were not filtered: %#v", detail.References)
	}
	if !strings.Contains(detail.RawYAML, "GET / HTTP/1.1") || detail.RawYAML == "" {
		t.Fatalf("raw YAML missing: %q", detail.RawYAML)
	}
	if _, err := store.Get(t.Context(), "missing-template"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing template error = %v, want ErrNotFound", err)
	}
	if _, err := store.Get(t.Context(), ""); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("empty template error = %v, want ErrInvalidQuery", err)
	}
}

func TestLargeTemplatePreviewIsBoundedAndDownloadIsComplete(t *testing.T) {
	root := t.TempDir()
	body := "id: huge-template\ninfo:\n  name: Huge Template\n  severity: low\n  description: A deliberately large template for bounds checking.\nhttp:\n  - raw:\n      - |\n        "
	body += strings.Repeat("a", PreviewChars+100) + "\n"
	writeTemplate(t, root, "http/misc/huge.yaml", body)
	index := filepath.Join(t.TempDir(), IndexFile)
	if _, err := Build(t.Context(), root, index); err != nil {
		t.Fatal(err)
	}
	store, err := OpenIndex(index)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	detail, err := store.Get(t.Context(), "huge-template")
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Truncated || detail.RawSize <= PreviewChars || len(detail.RawYAML) != PreviewChars {
		t.Fatalf("preview bounds: size=%d preview=%d truncated=%v", detail.RawSize, len(detail.RawYAML), detail.Truncated)
	}
	raw, err := store.Raw(t.Context(), "huge-template")
	if err != nil {
		t.Fatal(err)
	}
	if raw.RawYAML != body || len(raw.RawYAML) <= PreviewChars {
		t.Fatalf("download content is not complete: got %d bytes, want %d", len(raw.RawYAML), len(body))
	}
}

func TestBuildDoesNotModifyTemplatesOrIndex(t *testing.T) {
	templatesDir, indexPath, _ := buildFixture(t)
	templateFile := filepath.Join(templatesDir, "network", "default-login.yaml")
	templateBefore, err := os.ReadFile(templateFile)
	if err != nil {
		t.Fatal(err)
	}
	indexBefore, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenIndex(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Search(t.Context(), Query{Query: "log4j"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(t.Context(), "network-default-login"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	templateAfter, _ := os.ReadFile(templateFile)
	indexAfter, _ := os.ReadFile(indexPath)
	if sha256.Sum256(templateBefore) != sha256.Sum256(templateAfter) {
		t.Fatal("template source changed during index build/read")
	}
	if sha256.Sum256(indexBefore) != sha256.Sum256(indexAfter) {
		t.Fatal("generated index changed during read-only use")
	}
}

func TestBuildRejectsDuplicateIDs(t *testing.T) {
	root := t.TempDir()
	writeTemplate(t, root, "http/a.yaml", log4jTemplate)
	writeTemplate(t, root, "http/b.yaml", log4jTemplate)
	out := filepath.Join(t.TempDir(), IndexFile)
	if _, err := Build(t.Context(), root, out); err == nil || !strings.Contains(err.Error(), "duplicate nuclei template id") {
		t.Fatalf("Build error = %v, want duplicate-id failure", err)
	}
}

func TestOpenFailures(t *testing.T) {
	if _, err := OpenIndex(""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("empty index path error = %v, want ErrUnavailable", err)
	}
	if _, err := OpenIndex(filepath.Join(t.TempDir(), "missing.db")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing index error = %v, want ErrUnavailable", err)
	}
	corrupt := filepath.Join(t.TempDir(), "nuclei.db")
	if err := os.WriteFile(corrupt, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenIndex(corrupt); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("corrupt index error = %v, want ErrUnavailable", err)
	}
}
