package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	EventCheck  = "check"
	EventAdd    = "add"
	EventRevoke = "revoke"
)

const (
	EventFilterChecks  = "checks"
	EventFilterRefunds = "refunds"
	EventFilterStuck   = "stuck"
	EventFilterAdded   = "added"
	EventFilterStaff   = "staff"
)

var EventFilters = []string{EventFilterChecks, EventFilterRefunds, EventFilterStuck, EventFilterAdded, EventFilterStaff}

const StuckCheckAfter = 15 * time.Minute

var ErrCheckSettled = errors.New("check already settled")

type Reservation struct {
	Takes   []CreditTake
	EventID int64
}

func (r Reservation) Granted() int {
	n := 0
	for _, take := range r.Takes {
		n += take.Amount
	}
	return n
}

type ReasonCount struct {
	Code  string
	Count int
}

type CreditEvent struct {
	ID         int64
	MemberID   int64
	MemberCode string
	Kind       string
	Credits    int
	Refunded   int
	Numbers    int
	Free       int
	Reason     string
	Note       string
	LotID      int64
	LotSource  string
	ReceiptNo  int64
	AdminName  string
	RefID      int64
	Open       bool
	CreatedAt  time.Time
	SettledAt  time.Time
}

func (e CreditEvent) Net() int {
	return e.Credits + e.Refunded
}

func (e CreditEvent) Charged() int {
	if e.Kind != EventCheck {
		return 0
	}
	return -e.Credits
}

func (e CreditEvent) Short() int {
	if e.Kind != EventCheck {
		return 0
	}
	return max(e.Numbers-e.Free-e.Charged(), 0)
}

func (e CreditEvent) Stuck(now time.Time) bool {
	return e.Kind == EventCheck && e.Open && now.Sub(e.CreatedAt) >= StuckCheckAfter
}

func (e CreditEvent) Reasons() []ReasonCount {
	if e.Kind != EventCheck {
		return nil
	}
	return DecodeReasons(e.Reason)
}

func EncodeReasons(reasons map[string]int) string {
	codes := make([]string, 0, len(reasons))
	for code, n := range reasons {
		if n > 0 && code != "" && !strings.ContainsAny(code, ":,") {
			codes = append(codes, code)
		}
	}
	slices.Sort(codes)
	parts := make([]string, len(codes))
	for i, code := range codes {
		parts[i] = code + ":" + strconv.Itoa(reasons[code])
	}
	return strings.Join(parts, ",")
}

func DecodeReasons(raw string) []ReasonCount {
	var out []ReasonCount
	for part := range strings.SplitSeq(raw, ",") {
		code, count, ok := strings.Cut(part, ":")
		n, err := strconv.Atoi(count)
		if !ok || err != nil || code == "" {
			continue
		}
		out = append(out, ReasonCount{Code: code, Count: n})
	}
	return out
}

type EventQuery struct {
	MemberID int64
	Filter   string
	BeforeID int64
	Limit    int
	Now      time.Time
}

const eventSelect = `SELECT e.id, e.member_id, COALESCE(m.code, ''), e.kind, e.credits, e.refunded, e.numbers, e.free, e.reason, e.note,
	COALESCE(e.lot_id, 0), COALESCE(l.source, ''), COALESCE(l.receipt_no, 0), COALESCE(a.username, ''), COALESCE(e.ref_id, 0),
	e.open, e.created_at, COALESCE(e.settled_at, 0)
	FROM credit_events e
	LEFT JOIN members m ON m.id = e.member_id
	LEFT JOIN credit_lots l ON l.id = e.lot_id
	LEFT JOIN admin_users a ON a.id = e.admin_id`

func (s *Store) CreditEvents(ctx context.Context, q EventQuery) ([]CreditEvent, error) {
	var where []string
	var args []any
	if q.MemberID != 0 {
		where, args = append(where, `e.member_id = ?`), append(args, q.MemberID)
	}
	if q.BeforeID > 0 {
		where, args = append(where, `e.id < ?`), append(args, q.BeforeID)
	}
	switch q.Filter {
	case EventFilterChecks:
		where = append(where, `e.kind = 'check'`)
	case EventFilterRefunds:
		where = append(where, `e.kind = 'check' AND e.refunded > 0`)
	case EventFilterStuck:
		where, args = append(where, `e.kind = 'check' AND e.open = 1 AND e.created_at <= ?`), append(args, q.Now.Add(-StuckCheckAfter).Unix())
	case EventFilterAdded:
		where = append(where, `e.kind = 'add'`)
	case EventFilterStaff:
		where = append(where, `e.admin_id IS NOT NULL`)
	}
	query := eventSelect
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, ` AND `)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY e.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("read credit events: %w", err)
	}
	return scanEvents(rows)
}

func (s *Store) CreditEvent(ctx context.Context, id int64) (CreditEvent, error) {
	rows, err := s.db.QueryContext(ctx, eventSelect+` WHERE e.id = ?`, id)
	if err != nil {
		return CreditEvent{}, fmt.Errorf("read credit event: %w", err)
	}
	events, err := scanEvents(rows)
	if err != nil {
		return CreditEvent{}, err
	}
	if len(events) == 0 {
		return CreditEvent{}, sql.ErrNoRows
	}
	return events[0], nil
}

