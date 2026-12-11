package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	ChatOpen      = "open"
	ChatClosed    = "closed"
	SenderVisitor = "visitor"
	SenderAdmin   = "admin"
)

type ChatThread struct {
	ID          int64
	MemberID    int64
	MemberCode  string
	Status      string
	AdminReadID int64
	LastMessage string
	LastSender  string
	Unread      int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type ChatMessage struct {
	ID        int64
	ThreadID  int64
	Sender    string
	AdminName string
	Body      string
	CreatedAt time.Time
}

const threadSelect = `SELECT t.id, COALESCE(t.member_id, 0), COALESCE(m.code, ''), t.status, t.admin_read_id,
	COALESCE((SELECT body FROM chat_messages WHERE thread_id = t.id ORDER BY id DESC LIMIT 1), ''),
	COALESCE((SELECT sender FROM chat_messages WHERE thread_id = t.id ORDER BY id DESC LIMIT 1), ''),
	(SELECT COUNT(*) FROM chat_messages WHERE thread_id = t.id AND sender = 'visitor' AND id > t.admin_read_id),
	t.created_at, t.updated_at
	FROM chat_threads t LEFT JOIN members m ON m.id = t.member_id`

func (s *Store) ChatThreadByToken(ctx context.Context, tokenHash string) (ChatThread, bool, error) {
	return scanThread(s.db.QueryRowContext(ctx, threadSelect+` WHERE t.token_hash = ?`, tokenHash))
}

func (s *Store) ChatThread(ctx context.Context, id int64) (ChatThread, bool, error) {
	return scanThread(s.db.QueryRowContext(ctx, threadSelect+` WHERE t.id = ?`, id))
}

func (s *Store) CreateChatThread(ctx context.Context, tokenHash string, memberID int64, now time.Time) (ChatThread, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO chat_threads (token_hash, member_id, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		tokenHash, nullID(memberID), ChatOpen, now.Unix(), now.Unix(),
	)
	if err != nil {
		return ChatThread{}, fmt.Errorf("create chat thread: %w", err)
	}
	id, _ := res.LastInsertId()
	thread, _, err := s.ChatThread(ctx, id)
	return thread, err
}

func (s *Store) AddChatMessage(ctx context.Context, threadID int64, sender string, adminID, memberID int64, body string, now time.Time) (ChatMessage, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ChatMessage{}, fmt.Errorf("begin chat message: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO chat_messages (thread_id, sender, admin_id, body, created_at) VALUES (?, ?, ?, ?, ?)`,
		threadID, sender, nullID(adminID), body, now.Unix(),
	)
	if err != nil {
		return ChatMessage{}, fmt.Errorf("add chat message: %w", err)
	}
	id, _ := res.LastInsertId()
	var update string
	var args []any
	if sender == SenderVisitor {
		update = `UPDATE chat_threads SET updated_at = ?, status = ?, member_id = COALESCE(?, member_id) WHERE id = ?`
		args = []any{now.Unix(), ChatOpen, nullID(memberID), threadID}
	} else {
		update = `UPDATE chat_threads SET updated_at = ?, admin_read_id = MAX(admin_read_id, ?) WHERE id = ?`
		args = []any{now.Unix(), id, threadID}
	}
	if _, err := tx.ExecContext(ctx, update, args...); err != nil {
		return ChatMessage{}, fmt.Errorf("touch chat thread: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ChatMessage{}, fmt.Errorf("commit chat message: %w", err)
	}
	return ChatMessage{ID: id, ThreadID: threadID, Sender: sender, Body: body, CreatedAt: time.Unix(now.Unix(), 0).UTC()}, nil
}

func (s *Store) ChatMessages(ctx context.Context, threadID, afterID int64, limit int) ([]ChatMessage, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.thread_id, r.sender, COALESCE(a.username, ''), r.body, r.created_at FROM (
		   SELECT c.id, c.thread_id, c.sender, c.admin_id, c.body, c.created_at FROM chat_messages c
		   WHERE c.thread_id = ? AND c.id > ? ORDER BY c.id DESC LIMIT ?
		 ) r LEFT JOIN admin_users a ON a.id = r.admin_id ORDER BY r.id`,
		threadID, afterID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("read chat messages: %w", err)
	}
	defer rows.Close()
	var out []ChatMessage
	for rows.Next() {
		var m ChatMessage
		var created int64
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.Sender, &m.AdminName, &m.Body, &created); err != nil {
			return nil, fmt.Errorf("read chat message: %w", err)
		}
		m.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ChatThreads(ctx context.Context, status string, limit int) ([]ChatThread, error) {
	rows, err := s.db.QueryContext(ctx, threadSelect+` WHERE t.status = ? ORDER BY t.updated_at DESC, t.id DESC LIMIT ?`, status, limit)
	if err != nil {
		return nil, fmt.Errorf("read chat threads: %w", err)
	}
	defer rows.Close()
	var out []ChatThread
	for rows.Next() {
		thread, err := scanThreadRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, thread)
	}
	return out, rows.Err()
}

func (s *Store) UnreadChats(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM chat_threads t WHERE t.status = ? AND EXISTS (
		   SELECT 1 FROM chat_messages c WHERE c.thread_id = t.id AND c.sender = ? AND c.id > t.admin_read_id)`,
		ChatOpen, SenderVisitor,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count unread chats: %w", err)
	}
	return n, nil
}

func (s *Store) MarkChatRead(ctx context.Context, threadID, upToID int64) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE chat_threads SET admin_read_id = MAX(admin_read_id, ?) WHERE id = ?`, upToID, threadID,
	); err != nil {
		return fmt.Errorf("mark chat read: %w", err)
	}
	return nil
}

func (s *Store) SetChatStatus(ctx context.Context, threadID int64, status string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE chat_threads SET status = ?, updated_at = ? WHERE id = ?`, status, now.Unix(), threadID,
	); err != nil {
		return fmt.Errorf("set chat status: %w", err)
	}
	return nil
}

func (s *Store) PurgeChats(ctx context.Context, before time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM chat_threads WHERE updated_at < ?`, before.Unix()); err != nil {
		return fmt.Errorf("purge chats: %w", err)
	}
	return nil
}

func scanThread(row *sql.Row) (ChatThread, bool, error) {
	thread, err := scanThreadRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ChatThread{}, false, nil
	}
	return thread, err == nil, err
}

func scanThreadRow(row rowScanner) (ChatThread, error) {
	var t ChatThread
	var created, updated int64
	err := row.Scan(&t.ID, &t.MemberID, &t.MemberCode, &t.Status, &t.AdminReadID, &t.LastMessage, &t.LastSender, &t.Unread, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return t, err
	}
	if err != nil {
		return t, fmt.Errorf("read chat thread: %w", err)
	}
	t.CreatedAt = time.Unix(created, 0).UTC()
	t.UpdatedAt = time.Unix(updated, 0).UTC()
	return t, nil
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
