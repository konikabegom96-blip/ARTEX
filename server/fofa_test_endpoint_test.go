package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func callFofaTestEndpoint(t *testing.T, s *Server, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/settings/fofa/test", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.testFOFA(rec, req)
	var parsed map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("FOFA test endpoint returned non-JSON (status %d): %s", rec.Code, rec.Body.String())
	}
	return rec.Code, parsed
}

func TestTestFOFAUsesCandidateOrConfiguredCredentials(t *testing.T) {
	cases := []struct {
		name               string
		body               string
		savedEmail         string
		savedKey           string
		wantOK             bool
		wantProbe          bool
		wantConfigured     bool
		wantEmail, wantKey string
		probeErr           error
		wantError          string
	}{
		{
			name: "configured saved pair", body: `{}`, savedEmail: "saved@example.test", savedKey: "saved-key",
			wantOK: true, wantProbe: true, wantConfigured: true,
		},
		{
			name: "configured without a saved pair", body: `{}`,
			wantOK: true, wantProbe: true, wantConfigured: true,
		},
		{
			name: "explicit complete pair", body: `{"fofa_email":"new@example.test","fofa_api_key":"new-key"}`,
			savedEmail: "saved@example.test", savedKey: "saved-key", wantOK: true, wantProbe: true,
			wantEmail: "new@example.test", wantKey: "new-key",
		},
		{
			name: "new key with saved email", body: `{"fofa_api_key":"new-key"}`,
			savedEmail: "saved@example.test", savedKey: "saved-key", wantOK: true, wantProbe: true,
			wantEmail: "saved@example.test", wantKey: "new-key",
		},
		{
			name: "new email with saved key", body: `{"fofa_email":"new@example.test"}`,
			savedEmail: "saved@example.test", savedKey: "saved-key", wantOK: true, wantProbe: true,
			wantEmail: "new@example.test", wantKey: "saved-key",
		},
		{
			name: "email without a saved counterpart", body: `{"fofa_email":"only@example.test"}`,
			wantOK: false, wantError: "tested together",
		},
		{
			name: "probe failure redacts candidate", body: `{"fofa_email":"secret@example.test","fofa_api_key":"secret-key"}`,
			wantOK: false, wantProbe: true, wantEmail: "secret@example.test", wantKey: "secret-key",
			probeErr: errors.New("upstream rejected secret@example.test / secret-key"),
		},
		{
			name: "configured probe failure", body: `{}`,
			savedEmail: "saved@example.test", savedKey: "saved-key", wantOK: false, wantProbe: true, wantConfigured: true,
			probeErr: errors.New("upstream rejected the request"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			var gotEmail, gotKey string
			var gotConfigured bool
			s := &Server{
				m: &Manager{fofaEmail: tc.savedEmail, fofaKey: tc.savedKey},
				fofaProbe: func(_ context.Context, email, key string, configured bool) error {
					called = true
					gotEmail, gotKey, gotConfigured = email, key, configured
					return tc.probeErr
				},
			}
			code, body := callFofaTestEndpoint(t, s, tc.body)
			if code != http.StatusOK {
				t.Fatalf("status=%d, want 200: %v", code, body)
			}
			ok, _ := body["ok"].(bool)
			if ok != tc.wantOK {
				t.Fatalf("ok=%v, want %v: %v", ok, tc.wantOK, body)
			}
			if called != tc.wantProbe {
				t.Fatalf("probe called=%v, want %v", called, tc.wantProbe)
			}
			if tc.wantProbe {
				if gotConfigured != tc.wantConfigured {
					t.Fatalf("configured=%v, want %v", gotConfigured, tc.wantConfigured)
				}
				if !tc.wantConfigured && (gotEmail != tc.wantEmail || gotKey != tc.wantKey) {
					t.Fatalf("probe credentials = %q / %q, want %q / %q", gotEmail, gotKey, tc.wantEmail, tc.wantKey)
				}
			}
			message, _ := body["error"].(string)
			if tc.wantError != "" && !strings.Contains(message, tc.wantError) {
				t.Fatalf("error=%q, want it to contain %q", message, tc.wantError)
			}
			if tc.probeErr != nil {
				if strings.Contains(message, "secret@example.test") || strings.Contains(message, "secret-key") {
					t.Fatalf("probe error leaked candidate credentials: %q", message)
				}
				if !strings.Contains(message, "upstream rejected") {
					t.Fatalf("probe error was not returned: %q", message)
				}
			}
			if email, key := s.m.FOFAStored(); email != tc.savedEmail || key != tc.savedKey {
				t.Fatalf("test changed saved credentials to %q / %q", email, key)
			}
		})
	}
}

func TestTestFOFARejectsInvalidRequests(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: "{"},
		{name: "NUL in email", body: `{"fofa_email":"analyst\u0000@example.test"}`},
		{name: "NUL in key", body: `{"fofa_api_key":"key\u0000"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Server{m: &Manager{}}
			code, body := callFofaTestEndpoint(t, s, tc.body)
			if code != http.StatusBadRequest {
				t.Fatalf("status=%d, want 400: %v", code, body)
			}
		})
	}
}
