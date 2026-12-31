// Package corpus exposes the read-only vulnerability corpus and technique
// library shipped with the Windows 0.4.5 package. It opens the SQLite files in
// immutable read-only mode and never executes any content they contain.
package corpus

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const (
	// DefaultLimit and MaxLimit bound every list response. The transport layer
	// also validates them so a malformed request gets a 400, not a silent clamp.
	DefaultLimit = 20
	MaxLimit     = 100

	maxSearchRunes     = 256
	maxVendorRunes     = 128
	maxFilterRunes     = 64
	maxIdentifierRunes = 256
)

var (
	// ErrNotConfigured means no corpus directory was supplied.
	ErrNotConfigured = errors.New("knowledge corpus directory is not configured")
	// ErrUnavailable means the corpus is missing, unreadable, or malformed.
	ErrUnavailable = errors.New("knowledge corpus is unavailable")
	// ErrInvalidQuery means a caller supplied an invalid filter or page.
	ErrInvalidQuery = errors.New("invalid knowledge query")
	// ErrNotFound means the requested CVE or knowledge entry does not exist.
	ErrNotFound = errors.New("knowledge entry not found")
)

// Facet is one filter option with its dataset-wide count.
type Facet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// CVEQuery is a search over the offline CVE corpus.
type CVEQuery struct {
	Query  string
	Year   *int
	Vendor string
	Limit  int
	Offset int
}

// CVEListItem is the safe list projection of one CVE.
type CVEListItem struct {
	ID          string `json:"id"`
	Year        int    `json:"year"`
	Vendor      string `json:"vendor"`
	Products    string `json:"products"`
	Published   string `json:"published"`
	Description string `json:"description"`
}

// CVEList is a page of CVE search results plus immutable dataset metadata.
type CVEList struct {
	Items        []CVEListItem `json:"items"`
	Total        int           `json:"total"`
	Limit        int           `json:"limit"`
	Offset       int           `json:"offset"`
	DatasetTotal int           `json:"dataset_total"`
	YearMin      int           `json:"year_min"`
	YearMax      int           `json:"year_max"`
}

// CVEEntry is the full, public detail projection of one CVE. References are
// parsed from the stored JSON array and filtered to http(s) URLs.
type CVEEntry struct {
	CVEListItem
	References []string `json:"references"`
}

// POCQuery is a search over the bundled knowledge/technique database.
type POCQuery struct {
	Query    string
	Category string
	Kind     string
	Verified *bool
	Limit    int
	Offset   int
}

// POCListItem is the list projection. Historical engagement, asset, usage and
// verification-note columns are deliberately not selected or serialized.
type POCListItem struct {
	ID          int64    `json:"id"`
	Code        string   `json:"code"`
	Title       string   `json:"title"`
	Kind        string   `json:"kind"`
	Category    string   `json:"category"`
	CVE         string   `json:"cve"`
	Component   string   `json:"component"`
	Versions    string   `json:"versions"`
	Severity    string   `json:"severity"`
	Language    string   `json:"language"`
	Source      string   `json:"source"`
	Verified    bool     `json:"verified"`
	Tags        []string `json:"tags"`
	Description string   `json:"description"`
	UpdatedAt   string   `json:"updated_at"`
}

// POCList is a page of knowledge entries with dataset-wide facets.
type POCList struct {
	Items         []POCListItem `json:"items"`
	Total         int           `json:"total"`
	Limit         int           `json:"limit"`
	Offset        int           `json:"offset"`
	DatasetTotal  int           `json:"dataset_total"`
	VerifiedTotal int           `json:"verified_total"`
	Categories    []Facet       `json:"categories"`
	Kinds         []Facet       `json:"kinds"`
}

// POCEntry is the read-only reference detail. It intentionally omits the
// database's historical engagement/asset metadata and verification notes.
type POCEntry struct {
	POCListItem
	SourceURL string `json:"source_url"`
	Usage     string `json:"usage"`
	Content   string `json:"content"`
	Path      string `json:"path"`
	CreatedAt string `json:"created_at"`
}

// Store holds immutable read-only handles to both SQLite corpora.
type Store struct {
	cveDB *sql.DB
	pocDB *sql.DB

	datasetTotal int
	yearMin      int
	yearMax      int
	pocTotal     int
	pocVerified  int

	closeOnce sync.Once
	closeErr  error
}

