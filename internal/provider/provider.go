package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/shipment"
)

type Provider interface {
	Name() string
	MaxBatchSize() int
	Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error)
}

type Metered interface {
	Metered() bool
}

func IsMetered(p Provider) bool {
	m, ok := p.(Metered)
	return ok && m.Metered()
}

type charged struct {
	Provider
}

func (charged) Metered() bool { return true }

func Charged(p Provider) Provider {
	if p == nil || IsMetered(p) {
		return p
	}
	return charged{p}
}

type Error struct {
	Code shipment.ErrorCode
	Err  error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return string(e.Code)
	}
	return fmt.Sprintf("%s: %v", e.Code, e.Err)
}

func (e *Error) Unwrap() error {
	return e.Err
}

func Fail(code shipment.ErrorCode, err error) error {
	return &Error{Code: code, Err: err}
}

func ErrorCodeOf(err error) shipment.ErrorCode {
	var providerErr *Error
	if errors.As(err, &providerErr) {
		return providerErr.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return shipment.ErrTimeout
	}
	return shipment.ErrProviderUnavailable
}

type Router struct {
	byCarrier map[carrier.Code]Provider
}

func NewRouter() *Router {
	return &Router{byCarrier: make(map[carrier.Code]Provider)}
}

func (r *Router) Assign(code carrier.Code, p Provider) {
	if p == nil {
		return
	}
	r.byCarrier[code] = p
}

func (r *Router) For(code carrier.Code) (Provider, bool) {
	p, ok := r.byCarrier[code]
	return p, ok
}

func (r *Router) Configured(code carrier.Code) bool {
	_, ok := r.byCarrier[code]
	return ok
}

func (r *Router) Metered(code carrier.Code) bool {
	p, ok := r.byCarrier[code]
	return ok && IsMetered(p)
}

func (r *Router) AnyMetered() bool {
	for _, p := range r.byCarrier {
		if IsMetered(p) {
			return true
		}
	}
	return false
}
