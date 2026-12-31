package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/ratelimit"
	"github.com/naskung/api-trackbatch/internal/tracking"
	"github.com/naskung/api-trackbatch/internal/visitors"
)

type Options struct {
	MaxRequestBytes    int64
	MaxItemsPerRequest int
	TrustProxyHeaders  bool
	ClientHashSalt     string
	Presence           Presence
	VisitorKind        func(http.ResponseWriter, *http.Request) visitors.Kind
	Accounts           Accounts
	Site               func(*http.Request) any
}

type Accounts interface {
	MemberID(r *http.Request) (int64, bool)
}

type Presence interface {
	Seen(ctx context.Context, client string, kind visitors.Kind) visitors.Stats
}

type Server struct {
	tracking *tracking.Service
	limiter  *ratelimit.Limiter
	options  Options
	logger   *slog.Logger
}

func NewServer(service *tracking.Service, limiter *ratelimit.Limiter, options Options, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{tracking: service, limiter: limiter, options: options, logger: logger}
}

func (s *Server) Routes(site http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST /api/tracking/check", http.NewCrossOriginProtection().Handler(http.HandlerFunc(s.handleCheck)))
	mux.HandleFunc("/api/tracking/check", methodNotAllowed(http.MethodPost))
	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("/api/meta", methodNotAllowed(http.MethodGet))
	if s.options.Presence != nil {
		mux.Handle("POST /api/presence", http.NewCrossOriginProtection().Handler(http.HandlerFunc(s.handlePresence)))
		mux.HandleFunc("/api/presence", methodNotAllowed(http.MethodPost))
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "unknown API endpoint")
	})
	if site != nil {
		mux.Handle("/", site)
	}
	return s.logRequests(securityHeaders(mux))
}

func (s *Server) handlePresence(w http.ResponseWriter, r *http.Request) {
	kind := visitors.KindUnknown
	if s.options.VisitorKind != nil {
		kind = s.options.VisitorKind(w, r)
	}
	writeJSON(w, http.StatusOK, s.options.Presence.Seen(r.Context(), s.clientIP(r), kind))
}

func (s *Server) ClientID(r *http.Request) string {
	return s.clientID(r)
}

func (s *Server) clientID(r *http.Request) string {
	sum := sha256.Sum256([]byte(s.options.ClientHashSalt + "|" + s.clientIP(r)))
	return hex.EncodeToString(sum[:16])
}

func (s *Server) caller(r *http.Request) tracking.Caller {
	caller := tracking.Caller{ClientID: s.clientID(r)}
	if s.options.Accounts != nil {
		caller.MemberID, _ = s.options.Accounts.MemberID(r)
	}
	return caller
}

func (s *Server) clientIP(r *http.Request) string {
	if s.options.TrustProxyHeaders {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			first, _, _ := strings.Cut(forwarded, ",")
			if ip := strings.TrimSpace(first); ip != "" {
				return ip
			}
		}
		if real := strings.TrimSpace(r.Header.Get("X-Real-IP")); real != "" {
			return real
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func methodNotAllowed(allowed string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allowed)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use "+allowed)
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		s.logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(started).Milliseconds(),
		)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			h.Set("Referrer-Policy", "no-referrer")
		}
		next.ServeHTTP(w, r)
	})
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code              string `json:"code"`
	Message           string `json:"message"`
	RetryAfterSeconds int    `json:"retryAfterSeconds,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}