// Open opens cve.db and knowledge.db below dir. It never creates or modifies
// either file. A missing or malformed corpus is reported with ErrUnavailable so
// the HTTP layer can serve an explicit 503 instead of failing server startup.
func Open(dir string) (*Store, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, ErrNotConfigured
	}
	dir = filepath.Clean(dir)

	cveDB, err := openReadOnly(filepath.Join(dir, "cve.db"))
	if err != nil {
		return nil, fmt.Errorf("%w: cve database: %v", ErrUnavailable, err)
	}
	pocDB, err := openReadOnly(filepath.Join(dir, "knowledge.db"))
	if err != nil {
		_ = cveDB.Close()
		return nil, fmt.Errorf("%w: knowledge database: %v", ErrUnavailable, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := validateSchema(ctx, cveDB, "SELECT rowid FROM cve_fts LIMIT 1", "SELECT id FROM cve LIMIT 1"); err != nil {
		_ = cveDB.Close()
		_ = pocDB.Close()
		return nil, fmt.Errorf("%w: cve schema: %v", ErrUnavailable, err)
	}
	if err := validateSchema(ctx, pocDB, "SELECT rowid FROM poc_fts LIMIT 1", "SELECT id FROM poc LIMIT 1"); err != nil {
		_ = cveDB.Close()
		_ = pocDB.Close()
		return nil, fmt.Errorf("%w: knowledge schema: %v", ErrUnavailable, err)
	}

	s := &Store{cveDB: cveDB, pocDB: pocDB}
	var minYear, maxYear sql.NullInt64
	if err := cveDB.QueryRowContext(ctx, "SELECT COUNT(*), MIN(year), MAX(year) FROM cve").Scan(&s.datasetTotal, &minYear, &maxYear); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("%w: cve metadata: %v", ErrUnavailable, err)
	}
	if minYear.Valid {
		s.yearMin = int(minYear.Int64)
	}
	if maxYear.Valid {
		s.yearMax = int(maxYear.Int64)
	}
	if err := pocDB.QueryRowContext(ctx,
		"SELECT COUNT(*), COALESCE(SUM(CASE WHEN verified = 1 THEN 1 ELSE 0 END), 0) FROM poc",
	).Scan(&s.pocTotal, &s.pocVerified); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("%w: knowledge metadata: %v", ErrUnavailable, err)
	}
	return s, nil
}

