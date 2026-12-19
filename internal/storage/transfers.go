package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	TransferPending  = "pending"
	TransferApproved = "approved"
	TransferRejected = "rejected"
)

var (
	ErrTooManyTransfers = errors.New("too many transfer reports are waiting")
	ErrTransferResolved = errors.New("transfer report was already handled")
)

type NewTransfer struct {
	MemberID      int64
	Credits       int
	AmountSatang  int64
	TransferredAt time.Time
	CreatedAt     time.Time
}

type Transfer struct {
	ID            int64
	MemberID      int64
	MemberCode    string
	Credits       int
	AmountSatang  int64
	TransferredAt time.Time
	Status        string
	LotID         int64
	AdminName     string
	CreatedAt     time.Time
	ResolvedAt    time.Time
}

func (s *Store) CreateTransfer(ctx context.Context, t NewTransfer, maxPending int) (Transfer, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Transfer{}, fmt.Errorf("begin transfer report: %w", err)
	}
	defer tx.Rollback()
	var pending int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM transfer_reports WHERE member_id = ? AND status = ?`, t.MemberID, TransferPending,
	).Scan(&pending); err != nil {
		return Transfer{}, fmt.Errorf("count transfer reports: %w", err)
	}
	if pending >= maxPending {
		return Transfer{}, ErrTooManyTransfers
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO transfer_reports (member_id, credits, amount_satang, transferred_at, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		t.MemberID, t.Credits, t.AmountSatang, t.TransferredAt.Unix(), TransferPending, t.CreatedAt.Unix(),
	)
	if err != nil {
		return Transfer{}, fmt.Errorf("insert transfer report: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Transfer{}, fmt.Errorf("insert transfer report: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Transfer{}, fmt.Errorf("commit transfer report: %w", err)
	}
	return s.Transfer(ctx, id)
}

func (s *Store) Transfer(ctx context.Context, id int64) (Transfer, error) {
	transfers, err := s.queryTransfers(ctx, transferSelect+` WHERE t.id = ?`, id)
	if err != nil {
		return Transfer{}, err
	}
	if len(transfers) == 0 {
		return Transfer{}, sql.ErrNoRows
	}
	return transfers[0], nil
}

func (s *Store) MemberTransfers(ctx context.Context, memberID int64, limit int) ([]Transfer, error) {
	return s.queryTransfers(ctx, transferSelect+` WHERE t.member_id = ? ORDER BY t.created_at DESC, t.id DESC LIMIT ?`, memberID, limit)
}

func (s *Store) PendingTransfers(ctx context.Context, limit int) ([]Transfer, error) {
	return s.queryTransfers(ctx, transferSelect+` WHERE t.status = ? ORDER BY t.created_at, t.id LIMIT ?`, TransferPending, limit)
}

func (s *Store) CountPendingTransfers(ctx context.Context, memberID int64) (int, error) {
	query, args := `SELECT COUNT(*) FROM transfer_reports WHERE status = ?`, []any{TransferPending}
	if memberID != 0 {
		query += ` AND member_id = ?`
		args = append(args, memberID)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count transfer reports: %w", err)
	}
	return n, nil
}

func (s *Store) ApproveTransfer(ctx context.Context, id int64, lot NewLot, pool int) (Transfer, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Transfer{}, fmt.Errorf("begin transfer approval: %w", err)
	}
	defer tx.Rollback()
	var memberID, amount int64
	var credits int
	var status string
	err = tx.QueryRowContext(ctx,
		`SELECT member_id, credits, amount_satang, status FROM transfer_reports WHERE id = ?`, id,
	).Scan(&memberID, &credits, &amount, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return Transfer{}, sql.ErrNoRows
	}
	if err != nil {
		return Transfer{}, fmt.Errorf("read transfer report: %w", err)
	}
	if status != TransferPending {
		return Transfer{}, ErrTransferResolved
	}
	forSale, err := creditsForSale(ctx, tx, pool, lot.CreatedAt)
	if err != nil {
		return Transfer{}, err
	}
	if credits > forSale {
		return Transfer{}, ErrPoolExhausted
	}
	lot.MemberID, lot.Credits, lot.AmountSatang = memberID, credits, amount
	lotID, err := insertLot(ctx, tx, lot, nil)
	if err != nil {
		return Transfer{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE transfer_reports SET status = ?, lot_id = ?, admin_id = ?, resolved_at = ? WHERE id = ?`,
		TransferApproved, lotID, nullableID(lot.AdminID), lot.CreatedAt.Unix(), id,
	); err != nil {
		return Transfer{}, fmt.Errorf("approve transfer report: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Transfer{}, fmt.Errorf("commit transfer approval: %w", err)
	}
	return s.Transfer(ctx, id)
}

func (s *Store) RejectTransfer(ctx context.Context, id, adminID int64, now time.Time) (Transfer, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE transfer_reports SET status = ?, admin_id = ?, resolved_at = ? WHERE id = ? AND status = ?`,
		TransferRejected, nullableID(adminID), now.Unix(), id, TransferPending,
	)
	if err != nil {
		return Transfer{}, fmt.Errorf("reject transfer report: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Transfer(ctx, id); err != nil {
			return Transfer{}, err
		}
		return Transfer{}, ErrTransferResolved
	}
	return s.Transfer(ctx, id)
}

func (s *Store) PurgeTransfers(ctx context.Context, resolvedBefore time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM transfer_reports WHERE status != ? AND resolved_at < ?`, TransferPending, resolvedBefore.Unix(),
	); err != nil {
		return fmt.Errorf("purge transfer reports: %w", err)
	}
	return nil
}

func nullableID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

const transferSelect = `SELECT t.id, t.member_id, COALESCE(m.code, ''), t.credits, t.amount_satang, t.transferred_at, t.status,
	COALESCE(t.lot_id, 0), COALESCE(a.username, ''), t.created_at, COALESCE(t.resolved_at, 0)
	FROM transfer_reports t LEFT JOIN members m ON m.id = t.member_id LEFT JOIN admin_users a ON a.id = t.admin_id`

func (s *Store) queryTransfers(ctx context.Context, query string, args ...any) ([]Transfer, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read transfer reports: %w", err)
	}
	defer rows.Close()
	var out []Transfer
	for rows.Next() {
		var t Transfer
		var transferred, created, resolved int64
		if err := rows.Scan(&t.ID, &t.MemberID, &t.MemberCode, &t.Credits, &t.AmountSatang, &transferred, &t.Status,
			&t.LotID, &t.AdminName, &created, &resolved); err != nil {
			return nil, fmt.Errorf("read transfer report: %w", err)
		}
		t.TransferredAt = time.Unix(transferred, 0).UTC()
		t.CreatedAt = time.Unix(created, 0).UTC()
		if resolved > 0 {
			t.ResolvedAt = time.Unix(resolved, 0).UTC()
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
