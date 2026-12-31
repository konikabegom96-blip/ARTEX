package server

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/corpus"
)

// WithKnowledgeDir opens the read-only packaged CVE and knowledge databases.
// Missing or malformed corpus files do not prevent the panel from starting:
// only the corpus endpoints report 503 until the files are installed.
func WithKnowledgeDir(dir string) Option {
	return func(s *Server) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			s.knowledgeErr = corpus.ErrNotConfigured
			return
		}
		store, err := corpus.Open(dir)
		if err != nil {
			s.knowledgeErr = err
			log.Printf("[knowledge] read-only corpus unavailable: %v", err)
			return
		}
		s.knowledgeStore = store
		s.knowledgeErr = nil
		if s.ctx != nil {
			go func() {
				<-s.ctx.Done()
				_ = store.Close()
			}()
		}
	}
}

func (s *Server) knowledgeStoreOr503(w http.ResponseWriter) (*corpus.Store, bool) {
	if s.knowledgeStore == nil {
		writeErr(w, http.StatusServiceUnavailable, "knowledge corpus is unavailable; install cve.db and knowledge.db in the configured knowledge directory")
		return nil, false
	}
	return s.knowledgeStore, true
}

func parseKnowledgePage(r *http.Request) (limit, offset int, err error) {
	query := r.URL.Query()
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil {
			return 0, 0, err
		}
	}
	if raw := strings.TrimSpace(query.Get("offset")); raw != "" {
		offset, err = strconv.Atoi(raw)
		if err != nil {
			return 0, 0, err
		}
	}
	return limit, offset, nil
}

func parseKnowledgeYear(r *http.Request) (*int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("year"))
	if raw == "" {
		return nil, nil
	}
	year, err := strconv.Atoi(raw)
	if err != nil {
		return nil, err
	}
	return &year, nil
}

func parseKnowledgeVerified(r *http.Request) (*bool, error) {
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("verified")))
	if raw == "" {
		return nil, nil
	}
	switch raw {
	case "1", "true":
		v := true
		return &v, nil
	case "0", "false":
		v := false
		return &v, nil
	default:
		return nil, errors.New("verified must be true or false")
	}
}

func writeKnowledgeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, corpus.ErrInvalidQuery):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, corpus.ErrNotFound):
		writeErr(w, http.StatusNotFound, "knowledge entry not found")
	case errors.Is(err, corpus.ErrUnavailable), errors.Is(err, corpus.ErrNotConfigured):
		writeErr(w, http.StatusServiceUnavailable, "knowledge corpus is unavailable")
	default:
		log.Printf("[knowledge] query failed: %v", err)
		writeErr(w, http.StatusInternalServerError, "knowledge query failed")
	}
}

// GET /api/knowledge/cves?q=&year=&vendor=&limit=&offset=
func (s *Server) knowledgeCVEList(w http.ResponseWriter, r *http.Request) {
	store, ok := s.knowledgeStoreOr503(w)
	if !ok {
		return
	}
	limit, offset, err := parseKnowledgePage(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "limit and offset must be integers")
		return
	}
	year, err := parseKnowledgeYear(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "year must be an integer")
		return
	}
	page, err := store.SearchCVEs(r.Context(), corpus.CVEQuery{
		Query:  strings.TrimSpace(r.URL.Query().Get("q")),
		Year:   year,
		Vendor: strings.TrimSpace(r.URL.Query().Get("vendor")),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// GET /api/knowledge/cves/{id}
func (s *Server) knowledgeCVEEntry(w http.ResponseWriter, r *http.Request) {
	store, ok := s.knowledgeStoreOr503(w)
	if !ok {
		return
	}
	entry, err := store.GetCVE(r.Context(), r.PathValue("id"))
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// GET /api/knowledge/pocs?q=&category=&kind=&verified=&limit=&offset=
func (s *Server) knowledgePOCList(w http.ResponseWriter, r *http.Request) {
	store, ok := s.knowledgeStoreOr503(w)
	if !ok {
		return
	}
	limit, offset, err := parseKnowledgePage(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "limit and offset must be integers")
		return
	}
	verified, err := parseKnowledgeVerified(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "verified must be true or false")
		return
	}
	page, err := store.SearchPOCs(r.Context(), corpus.POCQuery{
		Query:    strings.TrimSpace(r.URL.Query().Get("q")),
		Category: strings.TrimSpace(r.URL.Query().Get("category")),
		Kind:     strings.TrimSpace(r.URL.Query().Get("kind")),
		Verified: verified,
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// GET /api/knowledge/pocs/{id} accepts either the numeric row id or the stable
// text slug and returns only the public read-only projection.
func (s *Server) knowledgePOCEntry(w http.ResponseWriter, r *http.Request) {
	store, ok := s.knowledgeStoreOr503(w)
	if !ok {
		return
	}
	entry, err := store.GetPOC(r.Context(), r.PathValue("id"))
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}
