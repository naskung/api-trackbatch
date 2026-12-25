package shipment

import (
	"sort"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
)

type Status string

const (
	StatusInfoReceived   Status = "info_received"
	StatusInTransit      Status = "in_transit"
	StatusOutForDelivery Status = "out_for_delivery"
	StatusAwaitingPickup Status = "awaiting_pickup"
	StatusDelivered      Status = "delivered"
	StatusDeliveryFailed Status = "delivery_failed"
	StatusReturning      Status = "returning"
	StatusException      Status = "exception"
	StatusExpired        Status = "expired"
	StatusNotFound       Status = "not_found"
	StatusUnknown        Status = "unknown"
)

type ErrorCode string

const (
	ErrInvalidNumber       ErrorCode = "invalid_number"
	ErrUnsupportedCarrier  ErrorCode = "unsupported_carrier"
	ErrNotConfigured       ErrorCode = "not_configured"
	ErrQuotaExceeded       ErrorCode = "quota_exceeded"
	ErrCreditsRequired     ErrorCode = "credits_required"
	ErrProviderUnavailable ErrorCode = "provider_unavailable"
	ErrProviderRejected    ErrorCode = "provider_rejected"
	ErrProviderRateLimited ErrorCode = "provider_rate_limited"
	ErrProviderPending     ErrorCode = "provider_pending"
	ErrTimeout             ErrorCode = "timeout"
	ErrCarrierNotDetected  ErrorCode = "carrier_not_detected"
)

type Event struct {
	Time        time.Time `json:"time,omitzero"`
	Status      Status    `json:"status,omitempty"`
	Description string    `json:"description"`
	Location    string    `json:"location,omitempty"`
}

type Report struct {
	Status          Status       `json:"status"`
	StatusText      string       `json:"statusText,omitempty"`
	Events          []Event      `json:"events"`
	DetectedCarrier carrier.Code `json:"detectedCarrier,omitempty"`
}

type Outcome struct {
	Report    *Report
	Error     ErrorCode
	Uncharged bool
	Answer    string
	Repeat    bool
}

func Found(report Report) Outcome {
	return Outcome{Report: &report}
}

func Failed(code ErrorCode) Outcome {
	return Outcome{Error: code}
}

func NewReport(events []Event, statusText string) Report {
	sorted := make([]Event, len(events))
	copy(sorted, events)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Time.After(sorted[j].Time)
	})
	report := Report{Status: StatusNotFound, StatusText: statusText, Events: sorted}
	if len(sorted) > 0 {
		report.Status = sorted[0].Status
		if report.Status == "" {
			report.Status = StatusUnknown
		}
		if report.StatusText == "" {
			report.StatusText = sorted[0].Description
		}
	}
	return report
}

func NotFoundReport() Report {
	return Report{Status: StatusNotFound, Events: []Event{}}
}

func (r Report) LatestEvent() (Event, bool) {
	if len(r.Events) == 0 {
		return Event{}, false
	}
	return r.Events[0], true
}