func scanEvents(rows *sql.Rows) ([]CreditEvent, error) {
	defer rows.Close()
	var out []CreditEvent
	for rows.Next() {
		var e CreditEvent
		var open int
		var created, settled int64
		if err := rows.Scan(&e.ID, &e.MemberID, &e.MemberCode, &e.Kind, &e.Credits, &e.Refunded, &e.Numbers, &e.Free, &e.Reason, &e.Note,
			&e.LotID, &e.LotSource, &e.ReceiptNo, &e.AdminName, &e.RefID, &open, &created, &settled); err != nil {
			return nil, fmt.Errorf("read credit event: %w", err)
		}
		e.Open = open == 1
		e.CreatedAt = time.Unix(created, 0).UTC()
		if settled > 0 {
			e.SettledAt = time.Unix(settled, 0).UTC()
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) CountStuckChecks(ctx context.Context, now time.Time) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM credit_events WHERE kind = 'check' AND open = 1 AND created_at <= ?`,
		now.Add(-StuckCheckAfter).Unix(),
	).Scan(&n); err != nil {
		return 0, fmt.Errorf("count stuck checks: %w", err)
	}
	return n, nil
}

type MemberCredits struct {
	Member
	Received    int
	Used        int
	Balance     int
	Expired     int
	Revoked     int
	PaidSatang  int64
	Refunded    int
	Compensated int
	LastUsedDay string
}

func (m MemberCredits) Lost() int {
	return m.Expired + m.Revoked
}

const (
	MemberSortRecent  = "recent"
	MemberSortBalance = "balance"
	MemberSortUsed    = "used"
	MemberSortNew     = "new"
)

var MemberSorts = []string{MemberSortRecent, MemberSortBalance, MemberSortUsed, MemberSortNew}

var memberOrder = map[string]string{
	MemberSortRecent:  `last_used DESC, m.created_at DESC, m.id DESC`,
	MemberSortBalance: `balance DESC, m.created_at DESC, m.id DESC`,
	MemberSortUsed:    `used DESC, m.created_at DESC, m.id DESC`,
	MemberSortNew:     `m.created_at DESC, m.id DESC`,
}

type MemberQuery struct {
	Code   string
	Sort   string
	Limit  int
	Offset int
	Now    time.Time
}

const memberCreditsSelect = `SELECT m.id, m.code, m.created_at,
	COALESCE(SUM(l.credits), 0),
	COALESCE(SUM(l.credits - l.remaining - l.revoked), 0) AS used,
	COALESCE(SUM(CASE WHEN l.expires_at > ? THEN l.remaining ELSE 0 END), 0) AS balance,
	COALESCE(SUM(CASE WHEN l.expires_at <= ? THEN l.remaining ELSE 0 END), 0),
	COALESCE(SUM(l.revoked), 0),
	COALESCE(SUM(l.amount_satang), 0),
	COALESCE((SELECT SUM(e.refunded) FROM credit_events e WHERE e.member_id = m.id AND e.kind = 'check'), 0),
	COALESCE(SUM(CASE WHEN l.source = 'compensation' THEN l.credits ELSE 0 END), 0),
	COALESCE((SELECT MAX(u.day) FROM credit_usage u WHERE u.member_id = m.id AND u.used > 0), '') AS last_used
	FROM members m LEFT JOIN credit_lots l ON l.member_id = m.id`

func (s *Store) MemberCredits(ctx context.Context, q MemberQuery) ([]MemberCredits, int, error) {
	code := "%" + q.Code + "%"
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE code LIKE ?`, code).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count members: %w", err)
	}
	order, ok := memberOrder[q.Sort]
	if !ok {
		order = memberOrder[MemberSortRecent]
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	now := q.Now.Unix()
	rows, err := s.db.QueryContext(ctx,
		memberCreditsSelect+` WHERE m.code LIKE ? GROUP BY m.id ORDER BY `+order+` LIMIT ? OFFSET ?`,
		now, now, code, limit, max(q.Offset, 0),
	)
	if err != nil {
		return nil, 0, fmt.Errorf("read member credits: %w", err)
	}
	out, err := scanMemberCredits(rows)
	return out, total, err
}

func (s *Store) MemberCreditsByID(ctx context.Context, memberID int64, now time.Time) (MemberCredits, error) {
	rows, err := s.db.QueryContext(ctx, memberCreditsSelect+` WHERE m.id = ? GROUP BY m.id`, now.Unix(), now.Unix(), memberID)
	if err != nil {
		return MemberCredits{}, fmt.Errorf("read member credits: %w", err)
	}
	out, err := scanMemberCredits(rows)
	if err != nil {
		return MemberCredits{}, err
	}
	if len(out) == 0 {
		return MemberCredits{}, sql.ErrNoRows
	}
	return out[0], nil
}

func scanMemberCredits(rows *sql.Rows) ([]MemberCredits, error) {
	defer rows.Close()
	var out []MemberCredits
	for rows.Next() {
		var m MemberCredits
		var created int64
		if err := rows.Scan(&m.ID, &m.Code, &created, &m.Received, &m.Used, &m.Balance, &m.Expired, &m.Revoked,
			&m.PaidSatang, &m.Refunded, &m.Compensated, &m.LastUsedDay); err != nil {
			return nil, fmt.Errorf("read member credits: %w", err)
		}
		m.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}

func insertEvent(ctx context.Context, tx *sql.Tx, e CreditEvent, adminID int64, open bool, at time.Time) (int64, error) {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO credit_events (member_id, kind, credits, numbers, free, reason, note, lot_id, admin_id, ref_id, open, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.MemberID, e.Kind, e.Credits, e.Numbers, e.Free, e.Reason, e.Note,
		nullableID(e.LotID), nullableID(adminID), nullableID(e.RefID), boolInt(open), at.Unix(),
	)
	if err != nil {
		return 0, fmt.Errorf("record credit event: %w", err)
	}
	return res.LastInsertId()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
