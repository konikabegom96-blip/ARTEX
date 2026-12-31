package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/egress"
	"github.com/Autumn-27/artex/traffic"
)

// --- proxy pool automatic failover ---
//
// An opt-in, health-check-driven failover for the active proxy pool entry.
// The active entry is checked on a fixed interval. After consecutive failed
// checks, up to a few other enabled entries are checked in ID order and the
// first healthy one is activated. The final save and apply go through the
// same Manager path as a manual activation, under the global proxy lock, and
// the expected active id is checked again first: a manual switch to another
// entry or to a hand-set proxy while the background check ran is not
// overwritten.
//
// This is deliberately not subscription rotation, protocol conversion, or
// target-ban detection. A passing check only proves what the configured check
// proves (reachability, or the operator's echo URL), not that a target will
// accept the proxy.

const (
	proxyFailoverCheckInterval    = 30 * time.Second
	proxyFailoverFailureThreshold = 2
	proxyFailoverCandidateLimit   = 3
	settingProxyFailoverState     = "proxy_pool_failover_state"
)

var (
	errProxyPoolActiveChanged = errors.New("the active proxy pool route changed")
	errProxyFailoverCheckBusy = errors.New("a check of this entry is already running")
	errProxyFailoverState     = errors.New("invalid saved proxy failover state")
)

// proxyFailoverTracker counts consecutive failed checks of the current active
// entry. A different active entry or a healthy check starts a fresh streak.
// Reaching the threshold consumes the streak: another failover needs the
// threshold again, even if no candidate passed.
type proxyFailoverTracker struct {
	activeID int64
	failures int
}

// savedProxyFailoverState is the small, non-secret memory of consecutive
// failures carried across a panel restart. Proxy addresses and route
// generations are deliberately not stored here.
type savedProxyFailoverState struct {
	ActiveID int64 `json:"active_id"`
	Failures int   `json:"failures"`
}

func loadProxyFailoverState(pg *db.DB) (proxyFailoverTracker, error) {
	raw, ok, err := pg.GetSetting(settingProxyFailoverState)
	if err != nil {
		return proxyFailoverTracker{}, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return proxyFailoverTracker{}, nil
	}
	var state savedProxyFailoverState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return proxyFailoverTracker{}, errProxyFailoverState
	}
	if state.ActiveID < 0 || state.Failures < 0 || state.Failures >= proxyFailoverFailureThreshold ||
		(state.Failures > 0 && state.ActiveID == 0) {
		return proxyFailoverTracker{}, errProxyFailoverState
	}
	return proxyFailoverTracker{activeID: state.ActiveID, failures: state.Failures}, nil
}

func saveProxyFailoverState(pg *db.DB, tracker proxyFailoverTracker) error {
	raw, err := json.Marshal(savedProxyFailoverState{ActiveID: tracker.activeID, Failures: tracker.failures})
	if err != nil {
		return err
	}
	return pg.SetSetting(settingProxyFailoverState, string(raw))
}

func (t *proxyFailoverTracker) reset() {
	*t = proxyFailoverTracker{}
}

// observe records one completed health check. It returns true when the
// active entry has now failed the configured number of consecutive checks.
func (t *proxyFailoverTracker) observe(activeID int64, healthy bool) bool {
	if t.activeID != activeID {
		t.activeID = activeID
		t.failures = 0
	}
	if healthy {
		t.failures = 0
		return false
	}
	t.failures++
	if t.failures < proxyFailoverFailureThreshold {
		return false
	}
	t.failures = 0
	return true
}

// proxyFailoverCandidates returns the entries that may replace activeID:
// enabled, not active, and in ascending ID order starting just after the
// active ID and wrapping around. At most limit entries are returned. The
// input order is irrelevant; duplicate IDs are returned once.
func proxyFailoverCandidates(activeID int64, entries []db.ProxyPoolEntry, limit int) []db.ProxyPoolEntry {
	if limit <= 0 {
		return nil
	}
	eligible := make([]db.ProxyPoolEntry, 0, len(entries))
	seen := make(map[int64]struct{}, len(entries))
	for _, entry := range entries {
		if entry.ID == activeID || !entry.Enabled || entry.Active {
			continue
		}
		if _, exists := seen[entry.ID]; exists {
			continue
		}
		seen[entry.ID] = struct{}{}
		eligible = append(eligible, entry)
	}
	if len(eligible) == 0 {
		return nil
	}
	sort.Slice(eligible, func(i, j int) bool { return eligible[i].ID < eligible[j].ID })
	start := sort.Search(len(eligible), func(i int) bool { return eligible[i].ID > activeID })
	if start == len(eligible) {
		start = 0
	}
	count := min(limit, len(eligible))
	out := make([]db.ProxyPoolEntry, count)
	for i := range count {
		out[i] = eligible[(start+i)%len(eligible)]
	}
	return out
}

