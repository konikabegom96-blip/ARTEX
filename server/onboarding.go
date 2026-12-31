package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Autumn-27/artex/sandbox"
)

// onboardingSandboxStatus is a sanitized, bounded view of the runner probe.
// It never contains the runner URL, token, or raw transport errors.
type onboardingSandboxStatus struct {
	Mode     string `json:"mode"`
	Required bool   `json:"required"`
	Ready    bool   `json:"ready"`
	Reason   string `json:"reason,omitempty"`
	Version  string `json:"version,omitempty"`
	Workers  int    `json:"workers,omitempty"`
}

type onboardingStatusResponse struct {
	Version       string                  `json:"version"`
	Ready         bool                    `json:"ready"`
	LLMConfigured bool                    `json:"llm_configured"`
	Sandbox       onboardingSandboxStatus `json:"sandbox"`
	Isolation     IsolationStatus         `json:"isolation"`
}

func onboardingSandboxFailure(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "health_timeout"
	case errors.Is(err, sandbox.ErrRunnerUnavailable):
		return "runner_unavailable"
	case errors.Is(err, sandbox.ErrDockerUnavailable):
		return "docker_unavailable"
	default:
		return "health_failed"
	}
}

// GET /api/onboarding — returns live readiness for the operator quick-start
// page. The runner probe is bounded to two seconds and only targets an already
// configured runner; it never changes configuration or starts a task.
func (s *Server) onboarding(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	probe := probeSandbox(ctx, s.sandboxMode, s.sandboxClient)
	sandboxStatus := onboardingSandboxStatus{
		Mode:     s.sandboxMode,
		Required: probe.required,
		Ready:    probe.err == nil,
	}
	if probe.err != nil {
		sandboxStatus.Reason = onboardingSandboxFailure(probe.err)
	} else {
		sandboxStatus.Version = probe.health.Version
		sandboxStatus.Workers = probe.health.Workers
	}
	llmConfigured := s.engine != nil && s.engine.Ready()
	writeJSON(w, http.StatusOK, onboardingStatusResponse{
		Version:       BuildVersion,
		Ready:         llmConfigured && sandboxStatus.Ready && sandboxStatus.Required,
		LLMConfigured: llmConfigured,
		Sandbox:       sandboxStatus,
		Isolation:     s.isolation,
	})
}
