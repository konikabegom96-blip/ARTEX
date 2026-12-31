package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/nuclei"
)

// WithTemplateLibrary opens the generated read-only nuclei template index
// below dir. Missing or malformed indexes do not prevent startup; only the
// template API returns 503 until the operator builds the index.
func WithTemplateLibrary(dir string) Option {
	return func(s *Server) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			s.templateErr = nuclei.ErrUnavailable
			return
		}
		store, err := nuclei.OpenIndex(filepath.Join(dir, nuclei.IndexFile))
		if err != nil {
			s.templateErr = err
			log.Printf("[nuclei] read-only template index unavailable: %v", err)
			return
		}
		s.templateIndex = store
		s.templateErr = nil
		if s.ctx != nil {
			go func() {
				<-s.ctx.Done()
				_ = store.Close()
			}()
		}
	}
}

func (s *Server) nucleiStoreOr503(w http.ResponseWriter) (*nuclei.Store, bool) {
	if s.templateIndex == nil {
		writeErr(w, http.StatusServiceUnavailable, "nuclei template index is unavailable; build it from the bundled nuclei-templates directory")
		return nil, false
	}
	return s.templateIndex, true
}

func writeNucleiError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, nuclei.ErrInvalidQuery):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, nuclei.ErrNotFound):
		writeErr(w, http.StatusNotFound, "nuclei template not found")
	case errors.Is(err, nuclei.ErrUnavailable):
		writeErr(w, http.StatusServiceUnavailable, "nuclei template index is unavailable")
	default:
		log.Printf("[nuclei] template query failed: %v", err)
		writeErr(w, http.StatusInternalServerError, "nuclei template query failed")
	}
}

// GET /api/knowledge/nuclei?q=&severity=&family=&limit=&offset=
func (s *Server) nucleiTemplateList(w http.ResponseWriter, r *http.Request) {
	store, ok := s.nucleiStoreOr503(w)
	if !ok {
		return
	}
	limit, offset, err := parseKnowledgePage(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "limit and offset must be integers")
		return
	}
	page, err := store.Search(r.Context(), nuclei.Query{
		Query:    strings.TrimSpace(r.URL.Query().Get("q")),
		Severity: strings.TrimSpace(r.URL.Query().Get("severity")),
		Family:   strings.TrimSpace(r.URL.Query().Get("family")),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		writeNucleiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// GET /api/knowledge/nuclei/{id}
func (s *Server) nucleiTemplateEntry(w http.ResponseWriter, r *http.Request) {
	store, ok := s.nucleiStoreOr503(w)
	if !ok {
		return
	}
	entry, err := store.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeNucleiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// GET /api/knowledge/nuclei/{id}/download returns the complete raw YAML as an
// authenticated attachment. The detail endpoint only carries a bounded preview.
func (s *Server) nucleiTemplateDownload(w http.ResponseWriter, r *http.Request) {
	store, ok := s.nucleiStoreOr503(w)
	if !ok {
		return
	}
	raw, err := store.Raw(r.Context(), r.PathValue("id"))
	if err != nil {
		writeNucleiError(w, err)
		return
	}
	filename := safeTemplateFilename(raw.ID)
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Content-Length", strconv.Itoa(len(raw.RawYAML)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(raw.RawYAML))
}

func safeTemplateFilename(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		b.WriteString("template")
	}
	b.WriteString(".yaml")
	return b.String()
}
