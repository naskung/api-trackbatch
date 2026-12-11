package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

func newService(t *testing.T) (*Service, *storage.Store) {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	svc := New(store, true)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })
	return svc, store
}

func TestVisitorConversationUsesACookieAndAdminRepliesShowUp(t *testing.T) {
	svc, store := newService(t)
	ctx := context.Background()

	rec := httptest.NewRecorder()
	first, err := svc.Send(rec, httptest.NewRequest(http.MethodPost, "/chat/messages", nil), "client", 0, "  hello \x00there  ")
	if err != nil || first.Body != "hello there" {
		t.Fatalf("send = %+v, %v", first, err)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == Cookie {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || !cookie.Secure || cookie.MaxAge <= 0 {
		t.Fatalf("chat cookie = %+v", cookie)
	}
	withCookie := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/chat/messages", nil)
		req.AddCookie(cookie)
		return req
	}
	if _, err := svc.Send(httptest.NewRecorder(), withCookie(), "client", 0, "second"); err != nil {
		t.Fatalf("second send: %v", err)
	}
	thread, ok := svc.Thread(withCookie())
	if !ok {
		t.Fatal("cookie should find the thread")
	}
	admin, _ := store.CreateAdmin(ctx, "staff", "hash", "support", time.Now())
	if _, err := svc.Reply(ctx, thread.ID, admin.ID, "we are here"); err != nil {
		t.Fatalf("reply: %v", err)
	}
	messages, found, err := svc.VisitorMessages(withCookie(), first.ID)
	if err != nil || !found || len(messages) != 2 || messages[1].Sender != storage.SenderAdmin {
		t.Fatalf("messages = %+v, %v, %v", messages, found, err)
	}
	if _, found, _ := svc.VisitorMessages(httptest.NewRequest(http.MethodGet, "/", nil), 0); found {
		t.Fatal("without the cookie there is no conversation")
	}
	_, all, _ := svc.Conversation(ctx, thread.ID, 0)
	if len(all) != 3 {
		t.Fatalf("conversation = %+v", all)
	}
	if n, _ := svc.Unread(ctx); n != 0 {
		t.Fatalf("opening the conversation should mark it read, unread = %d", n)
	}
}

func TestMessagesAreValidatedAndRateLimited(t *testing.T) {
	svc, _ := newService(t)
	req := httptest.NewRequest(http.MethodPost, "/chat/messages", nil)
	if _, err := svc.Send(httptest.NewRecorder(), req, "c", 0, "   "); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty = %v", err)
	}
	if _, err := svc.Send(httptest.NewRecorder(), req, "c", 0, strings.Repeat("ก", MaxRunes+1)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("too long = %v", err)
	}
	var limited error
	for range 10 {
		if _, err := svc.Send(httptest.NewRecorder(), req, "c", 0, "spam"); err != nil {
			limited = err
			break
		}
	}
	if !errors.Is(limited, ErrRateLimited) {
		t.Fatalf("flooding should be limited, got %v", limited)
	}
	if _, err := svc.Reply(context.Background(), 999, 1, "hi"); !errors.Is(err, ErrNoThread) {
		t.Fatalf("reply to a missing thread = %v", err)
	}
}
