package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

func (s *Store) Sales(ctx context.Context, from, before time.Time, code string) ([]CreditLot, error) {
	query := lotSelect + ` WHERE l.receipt_no IS NOT NULL AND l.created_at >= ? AND l.created_at < ?`
	args := []any{from.Unix(), before.Unix()}
	if code != "" {
		query += ` AND m.code = ?`
		args = append(args, code)
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY l.receipt_no DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("read sales: %w", err)
	}
	return scanLots(rows)
}

func (s *Store) LotTransferTime(ctx context.Context, lotID int64) (time.Time, bool, error) {
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT transferred_at FROM transfer_reports WHERE lot_id = ?`, lotID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("read transfer time: %w", err)
	}
	return time.Unix(at, 0).UTC(), true, nil
}
