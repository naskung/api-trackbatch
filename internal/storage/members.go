package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrDuplicateCode = errors.New("member code already in use")

const PendingPaymentWindow = time.Hour

const (
	PaymentPending = "pending"
	PaymentPaid    = "paid"
	PaymentFailed  = "failed"
	PaymentExpired = "expired"
)

type Member struct {
	ID         int64
	Code       string
	CreatedAt  time.Time
	Name       string
	PictureKey string
}

type SessionProfile struct {
	Name        string
	PictureKey  string
	PictureType string
	Picture     []byte
}

type NewLot struct {
	MemberID     int64
	Credits      int
	Source       string
	AmountSatang int64
	AdminID      int64
	Reason       string
	Note         string
	Settles      int64
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

type CreditLot struct {
	ID           int64
	MemberID     int64
	MemberCode   string
	Credits      int
	Remaining    int
	Revoked      int
	Source       string
	PaymentID    string
	AmountSatang int64
	AdminName    string
	ReceiptNo    int64
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

type CreditTake struct {
	LotID  int64
	Amount int
}

type CreditBalance struct {
	Credits         int
	NextExpiry      time.Time
	ExpiringCredits int
}

type DayUsage struct {
	Day  string
	Used int
}

type Payment struct {
	ID           string
	MemberID     int64
	Provider     string
	SessionID    string
	Credits      int
	AmountSatang int64
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type CreditTotals struct {
	Sold           int
	Outstanding    int
	PendingCredits int
	UsedInPeriod   int
	RevenueSatang  int64
}

func (s *Store) MemberByGoogleKey(ctx context.Context, key string) (Member, bool, error) {
	return scanMember(s.db.QueryRowContext(ctx, `SELECT id, code, created_at FROM members WHERE google_key = ?`, key))
}

func (s *Store) MemberByCode(ctx context.Context, code string) (Member, bool, error) {
	return scanMember(s.db.QueryRowContext(ctx, `SELECT id, code, created_at FROM members WHERE code = ?`, code))
}

func (s *Store) CreateMember(ctx context.Context, googleKey, code string, now time.Time) (Member, error) {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO members (google_key, code, created_at) VALUES (?, ?, ?) ON CONFLICT (google_key) DO NOTHING`,
		googleKey, code, now.Unix(),
	)
	if err != nil {
		if strings.Contains(err.Error(), "members.code") {
			return Member{}, ErrDuplicateCode
		}
		return Member{}, fmt.Errorf("create member: %w", err)
	}
	member, ok, err := s.MemberByGoogleKey(ctx, googleKey)
	if err == nil && !ok {
		err = errors.New("member vanished after insert")
	}
	return member, err
}

func (s *Store) DeleteMember(ctx context.Context, memberID int64, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete member: %w", err)
	}
	defer tx.Rollback()
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM member_sessions WHERE member_id = ?`, []any{memberID}},
		{`DELETE FROM credit_usage WHERE member_id = ?`, []any{memberID}},
		{`DELETE FROM credit_events WHERE member_id = ?`, []any{memberID}},
		{`DELETE FROM member_paid_numbers WHERE member_id = ?`, []any{memberID}},
		{`DELETE FROM chat_threads WHERE member_id = ?`, []any{memberID}},
		{`DELETE FROM transfer_reports WHERE member_id = ?`, []any{memberID}},
		{`UPDATE credit_lots SET remaining = 0 WHERE member_id = ?`, []any{memberID}},
		{`UPDATE payments SET status = ?, updated_at = ? WHERE member_id = ? AND status = ?`, []any{PaymentExpired, now.Unix(), memberID, PaymentPending}},
		{`DELETE FROM members WHERE id = ?`, []any{memberID}},
	} {
		if _, err := tx.ExecContext(ctx, stmt.query, stmt.args...); err != nil {
			return fmt.Errorf("delete member: %w", err)
		}
	}
	return tx.Commit()
}

func (s *Store) CreateSession(ctx context.Context, tokenHash string, memberID int64, profile SessionProfile, expiresAt time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO member_sessions (token_hash, member_id, expires_at, name, picture_key, picture_type, picture) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tokenHash, memberID, expiresAt.Unix(), profile.Name, profile.PictureKey, profile.PictureType, profile.Picture,
	); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (s *Store) SessionMember(ctx context.Context, tokenHash string, now time.Time) (Member, bool, error) {
	var m Member
	var created int64
	err := s.db.QueryRowContext(ctx,
		`SELECT m.id, m.code, m.created_at, s.name, s.picture_key FROM member_sessions s JOIN members m ON m.id = s.member_id
		 WHERE s.token_hash = ? AND s.expires_at > ?`,
		tokenHash, now.Unix(),
	).Scan(&m.ID, &m.Code, &created, &m.Name, &m.PictureKey)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, false, nil
	}
	if err != nil {
		return Member{}, false, fmt.Errorf("read session member: %w", err)
	}
	m.CreatedAt = time.Unix(created, 0).UTC()
	return m, true, nil
}