func openReadOnly(path string) (*sql.DB, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	slashPath := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	u := url.URL{Scheme: "file", Path: slashPath}
	q := u.Query()
	q.Set("mode", "ro")
	q.Set("immutable", "1")
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func validateSchema(ctx context.Context, db *sql.DB, queries ...string) error {
	for _, query := range queries {
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}

// Close releases both read-only database handles. It is safe to call repeatedly.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		var errs []error
		if s.cveDB != nil {
			if err := s.cveDB.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		if s.pocDB != nil {
			if err := s.pocDB.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		s.closeErr = errors.Join(errs...)
	})
	return s.closeErr
}

// SearchCVEs searches the FTS5 index, with a literal substring fallback for
// scripts that unicode61 does not word-segment (Han/Kana/Hangul). All values are
// bound parameters; search operators supplied by the user are treated as text.
func (s *Store) SearchCVEs(ctx context.Context, q CVEQuery) (CVEList, error) {
	limit, offset, err := pageBounds(q.Limit, q.Offset)
	if err != nil {
		return CVEList{}, err
	}
	plan, err := parseSearch(q.Query)
	if err != nil {
		return CVEList{}, err
	}
	vendor := strings.TrimSpace(q.Vendor)
	if utf8.RuneCountInString(vendor) > maxVendorRunes {
		return CVEList{}, fmt.Errorf("%w: vendor filter is too long", ErrInvalidQuery)
	}
	if q.Year != nil && (*q.Year < 1900 || *q.Year > 2100) {
		return CVEList{}, fmt.Errorf("%w: year is outside 1900-2100", ErrInvalidQuery)
	}

	var joins, conditions []string
	var args []any
	if plan.ftsQuery != "" {
		joins = append(joins, "JOIN cve_fts ON cve_fts.rowid = c.rowid")
		conditions = append(conditions, "cve_fts MATCH ?")
		args = append(args, plan.ftsQuery)
	}
	for _, term := range plan.likeTerms {
		pattern := likePattern(term)
		conditions = append(conditions, "(c.id LIKE ? ESCAPE '\\' OR c.vendor LIKE ? ESCAPE '\\' OR c.products LIKE ? ESCAPE '\\' OR c.desc LIKE ? ESCAPE '\\')")
		args = append(args, pattern, pattern, pattern, pattern)
	}
	if q.Year != nil {
		conditions = append(conditions, "c.year = ?")
		args = append(args, *q.Year)
	}
	if vendor != "" {
		conditions = append(conditions, "c.vendor LIKE ? ESCAPE '\\'")
		args = append(args, likePattern(vendor))
	}

	from := " FROM cve c " + strings.Join(joins, " ")
	where := joinWhere(conditions)
	var total int
	if err := s.cveDB.QueryRowContext(ctx, "SELECT COUNT(*)"+from+where, args...).Scan(&total); err != nil {
		return CVEList{}, fmt.Errorf("count CVEs: %w", err)
	}

	order := " ORDER BY c.year DESC, c.published DESC, c.id ASC"
	if plan.ftsQuery != "" {
		order = " ORDER BY bm25(cve_fts), c.year DESC, c.published DESC, c.id ASC"
	}
	query := "SELECT c.id, COALESCE(c.year, 0), COALESCE(c.vendor, ''), COALESCE(c.products, ''), COALESCE(c.published, ''), COALESCE(c.desc, '')" +
		from + where + order + " LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.cveDB.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return CVEList{}, fmt.Errorf("query CVEs: %w", err)
	}
	defer rows.Close()

	items := make([]CVEListItem, 0, limit)
	for rows.Next() {
		var item CVEListItem
		if err := rows.Scan(&item.ID, &item.Year, &item.Vendor, &item.Products, &item.Published, &item.Description); err != nil {
			return CVEList{}, fmt.Errorf("scan CVE: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return CVEList{}, fmt.Errorf("iterate CVEs: %w", err)
	}
	return CVEList{
		Items:        items,
		Total:        total,
		Limit:        limit,
		Offset:       offset,
		DatasetTotal: s.datasetTotal,
		YearMin:      s.yearMin,
		YearMax:      s.yearMax,
	}, nil
}

// GetCVE returns the detail projection for an exact CVE identifier.
func (s *Store) GetCVE(ctx context.Context, id string) (CVEEntry, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" || utf8.RuneCountInString(id) > maxIdentifierRunes {
		return CVEEntry{}, fmt.Errorf("%w: invalid CVE identifier", ErrInvalidQuery)
	}
	var entry CVEEntry
	var refsRaw string
	err := s.cveDB.QueryRowContext(ctx,
		"SELECT c.id, COALESCE(c.year, 0), COALESCE(c.vendor, ''), COALESCE(c.products, ''), COALESCE(c.published, ''), COALESCE(c.desc, ''), COALESCE(c.refs, '') FROM cve c WHERE c.id = ?",
		id,
	).Scan(&entry.ID, &entry.Year, &entry.Vendor, &entry.Products, &entry.Published, &entry.Description, &refsRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return CVEEntry{}, ErrNotFound
	}
	if err != nil {
		return CVEEntry{}, fmt.Errorf("query CVE detail: %w", err)
	}
	entry.References = parseReferences(refsRaw)
	return entry, nil
}

// SearchPOCs searches the knowledge/technique database. Private historical
// columns (engagement, target asset, verification note, used_on, found_by_agent)
// are not part of any query or response.
func (s *Store) SearchPOCs(ctx context.Context, q POCQuery) (POCList, error) {
	limit, offset, err := pageBounds(q.Limit, q.Offset)
	if err != nil {
		return POCList{}, err
	}
	plan, err := parseSearch(q.Query)
	if err != nil {
		return POCList{}, err
	}
	category := strings.TrimSpace(q.Category)
	kind := strings.TrimSpace(q.Kind)
	if utf8.RuneCountInString(category) > maxFilterRunes || utf8.RuneCountInString(kind) > maxFilterRunes {
		return POCList{}, fmt.Errorf("%w: filter is too long", ErrInvalidQuery)
	}

	var joins, conditions []string
	var args []any
	if plan.ftsQuery != "" {
		joins = append(joins, "JOIN poc_fts ON p.id = CAST(poc_fts.poc_id AS INTEGER)")
		conditions = append(conditions, "poc_fts MATCH ?")
		args = append(args, plan.ftsQuery)
	}
	for _, term := range plan.likeTerms {
		pattern := likePattern(term)
		conditions = append(conditions, "(p.title LIKE ? ESCAPE '\\' OR p.cve LIKE ? ESCAPE '\\' OR p.component LIKE ? ESCAPE '\\' OR p.versions LIKE ? ESCAPE '\\' OR p.tags LIKE ? ESCAPE '\\' OR p.description LIKE ? ESCAPE '\\' OR p.content LIKE ? ESCAPE '\\')")
		args = append(args, pattern, pattern, pattern, pattern, pattern, pattern, pattern)
	}
	if category != "" {
		conditions = append(conditions, "p.category = ?")
		args = append(args, category)
	}
	if kind != "" {
		conditions = append(conditions, "p.kind = ?")
		args = append(args, kind)
	}
	if q.Verified != nil {
		conditions = append(conditions, "COALESCE(p.verified, 0) = ?")
		v := 0
		if *q.Verified {
			v = 1
		}
		args = append(args, v)
	}

	from := " FROM poc p " + strings.Join(joins, " ")
	where := joinWhere(conditions)
	var total int
	if err := s.pocDB.QueryRowContext(ctx, "SELECT COUNT(*)"+from+where, args...).Scan(&total); err != nil {
		return POCList{}, fmt.Errorf("count knowledge entries: %w", err)
	}
	order := " ORDER BY COALESCE(p.verified, 0) DESC, p.updated_at DESC, p.id DESC"
	if plan.ftsQuery != "" {
		order = " ORDER BY bm25(poc_fts), COALESCE(p.verified, 0) DESC, p.updated_at DESC, p.id DESC"
	}
	const listColumns = `p.id, p.code, COALESCE(p.title, ''), COALESCE(p.kind, ''), COALESCE(p.category, ''), COALESCE(p.cve, ''), COALESCE(p.component, ''), COALESCE(p.versions, ''), COALESCE(p.severity, ''), COALESCE(p.language, ''), COALESCE(p.source, ''), COALESCE(p.verified, 0), COALESCE(p.tags, ''), COALESCE(p.description, ''), COALESCE(p.updated_at, '')`
	query := "SELECT " + listColumns + from + where + order + " LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.pocDB.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return POCList{}, fmt.Errorf("query knowledge entries: %w", err)
	}
	defer rows.Close()

	items := make([]POCListItem, 0, limit)
	for rows.Next() {
		item, err := scanPOCListItem(rows)
		if err != nil {
			return POCList{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return POCList{}, fmt.Errorf("iterate knowledge entries: %w", err)
	}
	categories, err := s.facets(ctx, "category")
	if err != nil {
		return POCList{}, err
	}
	kinds, err := s.facets(ctx, "kind")
	if err != nil {
		return POCList{}, err
	}
	return POCList{
		Items:         items,
		Total:         total,
		Limit:         limit,
		Offset:        offset,
		DatasetTotal:  s.pocTotal,
		VerifiedTotal: s.pocVerified,
		Categories:    categories,
		Kinds:         kinds,
	}, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanPOCListItem(row rowScanner) (POCListItem, error) {
	var item POCListItem
	var verified int
	var tags string
	if err := row.Scan(&item.ID, &item.Code, &item.Title, &item.Kind, &item.Category, &item.CVE, &item.Component, &item.Versions, &item.Severity, &item.Language, &item.Source, &verified, &tags, &item.Description, &item.UpdatedAt); err != nil {
		return POCListItem{}, fmt.Errorf("scan knowledge entry: %w", err)
	}
	item.Verified = verified != 0
	item.Tags = splitTags(tags)
	return item, nil
}

// GetPOC resolves either the numeric row id or the stable text code. The detail
// projection is read-only and excludes historical engagement/asset metadata.
func (s *Store) GetPOC(ctx context.Context, ref string) (POCEntry, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" || utf8.RuneCountInString(ref) > maxIdentifierRunes {
		return POCEntry{}, fmt.Errorf("%w: invalid knowledge entry identifier", ErrInvalidQuery)
	}
	const detailColumns = `p.id, p.code, COALESCE(p.title, ''), COALESCE(p.kind, ''), COALESCE(p.category, ''), COALESCE(p.cve, ''), COALESCE(p.component, ''), COALESCE(p.versions, ''), COALESCE(p.severity, ''), COALESCE(p.language, ''), COALESCE(p.source, ''), COALESCE(p.verified, 0), COALESCE(p.tags, ''), COALESCE(p.description, ''), COALESCE(p.updated_at, ''), COALESCE(p.source_url, ''), COALESCE(p.usage, ''), COALESCE(p.content, ''), COALESCE(p.path, ''), COALESCE(p.created_at, '')`
	const base = "SELECT " + detailColumns + " FROM poc p "
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil && id > 0 {
		entry, err := scanPOCDetail(s.pocDB.QueryRowContext(ctx, base+"WHERE p.id = ? LIMIT 1", id))
		if err == nil {
			return entry, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return POCEntry{}, fmt.Errorf("query knowledge entry: %w", err)
		}
	}
	entry, err := scanPOCDetail(s.pocDB.QueryRowContext(ctx, base+"WHERE p.code = ? LIMIT 1", ref))
	if errors.Is(err, sql.ErrNoRows) {
		return POCEntry{}, ErrNotFound
	}
	if err != nil {
		return POCEntry{}, fmt.Errorf("query knowledge entry by code: %w", err)
	}
	return entry, nil
}

func scanPOCDetail(row rowScanner) (POCEntry, error) {
	var entry POCEntry
	var verified int
	var tags string
	if err := row.Scan(&entry.ID, &entry.Code, &entry.Title, &entry.Kind, &entry.Category, &entry.CVE, &entry.Component, &entry.Versions, &entry.Severity, &entry.Language, &entry.Source, &verified, &tags, &entry.Description, &entry.UpdatedAt, &entry.SourceURL, &entry.Usage, &entry.Content, &entry.Path, &entry.CreatedAt); err != nil {
		return POCEntry{}, err
	}
	entry.Verified = verified != 0
	entry.Tags = splitTags(tags)
	return entry, nil
}

func (s *Store) facets(ctx context.Context, column string) ([]Facet, error) {
	// column is chosen only from the two internal constants below.
	var query string
	switch column {
	case "category":
		query = "SELECT category, COUNT(*) FROM poc WHERE category IS NOT NULL AND TRIM(category) <> '' GROUP BY category ORDER BY COUNT(*) DESC, category ASC"
	case "kind":
		query = "SELECT kind, COUNT(*) FROM poc WHERE kind IS NOT NULL AND TRIM(kind) <> '' GROUP BY kind ORDER BY COUNT(*) DESC, kind ASC"
	default:
		return nil, fmt.Errorf("%w: unsupported facet", ErrInvalidQuery)
	}
	rows, err := s.pocDB.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query knowledge facets: %w", err)
	}
	defer rows.Close()
	facets := make([]Facet, 0, 24)
	for rows.Next() {
		var facet Facet
		if err := rows.Scan(&facet.Name, &facet.Count); err != nil {
			return nil, fmt.Errorf("scan knowledge facet: %w", err)
		}
		facets = append(facets, facet)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate knowledge facets: %w", err)
	}
	return facets, nil
}

func pageBounds(limit, offset int) (int, int, error) {
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 1 || limit > MaxLimit {
		return 0, 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrInvalidQuery, MaxLimit)
	}
	if offset < 0 {
		return 0, 0, fmt.Errorf("%w: offset must not be negative", ErrInvalidQuery)
	}
	return limit, offset, nil
}

