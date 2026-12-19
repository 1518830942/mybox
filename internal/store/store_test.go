package store

import (
	"testing"
)

func TestOpenAndMigrateIdempotent(t *testing.T) {
	dir := t.TempDir()

	s1, err := Open(dir)
	if err != nil {
		t.Fatalf("first Open failed: %v", err)
	}
	tables := []string{
		"settings", "file_index", "app_usage", "app_prefix_latch",
		"vault_projects", "vault_docs", "vault_versions",
		"todos", "todo_attachments", "favorites",
		"plugins_state", "plugin_kv", "schema_migrations",
	}
	for _, tbl := range tables {
		var name string
		err := s1.DB().QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&name)
		if err != nil || name != tbl {
			t.Fatalf("expected table %q to exist, err=%v", tbl, err)
		}
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("close s1: %v", err)
	}

	// Second open must be idempotent.
	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	defer s2.Close()

	var migrationsCount int
	if err := s2.DB().QueryRow(`SELECT COUNT(1) FROM schema_migrations`).Scan(&migrationsCount); err != nil {
		t.Fatalf("query migrations: %v", err)
	}
	if migrationsCount != 2 {
		t.Fatalf("expected 2 applied migrations, got %d", migrationsCount)
	}
}
