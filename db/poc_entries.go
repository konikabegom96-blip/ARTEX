package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Autumn-27/artex/pocpack"
)

// PocEntry is one operator-authored POC/EXP methodology entry. It is always
// editable through the authenticated POC API; the embedded pack stays read-only.
type PocEntry struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Category  string    `json:"category"`
	Tags      []string  `json:"tags"`
	Summary   string    `json:"summary"`
	Content   string    `json:"content"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const pocEntryCols = `id, title, category, tags, summary, content, source, created_at, updated_at`

func scanPocEntry(row interface{ Scan(...any) error }) (PocEntry, error) {
	var out PocEntry
	var tagsRaw []byte
	if err := row.Scan(&out.ID, &out.Title, &out.Category, &tagsRaw, &out.Summary, &out.Content, &out.Source, &out.CreatedAt, &out.UpdatedAt); err != nil {
		return PocEntry{}, err
	}
	out.Tags = []string{}
	if len(tagsRaw) > 0 {
		if err := json.Unmarshal(tagsRaw, &out.Tags); err != nil {
			return PocEntry{}, err
		}
		if out.Tags == nil {
			out.Tags = []string{}
		}
	}
	return out, nil
}

// ListPocEntries returns custom entries newest first.
func (d *DB) ListPocEntries(ctx context.Context) ([]PocEntry, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+pocEntryCols+` FROM poc_entries ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PocEntry{}
	for rows.Next() {
		entry, err := scanPocEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

// GetPocEntry returns one custom entry, or (nil, nil) when it does not exist.
func (d *DB) GetPocEntry(ctx context.Context, id int64) (*PocEntry, error) {
	entry, err := scanPocEntry(d.QueryRowContext(ctx, `SELECT `+pocEntryCols+` FROM poc_entries WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

// CreatePocEntry validates and stores a new custom entry.
func (d *DB) CreatePocEntry(ctx context.Context, in pocpack.CustomEntryInput) (*PocEntry, error) {
	in, err := pocpack.NormalizeCustomEntry(in)
	if err != nil {
		return nil, err
	}
	tags, err := json.Marshal(in.Tags)
	if err != nil {
		return nil, err
	}
	entry, err := scanPocEntry(d.QueryRowContext(ctx, `
INSERT INTO poc_entries(title, category, tags, summary, content, source)
VALUES ($1, $2, $3::jsonb, $4, $5, $6)
RETURNING `+pocEntryCols, in.Title, in.Category, string(tags), in.Summary, in.Content, in.Source))
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

// CreatePocEntries validates every input, then stores them in one transaction.
// A validation or insert error rolls back the whole batch.
func (d *DB) CreatePocEntries(ctx context.Context, inputs []pocpack.CustomEntryInput) ([]PocEntry, error) {
	if len(inputs) == 0 {
		return []PocEntry{}, nil
	}
	normalized := make([]pocpack.CustomEntryInput, 0, len(inputs))
	for _, in := range inputs {
		entry, err := pocpack.NormalizeCustomEntry(in)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, entry)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := make([]PocEntry, 0, len(normalized))
	for _, in := range normalized {
		tags, err := json.Marshal(in.Tags)
		if err != nil {
			return nil, err
		}
		entry, err := scanPocEntry(tx.QueryRowContext(ctx, `
INSERT INTO poc_entries(title, category, tags, summary, content, source)
VALUES ($1, $2, $3::jsonb, $4, $5, $6)
RETURNING `+pocEntryCols, in.Title, in.Category, string(tags), in.Summary, in.Content, in.Source))
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdatePocEntry validates and updates a custom entry. A missing ID yields
// (nil, nil), matching GetPocEntry.
func (d *DB) UpdatePocEntry(ctx context.Context, id int64, in pocpack.CustomEntryInput) (*PocEntry, error) {
	in, err := pocpack.NormalizeCustomEntry(in)
	if err != nil {
		return nil, err
	}
	tags, err := json.Marshal(in.Tags)
	if err != nil {
		return nil, err
	}
	entry, err := scanPocEntry(d.QueryRowContext(ctx, `
UPDATE poc_entries
SET title=$2, category=$3, tags=$4::jsonb, summary=$5, content=$6, source=$7
WHERE id=$1
RETURNING `+pocEntryCols, id, in.Title, in.Category, string(tags), in.Summary, in.Content, in.Source))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeletePocEntry removes a custom entry and reports whether a row existed.
func (d *DB) DeletePocEntry(ctx context.Context, id int64) (bool, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM poc_entries WHERE id=$1`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
