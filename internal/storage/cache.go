package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/shipment"
)

type CacheKey struct {
	Carrier carrier.Code
	Number  string
}

type CachedReport struct {
	Report    shipment.Report
	FetchedAt time.Time
}

func (s *Store) CachedReports(ctx context.Context, keys []CacheKey) (map[CacheKey]CachedReport, error) {
	found := make(map[CacheKey]CachedReport, len(keys))
	now := s.now().Unix()
	for _, key := range keys {
		var payload string
		var fetchedAt int64
		err := s.db.QueryRowContext(ctx,
			`SELECT report_json, fetched_at FROM tracking_cache
			 WHERE carrier = ? AND tracking_number = ? AND expires_at > ?`,
			string(key.Carrier), key.Number, now,
		).Scan(&payload, &fetchedAt)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read tracking cache: %w", err)
		}
		var report shipment.Report
		if err := json.Unmarshal([]byte(payload), &report); err != nil {
			continue
		}
		found[key] = CachedReport{Report: report, FetchedAt: time.Unix(fetchedAt, 0).UTC()}
	}
	return found, nil
}

func (s *Store) SaveReport(ctx context.Context, key CacheKey, report shipment.Report, fetchedAt time.Time, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	payload, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO tracking_cache (carrier, tracking_number, report_json, fetched_at, expires_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (carrier, tracking_number) DO UPDATE SET
		   report_json = excluded.report_json,
		   fetched_at = excluded.fetched_at,
		   expires_at = excluded.expires_at`,
		string(key.Carrier), key.Number, string(payload), fetchedAt.Unix(), fetchedAt.Add(ttl).Unix(),
	)
	if err != nil {
		return fmt.Errorf("write tracking cache: %w", err)
	}
	return nil
}

func (s *Store) PurgeExpired(ctx context.Context, keepClientQuotaFromDay, keepQuotaFromDay string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM tracking_cache WHERE expires_at <= ?`, s.now().Unix())
	if err != nil {
		return 0, fmt.Errorf("purge tracking cache: %w", err)
	}
	removed, _ := res.RowsAffected()
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM quota_usage WHERE day < ? OR (day < ? AND scope LIKE 'client:%')`,
		keepQuotaFromDay, keepClientQuotaFromDay,
	); err != nil {
		return removed, fmt.Errorf("purge quota usage: %w", err)
	}
	return removed, nil
}
