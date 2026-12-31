package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/pocpack"
)

const (
	pocPackDefaultLimit = 20
	pocPackMaxLimit     = 100
	pocPackMaxQueryLen  = 400
	pocPackMaxCategory  = 64
	pocPackMaxBodyBytes = 2 << 20
	pocCustomIDPrefix   = "custom-"

	pocPackTransferFormat     = "artex-poc-pack"
	pocPackTransferVersion    = 1
	pocPackImportMaxEntries   = 200
	pocPackImportMaxBodyBytes = 32 << 20
)

// pocEntryStore is the persistence seam for operator-authored POC entries.
// The production implementation is *db.DB; server tests use an in-memory store.
type pocEntryStore interface {
	ListPocEntries(ctx context.Context) ([]db.PocEntry, error)
	GetPocEntry(ctx context.Context, id int64) (*db.PocEntry, error)
	CreatePocEntry(ctx context.Context, in pocpack.CustomEntryInput) (*db.PocEntry, error)
	CreatePocEntries(ctx context.Context, inputs []pocpack.CustomEntryInput) ([]db.PocEntry, error)
	UpdatePocEntry(ctx context.Context, id int64, in pocpack.CustomEntryInput) (*db.PocEntry, error)
	DeletePocEntry(ctx context.Context, id int64) (bool, error)
}

func (s *Server) pocStore() pocEntryStore {
	if s.pocCustomStore != nil {
		return s.pocCustomStore
	}
	if s.m != nil && s.m.pg != nil {
		return s.m.pg
	}
	return nil
}

func customPocID(id int64) string {
	return pocCustomIDPrefix + strconv.FormatInt(id, 10)
}

func parseCustomPocID(id string) (int64, bool) {
	raw, ok := strings.CutPrefix(strings.TrimSpace(id), pocCustomIDPrefix)
	if !ok || raw == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func customPocEntry(e db.PocEntry) pocpack.Entry {
	sum := sha256.Sum256([]byte(e.Content))
	tags := e.Tags
	if tags == nil {
		tags = []string{}
	}
	return pocpack.Entry{
		ID:            customPocID(e.ID),
		Title:         e.Title,
		Category:      e.Category,
		Tags:          append([]string(nil), tags...),
		Summary:       e.Summary,
		Content:       e.Content,
		Source:        e.Source,
		ContentSHA256: hex.EncodeToString(sum[:]),
		Origin:        "custom",
		Editable:      true,
	}
}

func pocCategoryCounts(entries []pocpack.Entry) []pocpack.CategoryCount {
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.Category]++
	}
	out := make([]pocpack.CategoryCount, 0, len(counts))
	for category, count := range counts {
		out = append(out, pocpack.CategoryCount{Category: category, Count: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Category < out[j].Category })
	return out
}

func (s *Server) pocLibraryEntries(ctx context.Context) ([]pocpack.Entry, *pocpack.Pack, int, error) {
	pack, err := pocpack.Load()
	if err != nil {
		return nil, nil, 0, err
	}
	entries := append([]pocpack.Entry{}, pack.Entries...)
	customCount := 0
	if store := s.pocStore(); store != nil {
		list, err := store.ListPocEntries(ctx)
		if err != nil {
			return nil, nil, 0, err
		}
		customCount = len(list)
		for _, entry := range list {
			entries = append(entries, customPocEntry(entry))
		}
	}
	return entries, pack, customCount, nil
}

// listPocPack serves the POC methodology library: the embedded read-only pack
// merged with operator-authored PostgreSQL entries by the same ranking rules.
func (s *Server) listPocPack(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	category := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("category")))
	if utf8.RuneCountInString(q) > pocPackMaxQueryLen {
		writeErr(w, http.StatusBadRequest, "query is too long (maximum 400 characters)")
		return
	}
	if utf8.RuneCountInString(category) > pocPackMaxCategory {
		writeErr(w, http.StatusBadRequest, "category is too long")
		return
	}
	limit := pocPackDefaultLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > pocPackMaxLimit {
			writeErr(w, http.StatusBadRequest, "limit must be between 1 and 100")
			return
		}
		limit = n
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeErr(w, http.StatusBadRequest, "offset must be zero or a positive integer")
			return
		}
		offset = n
	}

	entries, pack, customCount, err := s.pocLibraryEntries(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "POC library unavailable")
		return
	}
	matches := pocpack.Rank(entries, q, category)
	total := len(matches)
	page := []pocpack.Match{}
	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		page = matches[offset:end]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries":        page,
		"total":          total,
		"limit":          limit,
		"offset":         offset,
		"document_count": len(entries),
		"embedded_count": len(pack.Entries),
		"custom_count":   customCount,
		"generated_at":   pack.GeneratedAt,
		"categories":     pocCategoryCounts(entries),
	})
}

