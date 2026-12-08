package storage

import (
	"context"
	"fmt"
)

func (s *Store) AddDailyVisitor(ctx context.Context, day string) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO daily_visitors (day, visitors) VALUES (?, 1)
		 ON CONFLICT (day) DO UPDATE SET visitors = visitors + 1`,
		day,
	); err != nil {
		return fmt.Errorf("add daily visitor: %w", err)
	}
	return nil
}

func (s *Store) TotalVisitors(ctx context.Context) (int64, error) {
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(visitors), 0) FROM daily_visitors`).Scan(&total); err != nil {
		return 0, fmt.Errorf("read total visitors: %w", err)
	}
	return total, nil
}
