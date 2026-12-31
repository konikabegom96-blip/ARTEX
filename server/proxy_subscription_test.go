package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Autumn-27/artex/db"
	_ "modernc.org/sqlite"
)

func TestValidateProxySubscriptionURL(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		ok   bool
	}{
		{name: "empty clears", raw: "  ", ok: true},
		{name: "https secret in query", raw: "https://sub.example/feed?token=abc", ok: true},
		{name: "http userinfo", raw: "http://user:pass@sub.example:8080/feed", ok: true},
		{name: "http uppercase scheme", raw: "HTTP://sub.example/feed", ok: true},
		{name: "ftp", raw: "ftp://sub.example/feed"},
		{name: "missing host", raw: "https:///feed"},
		{name: "fragment", raw: "https://sub.example/feed#frag"},
		{name: "bad port", raw: "https://sub.example:70000/feed"},
		{name: "too long", raw: "https://sub.example/" + strings.Repeat("a", 4096)},
		{name: "NUL", raw: "https://sub.example/feed\x00x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validateProxySubscriptionURL(tc.raw)
			if tc.ok {
				if err != nil || (strings.TrimSpace(tc.raw) == "" && got != nil) {
					t.Fatalf("validate = %v, %v", got, err)
				}
				if got != nil && got.Scheme != "http" && got.Scheme != "https" {
					t.Fatalf("scheme = %q", got.Scheme)
				}
			} else if !errors.Is(err, errProxySubscriptionURL) {
				t.Fatalf("validate = %v, want subscription URL error", err)
			}
		})
	}
}

