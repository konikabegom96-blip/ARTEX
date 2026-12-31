package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func failoverProxy(id int64, enabled, active bool) db.ProxyPoolEntry {
	return db.ProxyPoolEntry{
		ID:      id,
		Label:   "entry",
		Address: "http://user:topsecret@proxy.example:3128",
		Enabled: enabled,
		Active:  active,
	}
}

func failoverIDs(entries []db.ProxyPoolEntry) []int64 {
	ids := make([]int64, len(entries))
	for i, entry := range entries {
		ids[i] = entry.ID
	}
	return ids
}

func TestProxyFailoverCandidates(t *testing.T) {
	entries := []db.ProxyPoolEntry{
		failoverProxy(7, true, false),
		failoverProxy(1, true, false),
		failoverProxy(2, true, true),
		failoverProxy(3, true, false),
		failoverProxy(4, false, false),
		failoverProxy(5, true, false),
		failoverProxy(6, true, false),
		failoverProxy(7, true, false), // duplicate ids cannot be activated twice
	}
	for _, tc := range []struct {
		name     string
		activeID int64
		limit    int
		want     []int64
	}{
		{name: "ordered after the active entry", activeID: 3, limit: 3, want: []int64{5, 6, 7}},
		{name: "wraps to the lowest id", activeID: 7, limit: 3, want: []int64{1, 3, 5}},
		{name: "limit one", activeID: 6, limit: 1, want: []int64{7}},
		{name: "unknown active id starts at the lowest", activeID: 99, limit: 2, want: []int64{1, 3}},
		{name: "zero limit", activeID: 3, limit: 0, want: []int64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := failoverIDs(proxyFailoverCandidates(tc.activeID, entries, tc.limit))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("candidates = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestProxyFailoverTrackerCountsConsecutiveFailures(t *testing.T) {
	var tracker proxyFailoverTracker
	if tracker.observe(1, false) {
		t.Fatal("the first failed check reached the threshold")
	}
	if tracker.observe(1, true) {
		t.Fatal("a healthy check triggered failover")
	}
	if tracker.failures != 0 {
		t.Fatalf("failures after a healthy check = %d, want 0", tracker.failures)
	}
	tracker.observe(1, false)
	if tracker.observe(1, false) != true {
		t.Fatal("the second consecutive failed check did not reach the threshold")
	}
	if tracker.failures != 0 {
		t.Fatalf("failures after triggering = %d, want 0", tracker.failures)
	}
	if tracker.observe(1, false) {
		t.Fatal("a previous trigger was counted toward a new streak")
	}

	// A new active entry starts with an empty streak.
	if tracker.observe(2, false) {
		t.Fatal("the first failure of a new active entry triggered failover")
	}
	if !tracker.observe(2, false) {
		t.Fatal("two failures of a new active entry did not trigger failover")
	}
}

type failoverCheckOutcome struct {
	ok  bool
	err error
}

type failoverFake struct {
	enabled     bool
	active      *db.ProxyPoolEntry
	generation  uint64
	entries     []db.ProxyPoolEntry
	activeErr   error
	listErr     error
	outcomes    map[int64][]failoverCheckOutcome
	activateErr func(candidateID, expectedActiveID int64, expectedGeneration uint64) error
	afterCheck  func(id int64)
	saveState   func(proxyFailoverTracker) error

	enabledCalls int
	activeCalls  int
	listCalls    int
	rebuilds     int
	checkCalls   []int64
	activations  [][3]int64
	savedStates  []proxyFailoverTracker
}

func (f *failoverFake) deps() proxyFailoverDeps {
	return proxyFailoverDeps{
		enabled: func() bool {
			f.enabledCalls++
			return f.enabled
		},
		active: func() (*db.ProxyPoolEntry, uint64, error) {
			f.activeCalls++
			return f.active, f.generation, f.activeErr
		},
		list: func() ([]db.ProxyPoolEntry, error) {
			f.listCalls++
			return f.entries, f.listErr
		},
		check: func(_ context.Context, id int64) (bool, error) {
			f.checkCalls = append(f.checkCalls, id)
			results := f.outcomes[id]
			if len(results) == 0 {
				return false, errors.New("unexpected check")
			}
			result := results[0]
			f.outcomes[id] = results[1:]
			if f.afterCheck != nil {
				f.afterCheck(id)
			}
			return result.ok, result.err
		},
		activate: func(candidateID, expectedActiveID int64, expectedGeneration uint64) error {
			f.activations = append(f.activations, [3]int64{candidateID, expectedActiveID, int64(expectedGeneration)})
			if f.activateErr != nil {
				return f.activateErr(candidateID, expectedActiveID, expectedGeneration)
			}
			return nil
		},
		rebuildAgents: func() string {
			f.rebuilds++
			return applySkipped
		},
		saveState: func(tracker proxyFailoverTracker) error {
			f.savedStates = append(f.savedStates, tracker)
			if f.saveState != nil {
				return f.saveState(tracker)
			}
			return nil
		},
	}
}

func failoverOutcomes(values map[int64][]failoverCheckOutcome) map[int64][]failoverCheckOutcome {
	return values
}

func TestProxyFailoverDisabledDoesNothingAndResetsTracker(t *testing.T) {
	f := &failoverFake{enabled: false}
	tracker := proxyFailoverTracker{activeID: 7, failures: 1}
	(&Server{}).proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if f.enabledCalls != 1 || f.activeCalls != 0 || f.listCalls != 0 || len(f.checkCalls) != 0 {
		t.Fatalf("disabled failover made calls: %+v", f)
	}
	if tracker != (proxyFailoverTracker{}) {
		t.Fatalf("tracker after disabled pass = %+v, want reset", tracker)
	}
}

func TestProxyFailoverHealthyEntryStaysActive(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: true}, {ok: true}},
		}),
	}
	tracker := proxyFailoverTracker{activeID: 1, failures: 1}
	s := &Server{}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.checkCalls, []int64{1, 1}) {
		t.Fatalf("check calls = %v, want the active entry twice", f.checkCalls)
	}
	if f.listCalls != 0 || len(f.activations) != 0 || f.rebuilds != 0 {
		t.Fatalf("healthy checks changed the route: list=%d activations=%v rebuilds=%d", f.listCalls, f.activations, f.rebuilds)
	}
	if tracker.failures != 0 {
		t.Fatalf("tracker failures = %d, want 0", tracker.failures)
	}
}

