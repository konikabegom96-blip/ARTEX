package nuclei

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
	// DefaultLimit and MaxLimit bound list responses.
	DefaultLimit = 20
	MaxLimit     = 100

	maxSearchRunes   = 256
	maxFilterRunes   = 64
	maxIdentifierLen = 256
	// PreviewChars bounds the raw YAML sent with the detail response. The full
	// file remains available from the authenticated download API.
	PreviewChars = 1 << 18
)

var (
	// ErrUnavailable means the generated template index is missing or malformed.
	ErrUnavailable = errors.New("nuclei template index is unavailable")
	// ErrInvalidQuery means a caller supplied an invalid filter or page.
	ErrInvalidQuery = errors.New("invalid nuclei template query")
	// ErrNotFound means the requested template ID does not exist.
	ErrNotFound = errors.New("nuclei template not found")
)

// Facet is one filter option with its dataset-wide count.
type Facet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Query is a search over the generated nuclei template index.
type Query struct {
	Query    string
	Severity string
	Family   string
	Limit    int
	Offset   int
}

// Item is the list projection of one template.
type Item struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Severity    string   `json:"severity"`
	Family      string   `json:"family"`
	CVSSScore   string   `json:"cvss_score"`
	Tags        []string `json:"tags"`
	Authors     []string `json:"authors"`
	CWEIDs      []string `json:"cwe_ids"`
}

// List is a page of template results plus dataset-wide counts.
type List struct {
	Items        []Item  `json:"items"`
	Total        int     `json:"total"`
	Limit        int     `json:"limit"`
	Offset       int     `json:"offset"`
	DatasetTotal int     `json:"dataset_total"`
	Severities   []Facet `json:"severities"`
	Families     []Facet `json:"families"`
}

// Detail adds the read-only template body and provenance to a list item.
type Detail struct {
	Item
	References []string `json:"references"`
	FilePath   string   `json:"file_path"`
	SHA256     string   `json:"sha256"`
	RawYAML    string   `json:"raw_yaml"`
	RawSize    int      `json:"raw_size"`
	Truncated  bool     `json:"truncated"`
}

// RawTemplate is the full raw template returned by the download API.
type RawTemplate struct {
	ID       string
	RawYAML  string
	SHA256   string
	FilePath string
}

// Store is a read-only handle to the generated index.
type Store struct {
	db         *sql.DB
	total      int
	severities []Facet
	families   []Facet
	closeOnce  sync.Once
	closeErr   error
}

