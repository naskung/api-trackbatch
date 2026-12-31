package storage

import (
	"context"
	"fmt"
	"time"
)

const (
	QuotaScopeGlobal  = "global"
	QuotaScopeMetered = "metered"
)

type LotStat struct {
	CreatedAt    time.Time
	Source       string
	Credits      int
	AmountSatang int64
}

func (s *Store) VisitorsByDay(ctx context.Context, fromDay, toDay string) (map[string]int, error) {
	return s.countsByDay(ctx, "read visitors by day",
		`SELECT day, visitors FROM daily_visitors WHERE day >= ? AND day <= ?`, fromDay, toDay)
}

func (s *Store) NewVisitorsByDay(ctx context.Context, fromDay, toDay string) (map[string]int, error) {
	return s.countsByDay(ctx, "read new visitors by day",
		`SELECT day, new_visitors FROM daily_visitors WHERE day >= ? AND day <= ?`, fromDay, toDay)
}

func (s *Store) ReturningVisitorsByDay(ctx context.Context, fromDay, toDay string) (map[string]int, error) {
	return s.countsByDay(ctx, "read returning visitors by day",
		`SELECT day, returning_visitors FROM daily_visitors WHERE day >= ? AND day <= ?`, fromDay, toDay)
}

func (s *Store) QuotaByDay(ctx context.Context, scope, fromDay, toDay string) (map[string]int, error) {
	return s.countsByDay(ctx, "read quota by day",
		`SELECT day, used FROM quota_usage WHERE scope = ? AND day >= ? AND day <= ?`, scope, fromDay, toDay)
}

func (s *Store) countsByDay(ctx context.Context, what, query string, args ...any) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var day string
		var n int
		if err := rows.Scan(&day, &n); err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		out[day] += n
	}
	return out, rows.Err()
}

func (s *Store) LotsSince(ctx context.Context, since time.Time) ([]LotStat, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT created_at, source, credits - revoked, amount_satang FROM credit_lots WHERE created_at >= ? ORDER BY created_at`,
		since.Unix(),
	)
	if err != nil {
		return nil, fmt.Errorf("read lots: %w", err)
	}
	defer rows.Close()
	var out []LotStat
	for rows.Next() {
		var l LotStat
		var created int64
		if err := rows.Scan(&created, &l.Source, &l.Credits, &l.AmountSatang); err != nil {
			return nil, fmt.Errorf("read lots: %w", err)
		}
		l.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) MemberCounts(ctx context.Context, since time.Time) (total, joined int, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(created_at >= ?), 0) FROM members`, since.Unix(),
	).Scan(&total, &joined)
	if err != nil {
		return 0, 0, fmt.Errorf("count members: %w", err)
	}
	return total, joined, nil
}
