package ratelimit

import (
	"testing"
	"time"
)

func TestLimiterAllowsBurstThenBlocks(t *testing.T) {
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	limiter := NewPerMinute(6, 3)
	limiter.SetClock(func() time.Time { return now })

	for i := range 3 {
		if ok, _ := limiter.Allow("client-a"); !ok {
			t.Fatalf("request %d within burst should pass", i+1)
		}
	}
	ok, wait := limiter.Allow("client-a")
	if ok {
		t.Fatal("request beyond burst should be blocked")
	}
	if wait <= 0 || wait > 10*time.Second {
		t.Fatalf("unexpected wait %v", wait)
	}

	if ok, _ := limiter.Allow("client-b"); !ok {
		t.Fatal("other clients have their own bucket")
	}

	now = now.Add(10 * time.Second)
	if ok, _ := limiter.Allow("client-a"); !ok {
		t.Fatal("token should refill after 10 seconds at 6/minute")
	}
}
