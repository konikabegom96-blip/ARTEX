package db

import (
	"strings"
	"testing"

	"github.com/Autumn-27/artex/pocpack"
)

func TestPocEntriesCRUD(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()
	ctx := t.Context()
	prefix := "t-poc-entry-" + strings.Repeat("x", 8)
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM poc_entries WHERE title LIKE $1`, prefix+"%")
	})

	created, err := d.CreatePocEntry(ctx, pocpack.CustomEntryInput{
		Title:    prefix + " created",
		Category: "web",
		Tags:     []string{"jwt", "auth", "jwt"},
		Content:  "## Steps\n\n1. Use a canary.\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.Title != prefix+" created" || created.Source != "manual" {
		t.Fatalf("created=%+v", created)
	}
	if len(created.Tags) != 2 || created.Summary == "" {
		t.Fatalf("created tags/summary not normalized: %+v", created)
	}

	got, err := d.GetPocEntry(ctx, created.ID)
	if err != nil || got == nil || got.ID != created.ID || got.Content != "## Steps\n\n1. Use a canary." {
		t.Fatalf("GetPocEntry = %+v, %v", got, err)
	}
	missing, err := d.GetPocEntry(ctx, 1<<62)
	if err != nil || missing != nil {
		t.Fatalf("missing GetPocEntry = %+v, %v", missing, err)
	}

	updated, err := d.UpdatePocEntry(ctx, created.ID, pocpack.CustomEntryInput{
		Title:    prefix + " updated",
		Category: "rce",
		Tags:     []string{"canary"},
		Content:  "updated body",
		Source:   "internal notes",
	})
	if err != nil || updated == nil || updated.Title != prefix+" updated" || updated.Category != "rce" {
		t.Fatalf("UpdatePocEntry = %+v, %v", updated, err)
	}
	if none, err := d.UpdatePocEntry(ctx, 1<<62, pocpack.CustomEntryInput{Title: "x", Category: "web", Content: "y"}); err != nil || none != nil {
		t.Fatalf("missing UpdatePocEntry = %+v, %v", none, err)
	}

	list, err := d.ListPocEntries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range list {
		if e.ID == created.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("created entry missing from ListPocEntries")
	}

	deleted, err := d.DeletePocEntry(ctx, created.ID)
	if err != nil || !deleted {
		t.Fatalf("DeletePocEntry = %v, %v", deleted, err)
	}
	if deleted, err := d.DeletePocEntry(ctx, created.ID); err != nil || deleted {
		t.Fatalf("second DeletePocEntry = %v, %v", deleted, err)
	}
}

func TestPocEntriesBulkCreate(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()
	ctx := t.Context()
	prefix := "t-poc-bulk-" + strings.Repeat("y", 8)
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM poc_entries WHERE title LIKE $1`, prefix+"%")
	})

	created, err := d.CreatePocEntries(ctx, []pocpack.CustomEntryInput{
		{Title: prefix + " one", Category: "web", Tags: []string{"A", "a"}, Content: "first body"},
		{Title: prefix + " two", Category: "rce", Content: "second body"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 2 || len(created[0].Tags) != 1 || created[0].Tags[0] != "a" || created[1].Source != "manual" {
		t.Fatalf("bulk-created entries were not normalized: %+v", created)
	}
	if empty, err := d.CreatePocEntries(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty bulk create = %v, %v", empty, err)
	}
	if _, err := d.CreatePocEntries(ctx, []pocpack.CustomEntryInput{
		{Title: prefix + " valid", Category: "web", Content: "should not be stored"},
		{Title: "", Category: "web", Content: "invalid title"},
	}); err == nil {
		t.Fatal("invalid bulk create was accepted")
	}

	list, err := d.ListPocEntries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range list {
		if strings.HasPrefix(entry.Title, prefix) {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("bulk entries in store = %d, want 2", count)
	}
}
