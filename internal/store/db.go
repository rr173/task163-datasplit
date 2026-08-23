// Package store 提供基于 SQLite（modernc.org/sqlite，纯 Go 驱动）的持久化能力。
// 所有业务实体（数据集、批次、样本、标签树、策略、试算、发布切分）均落盘，
// 服务重启后可通过数据库完整恢复运行状态。
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store 封装 SQLite 连接与建表迁移。
type Store struct {
	db   *sql.DB
	path string
}

// Path 返回数据库文件路径。
func (s *Store) Path() string { return s.path }

// DBPathForTest 返回数据库路径（测试别名）。
func (s *Store) DBPathForTest() string { return s.path }

// Open 打开（或创建）位于 path 的 SQLite 数据库并执行建表迁移。
// path 为空时使用临时文件，便于测试与自检。
func Open(path string) (*Store, error) {
	if path == "" {
		dir, err := os.MkdirTemp("", "datasplit-*")
		if err != nil {
			return nil, err
		}
		path = filepath.Join(dir, "datasplit.db")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// modernc 驱动默认串行写；开启 WAL 提升并发读体验。
	if _, err := db.Exec(`PRAGMA journal_mode=WAL;`); err != nil {
		return nil, fmt.Errorf("enable wal: %w", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=ON;`); err != nil {
		return nil, fmt.Errorf("enable fk: %w", err)
	}
	s := &Store{db: db, path: path}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// DB 返回底层连接，供事务使用。
func (s *Store) DB() *sql.DB { return s.db }

// Close 关闭数据库。
func (s *Store) Close() error { return s.db.Close() }

// migrate 按依赖顺序建表。业务数据全部落盘，具备重启恢复路径。
func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS datasets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS import_batches (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			dataset_id INTEGER NOT NULL REFERENCES datasets(id),
			source TEXT NOT NULL,
			status TEXT NOT NULL,
			content_hash TEXT NOT NULL DEFAULT '',
			row_count INTEGER NOT NULL DEFAULT 0,
			offset_n INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			completed_at TEXT
		);`,
		`CREATE TABLE IF NOT EXISTS samples (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			dataset_id INTEGER NOT NULL REFERENCES datasets(id),
			batch_id INTEGER NOT NULL REFERENCES import_batches(id),
			external_id TEXT NOT NULL,
			group_key TEXT NOT NULL DEFAULT '',
			labels TEXT NOT NULL DEFAULT '[]',
			features TEXT NOT NULL DEFAULT '{}',
			row_hash TEXT NOT NULL,
			created_at TEXT NOT NULL,
			UNIQUE(dataset_id, external_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_samples_dataset ON samples(dataset_id);`,
		`CREATE INDEX IF NOT EXISTS idx_samples_batch ON samples(batch_id);`,
		`CREATE TABLE IF NOT EXISTS label_nodes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			dataset_id INTEGER NOT NULL REFERENCES datasets(id),
			parent_id INTEGER NOT NULL DEFAULT 0,
			name TEXT NOT NULL,
			path TEXT NOT NULL,
			level INTEGER NOT NULL DEFAULT 0,
			UNIQUE(dataset_id, path)
		);`,
		`CREATE TABLE IF NOT EXISTS split_policies (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			dataset_id INTEGER NOT NULL REFERENCES datasets(id),
			name TEXT NOT NULL,
			version INTEGER NOT NULL DEFAULT 1,
			train_ratio REAL NOT NULL,
			val_ratio REAL NOT NULL,
			test_ratio REAL NOT NULL,
			group_key TEXT NOT NULL DEFAULT '',
			stratify_label TEXT NOT NULL DEFAULT '',
			seed INTEGER NOT NULL DEFAULT 42,
			min_per_split INTEGER NOT NULL DEFAULT 1,
			max_bias_tolerance REAL NOT NULL DEFAULT 0.2,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS trials (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			policy_id INTEGER NOT NULL REFERENCES split_policies(id),
			policy_version INTEGER NOT NULL,
			dataset_id INTEGER NOT NULL REFERENCES datasets(id),
			status TEXT NOT NULL,
			input_hash TEXT NOT NULL,
			created_at TEXT NOT NULL,
			completed_at TEXT,
			approved_at TEXT,
			approved_by TEXT NOT NULL DEFAULT '',
			remark TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS allocations (
			trial_id INTEGER NOT NULL REFERENCES trials(id),
			sample_id INTEGER NOT NULL REFERENCES samples(id),
			external_id TEXT NOT NULL,
			group_key TEXT NOT NULL DEFAULT '',
			split TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (trial_id, sample_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_allocations_trial ON allocations(trial_id);`,
		`CREATE TABLE IF NOT EXISTS audit_findings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trial_id INTEGER NOT NULL REFERENCES trials(id),
			type TEXT NOT NULL,
			severity TEXT NOT NULL,
			message TEXT NOT NULL,
			details TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_findings_trial ON audit_findings(trial_id);`,
		`CREATE TABLE IF NOT EXISTS published_splits (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			dataset_id INTEGER NOT NULL REFERENCES datasets(id),
			policy_id INTEGER NOT NULL REFERENCES split_policies(id),
			policy_version INTEGER NOT NULL,
			trial_id INTEGER NOT NULL REFERENCES trials(id),
			version INTEGER NOT NULL,
			name TEXT NOT NULL,
			dataset_hash TEXT NOT NULL,
			policy_hash TEXT NOT NULL,
			audit_summary TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			revoked_at TEXT,
			total_samples INTEGER NOT NULL DEFAULT 0,
			train_count INTEGER NOT NULL DEFAULT 0,
			val_count INTEGER NOT NULL DEFAULT 0,
			test_count INTEGER NOT NULL DEFAULT 0,
			UNIQUE(dataset_id, version)
		);`,
		`CREATE TABLE IF NOT EXISTS split_entries (
			split_id INTEGER NOT NULL REFERENCES published_splits(id),
			sample_id INTEGER NOT NULL,
			external_id TEXT NOT NULL,
			group_key TEXT NOT NULL DEFAULT '',
			split TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (split_id, sample_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_entries_split ON split_entries(split_id);`,
		`CREATE TABLE IF NOT EXISTS audit_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			actor TEXT NOT NULL,
			action TEXT NOT NULL,
			subject TEXT NOT NULL,
			detail TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	return nil
}

// IntegrityCheck 执行 SQLite 完整性自检，返回是否通过。
func (s *Store) IntegrityCheck() (bool, error) {
	var result string
	if err := s.db.QueryRow(`PRAGMA integrity_check;`).Scan(&result); err != nil {
		return false, err
	}
	return result == "ok", nil
}

// TableCount 返回指定表的行数。
func (s *Store) TableCount(table string) (int64, error) {
	var n int64
	err := s.db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s;`, table)).Scan(&n)
	return n, err
}
