package agent

import (
	"context"
	"sync"

	"github.com/Autumn-27/artex/pocpack"
)

// PocExtraProvider exposes operator-authored POC entries to the agent tools.
// The server wires it to PostgreSQL. Agents with no provider (unit tests,
// standalone use) still see the embedded read-only pack.
type PocExtraProvider interface {
	ListPocEntries(ctx context.Context) ([]pocpack.Entry, error)
	GetPocEntry(ctx context.Context, id string) (pocpack.Entry, bool, error)
}

var (
	pocExtraMu       sync.RWMutex
	pocExtraProvider PocExtraProvider
)

// SetPocExtraProvider installs or clears the custom POC source. Passing nil is
// supported for tests and leaves the embedded pack available.
func SetPocExtraProvider(p PocExtraProvider) {
	pocExtraMu.Lock()
	pocExtraProvider = p
	pocExtraMu.Unlock()
}

func currentPocExtraProvider() PocExtraProvider {
	pocExtraMu.RLock()
	defer pocExtraMu.RUnlock()
	return pocExtraProvider
}