func (s *Store) SessionPicture(ctx context.Context, tokenHash string, now time.Time) (SessionProfile, bool, error) {
	var p SessionProfile
	err := s.db.QueryRowContext(ctx,
		`SELECT name, picture_key, picture_type, picture FROM member_sessions
		 WHERE token_hash = ? AND expires_at > ? AND picture_key != ''`,
		tokenHash, now.Unix(),
	).Scan(&p.Name, &p.PictureKey, &p.PictureType, &p.Picture)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionProfile{}, false, nil
	}
	if err != nil {
		return SessionProfile{}, false, fmt.Errorf("read session picture: %w", err)
	}
	return p, true, nil
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM member_sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s *Store) PurgeMembers(ctx context.Context, now time.Time, keepUsageFromDay string, keepEventsFrom time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM member_sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return fmt.Errorf("purge sessions: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM credit_usage WHERE day < ?`, keepUsageFromDay); err != nil {
		return fmt.Errorf("purge credit usage: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM credit_events WHERE created_at < ?`, keepEventsFrom.Unix()); err != nil {
		return fmt.Errorf("purge credit events: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM member_paid_numbers WHERE expires_at <= ?`, now.Unix()); err != nil {
		return fmt.Errorf("purge paid numbers: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return fmt.Errorf("purge admin sessions: %w", err)
	}
	return nil
}

func (s *Store) GrantCredits(ctx context.Context, lot NewLot) (CreditLot, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CreditLot{}, fmt.Errorf("begin grant: %w", err)
	}
	defer tx.Rollback()
	id, err := insertLot(ctx, tx, lot, nil)
	if err != nil {
		return CreditLot{}, err
	}
	if err := tx.Commit(); err != nil {
		return CreditLot{}, fmt.Errorf("commit grant: %w", err)
	}
	return s.Lot(ctx, id)
}

func (s *Store) CreditsForSale(ctx context.Context, pool int, now time.Time) (int, error) {
	var sold, pending int
	if err := s.db.QueryRowContext(ctx,
		`SELECT
		   (SELECT COALESCE(SUM(credits - revoked), 0) FROM credit_lots),
		   (SELECT COALESCE(SUM(credits), 0) FROM payments WHERE status = ? AND created_at > ?)`,
		PaymentPending, now.Add(-PendingPaymentWindow).Unix(),
	).Scan(&sold, &pending); err != nil {
		return 0, fmt.Errorf("read credits sold: %w", err)
	}
	return pool - sold - pending, nil
}

func insertLot(ctx context.Context, tx *sql.Tx, lot NewLot, paymentID any) (int64, error) {
	var adminID any
	if lot.AdminID != 0 {
		adminID = lot.AdminID
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO credit_lots (member_id, credits, remaining, source, payment_id, amount_satang, admin_id, created_at, expires_at, receipt_no)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CASE WHEN ? > 0 THEN (SELECT COALESCE(MAX(receipt_no), 0) + 1 FROM credit_lots) END)`,
		lot.MemberID, lot.Credits, lot.Credits, lot.Source, paymentID, lot.AmountSatang, adminID, lot.CreatedAt.Unix(), lot.ExpiresAt.Unix(),
		lot.AmountSatang,
	)
	if err != nil {
		return 0, fmt.Errorf("insert credit lot: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("insert credit lot: %w", err)
	}
	if lot.Settles != 0 {
		res, err := tx.ExecContext(ctx,
			`UPDATE credit_events SET open = 0, settled_at = ? WHERE id = ? AND member_id = ? AND kind = 'check' AND open = 1`,
			lot.CreatedAt.Unix(), lot.Settles, lot.MemberID,
		)
		if err != nil {
			return 0, fmt.Errorf("settle credit check: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return 0, ErrCheckSettled
		}
	}
	event := CreditEvent{MemberID: lot.MemberID, Kind: EventAdd, Credits: lot.Credits, Reason: lot.Reason, Note: lot.Note, LotID: id, RefID: lot.Settles}
	if _, err := insertEvent(ctx, tx, event, lot.AdminID, false, lot.CreatedAt); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) Lot(ctx context.Context, id int64) (CreditLot, error) {
	rows, err := s.db.QueryContext(ctx, lotSelect+` WHERE l.id = ?`, id)
	if err != nil {
		return CreditLot{}, fmt.Errorf("read credit lot: %w", err)
	}
	lots, err := scanLots(rows)
	if err != nil {
		return CreditLot{}, err
	}
	if len(lots) == 0 {
		return CreditLot{}, sql.ErrNoRows
	}
	return lots[0], nil
}

func (s *Store) CreditBalance(ctx context.Context, memberID int64, now time.Time) (CreditBalance, error) {
	var balance CreditBalance
	var next sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(remaining), 0), MIN(expires_at) FROM credit_lots
		 WHERE member_id = ? AND remaining > 0 AND expires_at > ?`,
		memberID, now.Unix(),
	).Scan(&balance.Credits, &next)
	if err != nil {
		return balance, fmt.Errorf("read credit balance: %w", err)
	}
	if !next.Valid {
		return balance, nil
	}
	balance.NextExpiry = time.Unix(next.Int64, 0).UTC()
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(remaining), 0) FROM credit_lots WHERE member_id = ? AND remaining > 0 AND expires_at = ?`,
		memberID, next.Int64,
	).Scan(&balance.ExpiringCredits)
	if err != nil {
		return balance, fmt.Errorf("read expiring credits: %w", err)
	}
	return balance, nil
}

func (s *Store) ReserveCredits(ctx context.Context, memberID int64, want, free int, now time.Time, day string) (Reservation, error) {
	want, free = max(want, 0), max(free, 0)
	if want == 0 && free == 0 {
		return Reservation{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Reservation{}, fmt.Errorf("begin credit reservation: %w", err)
	}
	defer tx.Rollback()
	var res Reservation
	if want > 0 {
		rows, err := tx.QueryContext(ctx,
			`SELECT id, remaining FROM credit_lots WHERE member_id = ? AND remaining > 0 AND expires_at > ?
			 ORDER BY expires_at, id`,
			memberID, now.Unix(),
		)
		if err != nil {
			return Reservation{}, fmt.Errorf("read credit lots: %w", err)
		}
		left := want
		for rows.Next() && left > 0 {
			var take CreditTake
			var remaining int
			if err := rows.Scan(&take.LotID, &remaining); err != nil {
				rows.Close()
				return Reservation{}, fmt.Errorf("read credit lot: %w", err)
			}
			take.Amount = min(remaining, left)
			left -= take.Amount
			res.Takes = append(res.Takes, take)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return Reservation{}, fmt.Errorf("read credit lots: %w", err)
		}
	}
	for _, take := range res.Takes {
		if _, err := tx.ExecContext(ctx, `UPDATE credit_lots SET remaining = remaining - ? WHERE id = ?`, take.Amount, take.LotID); err != nil {
			return Reservation{}, fmt.Errorf("reserve credits: %w", err)
		}
	}
	granted := res.Granted()
	if granted > 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO credit_usage (member_id, day, used) VALUES (?, ?, ?)
			 ON CONFLICT (member_id, day) DO UPDATE SET used = used + excluded.used`,
			memberID, day, granted,
		); err != nil {
			return Reservation{}, fmt.Errorf("record credit usage: %w", err)
		}
	}
	if granted > 0 || free > 0 {
		event := CreditEvent{MemberID: memberID, Kind: EventCheck, Credits: -granted, Numbers: want + free, Free: free}
		if res.EventID, err = insertEvent(ctx, tx, event, 0, granted > 0, now); err != nil {
			return Reservation{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Reservation{}, fmt.Errorf("commit credit reservation: %w", err)
	}
	return res, nil
}

func (s *Store) ReleaseCredits(ctx context.Context, memberID int64, res Reservation, amount int, reason string, quiet bool, now time.Time, day string) error {
	granted := res.Granted()
	if granted == 0 {
		if !quiet || res.EventID == 0 {
			return nil
		}
		if _, err := s.db.ExecContext(ctx, `DELETE FROM credit_events WHERE id = ? AND member_id = ?`, res.EventID, memberID); err != nil {
			return fmt.Errorf("drop quiet re-check: %w", err)
		}
		return nil
	}
	released := max(min(amount, granted), 0)
	if released == 0 {
		reason = ""
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin credit release: %w", err)
	}
	defer tx.Rollback()
	if res.EventID != 0 {
		query := `UPDATE credit_events SET open = 0, refunded = ?, reason = ?, settled_at = ? WHERE id = ? AND member_id = ? AND open = 1`
		args := []any{released, reason, now.Unix(), res.EventID, memberID}
		if quiet && released == granted {
			query, args = `DELETE FROM credit_events WHERE id = ? AND member_id = ? AND open = 1`, args[3:]
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("settle credit check: %w", err)
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return ErrCheckSettled
		}
	}
	left := released
	for i := len(res.Takes) - 1; i >= 0 && left > 0; i-- {
		back := min(res.Takes[i].Amount, left)
		if _, err := tx.ExecContext(ctx,
			`UPDATE credit_lots SET remaining = remaining + ? WHERE id = ? AND member_id = ?`,
			back, res.Takes[i].LotID, memberID,
		); err != nil {
			return fmt.Errorf("release credits: %w", err)
		}
		left -= back
	}
	if released > 0 {
		if _, err := tx.ExecContext(ctx,
			`UPDATE credit_usage SET used = MAX(used - ?, 0) WHERE member_id = ? AND day = ?`,
			released, memberID, day,
		); err != nil {
			return fmt.Errorf("release credit usage: %w", err)
		}
	}
	return tx.Commit()
}

func (s *Store) MemberLots(ctx context.Context, memberID int64, limit int) ([]CreditLot, error) {
	rows, err := s.db.QueryContext(ctx, lotSelect+` WHERE l.member_id = ? ORDER BY l.created_at DESC, l.id DESC LIMIT ?`, memberID, limit)
	if err != nil {
		return nil, fmt.Errorf("read credit lots: %w", err)
	}
	return scanLots(rows)
}

func (s *Store) RecentLots(ctx context.Context, limit int) ([]CreditLot, error) {
	rows, err := s.db.QueryContext(ctx, lotSelect+` ORDER BY l.created_at DESC, l.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("read credit lots: %w", err)
	}
	return scanLots(rows)
}

func (s *Store) RevokeLot(ctx context.Context, lotID, adminID int64, now time.Time) (CreditLot, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CreditLot{}, fmt.Errorf("begin revoke: %w", err)
	}
	defer tx.Rollback()
	var memberID int64
	var remaining int
	err = tx.QueryRowContext(ctx, `SELECT member_id, remaining FROM credit_lots WHERE id = ? AND remaining > 0`, lotID).Scan(&memberID, &remaining)
	if errors.Is(err, sql.ErrNoRows) {
		return CreditLot{}, sql.ErrNoRows
	}
	if err != nil {
		return CreditLot{}, fmt.Errorf("read credit lot: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE credit_lots SET revoked = revoked + remaining, remaining = 0 WHERE id = ?`, lotID); err != nil {
		return CreditLot{}, fmt.Errorf("revoke credit lot: %w", err)
	}
	event := CreditEvent{MemberID: memberID, Kind: EventRevoke, Credits: -remaining, LotID: lotID}
	if _, err := insertEvent(ctx, tx, event, adminID, false, now); err != nil {
		return CreditLot{}, err
	}
	if err := tx.Commit(); err != nil {
		return CreditLot{}, fmt.Errorf("commit revoke: %w", err)
	}
	return s.Lot(ctx, lotID)
}

func (s *Store) MemberUsage(ctx context.Context, memberID int64, fromDay string) ([]DayUsage, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT day, used FROM credit_usage WHERE member_id = ? AND day >= ? AND used > 0 ORDER BY day DESC`,
		memberID, fromDay,
	)
	if err != nil {
		return nil, fmt.Errorf("read credit usage: %w", err)
	}
	defer rows.Close()
	var out []DayUsage
	for rows.Next() {
		var u DayUsage
		if err := rows.Scan(&u.Day, &u.Used); err != nil {
			return nil, fmt.Errorf("read credit usage: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CreditTotals(ctx context.Context, now time.Time, fromDay, beforeDay string) (CreditTotals, error) {
	var t CreditTotals
	err := s.db.QueryRowContext(ctx,
		`SELECT
		   (SELECT COALESCE(SUM(credits - revoked), 0) FROM credit_lots),
		   (SELECT COALESCE(SUM(remaining), 0) FROM credit_lots WHERE expires_at > ?),
		   (SELECT COALESCE(SUM(credits), 0) FROM payments WHERE status = ? AND created_at > ?),
		   (SELECT COALESCE(SUM(used), 0) FROM credit_usage WHERE day >= ? AND day < ?),
		   (SELECT COALESCE(SUM(amount_satang), 0) FROM credit_lots)`,
		now.Unix(), PaymentPending, now.Add(-PendingPaymentWindow).Unix(), fromDay, beforeDay,
	).Scan(&t.Sold, &t.Outstanding, &t.PendingCredits, &t.UsedInPeriod, &t.RevenueSatang)
	if err != nil {
		return t, fmt.Errorf("read credit totals: %w", err)
	}
	return t, nil
}

func (s *Store) CreatePayment(ctx context.Context, p Payment) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO payments (id, member_id, provider, session_id, credits, amount_satang, status, created_at, updated_at)
		 VALUES (?, ?, ?, NULL, ?, ?, ?, ?, ?)`,
		p.ID, p.MemberID, p.Provider, p.Credits, p.AmountSatang, PaymentPending, p.CreatedAt.Unix(), p.CreatedAt.Unix(),
	); err != nil {
		return fmt.Errorf("create payment: %w", err)
	}
	return nil
}

