package backoffice

import (
	"context"
	"sync"
	"time"
)

const (
	providerQuotaKept    = time.Minute
	providerQuotaTimeout = 4 * time.Second
)

type ProviderQuota struct {
	Total     int
	Used      int
	Remaining int
}

type providerQuotaTile struct {
	ProviderQuota
	Known bool
	Short int
}

type quotaReading struct {
	mu    sync.Mutex
	at    time.Time
	quota ProviderQuota
	known bool
}

func (o *Office) providerQuota(ctx context.Context, owed int) *providerQuotaTile {
	if o.options.ProviderQuota == nil {
		return nil
	}
	r := &o.quotaReading
	r.mu.Lock()
	defer r.mu.Unlock()
	if now := o.now(); r.at.IsZero() || now.Sub(r.at) >= providerQuotaKept {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), providerQuotaTimeout)
		defer cancel()
		quota, err := o.options.ProviderQuota(ctx)
		if err != nil {
			o.logger.Warn("read provider quota failed", "error", err)
		}
		r.at, r.quota, r.known = now, quota, err == nil
	}
	if !r.known {
		return &providerQuotaTile{}
	}
	return &providerQuotaTile{ProviderQuota: r.quota, Known: true, Short: max(owed-r.quota.Remaining, 0)}
}
