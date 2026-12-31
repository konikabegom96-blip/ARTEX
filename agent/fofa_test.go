package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	actool "github.com/Autumn-27/norma/tool"
)

func fofaTestToolSet(t *testing.T, handler http.HandlerFunc, key string) (*ToolSet, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	ts := NewToolSet(nil, "worker")
	ts.fofa = &fofaClient{
		searchURL:  srv.URL + "/search",
		accountURL: srv.URL + "/account",
		http:       srv.Client(),
		creds:      func() fofaCredentials { return fofaCredentials{Email: "analyst@example.test", Key: key} },
		pacer:      &fofaPacer{},
	}
	t.Cleanup(srv.Close)
	return ts, srv
}

func TestFOFASearchTool(t *testing.T) {
	const key = "fofa-secret-key-0123456789"
	ts, _ := fofaTestToolSet(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("email") != "analyst@example.test" || q.Get("key") != key {
			t.Errorf("missing credentials in upstream request")
		}
		raw, _ := base64.StdEncoding.DecodeString(q.Get("qbase64"))
		if string(raw) != `app="nginx" && country="CN"` {
			t.Errorf("qbase64=%q", raw)
		}
		if q.Get("size") != "2" || q.Get("page") != "1" || q.Get("fields") != "host,port" {
			t.Errorf("query parameters: %v", q)
		}
		_, _ = w.Write([]byte(`{"error":false,"size":2,"consumed_fpoint":1,"results":[["https://a.example:443","443"],["https://b.example:8443","8443"]]}`))
	}, key)

	res, err := ts.fofaSearch().Call(t.Context(), json.RawMessage(`{"query":"app=\"nginx\" && country=\"CN\"","size":2,"fields":"host,port"}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Flatten()
	for _, want := range []string{"https://a.example:443", "https://b.example:8443", "fofa_search", "third-party intelligence"} {
		if !strings.Contains(text, want) {
			t.Errorf("result missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, key) {
		t.Fatalf("API key leaked into tool output")
	}
}

func TestFOFAAccountToolAndAPIErrorRedaction(t *testing.T) {
	const key = "fofa-secret-key-0123456789"
	ts, _ := fofaTestToolSet(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"error":false,"email":"analyst@example.test","username":"analyst","fofa_point":12,"remain_free_point":9,"vip_level":1,"isvip":true,"not_needed":"x"}`))
	}, key)
	res, err := ts.fofaAccount().Call(t.Context(), json.RawMessage(`{}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Flatten()
	for _, want := range []string{"analyst@example.test", "fofa_point", "remain_free_point"} {
		if !strings.Contains(text, want) {
			t.Errorf("account result missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "not_needed") || strings.Contains(text, key) {
		t.Fatalf("account result included unexpected or secret data: %s", text)
	}

	bad, _ := fofaTestToolSet(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":true,"errmsg":"[-700] invalid key ` + key + `"}`))
	}, key)
	res, err = bad.fofaSearch().Call(t.Context(), json.RawMessage(`{"query":"app=\"nginx\""}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	text = res.Flatten()
	if strings.Contains(text, key) {
		t.Fatalf("API key leaked through an upstream error: %s", text)
	}
	if !strings.Contains(text, "[redacted]") {
		t.Fatalf("expected upstream error to be redacted: %s", text)
	}
}

func TestFOFANotConfigured(t *testing.T) {
	var calls atomic.Int32
	ts, _ := fofaTestToolSet(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"error":false,"results":[]}`))
	}, "unused")
	ts.fofa.creds = func() fofaCredentials { return fofaCredentials{} }
	res, err := ts.fofaSearch().Call(t.Context(), json.RawMessage(`{"query":"app=\"nginx\""}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Flatten()
	if !res.IsError || !strings.Contains(text, "FOFA_EMAIL") || !strings.Contains(text, "FOFA_KEY") {
		t.Fatalf("expected a clear configuration error, got: %s", text)
	}
	if calls.Load() != 0 {
		t.Fatalf("not-configured call still reached upstream %d times", calls.Load())
	}
}

func TestFOFARequestErrorStripsURL(t *testing.T) {
	const key = "fofa-secret-key-0123456789"
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	ts := NewToolSet(nil, "worker")
	ts.fofa = &fofaClient{
		searchURL: url + "/search",
		http:      &http.Client{Timeout: 2 * time.Second},
		creds:     func() fofaCredentials { return fofaCredentials{Email: "analyst@example.test", Key: key} },
		pacer:     &fofaPacer{},
	}
	res, err := ts.fofaSearch().Call(t.Context(), json.RawMessage(`{"query":"app=\"nginx\""}`), &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Flatten()
	if strings.Contains(text, key) || strings.Contains(text, "key=") || strings.Contains(text, "email=") {
		t.Fatalf("network error leaked the request URL or credentials: %s", text)
	}
	if !strings.Contains(text, "FOFA request failed") {
		t.Fatalf("unexpected network error text: %s", text)
	}
}

func TestFOFAPacingSerialisesCalls(t *testing.T) {
	p := &fofaPacer{interval: time.Hour}
	ctx := t.Context()
	start := time.Now()
	if err := p.wait(ctx); err != nil {
		t.Fatal(err)
	}
	// The first call has no predecessor and returns immediately. A second call
	// must wait for the interval; cancel it so the test stays fast.
	cctx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if err := p.wait(cctx); err == nil {
		t.Fatal("second paced call returned without waiting")
	}
	if time.Since(start) > time.Second {
		t.Fatal("pacer did not respect cancellation promptly")
	}
}

func TestFOFAToolsAreBound(t *testing.T) {
	seeds := BuiltinToolSeeds()
	found := map[string]bool{}
	for _, s := range seeds {
		found[s.Key] = true
	}
	for _, key := range []string{"fofa_search", "fofa_account", "poc_search", "poc_get"} {
		if !found[key] {
			t.Errorf("%s missing from builtin tool seeds", key)
		}
	}
}

func TestFOFACredentialsProviderAndEnvFallback(t *testing.T) {
	previous := SetFOFACredentialsProvider(nil)
	t.Cleanup(func() { SetFOFACredentialsProvider(previous) })
	t.Setenv("FOFA_EMAIL", "env@example.test")
	t.Setenv("FOFA_KEY", "env-secret")
	client := newFOFAClient()

	got := client.credentials()
	if got.Email != "env@example.test" || got.Key != "env-secret" {
		t.Fatalf("env fallback credentials = %+v", got)
	}
	if !FOFAEnvConfigured() {
		t.Fatal("complete environment credentials were reported as missing")
	}

	SetFOFACredentialsProvider(func() (string, string) { return " saved@example.test ", " saved-secret " })
	got = client.credentials()
	if got.Email != "saved@example.test" || got.Key != "saved-secret" {
		t.Fatalf("saved credentials were not preferred: %+v", got)
	}

	SetFOFACredentialsProvider(func() (string, string) { return "", "" })
	got = client.credentials()
	if got.Email != "env@example.test" || got.Key != "env-secret" {
		t.Fatalf("empty saved credentials did not fall back to env: %+v", got)
	}

	SetFOFACredentialsProvider(func() (string, string) { return "only@example.test", "" })
	got = client.credentials()
	if got.Email != "only@example.test" || got.Key != "" {
		t.Fatalf("partial saved credentials were mixed with env: %+v", got)
	}

	SetFOFACredentialsProvider(nil)
	t.Setenv("FOFA_KEY", "")
	if FOFAEnvConfigured() {
		t.Fatal("incomplete environment credentials were reported as configured")
	}
}

func TestCheckFOFACredentialsWithTestServer(t *testing.T) {
	const key = "probe-secret-key-0123456789"
	var gotEmail, gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account" {
			http.NotFound(w, r)
			return
		}
		gotEmail = r.URL.Query().Get("email")
		gotKey = r.URL.Query().Get("key")
		_, _ = w.Write([]byte(`{"error":false,"email":"probe@example.test","fofa_point":3}`))
	}))
	t.Cleanup(srv.Close)
	client := &fofaClient{
		accountURL: srv.URL + "/account",
		http:       srv.Client(),
		pacer:      &fofaPacer{},
	}
	if err := checkFOFACredentialsWithClient(t.Context(), client, " probe@example.test ", key); err != nil {
		t.Fatal(err)
	}
	if gotEmail != "probe@example.test" || gotKey != key {
		t.Fatalf("probe sent email=%q key=%q", gotEmail, gotKey)
	}
	if err := checkFOFACredentialsWithClient(t.Context(), client, "probe@example.test", " "); err == nil {
		t.Fatal("empty API key was accepted by the probe")
	}
}
