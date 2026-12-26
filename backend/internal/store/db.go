// Package store persists orchestra state in SQLite. Secret columns are
// encrypted transparently with the master key: callers always see plaintext.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/secret"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db  *sql.DB
	box *secret.Box
}

func Open(dataDir string, box *secret.Box) (*Store, error) {
	dsn := "file:" + filepath.Join(dataDir, "orchestra.db") +
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // sqlite: serialize writers, avoids SQLITE_BUSY
	s := &Store{db: db, box: box}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	s.fillPublicKeys()
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

var migrations = []string{
	`CREATE TABLE settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	CREATE TABLE projects (
		id             INTEGER PRIMARY KEY AUTOINCREMENT,
		name           TEXT NOT NULL,
		description    TEXT NOT NULL DEFAULT '',
		repo_url       TEXT NOT NULL DEFAULT '',
		default_branch TEXT NOT NULL DEFAULT '',
		setup_script   TEXT NOT NULL DEFAULT '',
		instructions   TEXT NOT NULL DEFAULT '',
		docker_enabled INTEGER NOT NULL DEFAULT 1,
		created_at     INTEGER NOT NULL,
		updated_at     INTEGER NOT NULL
	);
	CREATE TABLE servers (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		name            TEXT NOT NULL UNIQUE,
		host            TEXT NOT NULL,
		port            INTEGER NOT NULL DEFAULT 22,
		username        TEXT NOT NULL,
		private_key_enc TEXT NOT NULL DEFAULT '',
		description     TEXT NOT NULL DEFAULT '',
		created_at      INTEGER NOT NULL,
		updated_at      INTEGER NOT NULL
	);
	CREATE TABLE project_servers (
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		server_id  INTEGER NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
		PRIMARY KEY (project_id, server_id)
	);
	CREATE TABLE mcp_servers (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		name        TEXT NOT NULL UNIQUE,
		transport   TEXT NOT NULL,
		command     TEXT NOT NULL DEFAULT '',
		args_json   TEXT NOT NULL DEFAULT '[]',
		env_enc     TEXT NOT NULL DEFAULT '',
		url         TEXT NOT NULL DEFAULT '',
		headers_enc TEXT NOT NULL DEFAULT '',
		global      INTEGER NOT NULL DEFAULT 0,
		enabled     INTEGER NOT NULL DEFAULT 1,
		description TEXT NOT NULL DEFAULT '',
		created_at  INTEGER NOT NULL,
		updated_at  INTEGER NOT NULL
	);
	CREATE TABLE project_mcp (
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		mcp_id     INTEGER NOT NULL REFERENCES mcp_servers(id) ON DELETE CASCADE,
		PRIMARY KEY (project_id, mcp_id)
	);
	CREATE TABLE sessions (
		id                INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id        INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		title             TEXT NOT NULL,
		status            TEXT NOT NULL,
		error             TEXT NOT NULL DEFAULT '',
		container_id      TEXT NOT NULL DEFAULT '',
		container_state   TEXT NOT NULL DEFAULT 'none',
		claude_session_id TEXT NOT NULL DEFAULT '',
		tg_thread_id      INTEGER NOT NULL DEFAULT 0,
		pr_url            TEXT NOT NULL DEFAULT '',
		total_cost_usd    REAL NOT NULL DEFAULT 0,
		created_at        INTEGER NOT NULL,
		updated_at        INTEGER NOT NULL,
		last_activity_at  INTEGER NOT NULL
	);
	CREATE INDEX sessions_project ON sessions(project_id);
	CREATE TABLE events (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		kind       TEXT NOT NULL,
		payload    TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX events_session ON events(session_id, id);
	CREATE TABLE prompts (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id  INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		text        TEXT NOT NULL,
		source      TEXT NOT NULL,
		status      TEXT NOT NULL,
		created_at  INTEGER NOT NULL,
		finished_at INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX prompts_queue ON prompts(status, session_id, id);`,
	// 2: reusable SSH keys; servers reference a key instead of embedding one
	`CREATE TABLE ssh_keys (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		name            TEXT NOT NULL UNIQUE,
		private_key_enc TEXT NOT NULL,
		public_key      TEXT NOT NULL DEFAULT '',
		created_at      INTEGER NOT NULL,
		updated_at      INTEGER NOT NULL
	);
	ALTER TABLE servers ADD COLUMN key_id INTEGER REFERENCES ssh_keys(id);
	INSERT INTO ssh_keys (name, private_key_enc, created_at, updated_at)
		SELECT name || ' key', private_key_enc, created_at, updated_at FROM servers WHERE private_key_enc != '';
	UPDATE servers SET key_id = (SELECT k.id FROM ssh_keys k WHERE k.name = servers.name || ' key'), private_key_enc = ''
		WHERE private_key_enc != '';`,
	// 3: model / effort overrides per project and per session
	`ALTER TABLE projects ADD COLUMN model TEXT NOT NULL DEFAULT '';
	ALTER TABLE projects ADD COLUMN effort TEXT NOT NULL DEFAULT '';
	ALTER TABLE sessions ADD COLUMN model TEXT NOT NULL DEFAULT '';
	ALTER TABLE sessions ADD COLUMN effort TEXT NOT NULL DEFAULT '';`,
	// 4: files uploaded into sessions
	`CREATE TABLE uploads (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id   INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		name         TEXT NOT NULL,
		size         INTEGER NOT NULL,
		source       TEXT NOT NULL,
		delivered    INTEGER NOT NULL DEFAULT 0,
		announced    INTEGER NOT NULL DEFAULT 0,
		created_at   INTEGER NOT NULL
	);
	CREATE INDEX uploads_session ON uploads(session_id, id);`,
	// 5: automatic retries / waiting for subscription limits
	`ALTER TABLE prompts ADD COLUMN not_before INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE prompts ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE prompts ADD COLUMN resume INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE prompts ADD COLUMN started INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE sessions ADD COLUMN wait_until INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE sessions ADD COLUMN wait_reason TEXT NOT NULL DEFAULT '';
	UPDATE prompts SET started = 1 WHERE status = 'running';`,
	// 6: public previews of apps running in sessions, images sent by agents
	`CREATE TABLE previews (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		port       INTEGER NOT NULL,
		name       TEXT NOT NULL DEFAULT '',
		slug       TEXT NOT NULL UNIQUE,
		active     INTEGER NOT NULL DEFAULT 1,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		UNIQUE (session_id, port)
	);
	CREATE TABLE images (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		size       INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	);
	ALTER TABLE sessions ADD COLUMN agent_token TEXT NOT NULL DEFAULT '';`,
	`CREATE TABLE secrets (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		name        TEXT NOT NULL UNIQUE,
		description TEXT NOT NULL DEFAULT '',
		value_enc   TEXT NOT NULL DEFAULT '',
		created_at  INTEGER NOT NULL,
		updated_at  INTEGER NOT NULL
	);
	CREATE TABLE project_secrets (
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		secret_id  INTEGER NOT NULL REFERENCES secrets(id) ON DELETE CASCADE,
		PRIMARY KEY (project_id, secret_id)
	);`,
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_version (v INTEGER NOT NULL)`); err != nil {
		return err
	}
	var v int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(v), 0) FROM schema_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version (v) VALUES (?)`, i+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func now() int64 { return time.Now().UnixMilli() }

func (s *Store) enc(v string) (string, error) { return s.box.Encrypt(v) }

func (s *Store) dec(v string) string {
	out, err := s.box.Decrypt(v)
	if err != nil {
		return ""
	}
	return out
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
