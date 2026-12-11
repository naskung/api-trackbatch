package web

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/naskung/api-trackbatch/internal/chat"
	"github.com/naskung/api-trackbatch/internal/storage"
)

type chatMessageBody struct {
	ID   int64     `json:"id"`
	From string    `json:"from"`
	Body string    `json:"body"`
	At   time.Time `json:"at"`
}

func (s *Site) chatRoutes(mux *http.ServeMux) {
	if s.options.Chat == nil {
		return
	}
	mux.HandleFunc("GET /chat/messages", s.chatMessages)
	mux.Handle("POST /chat/messages", http.NewCrossOriginProtection().Handler(http.HandlerFunc(s.chatSend)))
}

func toChatBody(m storage.ChatMessage) chatMessageBody {
	return chatMessageBody{ID: m.ID, From: m.Sender, Body: m.Body, At: m.CreatedAt}
}

func (s *Site) chatMessages(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	messages, active, err := s.options.Chat.VisitorMessages(r, max(after, 0))
	if err != nil {
		s.logger.Error("read chat failed", "error", err)
		writeChatJSON(w, http.StatusInternalServerError, map[string]string{"error": "unavailable"})
		return
	}
	out := make([]chatMessageBody, len(messages))
	for i, m := range messages {
		out[i] = toChatBody(m)
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"active": active, "messages": out})
}

func (s *Site) chatSend(w http.ResponseWriter, r *http.Request) {
	if s.options.Settings != nil {
		if settings, err := s.options.Settings.Get(r.Context()); err == nil && !settings.ChatEnabled {
			writeChatJSON(w, http.StatusForbidden, map[string]string{"error": "closed"})
			return
		}
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		writeChatJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "json_only"})
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeChatJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return
	}
	memberID, _ := s.options.Members.MemberID(r)
	message, err := s.options.Chat.Send(w, r, s.options.ClientKey(r), memberID, req.Body)
	switch {
	case errors.Is(err, chat.ErrEmpty):
		writeChatJSON(w, http.StatusBadRequest, map[string]string{"error": "empty"})
	case errors.Is(err, chat.ErrTooLong):
		writeChatJSON(w, http.StatusBadRequest, map[string]string{"error": "too_long"})
	case errors.Is(err, chat.ErrRateLimited):
		writeChatJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limited"})
	case err != nil:
		s.logger.Error("send chat failed", "error", err)
		writeChatJSON(w, http.StatusInternalServerError, map[string]string{"error": "unavailable"})
	default:
		writeChatJSON(w, http.StatusOK, map[string]any{"message": toChatBody(message)})
	}
}

func writeChatJSON(w http.ResponseWriter, status int, body any) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