func TestProxyFailoverRotatesAfterTwoFailures(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled:    true,
		active:     &active,
		generation: 77,
		entries: []db.ProxyPoolEntry{
			active,
			failoverProxy(2, false, false),
			failoverProxy(3, true, false),
			failoverProxy(4, true, false),
			failoverProxy(5, true, false),
		},
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}, {ok: false}},
			3: {{ok: false}},
			4: {{ok: true}},
			5: {{ok: true}},
		}),
	}
	tracker := proxyFailoverTracker{activeID: 1, failures: 0}
	s := &Server{}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.checkCalls, []int64{1}) || f.listCalls != 0 || len(f.activations) != 0 {
		t.Fatalf("one failure should only count: checks=%v lists=%d activations=%v", f.checkCalls, f.listCalls, f.activations)
	}
	if tracker.failures != 1 {
		t.Fatalf("tracker failures = %d, want 1", tracker.failures)
	}

	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.checkCalls, []int64{1, 1, 3, 4}) {
		t.Fatalf("check calls = %v, want active then enabled candidates in id order", f.checkCalls)
	}
	if !reflect.DeepEqual(f.activations, [][3]int64{{4, 1, 77}}) {
		t.Fatalf("activations = %v, want candidate 4 after active 1 at generation 77", f.activations)
	}
	if f.listCalls != 1 || f.rebuilds != 1 {
		t.Fatalf("list calls = %d, rebuilds = %d, want 1 each", f.listCalls, f.rebuilds)
	}
	if tracker.failures != 0 {
		t.Fatalf("tracker failures = %d, want 0 after triggering", tracker.failures)
	}
}