type searchPlan struct {
	ftsQuery  string
	likeTerms []string
}

// parseSearch turns user text into a safe FTS5 query and a small set of literal
// LIKE terms. FTS operators/punctuation from the caller never reach the MATCH
// grammar unquoted. Prefix matching keeps partial product/vendor searches useful.
func parseSearch(raw string) (searchPlan, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return searchPlan{}, nil
	}
	if utf8.RuneCountInString(raw) > maxSearchRunes {
		return searchPlan{}, fmt.Errorf("%w: search text is too long", ErrInvalidQuery)
	}
	var plan searchPlan
	var ftsTokens []string
	var term []rune
	termScript := 0
	flush := func() {
		if len(term) == 0 {
			return
		}
		text := string(term)
		if termScript == 2 {
			plan.likeTerms = append(plan.likeTerms, text)
		} else {
			ftsTokens = append(ftsTokens, text)
		}
		term = term[:0]
		termScript = 0
	}
	for _, r := range raw {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		script := 1
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			script = 2
		}
		if termScript != 0 && termScript != script {
			flush()
		}
		termScript = script
		term = append(term, r)
	}
	flush()
	if len(ftsTokens) == 0 && len(plan.likeTerms) == 0 {
		return searchPlan{}, fmt.Errorf("%w: search text has no searchable characters", ErrInvalidQuery)
	}
	quoted := make([]string, 0, len(ftsTokens))
	for _, token := range ftsTokens {
		quoted = append(quoted, `"`+strings.ReplaceAll(token, `"`, `""`)+`"*`)
	}
	plan.ftsQuery = strings.Join(quoted, " AND ")
	return plan, nil
}

func joinWhere(conditions []string) string {
	if len(conditions) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(conditions, " AND ")
}

func likePattern(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	value = strings.ReplaceAll(value, `_`, `\_`)
	return "%" + value + "%"
}

func splitTags(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；'
	})
	tags := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, ok := seen[part]; ok {
			continue
		}
		seen[part] = struct{}{}
		tags = append(tags, part)
	}
	return tags
}

func parseReferences(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var decoded []string
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return []string{}
	}
	references := make([]string, 0, len(decoded))
	seen := make(map[string]struct{}, len(decoded))
	for _, candidate := range decoded {
		candidate = strings.TrimSpace(candidate)
		u, err := url.Parse(candidate)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}
		references = append(references, candidate)
	}
	return references
}
