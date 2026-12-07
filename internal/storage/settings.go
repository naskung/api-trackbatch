package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
)

const clientHashSaltKey = "client_hash_salt"

func (s *Store) ClientHashSalt(ctx context.Context) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, clientHashSaltKey).Scan(&value)
	if err == nil {
		return value, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read client hash salt: %w", err)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate client hash salt: %w", err)
	}
	value = hex.EncodeToString(buf)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO NOTHING`,
		clientHashSaltKey, value,
	); err != nil {
		return "", fmt.Errorf("store client hash salt: %w", err)
	}
	return s.ClientHashSalt(ctx)
}