func TestProxyFailoverTriesAtMostThreeCandidates(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		entries: []db.ProxyPoolEntry{
			active,
			failoverProxy(2, true, false),
			failoverProxy(3, true, false),
			failoverProxy(4, true, false),
			failoverProxy(5, true, false),
			failoverProxy(6, true, false),
		},
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}, {ok: false}},
			2: {{ok: false}, {ok: false}, {ok: false}, {ok: false}},
			3: {{ok: false}, {ok: false}, {ok: false}, {ok: false}},
			4: {{ok: false}, {ok: false}, {ok: false}, {ok: false}},
			5: {{ok: true}},
			6: {{ok: true}},
		}),
	}
	tracker := proxyFailoverTracker{}
	s := &Server{}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.checkCalls, []int64{1, 1, 2, 3, 4}) {
		t.Fatalf("check calls = %v, want active and only three candidates", f.checkCalls)
	}
	if len(f.activations) != 0 || f.rebuilds != 0 {
		t.Fatalf("failed health checks still activated or rebuilt: %v, %d", f.activations, f.rebuilds)
	}
}

func TestProxyFailoverDoesNotOverwriteAChangedActiveEntry(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		entries: []db.ProxyPoolEntry{
			active,
			failoverProxy(2, true, false),
			failoverProxy(3, true, false),
		},
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}, {ok: false}},
			2: {{ok: true}},
			3: {{ok: true}},
		}),
		activateErr: func(candidateID, expectedActiveID int64, expectedGeneration uint64) error {
			if candidateID == 2 && expectedActiveID == 1 {
				return errProxyPoolActiveChanged
			}
			return nil
		},
	}
	tracker := proxyFailoverTracker{}
	s := &Server{}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.activations, [][3]int64{{2, 1, 0}}) {
		t.Fatalf("activations = %v, want only the failed conditional activation", f.activations)
	}
	if f.rebuilds != 0 {
		t.Fatal("agents were rebuilt after the active entry changed")
	}
}

func TestProxyFailoverDisabledWhileCheckingDoesNotActivate(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		entries: []db.ProxyPoolEntry{
			active,
			failoverProxy(2, true, false),
		},
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}},
			2: {{ok: true}},
		}),
	}
	f.afterCheck = func(id int64) {
		if id == 2 {
			f.enabled = false
		}
	}
	tracker := proxyFailoverTracker{activeID: 1, failures: 1}
	(&Server{}).proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.checkCalls, []int64{1, 2}) {
		t.Fatalf("check calls = %v, want the active entry and one candidate", f.checkCalls)
	}
	if len(f.activations) != 0 || f.rebuilds != 0 {
		t.Fatalf("failover disabled during the checks still changed the route: activations=%v rebuilds=%d", f.activations, f.rebuilds)
	}
	if tracker != (proxyFailoverTracker{}) {
		t.Fatalf("tracker = %+v, want reset after disabling", tracker)
	}
}

func TestProxyFailoverDisabledBeforeTryingCandidates(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		entries: []db.ProxyPoolEntry{active, failoverProxy(2, true, false)},
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}},
		}),
	}
	f.afterCheck = func(id int64) {
		if id == 1 {
			f.enabled = false
		}
	}
	tracker := proxyFailoverTracker{activeID: 1, failures: 1}
	(&Server{}).proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.checkCalls, []int64{1}) {
		t.Fatalf("check calls = %v, want only the active entry", f.checkCalls)
	}
	if f.listCalls != 1 || len(f.activations) != 0 {
		t.Fatalf("disabled pass listed=%d activations=%v", f.listCalls, f.activations)
	}
	if tracker != (proxyFailoverTracker{}) {
		t.Fatalf("tracker = %+v, want reset", tracker)
	}
}

func TestProxyFailoverIncompleteChecksDoNotCount(t *testing.T) {
	active := failoverProxy(1, true, true)
	busy := errors.New("check busy")
	f := &failoverFake{
		enabled: true,
		active:  &active,
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{err: busy}, {ok: false}, {ok: false}},
		}),
	}
	tracker := proxyFailoverTracker{}
	s := &Server{}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if tracker.failures != 0 || f.listCalls != 0 {
		t.Fatalf("incomplete check counted as failure: %+v lists=%d", tracker, f.listCalls)
	}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if tracker.failures != 1 || f.listCalls != 0 {
		t.Fatalf("first failed check = %+v lists=%d, want failures=1 lists=0", tracker, f.listCalls)
	}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if f.listCalls != 1 {
		t.Fatalf("second consecutive failed check did not trigger failover: lists=%d", f.listCalls)
	}
	if len(f.activations) != 0 {
		t.Fatal("a pass without candidates activated an entry")
	}
}