func TestParseProxySubscriptionURIList(t *testing.T) {
	body := strings.Join([]string{
		"# provider comment",
		"http://user:pass@a.example:3128#Alpha%20One",
		"socks5://b.example:1080",
		"https://c.example",
		"socks5://b.example:1080",
		"vmess://unsupported",
		"not a subscription line",
		"http://d.example:9090/path",
	}, "\n")
	got, err := parseProxySubscription([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if got.Unsupported != 1 || got.Invalid != 2 || got.Duplicates != 1 {
		t.Fatalf("counts = unsupported %d invalid %d duplicates %d, want 1/2/1", got.Unsupported, got.Invalid, got.Duplicates)
	}
	want := []proxySubscriptionEntry{
		{Label: "Alpha One", Address: "http://user:pass@a.example:3128"},
		{Label: "Subscription 2", Address: "socks5://b.example:1080"},
		{Label: "Subscription 3", Address: "https://c.example:443"},
	}
	if !reflect.DeepEqual(got.Entries, want) {
		t.Fatalf("entries = %+v, want %+v", got.Entries, want)
	}
}

func TestParseProxySubscriptionBase64(t *testing.T) {
	plain := "http://u:p@one.example:8080#One\r\nsocks5://two.example:1080\r\n"
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{name: "padded", raw: base64.StdEncoding.EncodeToString([]byte(plain))},
		{name: "raw URL-safe", raw: base64.RawURLEncoding.EncodeToString([]byte(plain))},
		{name: "wrapped whitespace", raw: base64.StdEncoding.EncodeToString([]byte(plain))[:8] + "\n" + base64.StdEncoding.EncodeToString([]byte(plain))[8:]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseProxySubscription([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Entries) != 2 || got.Entries[0].Address != "http://u:p@one.example:8080" || got.Entries[1].Label != "Subscription 2" {
				t.Fatalf("decoded entries = %+v", got.Entries)
			}
		})
	}
}

func TestParseProxySubscriptionClashYAML(t *testing.T) {
	body := `proxies:
  - name: HTTP One
    type: http
    server: proxy1.example
    port: 8080
    username: alice
    password: secret
  - name: SOCKS Over TLS
    type: socks5
    tls: true
    server: proxy2.example
    port: 1080
  - name: Secure HTTP
    type: http
    tls: true
    server: proxy3.example
    port: 443
  - name: Modern Protocol
    type: vless
    server: proxy4.example
    port: 443
  - name: Bad Port
    type: http
    server: proxy5.example
    port: 70000
`
	got, err := parseProxySubscription([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if got.Unsupported != 2 || got.Invalid != 1 {
		t.Fatalf("counts = unsupported %d invalid %d, want 2/1", got.Unsupported, got.Invalid)
	}
	want := []proxySubscriptionEntry{
		{Label: "HTTP One", Address: "http://alice:secret@proxy1.example:8080"},
		{Label: "Secure HTTP", Address: "https://proxy3.example:443"},
	}
	if !reflect.DeepEqual(got.Entries, want) {
		t.Fatalf("YAML entries = %+v, want %+v", got.Entries, want)
	}
}

func TestParseProxySubscriptionYAMLRejectsAliases(t *testing.T) {
	body := `defaults: &defaults
  type: http
  server: proxy.example
  port: 8080
proxies:
  - <<: *defaults
    name: Alias
`
	if _, err := parseProxySubscription([]byte(body)); !errors.Is(err, errProxySubscriptionTooComplex) {
		t.Fatalf("parse error = %v, want YAML alias refusal", err)
	}
}

func TestProxySubscriptionFetchUsesPublicGuardAndLimits(t *testing.T) {
	t.Run("loopback refused by default", func(t *testing.T) {
		s := &Server{}
		_, err := s.fetchProxySubscription(context.Background(), "http://127.0.0.1:1/feed")
		status, message := proxySubscriptionPublicError(err)
		if status != http.StatusUnprocessableEntity || message != "the subscription URL is not allowed" {
			t.Fatalf("error = %d %q", status, message)
		}
	})

	t.Run("local feed fetches with the test loopback seam", func(t *testing.T) {
		got := "http://feed-proxy.example:3128"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("User-Agent") != "ARTEX-proxy-subscription/1" {
				t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
			}
			_, _ = io.WriteString(w, got)
		}))
		defer server.Close()
		s := &Server{allowLoopbackModels: true}
		body, err := s.fetchProxySubscription(context.Background(), server.URL+"/feed?token=supersecret")
		if err != nil || string(body) != got {
			t.Fatalf("fetch = %q, %v", body, err)
		}
	})

	t.Run("non-200 is fixed and does not leak the URL", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer server.Close()
		s := &Server{allowLoopbackModels: true}
		_, err := s.fetchProxySubscription(context.Background(), server.URL+"/feed?token=supersecret")
		status, message := proxySubscriptionPublicError(err)
		if status != http.StatusBadGateway || message != "the subscription URL returned HTTP 403" {
			t.Fatalf("error = %d %q", status, message)
		}
		if strings.Contains(message, "supersecret") || strings.Contains(message, server.URL) {
			t.Fatalf("error leaked the URL: %q", message)
		}
	})

	t.Run("body over one MiB refused", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(make([]byte, proxySubscriptionMaxBytes+1))
		}))
		defer server.Close()
		s := &Server{allowLoopbackModels: true}
		_, err := s.fetchProxySubscription(context.Background(), server.URL)
		status, message := proxySubscriptionPublicError(err)
		if status != http.StatusRequestEntityTooLarge || message != errProxySubscriptionTooLarge.Error() {
			t.Fatalf("error = %d %q", status, message)
		}
	})

	t.Run("separate subscription private endpoint allowlist", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "http://feed-proxy.example:3128")
		}))
		defer server.Close()
		t.Setenv(ProxySubscriptionPrivateEndpointsEnv, server.Listener.Addr().String())
		s := &Server{}
		if _, err := s.fetchProxySubscription(context.Background(), server.URL); err != nil {
			t.Fatalf("allow-listed subscription fetch: %v", err)
		}
	})

	t.Run("LLM allowlist does not open subscription fetches", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "http://feed-proxy.example:3128")
		}))
		defer server.Close()
		t.Setenv(ProxySubscriptionPrivateEndpointsEnv, "")
		t.Setenv(LLMPrivateEndpointsEnv, server.Listener.Addr().String())
		s := &Server{}
		_, err := s.fetchProxySubscription(context.Background(), server.URL)
		status, _ := proxySubscriptionPublicError(err)
		if status != http.StatusUnprocessableEntity {
			t.Fatalf("LLM allowlist opened a subscription fetch: %d %v", status, err)
		}
	})
}

type subscriptionImportCapture struct {
	batch []db.ProxyPoolImportEntry
	calls int
}

func (c *subscriptionImportCapture) importEntries(entries []db.ProxyPoolImportEntry) (db.ProxyPoolImportStats, error) {
	c.calls++
	c.batch = append([]db.ProxyPoolImportEntry(nil), entries...)
	return db.ProxyPoolImportStats{
		Added: len(entries), Existing: 1, Limited: 2, Updated: 3, Disabled: 4, KeptActive: 5,
	}, nil
}

func subscriptionImportTestServer(t *testing.T, feed string) (*Server, *subscriptionImportCapture, *httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, feed)
	}))
	t.Cleanup(upstream.Close)
	s, raw := settingsTestServer(t)
	s.allowLoopbackModels = true
	capture := &subscriptionImportCapture{}
	s.proxySubscriptionImporter = capture.importEntries
	insertSubscriptionSetting(t, raw, settingProxySubscriptionURL, upstream.URL+"/feed?token=supersecret")
	return s, capture, upstream, &hits
}

