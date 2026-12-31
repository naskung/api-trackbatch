package storage

import (
	"context"
	"fmt"
	"time"
)

type migration struct {
	version    int
	name       string
	statements []string
}

var migrations = []migration{
	{
		version: 1,
		name:    "tracking cache and quota usage",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS tracking_cache (
				carrier TEXT NOT NULL,
				tracking_number TEXT NOT NULL,
				report_json TEXT NOT NULL,
				fetched_at INTEGER NOT NULL,
				expires_at INTEGER NOT NULL,
				PRIMARY KEY (carrier, tracking_number)
			)`,
			`CREATE INDEX IF NOT EXISTS idx_tracking_cache_expires_at ON tracking_cache (expires_at)`,
			`CREATE TABLE IF NOT EXISTS quota_usage (
				day TEXT NOT NULL,
				scope TEXT NOT NULL,
				used INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (day, scope)
			)`,
			`CREATE TABLE IF NOT EXISTS app_settings (
				key TEXT PRIMARY KEY,
				value TEXT NOT NULL
			)`,
		},
	},
	{
		version: 2,
		name:    "daily visitor counts",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS daily_visitors (
				day TEXT PRIMARY KEY,
				visitors INTEGER NOT NULL DEFAULT 0
			)`,
		},
	},
	{
		version: 3,
		name:    "members, sessions, credits and payments",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS members (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				google_key TEXT NOT NULL UNIQUE,
				code TEXT NOT NULL UNIQUE,
				created_at INTEGER NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS member_sessions (
				token_hash TEXT PRIMARY KEY,
				member_id INTEGER NOT NULL REFERENCES members (id) ON DELETE CASCADE,
				expires_at INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_member_sessions_member ON member_sessions (member_id)`,
			`CREATE TABLE IF NOT EXISTS credit_lots (
				id INTEGER PRIMARY KEY,
				member_id INTEGER NOT NULL,
				credits INTEGER NOT NULL,
				remaining INTEGER NOT NULL,
				revoked INTEGER NOT NULL DEFAULT 0,
				source TEXT NOT NULL,
				payment_id TEXT UNIQUE,
				amount_satang INTEGER NOT NULL DEFAULT 0,
				admin_id INTEGER,
				created_at INTEGER NOT NULL,
				expires_at INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_credit_lots_member ON credit_lots (member_id, expires_at)`,
			`CREATE TABLE IF NOT EXISTS credit_usage (
				member_id INTEGER NOT NULL,
				day TEXT NOT NULL,
				used INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (member_id, day)
			)`,
			`CREATE TABLE IF NOT EXISTS payments (
				id TEXT PRIMARY KEY,
				member_id INTEGER NOT NULL,
				provider TEXT NOT NULL,
				session_id TEXT,
				credits INTEGER NOT NULL,
				amount_satang INTEGER NOT NULL,
				status TEXT NOT NULL,
				created_at INTEGER NOT NULL,
				updated_at INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_payments_member ON payments (member_id, created_at)`,
		},
	},
	{
		version: 4,
		name:    "back office users, sponsor ads and support chat",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS admin_users (
				id INTEGER PRIMARY KEY,
				username TEXT NOT NULL UNIQUE COLLATE NOCASE,
				password_hash TEXT NOT NULL,
				role TEXT NOT NULL,
				disabled INTEGER NOT NULL DEFAULT 0,
				created_at INTEGER NOT NULL,
				updated_at INTEGER NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS admin_sessions (
				token_hash TEXT PRIMARY KEY,
				admin_id INTEGER NOT NULL REFERENCES admin_users (id) ON DELETE CASCADE,
				expires_at INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_admin_sessions_admin ON admin_sessions (admin_id)`,
			`CREATE TABLE IF NOT EXISTS sponsor_ads (
				id INTEGER PRIMARY KEY,
				title TEXT NOT NULL,
				link_url TEXT NOT NULL,
				image BLOB NOT NULL,
				image_type TEXT NOT NULL,
				active INTEGER NOT NULL DEFAULT 1,
				created_at INTEGER NOT NULL,
				updated_at INTEGER NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS chat_threads (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				token_hash TEXT NOT NULL UNIQUE,
				member_id INTEGER,
				status TEXT NOT NULL,
				admin_read_id INTEGER NOT NULL DEFAULT 0,
				created_at INTEGER NOT NULL,
				updated_at INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_chat_threads_updated ON chat_threads (updated_at)`,
			`CREATE TABLE IF NOT EXISTS chat_messages (
				id INTEGER PRIMARY KEY,
				thread_id INTEGER NOT NULL REFERENCES chat_threads (id) ON DELETE CASCADE,
				sender TEXT NOT NULL,
				admin_id INTEGER,
				body TEXT NOT NULL,
				created_at INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_chat_messages_thread ON chat_messages (thread_id, id)`,
		},
	},
	{
		version: 5,
		name:    "member transfer reports",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS transfer_reports (
				id INTEGER PRIMARY KEY,
				member_id INTEGER NOT NULL,
				credits INTEGER NOT NULL,
				amount_satang INTEGER NOT NULL,
				transferred_at INTEGER NOT NULL,
				status TEXT NOT NULL,
				lot_id INTEGER,
				admin_id INTEGER,
				created_at INTEGER NOT NULL,
				resolved_at INTEGER
			)`,
			`CREATE INDEX IF NOT EXISTS idx_transfer_reports_member ON transfer_reports (member_id, created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_transfer_reports_status ON transfer_reports (status, created_at)`,
		},
	},
	{
		version: 6,
		name:    "ad zones and Google ad units",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS google_ads (
				id INTEGER PRIMARY KEY,
				title TEXT NOT NULL,
				slot TEXT NOT NULL,
				active INTEGER NOT NULL DEFAULT 1,
				created_at INTEGER NOT NULL,
				updated_at INTEGER NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS ad_placements (
				id INTEGER PRIMARY KEY,
				kind TEXT NOT NULL,
				ad_id INTEGER NOT NULL,
				page TEXT NOT NULL,
				zone TEXT NOT NULL,
				created_at INTEGER NOT NULL,
				UNIQUE (kind, ad_id, page, zone)
			)`,
			`INSERT OR IGNORE INTO ad_placements (kind, ad_id, page, zone, created_at)
				SELECT 'sponsor', id, '*', 'right', created_at FROM sponsor_ads ORDER BY id`,
		},
	},
	{
		version: 7,
		name:    "numbers a member already paid for",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS member_paid_numbers (
				member_id INTEGER NOT NULL,
				number_hash TEXT NOT NULL,
				expires_at INTEGER NOT NULL,
				PRIMARY KEY (member_id, number_hash)
			)`,
			`CREATE INDEX IF NOT EXISTS idx_member_paid_numbers_expires_at ON member_paid_numbers (expires_at)`,
		},
	},
	{
		version: 8,
		name:    "receipt numbers for paid credit lots",
		statements: []string{
			`ALTER TABLE credit_lots ADD COLUMN receipt_no INTEGER`,
			`UPDATE credit_lots SET receipt_no = (
				SELECT COUNT(*) FROM credit_lots p WHERE p.amount_satang > 0
				AND (p.created_at < credit_lots.created_at OR (p.created_at = credit_lots.created_at AND p.id <= credit_lots.id))
			) WHERE amount_satang > 0`,
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_credit_lots_receipt ON credit_lots (receipt_no)`,
			`CREATE INDEX IF NOT EXISTS idx_credit_lots_created ON credit_lots (created_at)`,
		},
	},
	{
		version: 9,
		name:    "credit event log",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS credit_events (
				id INTEGER PRIMARY KEY,
				member_id INTEGER NOT NULL,
				kind TEXT NOT NULL,
				credits INTEGER NOT NULL DEFAULT 0,
				refunded INTEGER NOT NULL DEFAULT 0,
				numbers INTEGER NOT NULL DEFAULT 0,
				free INTEGER NOT NULL DEFAULT 0,
				reason TEXT NOT NULL DEFAULT '',
				note TEXT NOT NULL DEFAULT '',
				lot_id INTEGER,
				admin_id INTEGER,
				ref_id INTEGER,
				open INTEGER NOT NULL DEFAULT 0,
				created_at INTEGER NOT NULL,
				settled_at INTEGER
			)`,
			`CREATE INDEX IF NOT EXISTS idx_credit_events_member ON credit_events (member_id, id)`,
			`CREATE INDEX IF NOT EXISTS idx_credit_events_created ON credit_events (created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_credit_events_open ON credit_events (open, created_at)`,
			`INSERT INTO credit_events (member_id, kind, credits, lot_id, admin_id, created_at)
			 SELECT l.member_id, 'add', l.credits, l.id, l.admin_id, l.created_at FROM credit_lots l
			 WHERE l.member_id IN (SELECT id FROM members) ORDER BY l.created_at, l.id`,
		},
	},
	{
		version: 10,
		name:    "system log",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS system_log (
				id INTEGER PRIMARY KEY,
				at INTEGER NOT NULL,
				level TEXT NOT NULL,
				area TEXT NOT NULL,
				message TEXT NOT NULL,
				attrs TEXT NOT NULL DEFAULT '[]'
			)`,
			`CREATE INDEX IF NOT EXISTS idx_system_log_at ON system_log (at)`,
			`CREATE INDEX IF NOT EXISTS idx_system_log_level ON system_log (level, at)`,
			`CREATE TABLE IF NOT EXISTS system_traffic (
				minute INTEGER PRIMARY KEY,
				requests INTEGER NOT NULL DEFAULT 0,
				client_errors INTEGER NOT NULL DEFAULT 0,
				server_errors INTEGER NOT NULL DEFAULT 0,
				slow INTEGER NOT NULL DEFAULT 0,
				max_ms INTEGER NOT NULL DEFAULT 0,
				numbers INTEGER NOT NULL DEFAULT 0,
				results INTEGER NOT NULL DEFAULT 0,
				pending INTEGER NOT NULL DEFAULT 0,
				failed INTEGER NOT NULL DEFAULT 0
			)`,
		},
	},
	{
		version: 11,
		name:    "new and returning visitors per day",
		statements: []string{
			`ALTER TABLE daily_visitors ADD COLUMN new_visitors INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE daily_visitors ADD COLUMN returning_visitors INTEGER NOT NULL DEFAULT 0`,
		},
	},
	{
		version: 12,
		name:    "name and picture on member sessions",
		statements: []string{
			`ALTER TABLE member_sessions ADD COLUMN name TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE member_sessions ADD COLUMN picture_key TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE member_sessions ADD COLUMN picture_type TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE member_sessions ADD COLUMN picture BLOB`,
		},
	},
}

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	for _, m := range migrations {
		if err := s.applyMigration(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, m migration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %d: %w", m.version, err)
	}
	defer tx.Rollback()

	var applied int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, m.version).Scan(&applied); err != nil {
		return fmt.Errorf("check migration %d: %w", m.version, err)
	}
	if applied > 0 {
		return nil
	}
	for _, stmt := range m.statements {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
		m.version, m.name, time.Now().UTC().Format(time.RFC3339),
	); err != nil {
		return fmt.Errorf("record migration %d: %w", m.version, err)
	}
	return tx.Commit()
}

func (s *Store) AppliedMigrations(ctx context.Context) ([]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []int
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}
