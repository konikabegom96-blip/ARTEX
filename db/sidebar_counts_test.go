package db

import "testing"

func TestSidebarCountsQuery(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()
	counts, err := d.SidebarCounts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if counts.RunningTasks < 0 || counts.QueuedTasks < 0 || counts.PausedTasks < 0 {
		t.Fatalf("negative sidebar counts: %+v", counts)
	}
}