// proxyFailoverDeps are the side effects of one failover pass. Production
// implementations read and write the server's store; tests replace them to
// exercise ordering, threshold and race handling without network or database.
type proxyFailoverDeps struct {
	enabled       func() bool
	active        func() (*db.ProxyPoolEntry, uint64, error)
	list          func() ([]db.ProxyPoolEntry, error)
	check         func(context.Context, int64) (bool, error)
	activate      func(candidateID, expectedActiveID int64, expectedGeneration uint64) error
	rebuildAgents func() string
	loadState     func() (proxyFailoverTracker, error)
	saveState     func(proxyFailoverTracker) error
}

func (s *Server) proxyFailoverDeps() proxyFailoverDeps {
	return proxyFailoverDeps{
		enabled: func() bool {
			return s.m.pg.GetBool(settingProxyPoolAutoFailover, false)
		},
		active: func() (*db.ProxyPoolEntry, uint64, error) {
			return s.m.proxyFailoverSnapshot()
		},
		list: func() ([]db.ProxyPoolEntry, error) {
			return s.m.pg.ListProxyPool()
		},
		check: func(ctx context.Context, id int64) (bool, error) {
			return s.checkProxyPoolEntryForFailover(ctx, id)
		},
		activate: func(candidateID, expectedActiveID int64, expectedGeneration uint64) error {
			_, _, err := s.m.ActivateProxyPoolEntryIfUnchanged(candidateID, expectedActiveID, expectedGeneration)
			return err
		},
		rebuildAgents: s.rebuildAgentsForProxy,
		loadState: func() (proxyFailoverTracker, error) {
			return loadProxyFailoverState(s.m.pg)
		},
		saveState: func(tracker proxyFailoverTracker) error {
			return saveProxyFailoverState(s.m.pg, tracker)
		},
	}
}

// runProxyPoolFailover checks the active entry until ctx is cancelled. The
// first check runs one interval after startup. The setting is read on every
// tick, so enabling or disabling it needs no restart or agent rebuild.
func (s *Server) runProxyPoolFailover(ctx context.Context) {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	deps := s.proxyFailoverDeps()
	var tracker proxyFailoverTracker
	if deps.loadState != nil {
		saved, err := deps.loadState()
		if err != nil {
			log.Printf("[proxy-failover] saved failure state could not be read; starting with a fresh streak")
		} else {
			tracker = saved
		}
	}
	ticker := time.NewTicker(proxyFailoverCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.proxyFailoverOnce(ctx, deps, &tracker)
		}
	}
}

