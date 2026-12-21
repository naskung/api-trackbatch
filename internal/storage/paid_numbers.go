package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

func (s *Store) PaidNumbers(ctx context.Context, memberID int64, hashes []string, now time.Time) (map[string]bool, error) {
	paid := make(map[string]bool, len(hashes))
	for _, hash := range hashes {
		var one int
		err := s.db.QueryRowContext(ctx,
			`SELECT 1 FROM member_paid_numbers WHERE member_id = ? AND number_hash = ? AND expires_at > ?`,
			memberID, hash, now.Unix(),
		).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read paid numbers: %w", err)
		}
		paid[hash] = true
	}
	return paid, nil
}

func (s *Store) CountPaidNumbers(ctx context.Context, memberID int64, now time.Time) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM member_paid_numbers WHERE member_id = ? AND expires_at > ?`,
		memberID, now.Unix(),
	).Scan(&n); err != nil {
		return 0, fmt.Errorf("count paid numbers: %w", err)
	}
	return n, nil
}

func (s *Store) RememberPaidNumbers(ctx context.Context, memberID int64, hashes []string, now, expiresAt time.Time) error {
	if len(hashes) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin paid numbers: %w", err)
	}
	defer tx.Rollback()
	for _, hash := range hashes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO member_paid_numbers (member_id, number_hash, expires_at) VALUES (?, ?, ?)
			 ON CONFLICT (member_id, number_hash) DO UPDATE SET expires_at = excluded.expires_at
			 WHERE member_paid_numbers.expires_at <= ?`,
			memberID, hash, expiresAt.Unix(), now.Unix(),
		); err != nil {
			return fmt.Errorf("write paid numbers: %w", err)
		}
	}
	return tx.Commit()
}
