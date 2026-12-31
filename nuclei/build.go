// Package nuclei builds and serves a read-only search index over the bundled
// nuclei-templates YAML collection. It never executes a template.
package nuclei

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	// IndexFile is the default filename for the generated template index.
	IndexFile = "nuclei.db"
	// Version identifies the current index schema and parser output.
	Version = 1

	// One generated WordPress plugin-detection template is ~9.6 MiB. Keep a
	// generous bound while still protecting the builder from arbitrary files.
	maxTemplateFileBytes = 32 << 20
)

// BuildStats describes what a Build pass scanned and indexed.
type BuildStats struct {
	YAMLFiles    int
	Templates    int
	Skipped      int
	ParseErrors  int
	LargeFiles   int
	FirstProblem string
	Bytes        int64
	Duration     time.Duration
}

// Template is the full parse result for one nuclei template.
type Template struct {
	ID          string
	Name        string
	Description string
	Severity    string
	Family      string
	Tags        []string
	Authors     []string
	CWEIDs      []string
	CVSSScore   string
	References  []string
	FilePath    string
	SHA256      string
	RawYAML     string
}

// Build parses every .yaml/.yml file below templatesDir and writes a new
// read-only index at outPath. Non-template YAML files (profiles, mapping
// helpers) are skipped; files with top-level id but unusable info are counted
// as parse errors. Existing template IDs must be unique.
func Build(ctx context.Context, templatesDir, outPath string) (BuildStats, error) {
	templatesDir = strings.TrimSpace(templatesDir)
	outPath = strings.TrimSpace(outPath)
	if templatesDir == "" || outPath == "" {
		return BuildStats{}, fmt.Errorf("%w: templates directory and output path are required", ErrInvalidQuery)
	}
	info, err := os.Stat(templatesDir)
	if err != nil {
		return BuildStats{}, err
	}
	if !info.IsDir() {
		return BuildStats{}, fmt.Errorf("%s is not a directory", templatesDir)
	}
	started := time.Now()
	var stats BuildStats
	entries := make([]Template, 0, 14000)
	seen := make(map[string]string, 14000)

	err = filepath.WalkDir(templatesDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}
		stats.YAMLFiles++
		fileInfo, err := entry.Info()
		if err != nil {
			return err
		}
		if fileInfo.Mode()&fs.ModeSymlink != 0 {
			stats.Skipped++
			return nil
		}
		if fileInfo.Size() > maxTemplateFileBytes {
			stats.Skipped++
			stats.LargeFiles++
			if stats.FirstProblem == "" {
				stats.FirstProblem = "file exceeds size limit: " + path
			}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		template, ok, parseErr := parseTemplate(data)
		if parseErr != nil {
			stats.Skipped++
			stats.ParseErrors++
			if stats.FirstProblem == "" {
				stats.FirstProblem = path + ": " + parseErr.Error()
			}
			return nil
		}
		if !ok {
			stats.Skipped++
			return nil
		}
		rel, err := filepath.Rel(templatesDir, path)
		if err != nil {
			return err
		}
		template.FilePath = filepath.ToSlash(rel)
		parts := strings.Split(template.FilePath, "/")
		if len(parts) > 1 && parts[0] != "" {
			template.Family = strings.ToLower(parts[0])
		} else {
			template.Family = "other"
		}
		sum := sha256.Sum256(data)
		template.SHA256 = hex.EncodeToString(sum[:])
		template.RawYAML = string(data)
		stats.Bytes += int64(len(data))

		if previous, exists := seen[template.ID]; exists {
			return fmt.Errorf("duplicate nuclei template id %q in %s and %s", template.ID, previous, template.FilePath)
		}
		seen[template.ID] = template.FilePath
		entries = append(entries, template)
		return nil
	})
	if err != nil {
		return BuildStats{}, err
	}
	if err := ctx.Err(); err != nil {
		return BuildStats{}, err
	}
	if err := writeIndex(ctx, outPath, entries); err != nil {
		return BuildStats{}, err
	}
	stats.Templates = len(entries)
	stats.Duration = time.Since(started)
	return stats, nil
}

type rawTemplate struct {
	ID   string  `yaml:"id"`
	Info rawInfo `yaml:"info"`
}

type rawInfo struct {
	Name           scalarString      `yaml:"name"`
	Author         scalarList        `yaml:"author"`
	Severity       scalarString      `yaml:"severity"`
	Description    scalarString      `yaml:"description"`
	Tags           scalarList        `yaml:"tags"`
	Reference      scalarList        `yaml:"reference"`
	Classification rawClassification `yaml:"classification"`
}

type rawClassification struct {
	CVSSScore scalarString `yaml:"cvss-score"`
	CWEID     scalarList   `yaml:"cwe-id"`
}

type scalarString string

func (s *scalarString) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*s = scalarString(node.Value)
	}
	return nil
}

type scalarList []string

func (s *scalarList) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag == "!!null" || strings.TrimSpace(node.Value) == "" {
			return nil
		}
		*s = []string{node.Value}
	case yaml.SequenceNode:
		values := make([]string, 0, len(node.Content))
		for _, child := range node.Content {
			if child.Kind != yaml.ScalarNode {
				continue
			}
			values = append(values, child.Value)
		}
		*s = values
	}
	return nil
}