func TestProxyFailoverSkipsBusyCandidate(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		entries: []db.ProxyPoolEntry{
			active,
			failoverProxy(2, true, false),
			failoverProxy(3, true, false),
		},
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}, {ok: false}},
			2: {{err: errProxyFailoverCheckBusy}},
			3: {{ok: true}},
		}),
	}
	tracker := proxyFailoverTracker{}
	s := &Server{}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.checkCalls, []int64{1, 1, 2, 3}) {
		t.Fatalf("check calls = %v, want the busy candidate skipped", f.checkCalls)
	}
	if !reflect.DeepEqual(f.activations, [][3]int64{{3, 1, 0}}) {
		t.Fatalf("activations = %v, want candidate 3", f.activations)
	}
}

func TestProxyFailoverActivationFailureTriesNextCandidate(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		entries: []db.ProxyPoolEntry{
			active,
			failoverProxy(2, true, false),
			failoverProxy(3, true, false),
		},
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}, {ok: false}},
			2: {{ok: true}},
			3: {{ok: true}},
		}),
		activateErr: func(candidateID, expectedActiveID int64, expectedGeneration uint64) error {
			if candidateID == 2 {
				return db.ErrProxyPoolDisabled
			}
			return nil
		},
	}
	tracker := proxyFailoverTracker{}
	s := &Server{}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.activations, [][3]int64{{2, 1, 0}, {3, 1, 0}}) {
		t.Fatalf("activations = %v, want both healthy candidates tried", f.activations)
	}
	if f.rebuilds != 1 {
		t.Fatalf("rebuilds = %d, want one after the successful activation", f.rebuilds)
	}
}

func TestProxyFailoverListAndNoActiveHandling(t *testing.T) {
	t.Run("no active entry resets and does nothing", func(t *testing.T) {
		f := &failoverFake{enabled: true}
		tracker := proxyFailoverTracker{activeID: 1, failures: 1}
		(&Server{}).proxyFailoverOnce(context.Background(), f.deps(), &tracker)
		if len(f.checkCalls) != 0 || f.listCalls != 0 || len(f.activations) != 0 {
			t.Fatalf("no-active pass made calls: %+v", f)
		}
		if tracker != (proxyFailoverTracker{}) {
			t.Fatalf("tracker = %+v, want reset", tracker)
		}
	})
	t.Run("list failure does not activate", func(t *testing.T) {
		active := failoverProxy(1, true, true)
		f := &failoverFake{
			enabled: true,
			active:  &active,
			listErr: errors.New("store unavailable"),
			outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
				1: {{ok: false}, {ok: false}},
			}),
		}
		tracker := proxyFailoverTracker{}
		s := &Server{}
		s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
		s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
		if f.listCalls != 1 || len(f.activations) != 0 || f.rebuilds != 0 {
			t.Fatalf("list failure changed the route: lists=%d activations=%v rebuilds=%d", f.listCalls, f.activations, f.rebuilds)
		}
	})
	t.Run("cancelled context does nothing", func(t *testing.T) {
		f := &failoverFake{enabled: true}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		(&Server{}).proxyFailoverOnce(ctx, f.deps(), &proxyFailoverTracker{})
		if f.enabledCalls != 0 || f.activeCalls != 0 || len(f.checkCalls) != 0 {
			t.Fatalf("cancelled pass made calls: %+v", f)
		}
	})
}

func TestProxyFailoverLogsOnlyEntryIDs(t *testing.T) {
	active := failoverProxy(1, true, true)
	secret := "topsecret"
	candidate := failoverProxy(2, true, false)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		entries: []db.ProxyPoolEntry{active, candidate},
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}, {ok: false}},
			2: {{ok: true}, {ok: true}},
		}),
		activateErr: func(candidateID, expectedActiveID int64, expectedGeneration uint64) error {
			return errors.New("activation failed for " + candidate.Address)
		},
	}
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })

	tracker := proxyFailoverTracker{}
	s := &Server{}
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	s.proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	text := logs.String()
	for _, leaked := range []string{secret, "proxy.example", "http://", "user:"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("failover log contains %q: %s", leaked, text)
		}
	}
	if !strings.Contains(text, "entry 1") || !strings.Contains(text, "entry 2") {
		t.Fatalf("failover log does not identify entries by id: %s", text)
	}
}

