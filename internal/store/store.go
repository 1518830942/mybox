package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store owns the local SQLite database connections (single writer + concurrent WAL reader pool)
// and schema migrations.
type Store struct {
	db      *sql.DB
	readDB  *sql.DB
	dataDir string
	dbPath  string
}

// Open initializes the SQLite database inside dataDir and applies pending migrations.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	dbPath := filepath.Join(dataDir, "mybox.db")
	writeDSN := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-8000)&_pragma=temp_store(MEMORY)", dbPath)
	db, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single-writer discipline avoids SQLITE_BUSY under concurrent desktop calls.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	readDSN := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=query_only(ON)&_pragma=cache_size(-8000)&_pragma=temp_store(MEMORY)", dbPath)
	readDB, err := sql.Open("sqlite", readDSN)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open sqlite reader pool: %w", err)
	}
	readDB.SetMaxOpenConns(4)
	readDB.SetMaxIdleConns(4)
	if err := readDB.Ping(); err != nil {
		_ = readDB.Close()
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite reader pool: %w", err)
	}

	s := &Store{
		db:      db,
		readDB:  readDB,
		dataDir: dataDir,
		dbPath:  dbPath,
	}
	if err := s.migrate(context.Background()); err != nil {
		_ = readDB.Close()
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return s, nil
}

// DB exposes the underlying write *sql.DB for domain services.
func (s *Store) DB() *sql.DB { return s.db }

// ReadDB exposes the concurrent WAL read-only *sql.DB pool so UI reads never stall behind writes.
func (s *Store) ReadDB() *sql.DB {
	if s.readDB != nil {
		return s.readDB
	}
	return s.db
}

// DataDir returns the root directory holding mybox.db and managed subdirectories.
func (s *Store) DataDir() string { return s.dataDir }

// DBPath returns the absolute path to mybox.db.
func (s *Store) DBPath() string { return s.dbPath }

// Close cleanly closes all SQLite database connections.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	var err1, err2 error
	if s.readDB != nil {
		err1 = s.readDB.Close()
	}
	if s.db != nil {
		err2 = s.db.Close()
	}
	if err2 != nil {
		return err2
	}
	return err1
}

type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		name:    "init_core_schema",
		sql: `
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS file_index (
  path TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  name_lower TEXT NOT NULL,
  pinyin_full TEXT NOT NULL DEFAULT '',
  pinyin_abbr TEXT NOT NULL DEFAULT '',
  ext TEXT NOT NULL DEFAULT '',
  dir TEXT NOT NULL,
  is_dir INTEGER NOT NULL DEFAULT 0,
  size INTEGER NOT NULL DEFAULT 0,
  mod_time INTEGER NOT NULL DEFAULT 0,
  root_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_file_name_lower ON file_index(name_lower);
CREATE INDEX IF NOT EXISTS idx_file_ext ON file_index(ext);
CREATE INDEX IF NOT EXISTS idx_file_root ON file_index(root_id);

CREATE TABLE IF NOT EXISTS app_usage (
  app_path TEXT PRIMARY KEY,
  launch_count INTEGER NOT NULL DEFAULT 0,
  last_used_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS vault_projects (
  id TEXT PRIMARY KEY,
  department TEXT NOT NULL,
  project TEXT NOT NULL,
  dir_path TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS vault_docs (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES vault_projects(id) ON DELETE CASCADE,
  doc_name TEXT NOT NULL,
  ext TEXT NOT NULL,
  active_version_id TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL,
  UNIQUE(project_id, doc_name, ext)
);

CREATE TABLE IF NOT EXISTS vault_versions (
  id TEXT PRIMARY KEY,
  doc_id TEXT NOT NULL REFERENCES vault_docs(id) ON DELETE CASCADE,
  version_label TEXT NOT NULL,
  file_path TEXT NOT NULL UNIQUE,
  note TEXT NOT NULL DEFAULT '',
  file_size INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS todos (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'todo',
  source_type TEXT NOT NULL DEFAULT 'manual',
  source_ref TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  completed_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS todo_attachments (
  id TEXT PRIMARY KEY,
  todo_id TEXT NOT NULL REFERENCES todos(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  label TEXT NOT NULL,
  target TEXT NOT NULL,
  managed INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS favorites (
  id TEXT PRIMARY KEY,
  platform TEXT NOT NULL,
  title TEXT NOT NULL,
  author TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL,
  canonical_url TEXT NOT NULL,
  cover_url TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'unread',
  collected_at INTEGER NOT NULL,
  last_reminded_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE(platform, canonical_url)
);

CREATE TABLE IF NOT EXISTS plugins_state (
  plugin_id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 1,
  install_path TEXT NOT NULL,
  is_builtin INTEGER NOT NULL DEFAULT 0,
  installed_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_kv (
  plugin_id TEXT NOT NULL,
  key TEXT NOT NULL,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (plugin_id, key)
);
`,
	},
	{
		version: 2,
		name:    "v3_prefix_latch",
		sql: `
CREATE TABLE IF NOT EXISTS app_prefix_latch (
  prefix TEXT PRIMARY KEY,
  app_path TEXT NOT NULL,
  hit_count INTEGER NOT NULL DEFAULT 1,
  updated_at INTEGER NOT NULL
);
`,
	},
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
  version INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  applied_at INTEGER NOT NULL
);`); err != nil {
		return err
	}

	for _, m := range migrations {
		var count int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.version).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, unixepoch())`, m.version, m.name); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
