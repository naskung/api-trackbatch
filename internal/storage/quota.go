package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type QuotaRequest struct {
	Scope string
	Limit int
}

func (s *Store) ReserveQuota(ctx context.Context, day string, want int, scopes []QuotaRequest) (int, error) {
	if want <= 0 || len(scopes) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin quota reservation: %w", err)
	}
	defer tx.Rollback()

	granted := want
	for _, scope := range scopes {
		used, err := usedInTx(ctx, tx, day, scope.Scope)
		if err != nil {
			return 0, err
		}
		remaining := max(scope.Limit-used, 0)
		granted = min(granted, remaining)
	}
	if granted == 0 {
		return 0, tx.Commit()
	}
	for _, scope := range scopes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO quota_usage (day, scope, used) VALUES (?, ?, ?)
			 ON CONFLICT (day, scope) DO UPDATE SET used = used + excluded.used`,
			day, scope.Scope, granted,
		); err != nil {
			return 0, fmt.Errorf("reserve quota: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit quota reservation: %w", err)
	}
	return granted, nil
}

func (s *Store) ReleaseQuota(ctx context.Context, day string, amount int, scopes []string) error {
	if amount <= 0 {
		return nil
	}
	for _, scope := range scopes {
		if _, err := s.db.ExecContext(ctx,
			`UPDATE quota_usage SET used = MAX(used - ?, 0) WHERE day = ? AND scope = ?`,
			amount, day, scope,
		); err != nil {
			return fmt.Errorf("release quota: %w", err)
		}
	}
	return nil
}

func (s *Store) QuotaUsed(ctx context.Context, day, scope string) (int, error) {
	var used int
	err := s.db.QueryRowContext(ctx, `SELECT used FROM quota_usage WHERE day = ? AND scope = ?`, day, scope).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read quota usage: %w", err)
	}
	return used, nil
}

func (s *Store) QuotaUsedBetween(ctx context.Context, scope, fromDay, beforeDay string) (int, error) {
	var used int
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(used), 0) FROM quota_usage WHERE scope = ? AND day >= ? AND day < ?`,
		scope, fromDay, beforeDay,
	).Scan(&used)
	if err != nil {
		return 0, fmt.Errorf("read quota usage: %w", err)
	}
	return used, nil
}

func usedInTx(ctx context.Context, tx *sql.Tx, day, scope string) (int, error) {
	var used int
	err := tx.QueryRowContext(ctx, `SELECT used FROM quota_usage WHERE day = ? AND scope = ?`, day, scope).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read quota usage: %w", err)
	}
	return used, nil
}
