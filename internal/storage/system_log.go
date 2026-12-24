package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	LogInfo  = "info"
	LogWarn  = "warn"
	LogError = "error"
)

var LogLevels = []string{LogInfo, LogWarn, LogError}

const maxLogMarks = 20000

type LogAttr struct {
	Key   string
	Value string
}

type LogEntry struct {
	ID      int64
	At      time.Time
	Level   string
	Area    string
	Message string
	Attrs   []LogAttr
}

func (e LogEntry) Attr(key string) string {
	for i := len(e.Attrs) - 1; i >= 0; i-- {
		if e.Attrs[i].Key == key {
			return e.Attrs[i].Value
		}
	}
	return ""
}

func (e LogEntry) Problem() bool {
	return e.Level == LogWarn || e.Level == LogError
}

type LogQuery struct {
	From     time.Time
	To       time.Time
	Levels   []string
	Area     string
	BeforeID int64
	Limit    int
}

type LogMark struct {
	At    time.Time
	Level string
}

type TrafficMinute struct {
	Minute       time.Time
	Requests     int
	ClientErrors int
	ServerErrors int
	Slow         int
	MaxMS        int64
	Numbers      int
	Results      int
	Pending      int
	Failed       int
}

func (t *TrafficMinute) Add(o TrafficMinute) {
	t.Requests += o.Requests
	t.ClientErrors += o.ClientErrors
	t.ServerErrors += o.ServerErrors
	t.Slow += o.Slow
	t.MaxMS = max(t.MaxMS, o.MaxMS)
	t.Numbers += o.Numbers
	t.Results += o.Results
	t.Pending += o.Pending
	t.Failed += o.Failed
}

func (s *Store) AddLogEntries(ctx context.Context, entries []LogEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO system_log (at, level, area, message, attrs) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, e := range entries {
		pairs := make([][2]string, len(e.Attrs))
		for i, a := range e.Attrs {
			pairs[i] = [2]string{a.Key, a.Value}
		}
		attrs, err := json.Marshal(pairs)
		if err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, e.At.UnixMilli(), e.Level, e.Area, e.Message, string(attrs)); err != nil {
			return fmt.Errorf("insert system log: %w", err)
		}
	}
	return tx.Commit()
}

func (s *Store) LogEntries(ctx context.Context, q LogQuery) ([]LogEntry, error) {
	var where []string
	var args []any
	if !q.From.IsZero() {
		where = append(where, "at >= ?")
		args = append(args, q.From.UnixMilli())
	}
	if !q.To.IsZero() {
		where = append(where, "at < ?")
		args = append(args, q.To.UnixMilli())
	}
	if len(q.Levels) > 0 {
		where = append(where, "level IN ("+strings.TrimSuffix(strings.Repeat("?,", len(q.Levels)), ",")+")")
		for _, l := range q.Levels {
			args = append(args, l)
		}
	}
	if q.Area != "" {
		where = append(where, "area = ?")
		args = append(args, q.Area)
	}
	if q.BeforeID > 0 {
		where = append(where, "id < ?")
		args = append(args, q.BeforeID)
	}
	query := `SELECT id, at, level, area, message, attrs FROM system_log`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogEntry
	for rows.Next() {
		var e LogEntry
		var at int64
		var attrs string
		if err := rows.Scan(&e.ID, &at, &e.Level, &e.Area, &e.Message, &attrs); err != nil {
			return nil, err
		}
		e.At = time.UnixMilli(at)
		var pairs [][2]string
		if err := json.Unmarshal([]byte(attrs), &pairs); err == nil {
			for _, p := range pairs {
				e.Attrs = append(e.Attrs, LogAttr{Key: p[0], Value: p[1]})
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) LogMarks(ctx context.Context, from, to time.Time) ([]LogMark, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, level FROM system_log WHERE at >= ? AND at < ? AND level IN (?, ?) ORDER BY at LIMIT ?`,
		from.UnixMilli(), to.UnixMilli(), LogWarn, LogError, maxLogMarks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogMark
	for rows.Next() {
		var m LogMark
		var at int64
		if err := rows.Scan(&at, &m.Level); err != nil {
			return nil, err
		}
		m.At = time.UnixMilli(at)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) CountLogProblems(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM system_log WHERE at >= ? AND level IN (?, ?)`,
		since.UnixMilli(), LogWarn, LogError).Scan(&n)
	return n, err
}

func (s *Store) AddTraffic(ctx context.Context, minutes []TrafficMinute) error {
	if len(minutes) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO system_traffic
		(minute, requests, client_errors, server_errors, slow, max_ms, numbers, results, pending, failed)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (minute) DO UPDATE SET
			requests = requests + excluded.requests,
			client_errors = client_errors + excluded.client_errors,
			server_errors = server_errors + excluded.server_errors,
			slow = slow + excluded.slow,
			max_ms = MAX(max_ms, excluded.max_ms),
			numbers = numbers + excluded.numbers,
			results = results + excluded.results,
			pending = pending + excluded.pending,
			failed = failed + excluded.failed`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, m := range minutes {
		if _, err := stmt.ExecContext(ctx, m.Minute.Unix()/60*60, m.Requests, m.ClientErrors, m.ServerErrors, m.Slow, m.MaxMS,
			m.Numbers, m.Results, m.Pending, m.Failed); err != nil {
			return fmt.Errorf("add system traffic: %w", err)
		}
	}
	return tx.Commit()
}

func (s *Store) Traffic(ctx context.Context, from, to time.Time) ([]TrafficMinute, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT minute, requests, client_errors, server_errors, slow, max_ms, numbers, results, pending, failed
		FROM system_traffic WHERE minute >= ? AND minute < ? ORDER BY minute`, from.Unix()/60*60, to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrafficMinute
	for rows.Next() {
		var m TrafficMinute
		var minute int64
		if err := rows.Scan(&minute, &m.Requests, &m.ClientErrors, &m.ServerErrors, &m.Slow, &m.MaxMS,
			&m.Numbers, &m.Results, &m.Pending, &m.Failed); err != nil {
			return nil, err
		}
		m.Minute = time.Unix(minute, 0)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) PurgeSystemLog(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM system_log WHERE at < ?`, before.UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("purge system log: %w", err)
	}
	removed, _ := res.RowsAffected()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM system_traffic WHERE minute < ?`, before.Unix()); err != nil {
		return removed, fmt.Errorf("purge system traffic: %w", err)
	}
	return removed, nil
}