func TestProxyFailoverPersistsTrackerChanges(t *testing.T) {
	active := failoverProxy(1, true, true)
	f := &failoverFake{
		enabled: true,
		active:  &active,
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			1: {{ok: false}},
		}),
	}
	tracker := proxyFailoverTracker{}
	(&Server{}).proxyFailoverOnce(context.Background(), f.deps(), &tracker)
	if !reflect.DeepEqual(f.savedStates, []proxyFailoverTracker{{activeID: 1, failures: 1}}) {
		t.Fatalf("saved states = %+v, want the first failure persisted", f.savedStates)
	}

	// A save failure does not undo the in-memory streak or abort the pass.
	active2 := failoverProxy(2, true, true)
	f2 := &failoverFake{
		enabled: true,
		active:  &active2,
		outcomes: failoverOutcomes(map[int64][]failoverCheckOutcome{
			2: {{ok: false}},
		}),
		saveState: func(proxyFailoverTracker) error { return errors.New("settings store unavailable") },
	}
	tracker2 := proxyFailoverTracker{}
	(&Server{}).proxyFailoverOnce(context.Background(), f2.deps(), &tracker2)
	if tracker2 != (proxyFailoverTracker{activeID: 2, failures: 1}) {
		t.Fatalf("in-memory tracker = %+v, want the failure kept", tracker2)
	}
	if len(f2.savedStates) != 1 {
		t.Fatalf("save attempts = %d, want 1", len(f2.savedStates))
	}
}

func TestProxyFailoverStateRoundTrip(t *testing.T) {
	s, _ := settingsTestServer(t)
	want := proxyFailoverTracker{activeID: 17, failures: 1}
	if err := saveProxyFailoverState(s.m.pg, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadProxyFailoverState(s.m.pg)
	if err != nil || got != want {
		t.Fatalf("loaded state = %+v, %v, want %+v", got, err, want)
	}
	for _, raw := range []string{
		`not-json`,
		`{"active_id":0,"failures":1}`,
		`{"active_id":1,"failures":-1}`,
		`{"active_id":1,"failures":2}`,
	} {
		if err := s.m.pg.SetSetting(settingProxyFailoverState, raw); err != nil {
			t.Fatal(err)
		}
		if _, err := loadProxyFailoverState(s.m.pg); !errors.Is(err, errProxyFailoverState) {
			t.Fatalf("loading %q returned %v, want invalid state", raw, err)
		}
	}
}

func TestProxyPoolAutoFailoverSetting(t *testing.T) {
	s, raw := settingsTestServer(t)
	put := func(body string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		s.putSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT %s: HTTP %d %s", body, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// The setting is off unless saved, and omitting it keeps the saved value.
	if got := s.settingsPayloadContext(context.Background())[settingProxyPoolAutoFailover]; got != false {
		t.Fatalf("default proxy_pool_auto_failover = %v, want false", got)
	}
	out := put(`{"proxy_pool_auto_failover":true}`)
	if out[settingProxyPoolAutoFailover] != true {
		t.Fatalf("PUT response proxy_pool_auto_failover = %v, want true", out[settingProxyPoolAutoFailover])
	}
	if got := storedSettings(t, raw)[settingProxyPoolAutoFailover]; got != "true" {
		t.Fatalf("stored proxy_pool_auto_failover = %q, want true", got)
	}
	if out := put(`{}`); out[settingProxyPoolAutoFailover] != true {
		t.Fatalf("omitting the setting changed it to %v", out[settingProxyPoolAutoFailover])
	}
	if out := put(`{"proxy_pool_auto_failover":false}`); out[settingProxyPoolAutoFailover] != false {
		t.Fatalf("PUT response after disabling = %v, want false", out[settingProxyPoolAutoFailover])
	}
	if got := storedSettings(t, raw)[settingProxyPoolAutoFailover]; got != "false" {
		t.Fatalf("stored proxy_pool_auto_failover after disabling = %q, want false", got)
	}
}
