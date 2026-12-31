package db

import "context"

// SidebarCounts holds the small set of task counters the persistent sidebar
// needs. They are cheap aggregate queries, not a task list.
type SidebarCounts struct {
	RunningTasks int64 `json:"running_tasks"`
	QueuedTasks  int64 `json:"queued_tasks"`
	PausedTasks  int64 `json:"paused_tasks"`
}

// SidebarCounts counts live (not deleted) tasks by persisted lifecycle state.
// A task queued or paused is excluded from running even if its persisted
// status column still says running; paused accepts either representation.
func (d *DB) SidebarCounts(ctx context.Context) (SidebarCounts, error) {
	var out SidebarCounts
	err := d.QueryRowContext(ctx, `
SELECT
    count(*) FILTER (WHERE status='running' AND NOT paused AND NOT queued),
    count(*) FILTER (WHERE queued AND status NOT IN ('done','failed','timeout')),
    count(*) FILTER (WHERE NOT queued AND status NOT IN ('done','failed','timeout')
                       AND (paused OR status='paused'))
FROM tasks
WHERE deleted_at IS NULL`).Scan(&out.RunningTasks, &out.QueuedTasks, &out.PausedTasks)
	return out, err
}