func (s *Store) SetPaymentSession(ctx context.Context, id, sessionID string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE payments SET session_id = ?, updated_at = ? WHERE id = ?`, sessionID, now.Unix(), id,
	); err != nil {
		return fmt.Errorf("update payment: %w", err)
	}
	return nil
}

func (s *Store) PaymentByID(ctx context.Context, id string) (Payment, bool, error) {
	return scanPayment(s.db.QueryRowContext(ctx, paymentSelect+` WHERE id = ?`, id))
}

func (s *Store) LatestPayment(ctx context.Context, memberID int64) (Payment, bool, error) {
	return scanPayment(s.db.QueryRowContext(ctx, paymentSelect+` WHERE member_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`, memberID))
}

func (s *Store) CompletePayment(ctx context.Context, id string, now, expiresAt time.Time) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin payment completion: %w", err)
	}
	defer tx.Rollback()
	p, ok, err := scanPayment(tx.QueryRowContext(ctx, paymentSelect+` WHERE id = ?`, id))
	if err != nil {
		return false, err
	}
	if !ok {
		return false, sql.ErrNoRows
	}
	if p.Status == PaymentPaid {
		return false, nil
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE id = ?`, p.MemberID).Scan(&exists); err != nil {
		return false, fmt.Errorf("read member: %w", err)
	}
	if exists > 0 {
		if _, err := insertLot(ctx, tx, NewLot{
			MemberID: p.MemberID, Credits: p.Credits, Source: p.Provider, AmountSatang: p.AmountSatang,
			CreatedAt: now, ExpiresAt: expiresAt,
		}, p.ID); err != nil {
			return false, err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE payments SET status = ?, updated_at = ? WHERE id = ?`, PaymentPaid, now.Unix(), id,
	); err != nil {
		return false, fmt.Errorf("mark payment paid: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit payment completion: %w", err)
	}
	return exists > 0, nil
}

func (s *Store) EndPayment(ctx context.Context, id, status string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE payments SET status = ?, updated_at = ? WHERE id = ? AND status = ?`,
		status, now.Unix(), id, PaymentPending,
	); err != nil {
		return fmt.Errorf("end payment: %w", err)
	}
	return nil
}

