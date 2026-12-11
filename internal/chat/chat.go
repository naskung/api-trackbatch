package chat

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/naskung/api-trackbatch/internal/ratelimit"
	"github.com/naskung/api-trackbatch/internal/storage"
)

var (
	ErrEmpty       = errors.New("message is empty")
	ErrTooLong     = errors.New("message is too long")
	ErrRateLimited = errors.New("too many messages")
	ErrNoThread    = errors.New("no such conversation")
)

const (
	Cookie       = "tb_chat"
	MaxRunes     = 1000
	cookieTTL    = 30 * 24 * time.Hour
	Retention    = 90 * 24 * time.Hour
	pageSize     = 100
	sendPerMin   = 6
	sendBurst    = 5
	threadPerMin = 2
	threadBurst  = 3
)

type Service struct {
	store   *storage.Store
	secure  bool
	sends   *ratelimit.Limiter
	threads *ratelimit.Limiter
	now     func() time.Time
}

func New(store *storage.Store, secureCookies bool) *Service {
	return &Service{
		store:   store,
		secure:  secureCookies,
		sends:   ratelimit.NewPerMinute(sendPerMin, sendBurst),
		threads: ratelimit.NewPerMinute(threadPerMin, threadBurst),
		now:     time.Now,
	}
}

func (s *Service) SetClock(now func() time.Time) {
	s.now = now
	s.sends.SetClock(now)
	s.threads.SetClock(now)
}

func (s *Service) Thread(r *http.Request) (storage.ChatThread, bool) {
	cookie, err := r.Cookie(Cookie)
	if err != nil || cookie.Value == "" {
		return storage.ChatThread{}, false
	}
	thread, ok, err := s.store.ChatThreadByToken(r.Context(), hashToken(cookie.Value))
	return thread, ok && err == nil
}

func (s *Service) VisitorMessages(r *http.Request, afterID int64) ([]storage.ChatMessage, bool, error) {
	thread, ok := s.Thread(r)
	if !ok {
		return nil, false, nil
	}
	messages, err := s.store.ChatMessages(r.Context(), thread.ID, afterID, pageSize)
	return messages, true, err
}

func (s *Service) Send(w http.ResponseWriter, r *http.Request, clientKey string, memberID int64, body string) (storage.ChatMessage, error) {
	body, err := clean(body)
	if err != nil {
		return storage.ChatMessage{}, err
	}
	if ok, _ := s.sends.Allow(clientKey); !ok {
		return storage.ChatMessage{}, ErrRateLimited
	}
	thread, ok := s.Thread(r)
	if !ok {
		if allowed, _ := s.threads.Allow(clientKey); !allowed {
			return storage.ChatMessage{}, ErrRateLimited
		}
		token := randomToken()
		if thread, err = s.store.CreateChatThread(r.Context(), hashToken(token), memberID, s.now()); err != nil {
			return storage.ChatMessage{}, err
		}
		http.SetCookie(w, &http.Cookie{
			Name: Cookie, Value: token, Path: "/", MaxAge: int(cookieTTL.Seconds()),
			HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
		})
	}
	return s.store.AddChatMessage(r.Context(), thread.ID, storage.SenderVisitor, 0, memberID, body, s.now())
}

func (s *Service) Reply(ctx context.Context, threadID, adminID int64, body string) (storage.ChatMessage, error) {
	body, err := clean(body)
	if err != nil {
		return storage.ChatMessage{}, err
	}
	if _, ok, err := s.store.ChatThread(ctx, threadID); err != nil || !ok {
		return storage.ChatMessage{}, errors.Join(ErrNoThread, err)
	}
	return s.store.AddChatMessage(ctx, threadID, storage.SenderAdmin, adminID, 0, body, s.now())
}

func (s *Service) Threads(ctx context.Context, status string) ([]storage.ChatThread, error) {
	return s.store.ChatThreads(ctx, status, 200)
}

func (s *Service) Conversation(ctx context.Context, threadID, afterID int64) (storage.ChatThread, []storage.ChatMessage, error) {
	thread, ok, err := s.store.ChatThread(ctx, threadID)
	if err != nil {
		return thread, nil, err
	}
	if !ok {
		return thread, nil, ErrNoThread
	}
	messages, err := s.store.ChatMessages(ctx, threadID, afterID, pageSize)
	if err != nil || len(messages) == 0 {
		return thread, messages, err
	}
	return thread, messages, s.store.MarkChatRead(ctx, threadID, messages[len(messages)-1].ID)
}

func (s *Service) SetStatus(ctx context.Context, threadID int64, status string) error {
	if status != storage.ChatOpen && status != storage.ChatClosed {
		return errors.New("unknown chat status")
	}
	return s.store.SetChatStatus(ctx, threadID, status, s.now())
}

func (s *Service) Unread(ctx context.Context) (int, error) {
	return s.store.UnreadChats(ctx)
}

func (s *Service) Purge(ctx context.Context) error {
	return s.store.PurgeChats(ctx, s.now().Add(-Retention))
}

func clean(body string) (string, error) {
	body = strings.TrimSpace(strings.ToValidUTF8(body, ""))
	body = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= 0x20 && r != 0x7f {
			return r
		}
		return -1
	}, body)
	if body == "" {
		return "", ErrEmpty
	}
	if utf8.RuneCountInString(body) > MaxRunes {
		return "", ErrTooLong
	}
	return body, nil
}

func randomToken() string {
	buf := make([]byte, 32)
	rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