// getPocPackEntry serves one embedded or operator-authored document.
func (s *Server) getPocPackEntry(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 64 {
		writeErr(w, http.StatusNotFound, "POC entry not found")
		return
	}
	if entry, ok, err := pocpack.Get(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "POC library unavailable")
		return
	} else if ok {
		writeJSON(w, http.StatusOK, map[string]any{"entry": entry, "read_only": true})
		return
	}
	numericID, ok := parseCustomPocID(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "POC entry not found")
		return
	}
	store := s.pocStore()
	if store == nil {
		writeErr(w, http.StatusNotFound, "POC entry not found")
		return
	}
	entry, err := store.GetPocEntry(r.Context(), numericID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "POC library unavailable")
		return
	}
	if entry == nil {
		writeErr(w, http.StatusNotFound, "POC entry not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": customPocEntry(*entry), "read_only": false})
}

type pocEntryRequest struct {
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
	Summary  string   `json:"summary"`
	Content  string   `json:"content"`
	Source   string   `json:"source"`
}

func (r pocEntryRequest) input() pocpack.CustomEntryInput {
	return pocpack.CustomEntryInput{
		Title:    r.Title,
		Category: r.Category,
		Tags:     r.Tags,
		Summary:  r.Summary,
		Content:  r.Content,
		Source:   r.Source,
	}
}

// pocPackTransfer is both the export envelope and the import request. Entries
// use the same shape as single-entry create/update requests; IDs are never
// exported or accepted, so imports always create custom entries.
type pocPackTransfer struct {
	Format     string            `json:"format"`
	Version    int               `json:"version"`
	ExportedAt string            `json:"exported_at,omitempty"`
	Entries    []pocEntryRequest `json:"entries"`
}

func decodePocEntryRequest(w http.ResponseWriter, r *http.Request) (pocpack.CustomEntryInput, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, pocPackMaxBodyBytes)
	var request pocEntryRequest
	if err := decode(w, r, &request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return pocpack.CustomEntryInput{}, false
	}
	normalized, err := pocpack.NormalizeCustomEntry(request.input())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return pocpack.CustomEntryInput{}, false
	}
	return normalized, true
}

// pocPackEntryKey identifies an entry for duplicate detection during import.
// Only the title, category and content take part; metadata edits alone do not
// make a second copy. Length prefixes make the key unambiguous for arbitrary
// text content.
func pocPackEntryKey(title, category, content string) [32]byte {
	h := sha256.New()
	for _, part := range [3]string{title, category, content} {
		_, _ = h.Write([]byte(strconv.Itoa(len(part))))
		_, _ = h.Write([]byte(":"))
		_, _ = h.Write([]byte(part))
	}
	var key [32]byte
	copy(key[:], h.Sum(nil))
	return key
}

// exportPocPack returns operator-authored entries only. The embedded pack is
// part of the application release and is not redistributed through this API.
func (s *Server) exportPocPack(w http.ResponseWriter, r *http.Request) {
	store := s.pocStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "POC knowledge base storage is not connected")
		return
	}
	list, err := store.ListPocEntries(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "POC library unavailable")
		return
	}
	entries := make([]pocEntryRequest, 0, len(list))
	for _, entry := range list {
		entries = append(entries, pocEntryRequest{
			Title:    entry.Title,
			Category: entry.Category,
			Tags:     append([]string{}, entry.Tags...),
			Summary:  entry.Summary,
			Content:  entry.Content,
			Source:   entry.Source,
		})
	}
	// This is a full copy of operator notes; do not let an authenticated
	// response sit in a browser or proxy cache.
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, pocPackTransfer{
		Format:     pocPackTransferFormat,
		Version:    pocPackTransferVersion,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		Entries:    entries,
	})
}

