package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

type SponsorAd struct {
	ID        int64
	Title     string
	LinkURL   string
	ImageType string
	Image     []byte
	Active    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (s *Store) CreateSponsorAd(ctx context.Context, ad SponsorAd) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO sponsor_ads (title, link_url, image, image_type, active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ad.Title, ad.LinkURL, ad.Image, ad.ImageType, ad.Active, ad.CreatedAt.Unix(), ad.CreatedAt.Unix(),
	)
	if err != nil {
		return 0, fmt.Errorf("create sponsor ad: %w", err)
	}
	return res.LastInsertId()
}

func (s *Store) SponsorAds(ctx context.Context, activeOnly bool) ([]SponsorAd, error) {
	query := `SELECT id, title, link_url, image_type, active, created_at, updated_at FROM sponsor_ads`
	if activeOnly {
		query += ` WHERE active = 1`
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY id DESC`)
	if err != nil {
		return nil, fmt.Errorf("read sponsor ads: %w", err)
	}
	defer rows.Close()
	var out []SponsorAd
	for rows.Next() {
		var ad SponsorAd
		var created, updated int64
		if err := rows.Scan(&ad.ID, &ad.Title, &ad.LinkURL, &ad.ImageType, &ad.Active, &created, &updated); err != nil {
			return nil, fmt.Errorf("read sponsor ad: %w", err)
		}
		ad.CreatedAt = time.Unix(created, 0).UTC()
		ad.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, ad)
	}
	return out, rows.Err()
}

func (s *Store) SponsorAdImage(ctx context.Context, id int64) (SponsorAd, bool, error) {
	var ad SponsorAd
	var updated int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, image, image_type, active, updated_at FROM sponsor_ads WHERE id = ?`, id,
	).Scan(&ad.ID, &ad.Image, &ad.ImageType, &ad.Active, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ad, false, nil
	}
	if err != nil {
		return ad, false, fmt.Errorf("read sponsor ad image: %w", err)
	}
	ad.UpdatedAt = time.Unix(updated, 0).UTC()
	return ad, true, nil
}

func (s *Store) SetSponsorAdActive(ctx context.Context, id int64, active bool, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE sponsor_ads SET active = ?, updated_at = ? WHERE id = ?`, active, now.Unix(), id,
	); err != nil {
		return fmt.Errorf("update sponsor ad: %w", err)
	}
	return nil
}

func (s *Store) DeleteSponsorAd(ctx context.Context, id int64) error {
	return s.deleteAd(ctx, "sponsor", `DELETE FROM sponsor_ads WHERE id = ?`, id)
}

func (s *Store) deleteAd(ctx context.Context, kind, query string, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delete %s ad: %w", kind, err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, query, id); err != nil {
		return fmt.Errorf("delete %s ad: %w", kind, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ad_placements WHERE kind = ? AND ad_id = ?`, kind, id); err != nil {
		return fmt.Errorf("delete %s ad placements: %w", kind, err)
	}
	return tx.Commit()
}

type GoogleAd struct {
	ID        int64
	Title     string
	Slot      string
	Active    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (s *Store) CreateGoogleAd(ctx context.Context, ad GoogleAd) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO google_ads (title, slot, active, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		ad.Title, ad.Slot, ad.Active, ad.CreatedAt.Unix(), ad.CreatedAt.Unix(),
	)
	if err != nil {
		return 0, fmt.Errorf("create google ad: %w", err)
	}
	return res.LastInsertId()
}