// OpenIndex opens a generated nucleus template index read-only. It validates
// the schema version, FTS table and template table before returning the store.
func OpenIndex(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("%w: index path is empty", ErrUnavailable)
	}
	db, err := openReadOnly(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var rawVersion string
	if err := db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&rawVersion); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: schema version: %v", ErrUnavailable, err)
	}
	version, err := strconv.Atoi(rawVersion)
	if err != nil || version != Version {
		_ = db.Close()
		return nil, fmt.Errorf("%w: unsupported template index version %q", ErrUnavailable, rawVersion)
	}
	for _, query := range []string{
		`SELECT rowid FROM templates_fts LIMIT 1`,
		`SELECT id FROM templates LIMIT 1`,
	} {
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("%w: schema validation: %v", ErrUnavailable, err)
		}
		if err := rows.Close(); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("%w: schema validation: %v", ErrUnavailable, err)
		}
	}
	store := &Store{db: db}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM templates`).Scan(&store.total); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: count templates: %v", ErrUnavailable, err)
	}
	store.severities, err = store.loadFacets(ctx, "severity")
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	store.families, err = store.loadFacets(ctx, "family")
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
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

// Close releases the read-only index handle. It is safe to call repeatedly.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		if s.db != nil {
			s.closeErr = s.db.Close()
		}
	})
	return s.closeErr
}

func (s *Store) loadFacets(ctx context.Context, column string) ([]Facet, error) {
	query := ""
	switch column {
	case "severity":
		query = `SELECT severity, COUNT(*) FROM templates GROUP BY severity
			ORDER BY CASE severity
				WHEN 'critical' THEN 5 WHEN 'high' THEN 4 WHEN 'medium' THEN 3
				WHEN 'low' THEN 2 WHEN 'info' THEN 1 ELSE 0 END DESC, severity ASC`
	case "family":
		query = `SELECT family, COUNT(*) FROM templates GROUP BY family ORDER BY COUNT(*) DESC, family ASC`
	default:
		return nil, fmt.Errorf("%w: unsupported facet", ErrUnavailable)
	}
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("%w: load facets: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	facets := make([]Facet, 0, 16)
	for rows.Next() {
		var facet Facet
		if err := rows.Scan(&facet.Name, &facet.Count); err != nil {
			return nil, fmt.Errorf("%w: scan facet: %v", ErrUnavailable, err)
		}
		facets = append(facets, facet)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: iterate facets: %v", ErrUnavailable, err)
	}
	return facets, nil
}

const severityRank = `CASE t.severity
	WHEN 'critical' THEN 5 WHEN 'high' THEN 4 WHEN 'medium' THEN 3
	WHEN 'low' THEN 2 WHEN 'info' THEN 1 ELSE 0 END`

// Search searches template metadata and raw YAML through FTS5. User text never
// reaches the MATCH grammar as operators, and non-segmented scripts use a
// parameterized literal LIKE fallback.
func (s *Store) Search(ctx context.Context, q Query) (List, error) {
	limit, offset, err := pageBounds(q.Limit, q.Offset)
	if err != nil {
		return List{}, err
	}
	plan, err := parseSearch(q.Query)
	if err != nil {
		return List{}, err
	}
	severity := strings.ToLower(strings.TrimSpace(q.Severity))
	family := strings.ToLower(strings.TrimSpace(q.Family))
	if utf8.RuneCountInString(severity) > maxFilterRunes || utf8.RuneCountInString(family) > maxFilterRunes {
		return List{}, fmt.Errorf("%w: filter is too long", ErrInvalidQuery)
	}

	var joins, conditions []string
	var args []any
	if plan.ftsQuery != "" {
		joins = append(joins, "JOIN templates_fts ON templates_fts.rowid = t.rowid")
		conditions = append(conditions, "templates_fts MATCH ?")
		args = append(args, plan.ftsQuery)
	}
	for _, term := range plan.likeTerms {
		pattern := likePattern(term)
		conditions = append(conditions,
			`(t.id LIKE ? ESCAPE '\' OR t.name LIKE ? ESCAPE '\' OR t.description LIKE ? ESCAPE '\' OR t.tags LIKE ? ESCAPE '\' OR t.authors LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern, pattern, pattern, pattern)
	}
	if severity != "" {
		conditions = append(conditions, "t.severity = ?")
		args = append(args, severity)
	}
	if family != "" {
		conditions = append(conditions, "t.family = ?")
		args = append(args, family)
	}
	from := " FROM templates t " + strings.Join(joins, " ")
	where := joinWhere(conditions)

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*)"+from+where, args...).Scan(&total); err != nil {
		return List{}, fmt.Errorf("count nuclei templates: %w", err)
	}
	order := " ORDER BY " + severityRank + " DESC, t.name COLLATE NOCASE ASC, t.id ASC"
	if plan.ftsQuery != "" {
		order = " ORDER BY bm25(templates_fts), " + severityRank + " DESC, t.name COLLATE NOCASE ASC, t.id ASC"
	}
	const listColumns = `t.id, t.name, t.description, t.severity, t.family, t.cvss_score, t.tags, t.authors, t.cwe_ids`
	query := "SELECT " + listColumns + from + where + order + " LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return List{}, fmt.Errorf("query nuclei templates: %w", err)
	}
	defer rows.Close()

	items := make([]Item, 0, limit)
	for rows.Next() {
		var item Item
		var tagsRaw, authorsRaw, cwesRaw string
		if err := rows.Scan(&item.ID, &item.Name, &item.Description, &item.Severity, &item.Family,
			&item.CVSSScore, &tagsRaw, &authorsRaw, &cwesRaw); err != nil {
			return List{}, fmt.Errorf("scan nuclei template: %w", err)
		}
		item.Tags = decodeStrings(tagsRaw)
		item.Authors = decodeStrings(authorsRaw)
		item.CWEIDs = decodeStrings(cwesRaw)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return List{}, fmt.Errorf("iterate nuclei templates: %w", err)
	}
	return List{
		Items:        items,
		Total:        total,
		Limit:        limit,
		Offset:       offset,
		DatasetTotal: s.total,
		Severities:   s.severities,
		Families:     s.families,
	}, nil
}

