package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrDuplicateUsername = errors.New("username already in use")

type AdminUser struct {
	ID           int64
	Username     string
	PasswordHash string
	Role         string
	Disabled     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const adminSelect = `SELECT id, username, password_hash, role, disabled, created_at, updated_at FROM admin_users`

func (s *Store) CreateAdmin(ctx context.Context, username, passwordHash, role string, now time.Time) (AdminUser, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO admin_users (username, password_hash, role, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		username, passwordHash, role, now.Unix(), now.Unix(),
	)
	if err != nil {
		if strings.Contains(err.Error(), "admin_users.username") {
			return AdminUser{}, ErrDuplicateUsername
		}
		return AdminUser{}, fmt.Errorf("create admin: %w", err)
	}
	id, _ := res.LastInsertId()
	user, _, err := s.AdminByID(ctx, id)
	return user, err
}

func (s *Store) AdminByUsername(ctx context.Context, username string) (AdminUser, bool, error) {
	return scanAdmin(s.db.QueryRowContext(ctx, adminSelect+` WHERE username = ?`, username))
}

func (s *Store) AdminByID(ctx context.Context, id int64) (AdminUser, bool, error) {
	return scanAdmin(s.db.QueryRowContext(ctx, adminSelect+` WHERE id = ?`, id))
}

func (s *Store) Admins(ctx context.Context) ([]AdminUser, error) {
	rows, err := s.db.QueryContext(ctx, adminSelect+` ORDER BY username COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("read admins: %w", err)
	}
	defer rows.Close()
	var out []AdminUser
	for rows.Next() {
		user, err := scanAdminRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, user)
	}
	return out, rows.Err()
}

func (s *Store) CountActiveAdmins(ctx context.Context, role string) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_users WHERE role = ? AND disabled = 0`, role).Scan(&n); err != nil {
		return 0, fmt.Errorf("count admins: %w", err)
	}
	return n, nil
}

func (s *Store) UpdateAdmin(ctx context.Context, id int64, role string, disabled bool, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE admin_users SET role = ?, disabled = ?, updated_at = ? WHERE id = ?`, role, disabled, now.Unix(), id,
	); err != nil {
		return fmt.Errorf("update admin: %w", err)
	}
	if disabled {
		return s.DeleteAdminSessions(ctx, id, "")
	}
	return nil
}

func (s *Store) SetAdminPassword(ctx context.Context, id int64, passwordHash string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE admin_users SET password_hash = ?, updated_at = ? WHERE id = ?`, passwordHash, now.Unix(), id,
	); err != nil {
		return fmt.Errorf("set admin password: %w", err)
	}
	return nil
}

func (s *Store) CreateAdminSession(ctx context.Context, tokenHash string, adminID int64, expiresAt time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO admin_sessions (token_hash, admin_id, expires_at) VALUES (?, ?, ?)`, tokenHash, adminID, expiresAt.Unix(),
	); err != nil {
		return fmt.Errorf("create admin session: %w", err)
	}
	return nil
}

func (s *Store) AdminSession(ctx context.Context, tokenHash string, now time.Time) (AdminUser, bool, error) {
	return scanAdmin(s.db.QueryRowContext(ctx,
		`SELECT a.id, a.username, a.password_hash, a.role, a.disabled, a.created_at, a.updated_at
		 FROM admin_sessions s JOIN admin_users a ON a.id = s.admin_id
		 WHERE s.token_hash = ? AND s.expires_at > ? AND a.disabled = 0`,
		tokenHash, now.Unix(),
	))
}

func (s *Store) DeleteAdminSession(ctx context.Context, tokenHash string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("delete admin session: %w", err)
	}
	return nil
}

func (s *Store) DeleteAdminSessions(ctx context.Context, adminID int64, keepTokenHash string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM admin_sessions WHERE admin_id = ? AND token_hash <> ?`, adminID, keepTokenHash,
	); err != nil {
		return fmt.Errorf("delete admin sessions: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAdmin(row *sql.Row) (AdminUser, bool, error) {
	user, err := scanAdminRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return AdminUser{}, false, nil
	}
	return user, err == nil, err
}

func scanAdminRow(row rowScanner) (AdminUser, error) {
	var u AdminUser
	var created, updated int64
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Disabled, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return u, err
	}
	if err != nil {
		return u, fmt.Errorf("read admin: %w", err)
	}
	u.CreatedAt = time.Unix(created, 0).UTC()
	u.UpdatedAt = time.Unix(updated, 0).UTC()
	return u, nil
}
