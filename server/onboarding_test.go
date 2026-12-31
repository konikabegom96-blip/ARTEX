package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Autumn-27/artex/sandbox"
	"github.com/Autumn-27/artex/server/perm"
)

func decodeOnboarding(t *testing.T, s *Server) onboardingStatusResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	s.onboarding(rec, httptest.NewRequest(http.MethodGet, "/api/onboarding", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out onboardingStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOnboardingReadinessReportsBlockedEnvironment(t *testing.T) {
	s := &Server{
		sandboxMode: sandbox.ModeRequired,
		isolation:   IsolationStatus{Mode: IsolationDegraded, Reason: "platform unsupported"},
	}
	out := decodeOnboarding(t, s)
	if out.Ready || out.LLMConfigured || out.Sandbox.Ready || !out.Sandbox.Required ||
		out.Sandbox.Mode != sandbox.ModeRequired || out.Sandbox.Reason != "runner_unavailable" {
		t.Fatalf("unexpected blocked readiness: %+v", out)
	}
	if out.Isolation.Mode != IsolationDegraded || out.Isolation.Reason != "platform unsupported" {
		t.Fatalf("isolation not propagated: %+v", out.Isolation)
	}
}

func TestOnboardingReadinessReportsHealthyRunnerAndLLM(t *testing.T) {
	oldVersion := BuildVersion
	BuildVersion = "test-version"
	t.Cleanup(func() { BuildVersion = oldVersion })

	s := &Server{
		sandboxMode: sandbox.ModeRequired,
		sandboxClient: &stubSandboxClient{health: sandbox.HealthResponse{
			OK: true, Docker: true, Version: "runner-1.2.3", Workers: 4,
		}},
		engine:    &Engine{readiness: func() bool { return true }},
		isolation: IsolationStatus{Mode: IsolationIsolated},
	}
	out := decodeOnboarding(t, s)
	if !out.Ready || !out.LLMConfigured || !out.Sandbox.Ready || !out.Sandbox.Required ||
		out.Sandbox.Version != "runner-1.2.3" || out.Sandbox.Workers != 4 ||
		out.Version != "test-version" || out.Isolation.Mode != IsolationIsolated {
		t.Fatalf("unexpected healthy readiness: %+v", out)
	}
}

func TestOnboardingReadinessReportsDockerFailure(t *testing.T) {
	s := &Server{
		sandboxMode: sandbox.ModeRequired,
		sandboxClient: &stubSandboxClient{health: sandbox.HealthResponse{
			OK: true, Docker: false,
		}},
		engine: &Engine{readiness: func() bool { return true }},
	}
	out := decodeOnboarding(t, s)
	if out.Ready || !out.LLMConfigured || out.Sandbox.Ready || out.Sandbox.Reason != "docker_unavailable" {
		t.Fatalf("unexpected Docker failure readiness: %+v", out)
	}
}

func TestOnboardingReadinessTimesOutWithoutBlocking(t *testing.T) {
	s := &Server{
		sandboxMode: sandbox.ModeRequired,
		sandboxClient: &stubSandboxClient{
			healthEr: context.DeadlineExceeded,
		},
	}
	out := decodeOnboarding(t, s)
	if out.Sandbox.Ready || out.Sandbox.Reason != "health_timeout" {
		t.Fatalf("unexpected timeout readiness: %+v", out)
	}
}

func TestOnboardingRouteRequiresAuthenticatedSession(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	mux := s.apiRoutes()
	if got := mux.perms["GET /api/onboarding"]; got != perm.Authenticated {
		t.Fatalf("permission=%v, want Authenticated", got)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/onboarding", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d body=%s, want 401", rec.Code, rec.Body.String())
	}
}