// Get returns one template's public metadata and raw YAML. The content is
// returned as data only and is never interpreted or executed.
func (s *Store) Get(ctx context.Context, id string) (Detail, error) {
	id = strings.TrimSpace(id)
	if id == "" || utf8.RuneCountInString(id) > maxIdentifierLen {
		return Detail{}, fmt.Errorf("%w: invalid template identifier", ErrInvalidQuery)
	}
	var detail Detail
	var tagsRaw, authorsRaw, cwesRaw, referencesRaw string
	err := s.db.QueryRowContext(ctx, `
SELECT t.id, t.name, t.description, t.severity, t.family, t.cvss_score,
       t.tags, t.authors, t.cwe_ids, t.references_json, t.file_path, t.sha256,
       length(CAST(t.raw_yaml AS BLOB)),
       CASE WHEN length(CAST(t.raw_yaml AS BLOB)) > ?
            THEN substr(t.raw_yaml, 1, ?) ELSE t.raw_yaml END
FROM templates t WHERE t.id COLLATE NOCASE = ? LIMIT 1`, PreviewChars, PreviewChars, id,
	).Scan(&detail.ID, &detail.Name, &detail.Description, &detail.Severity, &detail.Family,
		&detail.CVSSScore, &tagsRaw, &authorsRaw, &cwesRaw, &referencesRaw,
		&detail.FilePath, &detail.SHA256, &detail.RawSize, &detail.RawYAML)
	if errors.Is(err, sql.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("query nuclei template detail: %w", err)
	}
	detail.Tags = decodeStrings(tagsRaw)
	detail.Authors = decodeStrings(authorsRaw)
	detail.CWEIDs = decodeStrings(cwesRaw)
	detail.References = safeReferences(decodeStrings(referencesRaw))
	detail.Truncated = detail.RawSize > PreviewChars
	return detail, nil
}

// Raw returns the complete untrusted YAML for authenticated download. It is
// intentionally separate from Get so routine detail responses stay bounded.
func (s *Store) Raw(ctx context.Context, id string) (RawTemplate, error) {
	id = strings.TrimSpace(id)
	if id == "" || utf8.RuneCountInString(id) > maxIdentifierLen {
		return RawTemplate{}, fmt.Errorf("%w: invalid template identifier", ErrInvalidQuery)
	}
	var raw RawTemplate
	err := s.db.QueryRowContext(ctx, `
SELECT t.id, t.raw_yaml, t.sha256, t.file_path
FROM templates t WHERE t.id COLLATE NOCASE = ? LIMIT 1`, id,
	).Scan(&raw.ID, &raw.RawYAML, &raw.SHA256, &raw.FilePath)
	if errors.Is(err, sql.ErrNoRows) {
		return RawTemplate{}, ErrNotFound
	}
	if err != nil {
		return RawTemplate{}, fmt.Errorf("query raw nuclei template: %w", err)
	}
	return raw, nil
}

func decodeStrings(raw string) []string {
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil || values == nil {
		return []string{}
	}
	return values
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

func isHTTPReference(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}
