package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/nuclei"
	"github.com/Autumn-27/artex/server/perm"
)

const nucleiAPITemplate = `id: CVE-2021-44228
info:
  name: Apache Log4j2 Remote Code Execution
  author: pdteam
  severity: critical
  description: Apache Log4j2 JNDI lookup vulnerability.
  reference:
    - https://logging.apache.org/log4j/2.x/security.html
    - javascript:alert(1)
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

func createNucleiAPIServer(t *testing.T) *Server {
	t.Helper()
	templates := filepath.Join(t.TempDir(), "templates")
	if err := os.MkdirAll(filepath.Join(templates, "http", "cves", "2021"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(templates, "http", "cves", "2021", "CVE-2021-44228.yaml"), []byte(nucleiAPITemplate), 0o644); err != nil {
		t.Fatal(err)
	}
	indexDir := t.TempDir()
	if _, err := nuclei.Build(t.Context(), templates, filepath.Join(indexDir, nuclei.IndexFile)); err != nil {
		t.Fatal(err)
	}
	s := &Server{ctx: t.Context()}
	WithTemplateLibrary(indexDir)(s)
	if s.templateIndex == nil {
		t.Fatalf("nuclei template index unavailable: %v", s.templateErr)
	}
	t.Cleanup(func() { _ = s.templateIndex.Close() })
	return s
}

func TestNucleiTemplateListAndDetailAPI(t *testing.T) {
	s := createNucleiAPIServer(t)

	code, body := knowledgeJSON(t, s.nucleiTemplateList, "/api/knowledge/nuclei?q=log4j&severity=critical&family=http", "")
	if code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", code, body)
	}
	var list nuclei.List
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != "CVE-2021-44228" ||
		list.DatasetTotal != 1 || len(list.Severities) != 1 || len(list.Families) != 1 {
		t.Fatalf("unexpected list: %+v", list)
	}
	if strings.Contains(string(body), `"raw_yaml"`) || strings.Contains(string(body), `"references"`) {
		t.Fatal("list response must not embed raw template bodies or reference arrays")
	}

	code, body = knowledgeJSON(t, s.nucleiTemplateEntry, "/api/knowledge/nuclei/CVE-2021-44228", "CVE-2021-44228")
	if code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", code, body)
	}
	var detail nuclei.Detail
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.ID != "CVE-2021-44228" || len(detail.References) != 1 || detail.CVSSScore != "10.0" ||
		!strings.Contains(detail.RawYAML, "GET / HTTP/1.1") || len(detail.SHA256) != 64 {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	code, body = knowledgeJSON(t, s.nucleiTemplateEntry, "/api/knowledge/nuclei/cve-2021-44228", "cve-2021-44228")
	if code != http.StatusOK {
		t.Fatalf("case-insensitive lookup status=%d body=%s", code, body)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/knowledge/nuclei/CVE-2021-44228/download", nil)
	req.SetPathValue("id", "CVE-2021-44228")
	rec := httptest.NewRecorder()
	s.nucleiTemplateDownload(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != nucleiAPITemplate {
		t.Fatalf("download status=%d body=%q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "CVE-2021-44228.yaml") {
		t.Fatalf("download disposition=%q", got)
	}
	if got := rec.Header().Get("Content-Type"); !strings.Contains(got, "application/yaml") {
		t.Fatalf("download content type=%q", got)
	}
	code, _ = knowledgeJSON(t, s.nucleiTemplateEntry, "/api/knowledge/nuclei/missing", "missing")
	if code != http.StatusNotFound {
		t.Fatalf("unknown template status=%d, want 404", code)
	}
}

func TestNucleiTemplateAPIRejectsBadParameters(t *testing.T) {
	s := createNucleiAPIServer(t)
	for _, target := range []string{
		"/api/knowledge/nuclei?limit=abc",
		"/api/knowledge/nuclei?offset=-1",
		"/api/knowledge/nuclei?limit=101",
		"/api/knowledge/nuclei?q=" + strings.Repeat("q", 257),
		"/api/knowledge/nuclei?severity=" + strings.Repeat("s", 65),
	} {
		code, body := knowledgeJSON(t, s.nucleiTemplateList, target, "")
		if code != http.StatusBadRequest {
			t.Errorf("%s status=%d body=%s, want 400", target, code, body)
		}
	}
}

func TestNucleiTemplateAPIUnavailable(t *testing.T) {
	s := &Server{}
	code, body := knowledgeJSON(t, s.nucleiTemplateList, "/api/knowledge/nuclei", "")
	if code != http.StatusServiceUnavailable || !strings.Contains(string(body), "unavailable") {
		t.Fatalf("status=%d body=%s, want explicit 503", code, body)
	}
	missing := &Server{}
	WithTemplateLibrary(t.TempDir())(missing)
	if missing.templateIndex != nil {
		t.Fatal("missing nuclei index should not produce a store")
	}
}

func TestNucleiTemplateRoutesRequireAuthenticatedSession(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	mux := s.apiRoutes()
	for _, pattern := range []string{
		"GET /api/knowledge/nuclei", "GET /api/knowledge/nuclei/{id}",
		"GET /api/knowledge/nuclei/{id}/download",
	} {
		if got := mux.perms[pattern]; got != perm.Authenticated {
			t.Errorf("%s permission=%v, want Authenticated", pattern, got)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/knowledge/nuclei", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d body=%s, want 401", rec.Code, rec.Body.String())
	}
}
