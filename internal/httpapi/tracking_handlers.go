package httpapi

import (
	"encoding/json"
	"errors"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/shipment"
	"github.com/naskung/api-trackbatch/internal/tracking"
)

const maxFieldLength = 64

type checkRequest struct {
	Items []checkItem `json:"items"`
}

type checkItem struct {
	Carrier        string `json:"carrier"`
	TrackingNumber string `json:"trackingNumber"`
}

type checkResponse struct {
	Results []resultBody `json:"results"`
	Quota   quotaBody    `json:"quota"`
	Account *accountBody `json:"account,omitempty"`
}

type accountBody struct {
	SignedIn     bool `json:"signedIn"`
	Credits      int  `json:"credits"`
	FreeRechecks int  `json:"freeRechecks"`
}

type resultBody struct {
	Carrier         string           `json:"carrier"`
	TrackingNumber  string           `json:"trackingNumber"`
	OK              bool             `json:"ok"`
	ErrorCode       string           `json:"errorCode,omitempty"`
	Status          string           `json:"status,omitempty"`
	StatusText      string           `json:"statusText,omitempty"`
	Events          []shipment.Event `json:"events,omitempty"`
	DetectedCarrier string           `json:"detectedCarrier,omitempty"`
	CheckedAt       *time.Time       `json:"checkedAt,omitempty"`
	Cached          bool             `json:"cached"`
}

type quotaBody struct {
	DailyLimit      int               `json:"dailyLimit"`
	UsedToday       int               `json:"usedToday"`
	ClientLimit     int               `json:"clientLimit"`
	ClientUsedToday int               `json:"clientUsedToday"`
	Metered         *meteredQuotaBody `json:"metered,omitempty"`
}

type meteredQuotaBody struct {
	MonthlyLimit    int    `json:"monthlyLimit"`
	UsedThisMonth   int    `json:"usedThisMonth"`
	TodayLimit      int    `json:"todayLimit"`
	UsedToday       int    `json:"usedToday"`
	ClientLimit     int    `json:"clientLimit"`
	ClientUsedToday int    `json:"clientUsedToday"`
	Available       int    `json:"available"`
	Source          string `json:"source"`
}

func toQuotaBody(quota tracking.QuotaInfo) quotaBody {
	body := quotaBody{
		DailyLimit:      quota.DailyLimit,
		UsedToday:       quota.UsedToday,
		ClientLimit:     quota.ClientLimit,
		ClientUsedToday: quota.ClientUsedToday,
	}
	if m := quota.Metered; m != nil {
		metered := meteredQuotaBody(*m)
		body.Metered = &metered
	}
	return body
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "send JSON with Content-Type: application/json")
		return
	}

	caller := s.caller(r)
	if allowed, wait := s.limiter.Allow(caller.ClientID); !allowed {
		seconds := max(int(math.Ceil(wait.Seconds())), 1)
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSON(w, http.StatusTooManyRequests, errorBody{Error: errorDetail{
			Code: "rate_limited", Message: "too many requests", RetryAfterSeconds: seconds,
		}})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.options.MaxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var req checkRequest
	if err := decoder.Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_json", "body must be {\"items\":[{\"carrier\":\"...\",\"trackingNumber\":\"...\"}]}")
		return
	}
	if decoder.More() {
		writeError(w, http.StatusBadRequest, "invalid_json", "body must contain a single JSON object")
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "empty_items", "items must not be empty")
		return
	}
	if len(req.Items) > s.options.MaxItemsPerRequest {
		writeError(w, http.StatusRequestEntityTooLarge, "too_many_items",
			"at most "+strconv.Itoa(s.options.MaxItemsPerRequest)+" items per request")
		return
	}

	items := make([]tracking.Item, len(req.Items))
	for i, item := range req.Items {
		if len(item.Carrier) > maxFieldLength || len(item.TrackingNumber) > maxFieldLength {
			writeError(w, http.StatusBadRequest, "field_too_long", "carrier and trackingNumber must be short strings")
			return
		}
		items[i] = tracking.Item{Carrier: carrier.Code(item.Carrier), Number: item.TrackingNumber}
	}

	results, err := s.tracking.Check(r.Context(), caller, items)
	if err != nil {
		s.logger.Error("tracking check failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not check tracking numbers")
		return
	}

	body := checkResponse{Results: make([]resultBody, len(results))}
	for i, result := range results {
		body.Results[i] = toResultBody(result)
	}
	if quota, err := s.tracking.Quota(r.Context(), caller); err == nil {
		body.Quota = toQuotaBody(quota)
		body.Account = s.accountBody(quota)
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) accountBody(quota tracking.QuotaInfo) *accountBody {
	if s.options.Accounts == nil {
		return nil
	}
	return &accountBody{SignedIn: quota.SignedIn, Credits: quota.Credits, FreeRechecks: quota.FreeRechecks}
}

func toResultBody(result tracking.Result) resultBody {
	body := resultBody{
		Carrier:        string(result.Carrier),
		TrackingNumber: result.Number,
		Cached:         result.FromCache,
	}
	if !result.CheckedAt.IsZero() {
		checkedAt := result.CheckedAt.UTC()
		body.CheckedAt = &checkedAt
	}
	if result.Report == nil {
		body.ErrorCode = string(result.Error)
		if body.ErrorCode == "" {
			body.ErrorCode = string(shipment.ErrProviderUnavailable)
		}
		return body
	}
	body.OK = true
	body.Status = string(result.Report.Status)
	body.StatusText = result.Report.StatusText
	body.Events = result.Report.Events
	body.DetectedCarrier = string(result.Report.DetectedCarrier)
	if body.Events == nil {
		body.Events = []shipment.Event{}
	}
	return body
}

type metaResponse struct {
	TrackingConfigured bool          `json:"trackingConfigured"`
	MaxItemsPerRequest int           `json:"maxItemsPerRequest"`
	Carriers           []carrierBody `json:"carriers"`
	Quota              quotaBody     `json:"quota"`
	Account            *accountBody  `json:"account,omitempty"`
	Site               any           `json:"site,omitempty"`
}

type carrierBody struct {
	Code              string `json:"code"`
	Name              string `json:"name"`
	TrackingAvailable bool   `json:"trackingAvailable"`
	Metered           bool   `json:"metered"`
	OfficialDomain    string `json:"officialDomain,omitempty"`
	OfficialSearchURL string `json:"officialSearchUrl,omitempty"`
	DirectURLTemplate string `json:"directUrlTemplate,omitempty"`
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	body := metaResponse{MaxItemsPerRequest: s.options.MaxItemsPerRequest}
	for _, c := range carrier.All() {
		available := s.tracking.CarrierConfigured(c.Code)
		body.TrackingConfigured = body.TrackingConfigured || available
		body.Carriers = append(body.Carriers, carrierBody{
			Code:              string(c.Code),
			Name:              c.Name,
			TrackingAvailable: available,
			Metered:           s.tracking.CarrierMetered(c.Code),
			OfficialDomain:    c.OfficialDomain,
			OfficialSearchURL: c.OfficialSearchURL,
			DirectURLTemplate: c.DirectURLTemplate(),
		})
	}
	if quota, err := s.tracking.Quota(r.Context(), s.caller(r)); err == nil {
		body.Quota = toQuotaBody(quota)
		body.Account = s.accountBody(quota)
	}
	if s.options.Site != nil {
		body.Site = s.options.Site(r)
	}
	w.Header().Set("Vary", "Cookie")
	writeJSON(w, http.StatusOK, body)
}
