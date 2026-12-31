package server

import (
	"context"
	"net/http"

	"github.com/Autumn-27/artex/db"
)

// sidebarCountSource is the persistence seam for the lightweight sidebar
// status endpoint. Production uses *db.DB; server tests use an in-memory fake.
type sidebarCountSource interface {
	SidebarCounts(ctx context.Context) (db.SidebarCounts, error)
	CountPendingIntercepts(ctx context.Context) (int64, error)
}

func (s *Server) sidebarStatusSource() sidebarCountSource {
	if s.sidebarStatusOverride != nil {
		return s.sidebarStatusOverride
	}
	if s.m != nil && s.m.pg != nil {
		return s.m.pg
	}
	return nil
}

// sidebarStatus answers the badge counters for the navigation rail in one tiny
// response, so polling the sidebar does not fetch whole task or approval lists.
func (s *Server) sidebarStatus(w http.ResponseWriter, r *http.Request) {
	source := s.sidebarStatusSource()
	if source == nil {
		writeErr(w, http.StatusServiceUnavailable, "sidebar status data source is not connected")
		return
	}
	counts, err := source.SidebarCounts(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to load task counts")
		return
	}
	pending, err := source.CountPendingIntercepts(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to load pending approvals")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"running_tasks":     counts.RunningTasks,
		"queued_tasks":      counts.QueuedTasks,
		"paused_tasks":      counts.PausedTasks,
		"pending_approvals": pending,
	})
}