const lotSelect = `SELECT l.id, l.member_id, COALESCE(m.code, ''), l.credits, l.remaining, l.revoked, l.source,
	COALESCE(l.payment_id, ''), l.amount_satang, COALESCE(a.username, ''), COALESCE(l.receipt_no, 0), l.created_at, l.expires_at
	FROM credit_lots l LEFT JOIN members m ON m.id = l.member_id LEFT JOIN admin_users a ON a.id = l.admin_id`

const paymentSelect = `SELECT id, member_id, provider, COALESCE(session_id, ''), credits, amount_satang, status, created_at, updated_at FROM payments`

func scanLots(rows *sql.Rows) ([]CreditLot, error) {
	defer rows.Close()
	var out []CreditLot
	for rows.Next() {
		var l CreditLot
		var created, expires int64
		if err := rows.Scan(&l.ID, &l.MemberID, &l.MemberCode, &l.Credits, &l.Remaining, &l.Revoked, &l.Source,
			&l.PaymentID, &l.AmountSatang, &l.AdminName, &l.ReceiptNo, &created, &expires); err != nil {
			return nil, fmt.Errorf("read credit lot: %w", err)
		}
		l.CreatedAt = time.Unix(created, 0).UTC()
		l.ExpiresAt = time.Unix(expires, 0).UTC()
		out = append(out, l)
	}
	return out, rows.Err()
}

func scanMember(row *sql.Row) (Member, bool, error) {
	var m Member
	var created int64
	err := row.Scan(&m.ID, &m.Code, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, false, nil
	}
	if err != nil {
		return Member{}, false, fmt.Errorf("read member: %w", err)
	}
	m.CreatedAt = time.Unix(created, 0).UTC()
	return m, true, nil
}

func scanPayment(row *sql.Row) (Payment, bool, error) {
	var p Payment
	var created, updated int64
	err := row.Scan(&p.ID, &p.MemberID, &p.Provider, &p.SessionID, &p.Credits, &p.AmountSatang, &p.Status, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Payment{}, false, nil
	}
	if err != nil {
		return Payment{}, false, fmt.Errorf("read payment: %w", err)
	}
	p.CreatedAt = time.Unix(created, 0).UTC()
	p.UpdatedAt = time.Unix(updated, 0).UTC()
	return p, true, nil
}