func insertSubscriptionSetting(t *testing.T, raw *sql.DB, key, value string) {
	t.Helper()
	if _, err := raw.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)
ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value); err != nil {
		t.Fatal(err)
	}
}

func TestProxySubscriptionImportEndpoint(t *testing.T) {
	s, capture, upstream, _ := subscriptionImportTestServer(t, "http://one.example:8080\nvmess://skip\n")
	rec := httptest.NewRecorder()
	s.proxyPoolImportSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/proxy-pool/subscription/import", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	var got proxySubscriptionImportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Added != 1 || got.Existing != 1 || got.Limited != 2 || got.Updated != 3 ||
		got.Disabled != 4 || got.KeptActive != 5 || got.Unsupported != 1 || len(capture.batch) != 1 {
		t.Fatalf("result = %+v, batch = %+v", got, capture.batch)
	}
	if capture.batch[0].Label != "Subscription 1" || strings.Contains(capture.batch[0].Label, upstream.URL) {
		t.Fatalf("imported label = %q", capture.batch[0].Label)
	}
	if strings.Contains(rec.Body.String(), "supersecret") {
		t.Fatal("the response leaked the subscription URL")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	status := loadProxySubscriptionStatus(s.m.pg)
	if status == nil || !status.OK || status.Trigger != "manual" || status.Result == nil ||
		status.Result.Added != 1 || status.Result.Disabled != 4 || status.LastSuccessAt == nil {
		t.Fatalf("refresh status = %+v", status)
	}
}

func TestProxySubscriptionImportEndpointErrors(t *testing.T) {
	t.Run("missing URL", func(t *testing.T) {
		s, _ := settingsTestServer(t)
		rec := httptest.NewRecorder()
		s.proxyPoolImportSubscription(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("private URL", func(t *testing.T) {
		s, raw := settingsTestServer(t)
		called := false
		s.proxySubscriptionImporter = func([]db.ProxyPoolImportEntry) (db.ProxyPoolImportStats, error) {
			called = true
			return db.ProxyPoolImportStats{}, nil
		}
		insertSubscriptionSetting(t, raw, settingProxySubscriptionURL, "http://127.0.0.1:9/feed")
		rec := httptest.NewRecorder()
		s.proxyPoolImportSubscription(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		if rec.Code != http.StatusUnprocessableEntity || called {
			t.Fatalf("status = %d, importer called = %v, body=%s", rec.Code, called, rec.Body.String())
		}
	})
	t.Run("busy", func(t *testing.T) {
		s, _ := settingsTestServer(t)
		s.proxySubscriptionImportMu.Lock()
		rec := httptest.NewRecorder()
		s.proxyPoolImportSubscription(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		s.proxySubscriptionImportMu.Unlock()
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
		}
	})
}

func TestProxySubscriptionNoSupportedEntriesIsRefused(t *testing.T) {
	s, capture, _, _ := subscriptionImportTestServer(t, "vmess://unsupported\n")
	rec := httptest.NewRecorder()
	s.proxyPoolImportSubscription(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusUnprocessableEntity || capture.calls != 0 {
		t.Fatalf("status = %d, importer calls = %d, body=%s", rec.Code, capture.calls, rec.Body.String())
	}
	status := loadProxySubscriptionStatus(s.m.pg)
	if status == nil || status.OK || !strings.Contains(status.Error, "no supported") || status.Trigger != "manual" {
		t.Fatalf("refresh status = %+v", status)
	}
}

func TestProxySubscriptionRefreshFailureKeepsLastSuccess(t *testing.T) {
	s, raw := settingsTestServer(t)
	s.allowLoopbackModels = true
	s.proxySubscriptionImporter = func(entries []db.ProxyPoolImportEntry) (db.ProxyPoolImportStats, error) {
		return db.ProxyPoolImportStats{Added: len(entries)}, nil
	}
	var fail atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, "http://feed-proxy.example:3128\n")
	}))
	defer upstream.Close()
	insertSubscriptionSetting(t, raw, settingProxySubscriptionURL, upstream.URL+"/feed")

	call := func() int {
		rec := httptest.NewRecorder()
		s.proxyPoolImportSubscription(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		return rec.Code
	}
	if code := call(); code != http.StatusOK {
		t.Fatalf("first refresh status = %d", code)
	}
	first := loadProxySubscriptionStatus(s.m.pg)
	if first == nil || !first.OK || first.LastSuccessAt == nil {
		t.Fatalf("first status = %+v", first)
	}
	lastSuccess := *first.LastSuccessAt
	fail.Store(true)
	if code := call(); code != http.StatusBadGateway {
		t.Fatalf("failed refresh status = %d", code)
	}
	failed := loadProxySubscriptionStatus(s.m.pg)
	if failed == nil || failed.OK || failed.Error != "the subscription URL returned HTTP 500" ||
		failed.LastSuccessAt == nil || !failed.LastSuccessAt.Equal(lastSuccess) {
		t.Fatalf("failed status = %+v, previous success = %v", failed, lastSuccess)
	}
}

func TestProxySubscriptionURLChangeDiscardsImport(t *testing.T) {
	s, raw := settingsTestServer(t)
	s.allowLoopbackModels = true
	called := false
	s.proxySubscriptionImporter = func([]db.ProxyPoolImportEntry) (db.ProxyPoolImportStats, error) {
		called = true
		return db.ProxyPoolImportStats{Added: 1}, nil
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := raw.Exec(`UPDATE settings SET value=? WHERE key=?`, "http://changed.example/feed", settingProxySubscriptionURL); err != nil {
			t.Errorf("replace subscription URL during fetch: %v", err)
		}
		_, _ = io.WriteString(w, "http://feed-proxy.example:3128\n")
	}))
	defer upstream.Close()
	insertSubscriptionSetting(t, raw, settingProxySubscriptionURL, upstream.URL+"/feed")
	rec := httptest.NewRecorder()
	s.proxyPoolImportSubscription(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusConflict || called {
		t.Fatalf("status = %d, importer called = %v, body=%s", rec.Code, called, rec.Body.String())
	}
}

func TestProxySubscriptionAutoRefreshDisabledDuringFetchDiscardsImport(t *testing.T) {
	s, raw := settingsTestServer(t)
	s.allowLoopbackModels = true
	called := false
	s.proxySubscriptionImporter = func([]db.ProxyPoolImportEntry) (db.ProxyPoolImportStats, error) {
		called = true
		return db.ProxyPoolImportStats{Added: 1}, nil
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := raw.Exec(`UPDATE settings SET value='false' WHERE key=?`, settingProxySubscriptionAutoRefresh); err != nil {
			t.Errorf("disable auto refresh during fetch: %v", err)
		}
		_, _ = io.WriteString(w, "http://feed-proxy.example:3128\n")
	}))
	defer upstream.Close()
	insertSubscriptionSetting(t, raw, settingProxySubscriptionURL, upstream.URL+"/feed")
	insertSubscriptionSetting(t, raw, settingProxySubscriptionAutoRefresh, "true")
	s.autoRefreshProxySubscription(context.Background())
	if called {
		t.Fatal("auto refresh disabled during the fetch still imported entries")
	}
}

