//go:build !linux

package server

// readHostResources is Linux-only for now: other platforms still get Go
// runtime figures from the endpoint, and the UI states that host metrics are
// unavailable instead of guessing from platform-specific commands.
func readHostResources() hostResourceSnapshot {
	return hostResourceSnapshot{}
}
