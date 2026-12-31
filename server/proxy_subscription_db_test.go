package server

import (
	"errors"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestSyncSubscriptionProxyPool(t *testing.T) {
	s, _, _ := trafficEvidenceServer(t)
	pg := s.m.PG()
	clean := func() {
		if _, err := pg.Exec(`DELETE FROM proxy_pool WHERE label LIKE 't-ppsub-%'`); err != nil {
			t.Errorf("clean subscription proxy entries: %v", err)
		}
	}
	clean()
	t.Cleanup(func() {
		if err := s.m.SetGlobalProxy(""); err != nil {
			t.Errorf("clear the global proxy: %v", err)
		}
		clean()
	})

	manual, err := pg.CreateProxyPoolEntry("t-ppsub-manual", "http://ppsub-manual.example:3128", true)
	if err != nil {
		t.Fatal(err)
	}
	find := func(label string) db.ProxyPoolEntry {
		t.Helper()
		list, err := pg.ListProxyPool()
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range list {
			if entry.Label == label {
				return entry
			}
		}
		t.Fatalf("proxy entry %q not found", label)
		return db.ProxyPoolEntry{}
	}
	entries := []db.ProxyPoolImportEntry{
		{Label: "t-ppsub-a", Address: "http://u:pass@ppsub-a.example:3128"},
		{Label: "t-ppsub-b", Address: "socks5://ppsub-b.example"},
		{Label: "t-ppsub-manual", Address: "http://ppsub-manual.example:3128"},
	}
	stats, err := pg.SyncSubscriptionProxyPool(entries)
	if err != nil || stats.Added != 2 || stats.Existing != 1 || stats.Updated != 0 || stats.Disabled != 0 {
		t.Fatalf("first sync = %+v, %v", stats, err)
	}
	a, b := find("t-ppsub-a"), find("t-ppsub-b")
	if !a.SubscriptionManaged || !b.SubscriptionManaged || find("t-ppsub-manual").SubscriptionManaged {
		t.Fatalf("managed flags = a:%t b:%t manual:%t", a.SubscriptionManaged, b.SubscriptionManaged, find("t-ppsub-manual").SubscriptionManaged)
	}

	// The active subscription entry is missing from the next feed: it stays
	// active (the database forbids active+disabled) and is counted.
	if _, _, err := s.m.ActivateProxyPoolEntry(b.ID); err != nil {
		t.Fatalf("activate b: %v", err)
	}
	second := []db.ProxyPoolImportEntry{
		{Label: "t-ppsub-a-renamed", Address: "http://u:pass@ppsub-a.example:3128"},
		{Label: "t-ppsub-manual", Address: "http://ppsub-manual.example:3128"},
	}
	stats, err = pg.SyncSubscriptionProxyPool(second)
	if err != nil || stats.Added != 0 || stats.Existing != 2 || stats.Updated != 1 || stats.KeptActive != 1 || stats.Disabled != 0 {
		t.Fatalf("second sync = %+v, %v", stats, err)
	}
	if rename := find("t-ppsub-a-renamed"); rename.ID != a.ID || find("t-ppsub-manual").Label != "t-ppsub-manual" {
		t.Fatalf("managed rename or manual row changed unexpectedly")
	}
	if active, _ := pg.ActiveProxyPoolEntry(); active == nil || active.ID != b.ID {
		t.Fatal("removed active subscription entry did not stay active")
	}

	// Once the pool is switched away, the next sync disables the stale row.
	if err := s.m.SetGlobalProxy(""); err != nil {
		t.Fatal(err)
	}
	stats, err = pg.SyncSubscriptionProxyPool(second)
	if err != nil || stats.Disabled != 1 || stats.KeptActive != 0 {
		t.Fatalf("third sync = %+v, %v", stats, err)
	}
	if stale := find("t-ppsub-b"); stale.Enabled || stale.Active || !stale.SubscriptionManaged {
		t.Fatalf("stale entry = %+v, want disabled and managed", stale)
	}

	// An empty feed is refused and leaves managed rows untouched.
	if _, err := pg.SyncSubscriptionProxyPool(nil); !errors.Is(err, db.ErrProxyPoolEmptyImport) {
		t.Fatalf("empty sync error = %v", err)
	}
	if find("t-ppsub-a-renamed").Enabled != true {
		t.Fatal("empty sync disabled an existing managed entry")
	}

	// A manual label edit detaches the row from subscription management.
	label := "t-ppsub-detached"
	if _, err := pg.UpdateProxyPoolEntry(a.ID, db.ProxyPoolEdit{Label: &label}); err != nil {
		t.Fatal(err)
	}
	if detached := find(label); detached.SubscriptionManaged {
		t.Fatal("manual label edit did not detach the subscription row")
	}
	stats, err = pg.SyncSubscriptionProxyPool([]db.ProxyPoolImportEntry{
		{Label: "t-ppsub-manual", Address: "http://ppsub-manual.example:3128"},
	})
	if err != nil || stats.Disabled != 0 {
		t.Fatalf("sync after detach = %+v, %v", stats, err)
	}
	if detached := find(label); !detached.Enabled {
		t.Fatal("sync disabled a detached manual row")
	}

	// Validation happens before the table is touched.
	if _, err := pg.SyncSubscriptionProxyPool([]db.ProxyPoolImportEntry{
		{Label: "t-ppsub-invalid", Address: "ftp://ppsub-invalid.example:21"},
	}); !errors.Is(err, db.ErrProxyPoolInvalid) {
		t.Fatalf("invalid import error = %v", err)
	}
	_ = manual
}
