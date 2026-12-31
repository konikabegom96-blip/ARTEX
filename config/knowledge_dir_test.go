package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestKnowledgeDirEnvOverrideDoesNotCreateDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing-corpus")
	t.Setenv("ARTEX_KNOWLEDGE_DIR", dir)
	got, err := KnowledgeDir()
	if err != nil {
		t.Fatalf("KnowledgeDir: %v", err)
	}
	if got != filepath.Clean(dir) {
		t.Fatalf("KnowledgeDir = %q, want %q", got, filepath.Clean(dir))
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("KnowledgeDir created %q or stat failed: %v", dir, err)
	}
}