// proxyFailoverOnce runs one pass: check the active entry and, after the
// failure threshold, try the bounded candidate list. A check that did not
// complete (busy, store error, cancelled) does not count as a failed health
// check. Logs contain entry IDs and fixed outcomes, never addresses or URL
// details.
func (s *Server) proxyFailoverOnce(ctx context.Context, deps proxyFailoverDeps, tracker *proxyFailoverTracker) {
	if tracker == nil {
		return
	}
	if deps.saveState != nil {
		before := *tracker
		defer func() {
			if *tracker == before {
				return
			}
			if err := deps.saveState(*tracker); err != nil {
				log.Printf("[proxy-failover] failure state could not be saved; the in-memory streak is kept")
			}
		}()
	}
	if ctx.Err() != nil || tracker == nil || deps.enabled == nil || !deps.enabled() {
		tracker.reset()
		return
	}
	active, generation, err := deps.active()
	if err != nil {
		log.Printf("[proxy-failover] could not read the active proxy pool entry; this pass is skipped")
		return
	}
	if active == nil {
		tracker.reset()
		return
	}
	if ctx.Err() != nil {
		return
	}

	healthy, err := deps.check(ctx, active.ID)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[proxy-failover] check of active entry %d did not complete; failure count unchanged", active.ID)
		}
		return
	}
	if ctx.Err() != nil {
		return
	}
	if !tracker.observe(active.ID, healthy) {
		if !healthy {
			log.Printf("[proxy-failover] active entry %d failed a health check (%d/%d)", active.ID, tracker.failures, proxyFailoverFailureThreshold)
		}
		return
	}
	log.Printf("[proxy-failover] active entry %d failed %d consecutive health checks", active.ID, proxyFailoverFailureThreshold)

	entries, err := deps.list()
	if err != nil {
		log.Printf("[proxy-failover] could not list candidate entries after failure of entry %d; failover deferred", active.ID)
		return
	}
	candidates := proxyFailoverCandidates(active.ID, entries, proxyFailoverCandidateLimit)
	if len(candidates) == 0 {
		log.Printf("[proxy-failover] no enabled candidate entry is available after repeated failures of entry %d", active.ID)
		return
	}
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return
		}
		if !deps.enabled() {
			tracker.reset()
			log.Printf("[proxy-failover] automatic failover was disabled; no candidate entry is activated")
			return
		}
		healthy, err := deps.check(ctx, candidate.ID)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("[proxy-failover] candidate entry %d check did not complete; trying the next candidate", candidate.ID)
			}
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if !healthy {
			log.Printf("[proxy-failover] candidate entry %d failed its health check; trying the next candidate", candidate.ID)
			continue
		}
		// The checks can take several seconds. Turning automatic failover off
		// while they run must prevent the activation they were preparing.
		if !deps.enabled() {
			tracker.reset()
			log.Printf("[proxy-failover] candidate entry %d was not activated because automatic failover was disabled", candidate.ID)
			return
		}
		if err := deps.activate(candidate.ID, active.ID, generation); err != nil {
			if errors.Is(err, errProxyPoolActiveChanged) {
				log.Printf("[proxy-failover] activation of entry %d was skipped because the active route changed", candidate.ID)
				return
			}
			log.Printf("[proxy-failover] could not activate candidate entry %d; trying the next candidate", candidate.ID)
			continue
		}
		log.Printf("[proxy-failover] activated entry %d after repeated failures of entry %d", candidate.ID, active.ID)
		// Activating saved and applied the address under the Manager lock;
		// rebuilding agents is the same best-effort step manual activation runs.
		if deps.rebuildAgents != nil {
			deps.rebuildAgents()
		}
		return
	}
	log.Printf("[proxy-failover] no enabled candidate entry passed; entry %d remains active", active.ID)
}

// checkProxyPoolEntryForFailover checks one stored entry with a fresh echo
// URL and stores the result. It shares the per-entry guard with the manual
// endpoint, so a background check and a manual Check never probe one entry
// concurrently. A cancelled parent context does not record a result. It
// returns the health result; an error means the result is unknown or was
// discarded because the entry changed.
func (s *Server) checkProxyPoolEntryForFailover(ctx context.Context, id int64) (bool, error) {
	if _, busy := s.proxyChecks.LoadOrStore(id, struct{}{}); busy {
		return false, errProxyFailoverCheckBusy
	}
	defer s.proxyChecks.Delete(id)

	pg := s.m.pg
	e, err := pg.GetProxyPoolEntry(id)
	if err != nil {
		return false, err
	}
	rawEcho, _, err := pg.GetSetting(settingProxyCheckURL)
	if err != nil {
		return false, err
	}
	echo, err := validateProxyCheckURL(rawEcho)
	if err != nil {
		return false, err
	}
	mode := proxyCheckReachability
	if echo != nil {
		mode = proxyCheckEcho
	}
	res := proxyCheckResult{Mode: mode}
	if proxy, err := traffic.ValidateProxyURL(e.Address); err != nil {
		res.Error = msgProxyCheckInvalid
	} else {
		checkCtx, cancel := context.WithTimeout(ctx, proxyCheckTimeout)
		defer cancel()
		pace := echo
		if pace == nil {
			pace = proxyCheckPaceURL(id)
		}
		res, err = egress.Do(egress.Current(), checkCtx, pace, func() (proxyCheckResult, error) {
			return probeProxy(checkCtx, proxy, echo), nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			res = proxyCheckResult{Mode: mode, Error: msgProxyCheckTimeout}
		}
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var egressIP *string
	if res.EgressIP != "" {
		egressIP = &res.EgressIP
	}
	if _, err := pg.RecordProxyPoolCheck(id, e.Address, e.UpdatedAt, res.OK, egressIP); err != nil {
		return false, err
	}
	log.Printf("[proxy-failover] checked entry %d: ok=%t mode=%s", id, res.OK, res.Mode)
	return res.OK, nil
}
