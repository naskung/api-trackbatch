package visitors

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	DefaultOnlineWindow = 5 * time.Minute
	DefaultMaxTracked   = 200_000
	pruneInterval       = 30 * time.Second
	saltBytes           = 32
	idBytes             = 16
)

type Kind uint8

const (
	KindUnknown Kind = iota
	KindNew
	KindReturning
)

type Store interface {
	AddDailyVisitor(ctx context.Context, day string) error
	AddVisitorKind(ctx context.Context, day string, returning bool) error
	TotalVisitors(ctx context.Context) (int64, error)
}

type Stats struct {
	Online   int   `json:"online"`
	Visitors int64 `json:"visitors"`
}

type Options struct {
	Location     *time.Location
	OnlineWindow time.Duration
	MaxTracked   int
	Now          func() time.Time
	Logger       *slog.Logger
}

type Counter struct {
	store   Store
	options Options

	mu     sync.Mutex
	day    string
	salt   []byte
	seen   map[string]Kind
	online map[string]time.Time
	total  int64
	pruned time.Time
}

func New(ctx context.Context, store Store, options Options) (*Counter, error) {
	if options.Location == nil {
		options.Location = time.UTC
	}
	if options.OnlineWindow <= 0 {
		options.OnlineWindow = DefaultOnlineWindow
	}
	if options.MaxTracked <= 0 {
		options.MaxTracked = DefaultMaxTracked
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	total, err := store.TotalVisitors(ctx)
	if err != nil {
		return nil, fmt.Errorf("load visitor total: %w", err)
	}
	return &Counter{store: store, options: options, total: total}, nil
}

func (c *Counter) Seen(ctx context.Context, client string, kind Kind) Stats {
	now := c.options.Now()
	c.mu.Lock()
	c.rotate(now)
	id := c.identify(client)
	added, sorted := false, false
	before, known := c.seen[id]
	if known || len(c.seen) < c.options.MaxTracked {
		added = !known
		sorted = before == KindUnknown && kind != KindUnknown
		if added {
			c.total++
		}
		if added || sorted {
			c.seen[id] = kind
		}
	}
	if _, known := c.online[id]; known || len(c.online) < c.options.MaxTracked {
		c.online[id] = now
	}
	c.prune(now)
	stats := Stats{Online: len(c.online), Visitors: c.total}
	day := c.day
	c.mu.Unlock()

	ctx = context.WithoutCancel(ctx)
	if added {
		if err := c.store.AddDailyVisitor(ctx, day); err != nil {
			c.options.Logger.Error("record visitor failed", "error", err)
		}
	}
	if sorted {
		if err := c.store.AddVisitorKind(ctx, day, kind == KindReturning); err != nil {
			c.options.Logger.Error("record visitor failed", "error", err)
		}
	}
	return stats
}

func (c *Counter) Stats() Stats {
	now := c.options.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rotate(now)
	c.prune(now)
	return Stats{Online: len(c.online), Visitors: c.total}
}

func (c *Counter) rotate(now time.Time) {
	day := now.In(c.options.Location).Format(time.DateOnly)
	if day == c.day {
		return
	}
	c.day = day
	c.salt = make([]byte, saltBytes)
	rand.Read(c.salt)
	c.seen = make(map[string]Kind)
	c.online = make(map[string]time.Time)
	c.pruned = now
}

func (c *Counter) prune(now time.Time) {
	if now.Sub(c.pruned) < pruneInterval {
		return
	}
	c.pruned = now
	cutoff := now.Add(-c.options.OnlineWindow)
	for id, last := range c.online {
		if !last.After(cutoff) {
			delete(c.online, id)
		}
	}
}

func (c *Counter) identify(client string) string {
	mac := hmac.New(sha256.New, c.salt)
	mac.Write([]byte(client))
	return hex.EncodeToString(mac.Sum(nil)[:idBytes])
}