func parseTemplate(data []byte) (Template, bool, error) {
	var raw rawTemplate
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return Template{}, false, err
	}
	id := strings.TrimSpace(raw.ID)
	name := strings.TrimSpace(string(raw.Info.Name))
	if id == "" && name == "" {
		// Profiles, payload mappings and other helper YAML files.
		return Template{}, false, nil
	}
	if id == "" {
		return Template{}, false, errors.New("template has info but no id")
	}
	if name == "" {
		return Template{}, false, errors.New("template has id but no info.name")
	}
	if utf8.RuneCountInString(id) > 256 {
		return Template{}, false, errors.New("template id is too long")
	}
	severity := strings.ToLower(strings.TrimSpace(string(raw.Info.Severity)))
	if severity == "" {
		severity = "unknown"
	}
	return Template{
		ID:          id,
		Name:        name,
		Description: strings.TrimSpace(string(raw.Info.Description)),
		Severity:    severity,
		Tags:        splitAndDedupe(raw.Info.Tags, true),
		Authors:     splitAndDedupe(raw.Info.Author, true),
		CWEIDs:      splitAndDedupe(raw.Info.Classification.CWEID, true),
		CVSSScore:   strings.TrimSpace(string(raw.Info.Classification.CVSSScore)),
		References:  safeReferences(raw.Info.Reference),
	}, true, nil
}

func splitAndDedupe(values []string, splitCommas bool) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	for _, value := range values {
		if !splitCommas {
			add(value)
			continue
		}
		for _, part := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == '，' || r == ';' || r == '；'
		}) {
			add(part)
		}
	}
	return out
}

func safeReferences(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !isHTTPReference(value) {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func writeIndex(ctx context.Context, outPath string, entries []Template) error {
	dir := filepath.Dir(outPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".nuclei-index-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Remove(tmpPath); err != nil {
		return err
	}
	cleanup := func() {
		_ = os.Remove(tmpPath)
		_ = os.Remove(tmpPath + "-journal")
		_ = os.Remove(tmpPath + "-wal")
		_ = os.Remove(tmpPath + "-shm")
	}

	db, err := sql.Open("sqlite", tmpPath)
	if err != nil {
		cleanup()
		return err
	}
	ok := false
	defer func() {
		_ = db.Close()
		if !ok {
			cleanup()
		}
	}()

	for _, pragma := range []string{
		"PRAGMA journal_mode = OFF",
		"PRAGMA synchronous = OFF",
		"PRAGMA temp_store = MEMORY",
	} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			return err
		}
	}
	for _, statement := range []string{
		`CREATE TABLE templates (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL,
			severity TEXT NOT NULL,
			family TEXT NOT NULL,
			tags TEXT NOT NULL,
			authors TEXT NOT NULL,
			cwe_ids TEXT NOT NULL,
			cvss_score TEXT NOT NULL,
			references_json TEXT NOT NULL,
			file_path TEXT NOT NULL,
			sha256 TEXT NOT NULL,
			raw_yaml TEXT NOT NULL
		)`,
		`CREATE INDEX idx_templates_severity ON templates(severity)`,
		`CREATE INDEX idx_templates_family ON templates(family)`,
		`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE VIRTUAL TABLE templates_fts USING fts5(
			id, name, description, tags, authors, cwe_ids, raw_yaml,
			content='templates', content_rowid='rowid',
			tokenize='unicode61 remove_diacritics 2'
		)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	insert, err := tx.PrepareContext(ctx, `
INSERT INTO templates (
  id, name, description, severity, family, tags, authors, cwe_ids,
  cvss_score, references_json, file_path, sha256, raw_yaml
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	for index, entry := range entries {
		if index%200 == 0 {
			if err := ctx.Err(); err != nil {
				_ = insert.Close()
				_ = tx.Rollback()
				return err
			}
		}
		tags, _ := json.Marshal(entry.Tags)
		authors, _ := json.Marshal(entry.Authors)
		cwes, _ := json.Marshal(entry.CWEIDs)
		references, _ := json.Marshal(entry.References)
		if _, err := insert.ExecContext(ctx,
			entry.ID, entry.Name, entry.Description, entry.Severity, entry.Family,
			string(tags), string(authors), string(cwes), entry.CVSSScore,
			string(references), entry.FilePath, entry.SHA256, entry.RawYAML,
		); err != nil {
			_ = insert.Close()
			_ = tx.Rollback()
			return fmt.Errorf("insert template %q: %w", entry.ID, err)
		}
	}
	if err := insert.Close(); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES ('schema_version', ?), ('template_count', ?)`,
		fmt.Sprint(Version), fmt.Sprint(len(entries))); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO templates_fts(templates_fts) VALUES('rebuild')`); err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}

	backup := outPath + ".bak"
	hadExisting := false
	if _, err := os.Stat(outPath); err == nil {
		if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			cleanup()
			return err
		}
		if err := os.Rename(outPath, backup); err != nil {
			cleanup()
			return err
		}
		hadExisting = true
	} else if !errors.Is(err, os.ErrNotExist) {
		cleanup()
		return err
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		if hadExisting {
			_ = os.Rename(backup, outPath)
		}
		cleanup()
		return err
	}
	if hadExisting {
		_ = os.Remove(backup)
	}
	ok = true
	return nil
}
