package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Autumn-27/artex/db"
)

type fakeSidebarCountSource struct {
	counts    db.SidebarCounts
	approvals int64
}

func (f fakeSidebarCountSource) SidebarCounts(context.Context) (db.SidebarCounts, error) {
	return f.counts, nil
}

func (f fakeSidebarCountSource) CountPendingIntercepts(context.Context) (int64, error) {
	return f.approvals, nil
}

func TestSidebarStatusAPI(t *testing.T) {
	s := &Server{sidebarStatusOverride: fakeSidebarCountSource{
		counts:    db.SidebarCounts{RunningTasks: 3, QueuedTasks: 2, PausedTasks: 1},
		approvals: 4,
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/sidebar-status", nil)
	rec := httptest.NewRecorder()
	s.sidebarStatus(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Running   *int64 `json:"running_tasks"`
		Queued    *int64 `json:"queued_tasks"`
		Paused    *int64 `json:"paused_tasks"`
		Approvals *int64 `json:"pending_approvals"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Running == nil || *body.Running != 3 || body.Queued == nil || *body.Queued != 2 ||
		body.Paused == nil || *body.Paused != 1 || body.Approvals == nil || *body.Approvals != 4 {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	if rec.Body.Len() > 160 {
		t.Fatalf("sidebar status response is unexpectedly large: %d bytes", rec.Body.Len())
	}
}

func TestSidebarStatusWithoutDatabase(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.sidebarStatus(rec, httptest.NewRequest(http.MethodGet, "/api/sidebar-status", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want 503", rec.Code)
	}
}

func TestSidebarAndResourceRoutesRegistered(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	mux := s.apiRoutes()
	for _, pattern := range []string{"GET /api/sidebar-status", "GET /api/system-resources"} {
		if _, ok := mux.perms[pattern]; !ok {
			t.Errorf("route %q is not registered with a permission", pattern)
		}
	}
}
