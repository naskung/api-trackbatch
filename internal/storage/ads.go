package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sponsor_ads WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete sponsor ad: %w", err)
	}
	return nil
}
