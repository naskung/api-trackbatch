package members

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

var ErrBadSignature = errors.New("webhook signature does not match")

const (
	stripeProvider   = "stripe"
	webhookTolerance = 5 * time.Minute
	checkoutLifetime = 35 * time.Minute
	stripeAPIVersion = "2026-12-16.endive"
)

func (s *Service) StartCheckout(ctx context.Context, member storage.Member, credits int, productName, lang string) (string, error) {
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return "", err
	}
	if !s.StripeConfigured() || !settings.AutoTopUp {
		return "", ErrAutoTopUpOff
	}
	pkg, ok := settings.Price(credits)
	if !ok {
		return "", ErrUnknownPackage
	}
	now := s.now()
	payment := storage.Payment{
		ID: "tb_" + randomToken()[:24], MemberID: member.ID, Provider: stripeProvider,
		Credits: pkg.Credits, AmountSatang: int64(pkg.PriceBaht) * 100, CreatedAt: now,
	}
	if err := s.store.CreatePayment(ctx, payment, settings.CreditPool); err != nil {
		if errors.Is(err, storage.ErrPoolExhausted) {
			return "", ErrSoldOut
		}
		return "", err
	}
	sessionID, checkoutURL, err := s.createCheckoutSession(ctx, payment, productName, lang)
	if err != nil {
		if endErr := s.store.EndPayment(context.WithoutCancel(ctx), payment.ID, storage.PaymentFailed, s.now()); endErr != nil {
			s.logger.Error("end payment failed", "error", endErr)
		}
		return "", err
	}
	if err := s.store.SetPaymentSession(ctx, payment.ID, sessionID, s.now()); err != nil {
		return "", err
	}
	return checkoutURL, nil
}

func (s *Service) createCheckoutSession(ctx context.Context, payment storage.Payment, productName, lang string) (string, string, error) {
	form := url.Values{
		"mode":                                          {"payment"},
		"allowed_payment_method_types[0]":               {"promptpay"},
		"line_items[0][quantity]":                       {"1"},
		"line_items[0][price_data][currency]":           {"thb"},
		"line_items[0][price_data][unit_amount]":        {strconv.FormatInt(payment.AmountSatang, 10)},
		"line_items[0][price_data][product_data][name]": {productName},
		"client_reference_id":                           {payment.ID},
		"success_url":                                   {s.options.BaseURL + "/account?payment=done"},
		"cancel_url":                                    {s.options.BaseURL + "/account"},
		"locale":                                        {stripeLocale(lang)},
		"expires_at":                                    {strconv.FormatInt(payment.CreatedAt.Add(checkoutLifetime).Unix(), 10)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.options.Stripe.BaseURL+"/v1/checkout/sessions", strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.options.Stripe.SecretKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Idempotency-Key", payment.ID)
	req.Header.Set("Stripe-Version", stripeAPIVersion)
	resp, err := s.http.Do(req)
	if err != nil {
		return "", "", errors.New("payment provider unreachable")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("payment provider answered %d%s", resp.StatusCode, stripeErrorText(body))
	}
	var session struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &session); err != nil || session.ID == "" || !strings.HasPrefix(session.URL, "http") {
		return "", "", errors.New("payment provider sent an unexpected checkout session")
	}
	return session.ID, session.URL, nil
}

type stripeEvent struct {
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID                string `json:"id"`
			ClientReferenceID string `json:"client_reference_id"`
			PaymentStatus     string `json:"payment_status"`
			AmountTotal       int64  `json:"amount_total"`
			Currency          string `json:"currency"`
		} `json:"object"`
	} `json:"data"`
}

func (s *Service) HandleStripeWebhook(ctx context.Context, payload []byte, signature string) error {
	if !s.StripeConfigured() {
		return ErrBadSignature
	}
	if err := verifyStripeSignature(payload, signature, s.options.Stripe.WebhookSecret, s.now()); err != nil {
		return err
	}
	var event stripeEvent
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil
	}
	session := event.Data.Object
	switch event.Type {
	case "checkout.session.completed":
		if session.PaymentStatus != "paid" {
			return nil
		}
	case "checkout.session.async_payment_succeeded":
	case "checkout.session.async_payment_failed":
		return s.store.EndPayment(ctx, session.ClientReferenceID, storage.PaymentFailed, s.now())
	case "checkout.session.expired":
		return s.store.EndPayment(ctx, session.ClientReferenceID, storage.PaymentExpired, s.now())
	default:
		return nil
	}

	payment, ok, err := s.store.PaymentByID(ctx, session.ClientReferenceID)
	if err != nil {
		return err
	}
	if !ok || payment.Provider != stripeProvider || (payment.SessionID != "" && payment.SessionID != session.ID) {
		s.logger.Warn("stripe event for an unknown payment", "type", event.Type)
		return nil
	}
	if session.AmountTotal != payment.AmountSatang || !strings.EqualFold(session.Currency, "thb") {
		s.logger.Error("stripe amount does not match the payment", "payment", payment.ID)
		return nil
	}
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	granted, err := s.store.CompletePayment(ctx, payment.ID, now, s.expiry(now, settings))
	if err != nil {
		return err
	}
	if granted {
		s.logger.Info("credits added after payment", "payment", payment.ID, "credits", payment.Credits)
	}
	return nil
}

func verifyStripeSignature(payload []byte, header, secret string, now time.Time) error {
	var timestamp string
	var signatures []string
	for _, part := range strings.Split(header, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch key {
		case "t":
			timestamp = value
		case "v1":
			signatures = append(signatures, value)
		}
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || len(signatures) == 0 {
		return ErrBadSignature
	}
	if age := now.Sub(time.Unix(seconds, 0)); age > webhookTolerance || age < -webhookTolerance {
		return ErrBadSignature
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(payload)
	expected := mac.Sum(nil)
	for _, candidate := range signatures {
		decoded, err := hex.DecodeString(candidate)
		if err == nil && hmac.Equal(decoded, expected) {
			return nil
		}
	}
	return ErrBadSignature
}

func SignStripePayload(payload []byte, secret string, at time.Time) string {
	timestamp := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(payload)
	return "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func stripeLocale(lang string) string {
	switch lang {
	case "en":
		return "en"
	case "zh-Hans":
		return "zh"
	default:
		return "th"
	}
}

func stripeErrorText(body []byte) string {
	var answer struct {
		Error struct {
			Code    string `json:"code"`
			Param   string `json:"param"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return ""
	}
	var parts []string
	for _, part := range []string{answer.Error.Code, answer.Error.Param, answer.Error.Message} {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	text := strings.Join(parts, ": ")
	if runes := []rune(text); len(runes) > 300 {
		text = string(runes[:300])
	}
	if text == "" {
		return ""
	}
	return " (" + text + ")"
}