func TestProxySubscriptionAutoRefreshIsOffByDefault(t *testing.T) {
	s, capture, _, hits := subscriptionImportTestServer(t, "http://one.example:8080\n")
	// The URL is saved, but auto refresh is unset (off).
	s.autoRefreshProxySubscription(context.Background())
	if hits.Load() != 0 || capture.calls != 0 {
		t.Fatalf("disabled auto refresh fetched: hits=%d imports=%d", hits.Load(), capture.calls)
	}
	s.m.pg.SetBool(settingProxySubscriptionAutoRefresh, true)
	s.autoRefreshProxySubscription(context.Background())
	if hits.Load() != 1 || capture.calls != 1 {
		t.Fatalf("enabled auto refresh: hits=%d imports=%d", hits.Load(), capture.calls)
	}
	if status := loadProxySubscriptionStatus(s.m.pg); status == nil || !status.OK || status.Trigger != "automatic" {
		t.Fatalf("automatic refresh status = %+v", status)
	}
}

func TestProxySubscriptionSettingsAreMaskedAndValidated(t *testing.T) {
	s, raw := settingsTestServer(t)
	const secretURL = "http://127.0.0.1:9/feed?token=supersecret"
	if _, err := raw.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)`, settingProxySubscriptionURL, secretURL); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO settings(key, value) VALUES(?, 'true')`, settingProxySubscriptionAutoRefresh); err != nil {
		t.Fatal(err)
	}
	payload := s.settingsPayloadContext(context.Background())
	if payload["proxy_subscription_url_set"] != true || payload["proxy_subscription_auto_refresh"] != true ||
		payload["proxy_subscription_url"] != maskedSecret(secretURL) {
		t.Fatalf("settings payload = %#v", payload)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "supersecret") {
		t.Fatal("GET settings leaked the subscription URL")
	}

	for _, bad := range []string{
		`{"proxy_subscription_url":"ftp://example.test/feed"}`,
		`{"proxy_subscription_url":"https://example.test/feed#fragment"}`,
	} {
		rec := httptest.NewRecorder()
		s.putSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(bad)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("PUT %s: status = %d %s", bad, rec.Code, rec.Body.String())
		}
	}
}