func (s *Store) GoogleAds(ctx context.Context) ([]GoogleAd, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, title, slot, active, created_at, updated_at FROM google_ads ORDER BY id DESC`)
	if err != nil {
		return nil, fmt.Errorf("read google ads: %w", err)
	}
	defer rows.Close()
	var out []GoogleAd
	for rows.Next() {
		var ad GoogleAd
		var created, updated int64
		if err := rows.Scan(&ad.ID, &ad.Title, &ad.Slot, &ad.Active, &created, &updated); err != nil {
			return nil, fmt.Errorf("read google ad: %w", err)
		}
		ad.CreatedAt = time.Unix(created, 0).UTC()
		ad.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, ad)
	}
	return out, rows.Err()
}

func (s *Store) SetGoogleAdActive(ctx context.Context, id int64, active bool, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE google_ads SET active = ?, updated_at = ? WHERE id = ?`, active, now.Unix(), id,
	); err != nil {
		return fmt.Errorf("update google ad: %w", err)
	}
	return nil
}

func (s *Store) DeleteGoogleAd(ctx context.Context, id int64) error {
	return s.deleteAd(ctx, "google", `DELETE FROM google_ads WHERE id = ?`, id)
}

type AdPlacement struct {
	ID        int64
	Kind      string
	AdID      int64
	Page      string
	Zone      string
	CreatedAt time.Time
}

func (s *Store) AdPlacements(ctx context.Context) ([]AdPlacement, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, ad_id, page, zone, created_at FROM ad_placements ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("read ad placements: %w", err)
	}
	defer rows.Close()
	var out []AdPlacement
	for rows.Next() {
		var p AdPlacement
		var created int64
		if err := rows.Scan(&p.ID, &p.Kind, &p.AdID, &p.Page, &p.Zone, &created); err != nil {
			return nil, fmt.Errorf("read ad placement: %w", err)
		}
		p.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) AddAdPlacement(ctx context.Context, p AdPlacement) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO ad_placements (kind, ad_id, page, zone, created_at) VALUES (?, ?, ?, ?, ?)`,
		p.Kind, p.AdID, p.Page, p.Zone, p.CreatedAt.Unix(),
	); err != nil {
		return fmt.Errorf("add ad placement: %w", err)
	}
	return nil
}

func (s *Store) MoveAdPlacement(ctx context.Context, id int64, zone string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE OR IGNORE ad_placements SET zone = ? WHERE id = ?`, zone, id); err != nil {
		return fmt.Errorf("move ad placement: %w", err)
	}
	return nil
}

func (s *Store) DeleteAdPlacement(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM ad_placements WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete ad placement: %w", err)
	}
	return nil
}

type PlacedAd struct {
	Zone      string
	Kind      string
	AdID      int64
	Title     string
	LinkURL   string
	Slot      string
	UpdatedAt time.Time
}

func (s *Store) PlacedAds(ctx context.Context, page string) ([]PlacedAd, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.zone, p.kind, p.ad_id, COALESCE(sa.title, ga.title), COALESCE(sa.link_url, ''), COALESCE(ga.slot, ''), COALESCE(sa.updated_at, ga.updated_at)
		FROM ad_placements p
		LEFT JOIN sponsor_ads sa ON p.kind = 'sponsor' AND sa.id = p.ad_id AND sa.active = 1
		LEFT JOIN google_ads ga ON p.kind = 'google' AND ga.id = p.ad_id AND ga.active = 1
		WHERE (sa.id IS NOT NULL OR ga.id IS NOT NULL) AND p.page IN ('*', ?)
		ORDER BY p.id`, page)
	if err != nil {
		return nil, fmt.Errorf("read placed ads: %w", err)
	}
	defer rows.Close()
	var out []PlacedAd
	seen := map[string]bool{}
	for rows.Next() {
		var ad PlacedAd
		var updated int64
		if err := rows.Scan(&ad.Zone, &ad.Kind, &ad.AdID, &ad.Title, &ad.LinkURL, &ad.Slot, &updated); err != nil {
			return nil, fmt.Errorf("read placed ad: %w", err)
		}
		key := ad.Zone + "|" + ad.Kind + "|" + strconv.FormatInt(ad.AdID, 10)
		if seen[key] {
			continue
		}
		seen[key] = true
		ad.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, ad)
	}
	return out, rows.Err()
}
