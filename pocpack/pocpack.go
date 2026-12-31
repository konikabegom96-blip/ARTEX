// Package pocpack embeds the read-only POC methodology pack merged from the
// ARTEX 0.4.5 win-x64 red-team collection. It contains Markdown documents only;
// executable scripts and payload files are deliberately excluded.
package pocpack

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

const (
	Format        = "artex-poc-pack-v1"
	MaxSearch     = 20
	DefaultLimit  = 8
	MaxBrowse     = 200
	DefaultBrowse = 20
)

//go:embed pocs.json
var rawPack []byte

// Entry is one read-only POC methodology document.
type Entry struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Category      string   `json:"category"`
	Tags          []string `json:"tags"`
	Summary       string   `json:"summary"`
	Content       string   `json:"content"`
	Source        string   `json:"source"`
	ContentSHA256 string   `json:"content_sha256"`
	Origin        string   `json:"origin,omitempty"`
	Editable      bool     `json:"editable,omitempty"`
}

// Pack is the on-disk JSON shape.
type Pack struct {
	Format      string  `json:"format"`
	GeneratedAt string  `json:"generated_at"`
	Source      string  `json:"source"`
	Count       int     `json:"count"`
	Entries     []Entry `json:"entries"`
}

// Match is a search hit without the document body, so callers fetch the full
// text explicitly with Get.
type Match struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
	Summary  string   `json:"summary"`
	Score    int      `json:"score"`
	Origin   string   `json:"origin,omitempty"`
	Editable bool     `json:"editable,omitempty"`
}

type indexedEntry struct {
	entry        Entry
	lowerTitle   string
	lowerTags    string
	lowerSummary string
	lowerContent string
}

type index struct {
	pack    Pack
	entries []indexedEntry
	byID    map[string]int
}

var (
	loadOnce sync.Once
	loaded   *index
	loadErr  error
)

func load() (*index, error) {
	loadOnce.Do(func() {
		var p Pack
		if err := json.Unmarshal(rawPack, &p); err != nil {
			loadErr = fmt.Errorf("pocpack: parse embedded pack: %w", err)
			return
		}
		if p.Format != Format {
			loadErr = fmt.Errorf("pocpack: unsupported format %q", p.Format)
			return
		}
		if len(p.Entries) == 0 {
			loadErr = fmt.Errorf("pocpack: pack has no entries")
			return
		}
		if p.Count != len(p.Entries) {
			loadErr = fmt.Errorf("pocpack: count=%d but %d entries", p.Count, len(p.Entries))
			return
		}
		idx := &index{pack: p, entries: make([]indexedEntry, 0, len(p.Entries)), byID: make(map[string]int, len(p.Entries))}
		for i := range p.Entries {
			e := &p.Entries[i]
			e.Origin = "builtin"
			e.Editable = false
			if e.ID == "" || e.Title == "" || e.Category == "" || strings.TrimSpace(e.Content) == "" {
				loadErr = fmt.Errorf("pocpack: entry %q is missing a required field", e.ID)
				return
			}
			if _, dup := idx.byID[e.ID]; dup {
				loadErr = fmt.Errorf("pocpack: duplicate entry id %q", e.ID)
				return
			}
			idx.byID[e.ID] = len(idx.entries)
			idx.entries = append(idx.entries, indexedEntry{
				entry:        *e,
				lowerTitle:   strings.ToLower(e.Title),
				lowerTags:    strings.ToLower(strings.Join(e.Tags, " ")),
				lowerSummary: strings.ToLower(e.Summary),
				lowerContent: strings.ToLower(e.Content),
			})
		}
		loaded = idx
	})
	return loaded, loadErr
}

// Load returns a copy of the embedded pack.
func Load() (*Pack, error) {
	idx, err := load()
	if err != nil {
		return nil, err
	}
	p := idx.pack
	p.Entries = append([]Entry(nil), idx.pack.Entries...)
	return &p, nil
}

// Count reports the number of embedded documents.
func Count() (int, error) {
	idx, err := load()
	if err != nil {
		return 0, err
	}
	return len(idx.entries), nil
}

// Get returns one entry by ID.
func Get(id string) (Entry, bool, error) {
	idx, err := load()
	if err != nil {
		return Entry{}, false, err
	}
	pos, ok := idx.byID[strings.TrimSpace(id)]
	if !ok {
		return Entry{}, false, nil
	}
	return idx.entries[pos].entry, true, nil
}

