package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Autumn-27/artex/agent"
)

const fofaProbeTimeout = 30 * time.Second

func (s *Server) fofaTestProbe() func(context.Context, string, string, bool) error {
	if s.fofaProbe != nil {
		return s.fofaProbe
	}
	return func(ctx context.Context, email, key string, configured bool) error {
		if configured {
			return agent.CheckConfiguredFOFACredentials(ctx)
		}
		return agent.CheckFOFACredentials(ctx, email, key)
	}
}

// testFOFA verifies candidate credentials without saving them. An omitted or
// empty candidate probes the pair the built-in tools currently use. An explicit
// candidate may supply one half when the saved pair provides the other, but it
// never falls back to an environment half, so the test never mixes sources.
func (s *Server) testFOFA(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		FofaEmail  *string `json:"fofa_email"`
		FofaAPIKey *string `json:"fofa_api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid FOFA test request")
		return
	}
	for _, field := range []struct {
		name  string
		value *string
	}{
		{"fofa_email", req.FofaEmail},
		{"fofa_api_key", req.FofaAPIKey},
	} {
		if field.value != nil && strings.ContainsRune(*field.value, 0) {
			writeErr(w, http.StatusBadRequest, field.name+" must not contain a NUL character")
			return
		}
	}

	hasEmail := req.FofaEmail != nil && strings.TrimSpace(*req.FofaEmail) != ""
	hasKey := req.FofaAPIKey != nil && strings.TrimSpace(*req.FofaAPIKey) != ""
	explicit := hasEmail || hasKey
	var email, key string
	if explicit {
		email, key = s.m.FOFAStored()
		if req.FofaEmail != nil {
			email = strings.TrimSpace(*req.FofaEmail)
		}
		if req.FofaAPIKey != nil {
			key = strings.TrimSpace(*req.FofaAPIKey)
		}
		if (email == "") != (key == "") {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":    false,
				"error": "FOFA email and API key must be tested together",
			})
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), fofaProbeTimeout)
	defer cancel()
	var err error
	if explicit {
		err = s.fofaTestProbe()(ctx, email, key, false)
	} else {
		err = s.fofaTestProbe()(ctx, "", "", true)
	}
	if err != nil {
		message := err.Error()
		if explicit {
			// The agent already sanitizes its own errors. Redact the candidate
			// again so a test seam or future error wrapper cannot echo it.
			for _, secret := range []string{email, key} {
				if secret != "" {
					message = strings.ReplaceAll(message, secret, "[redacted]")
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": message})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