// importPocPack validates the whole envelope and every entry before writing.
// Entries exactly matching an existing custom entry by title, category and
// content (or an earlier entry in the same file) are skipped. The remaining
// entries are stored in one database transaction.
func (s *Server) importPocPack(w http.ResponseWriter, r *http.Request) {
	store := s.pocStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "POC knowledge base storage is not connected")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, pocPackImportMaxBodyBytes)
	var request pocPackTransfer
	if err := decode(w, r, &request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if request.Format != pocPackTransferFormat {
		writeErr(w, http.StatusBadRequest, "unsupported POC pack format")
		return
	}
	if request.Version != pocPackTransferVersion {
		writeErr(w, http.StatusBadRequest, "unsupported POC pack version")
		return
	}
	if len(request.Entries) == 0 {
		writeErr(w, http.StatusBadRequest, "POC pack contains no entries")
		return
	}
	if len(request.Entries) > pocPackImportMaxEntries {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("POC pack contains too many entries (maximum %d)", pocPackImportMaxEntries))
		return
	}

	normalized := make([]pocpack.CustomEntryInput, 0, len(request.Entries))
	for index, raw := range request.Entries {
		entry, err := pocpack.NormalizeCustomEntry(raw.input())
		if err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("entry %d: %s", index+1, err.Error()))
			return
		}
		normalized = append(normalized, entry)
	}

	existing, err := store.ListPocEntries(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "POC library unavailable")
		return
	}
	seen := make(map[[32]byte]struct{}, len(existing)+len(normalized))
	for _, entry := range existing {
		seen[pocPackEntryKey(entry.Title, entry.Category, entry.Content)] = struct{}{}
	}
	fresh := make([]pocpack.CustomEntryInput, 0, len(normalized))
	skipped := 0
	for _, entry := range normalized {
		key := pocPackEntryKey(entry.Title, entry.Category, entry.Content)
		if _, duplicate := seen[key]; duplicate {
			skipped++
			continue
		}
		seen[key] = struct{}{}
		fresh = append(fresh, entry)
	}

	imported := 0
	if len(fresh) > 0 {
		created, err := store.CreatePocEntries(r.Context(), fresh)
		if err != nil {
			writePocWriteError(w, err)
			return
		}
		imported = len(created)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"received":           len(normalized),
		"imported":           imported,
		"skipped_duplicates": skipped,
	})
}

func writePocWriteError(w http.ResponseWriter, err error) {
	if errors.Is(err, pocpack.ErrPocEntryInvalid) {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeErr(w, http.StatusInternalServerError, "failed to save POC entry")
}

// createPocEntry adds an operator-authored entry to the library.
func (s *Server) createPocEntry(w http.ResponseWriter, r *http.Request) {
	store := s.pocStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "POC knowledge base storage is not connected")
		return
	}
	input, ok := decodePocEntryRequest(w, r)
	if !ok {
		return
	}
	entry, err := store.CreatePocEntry(r.Context(), input)
	if err != nil {
		writePocWriteError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": customPocEntry(*entry), "read_only": false})
}

// updatePocEntry edits an operator-authored entry. Embedded pack entries are
// immutable through the API and answer 409.
func (s *Server) updatePocEntry(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok, err := pocpack.Get(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "POC library unavailable")
		return
	} else if ok {
		writeErr(w, http.StatusConflict, "embedded POC entries are read-only")
		return
	}
	numericID, ok := parseCustomPocID(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "POC entry not found")
		return
	}
	store := s.pocStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "POC knowledge base storage is not connected")
		return
	}
	input, ok := decodePocEntryRequest(w, r)
	if !ok {
		return
	}
	entry, err := store.UpdatePocEntry(r.Context(), numericID, input)
	if err != nil {
		writePocWriteError(w, err)
		return
	}
	if entry == nil {
		writeErr(w, http.StatusNotFound, "POC entry not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": customPocEntry(*entry), "read_only": false})
}

// deletePocEntry removes an operator-authored entry. Embedded entries answer 409.
func (s *Server) deletePocEntry(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok, err := pocpack.Get(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "POC library unavailable")
		return
	} else if ok {
		writeErr(w, http.StatusConflict, "embedded POC entries are read-only")
		return
	}
	numericID, ok := parseCustomPocID(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "POC entry not found")
		return
	}
	store := s.pocStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "POC knowledge base storage is not connected")
		return
	}
	deleted, err := store.DeletePocEntry(r.Context(), numericID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to delete POC entry")
		return
	}
	if !deleted {
		writeErr(w, http.StatusNotFound, "POC entry not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

// pocExtraAdapter exposes the PostgreSQL-backed custom entries to the agent
// package, which cannot import server or db without an import cycle.
type pocExtraAdapter struct {
	store pocEntryStore
}

func (p pocExtraAdapter) ListPocEntries(ctx context.Context) ([]pocpack.Entry, error) {
	list, err := p.store.ListPocEntries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]pocpack.Entry, 0, len(list))
	for _, e := range list {
		out = append(out, customPocEntry(e))
	}
	return out, nil
}

func (p pocExtraAdapter) GetPocEntry(ctx context.Context, id string) (pocpack.Entry, bool, error) {
	n, ok := parseCustomPocID(id)
	if !ok {
		return pocpack.Entry{}, false, nil
	}
	entry, err := p.store.GetPocEntry(ctx, n)
	if err != nil || entry == nil {
		return pocpack.Entry{}, false, err
	}
	return customPocEntry(*entry), true, nil
}