func rankMatches(idx *index, query, category string) []Match {
	seen := map[string]bool{}
	tokens := make([]string, 0, 6)
	for _, token := range strings.Fields(query) {
		if token != "" && !seen[token] {
			seen[token] = true
			tokens = append(tokens, token)
		}
	}

	out := make([]Match, 0, len(idx.entries))
	for _, e := range idx.entries {
		if category != "" && strings.ToLower(e.entry.Category) != category {
			continue
		}
		score := 0
		if query != "" {
			for _, token := range tokens {
				matched := false
				if strings.Contains(e.lowerTitle, token) {
					score += 10
					matched = true
				}
				if strings.Contains(e.lowerTags, token) {
					score += 6
					matched = true
				}
				if strings.Contains(e.lowerSummary, token) {
					score += 3
					matched = true
				}
				if strings.Contains(e.lowerContent, token) {
					score++
					matched = true
				}
				if !matched {
					score = 0
					break
				}
			}
			if score == 0 {
				continue
			}
			if strings.Contains(e.lowerTitle, query) {
				score += 12
			}
		}
		out = append(out, Match{
			ID:       e.entry.ID,
			Title:    e.entry.Title,
			Category: e.entry.Category,
			Tags:     append([]string(nil), e.entry.Tags...),
			Summary:  e.entry.Summary,
			Score:    score,
			Origin:   e.entry.Origin,
			Editable: e.entry.Editable,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Title != out[j].Title {
			return out[i].Title < out[j].Title
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Search returns ranked matches for agents. Query and category are
// case-insensitive; category is an exact category key. A blank query with a
// category lists that category. A blank query without a category returns no
// matches, which keeps a tool call from dumping the whole pack.
func Search(query, category string, limit int) ([]Match, error) {
	idx, err := load()
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	category = strings.ToLower(strings.TrimSpace(category))
	if query == "" && category == "" {
		return []Match{}, nil
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxSearch {
		limit = MaxSearch
	}
	out := rankMatches(idx, query, category)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Browse is the paginated, larger-limit search used by the Web UI. With blank
// query and category it returns every document so the library can be browsed.
// The agent-facing Search keeps its smaller cap and its empty-filter refusal.
func Browse(query, category string, limit, offset int) ([]Match, int, error) {
	idx, err := load()
	if err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = DefaultBrowse
	}
	if limit > MaxBrowse {
		limit = MaxBrowse
	}
	if offset < 0 {
		offset = 0
	}
	query = strings.ToLower(strings.TrimSpace(query))
	category = strings.ToLower(strings.TrimSpace(category))
	all := rankMatches(idx, query, category)
	total := len(all)
	if offset >= total {
		return []Match{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return all[offset:end], total, nil
}

// Rank scores an arbitrary entry set with the same rules as the embedded pack.
// The Web API and the agent tools use it to merge built-in documents with
// operator-authored entries without giving custom entries a second search path.
func Rank(entries []Entry, query, category string) []Match {
	idx := &index{entries: make([]indexedEntry, 0, len(entries))}
	for _, e := range entries {
		if e.Origin == "" {
			e.Origin = "custom"
		}
		idx.entries = append(idx.entries, indexedEntry{
			entry:        e,
			lowerTitle:   strings.ToLower(e.Title),
			lowerTags:    strings.ToLower(strings.Join(e.Tags, " ")),
			lowerSummary: strings.ToLower(e.Summary),
			lowerContent: strings.ToLower(e.Content),
		})
	}
	query = strings.ToLower(strings.TrimSpace(query))
	category = strings.ToLower(strings.TrimSpace(category))
	return rankMatches(idx, query, category)
}

// CategoryCount is one category and how many embedded documents it holds.
type CategoryCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// CategoryCounts returns every category with its document count, sorted by key.
func CategoryCounts() ([]CategoryCount, error) {
	idx, err := load()
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, e := range idx.entries {
		counts[e.entry.Category]++
	}
	out := make([]CategoryCount, 0, len(counts))
	for c, n := range counts {
		out = append(out, CategoryCount{Category: c, Count: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Category < out[j].Category })
	return out, nil
}

// Categories returns the embedded category keys in deterministic order.
func Categories() ([]string, error) {
	idx, err := load()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, e := range idx.entries {
		seen[e.entry.Category] = true
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	return out, nil
}
