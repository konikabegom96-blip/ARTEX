package server

import (
	"errors"
	"testing"
)

// ActivateProxyPoolEntryIfUnchanged must refuse a stale expected id or route
// generation and leave both the active row and the global proxy untouched.
// The generation catches a manual re-apply of the same active id.
func TestActivateProxyPoolEntryIfUnchanged(t *testing.T) {
	s, _, _ := trafficEvidenceServer(t)
	pg := s.m.PG()
	clean := func() {
		if _, err := pg.Exec(`DELETE FROM proxy_pool WHERE label LIKE 't-ppfail-%'`); err != nil {
			t.Errorf("clean proxy pool: %v", err)
		}
	}
	clean()
	t.Cleanup(func() {
		if err := s.m.SetGlobalProxy(""); err != nil {
			t.Errorf("clear the global proxy: %v", err)
		}
		clean()
	})
	a, err := pg.CreateProxyPoolEntry("t-ppfail-a", "http://ppfail-a.example:3128", true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := pg.CreateProxyPoolEntry("t-ppfail-b", "http://ppfail-b.example:3128", true)
	if err != nil {
		t.Fatal(err)
	}
	c, err := pg.CreateProxyPoolEntry("t-ppfail-c", "http://ppfail-c.example:3128", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.m.ActivateProxyPoolEntry(a.ID); err != nil {
		t.Fatalf("activate a: %v", err)
	}
	activeA, generationA, err := s.m.proxyFailoverSnapshot()
	if err != nil || activeA == nil || activeA.ID != a.ID {
		t.Fatalf("snapshot of a = %+v, %d, %v", activeA, generationA, err)
	}

	if _, _, err := s.m.ActivateProxyPoolEntryIfUnchanged(b.ID, 424242, generationA); !errors.Is(err, errProxyPoolActiveChanged) {
		t.Fatalf("conditional activation with a stale active id = %v, want active-changed", err)
	}
	if active, _ := pg.ActiveProxyPoolEntry(); active == nil || active.ID != a.ID {
		t.Fatal("a stale conditional activation changed the active entry")
	}
	if got := s.m.GlobalProxy(); got != a.Address {
		t.Fatal("a stale conditional activation changed the global proxy")
	}

	if got, applied, err := s.m.ActivateProxyPoolEntryIfUnchanged(b.ID, activeA.ID, generationA); err != nil || got.ID != b.ID || !applied.Saved {
		t.Fatalf("conditional activation of b = %+v, %+v, %v", got, applied, err)
	}
	if got := s.m.GlobalProxy(); got != b.Address {
		t.Fatal("conditional activation did not apply the new global proxy")
	}

	// Re-applying the current active entry advances the route generation even
	// though the active id is unchanged. A background takeover started before
	// that re-apply must be refused.
	activeB, generationB, err := s.m.proxyFailoverSnapshot()
	if err != nil || activeB == nil || activeB.ID != b.ID {
		t.Fatalf("snapshot of b = %+v, %d, %v", activeB, generationB, err)
	}
	if _, _, err := s.m.ActivateProxyPoolEntry(b.ID); err != nil {
		t.Fatalf("reapply b: %v", err)
	}
	if generationB == generationA {
		t.Fatal("activating b did not advance the route generation")
	}
	if _, _, err := s.m.ActivateProxyPoolEntryIfUnchanged(c.ID, activeB.ID, generationB); !errors.Is(err, errProxyPoolActiveChanged) {
		t.Fatalf("conditional activation after re-applying the same active id = %v, want route-changed", err)
	}
	if active, _ := pg.ActiveProxyPoolEntry(); active == nil || active.ID != b.ID {
		t.Fatal("a stale conditional activation changed the re-applied active entry")
	}

	// A manual global proxy deactivates the pool. A conditional activation
	// started before that change must not bring c back as the active entry.
	if err := s.m.SetGlobalProxy("http://manual.example:8080"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.m.ActivateProxyPoolEntryIfUnchanged(c.ID, activeB.ID, generationB+1); !errors.Is(err, errProxyPoolActiveChanged) {
		t.Fatalf("conditional activation after a manual route = %v, want active-changed", err)
	}
	if active, _ := pg.ActiveProxyPoolEntry(); active != nil {
		t.Fatal("a conditional activation reactivated the pool after a manual route")
	}
	if got := s.m.GlobalProxy(); got != "http://manual.example:8080" {
		t.Fatal("a conditional activation overwrote the manual global proxy")
	}
}
