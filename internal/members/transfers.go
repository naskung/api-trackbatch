package members

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

var (
	ErrTransferOff      = errors.New("manual transfer is not set up")
	ErrTransferTime     = errors.New("transfer time is out of range")
	ErrTooManyTransfers = errors.New("too many transfer reports are waiting")
	ErrTransferResolved = errors.New("transfer report was already handled")
	ErrUnknownTransfer  = errors.New("unknown transfer report")
)

const (
	MaxPendingTransfers = 3
	TransferWindow      = 7 * 24 * time.Hour
	transferLead        = 10 * time.Minute
	transferRetention   = 400 * 24 * time.Hour
	SourceTransfer      = "transfer"
	LowCredits          = 20
	ExpiringSoon        = 14 * 24 * time.Hour
)

type Summary struct {
	Balance          storage.CreditBalance
	PendingTransfers int
	TransferOpen     bool
}

func (s *Service) Summary(ctx context.Context, memberID int64) (Summary, error) {
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return Summary{}, err
	}
	out := Summary{TransferOpen: settings.PromptPayAccount != ""}
	if out.Balance, err = s.store.CreditBalance(ctx, memberID, s.now()); err != nil {
		return out, err
	}
	out.PendingTransfers, err = s.store.CountPendingTransfers(ctx, memberID)
	return out, err
}

func (s *Service) Now() time.Time {
	return s.now()
}

func (s *Service) ReportTransfer(ctx context.Context, member storage.Member, credits int, transferredAt time.Time) (storage.Transfer, error) {
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return storage.Transfer{}, err
	}
	if settings.PromptPayAccount == "" {
		return storage.Transfer{}, ErrTransferOff
	}
	priceBaht := -1
	for _, p := range settings.Packages {
		if p.Credits == credits {
			priceBaht = p.PriceBaht
		}
	}
	if priceBaht < 0 {
		return storage.Transfer{}, ErrUnknownPackage
	}
	now := s.now()
	if transferredAt.After(now.Add(transferLead)) || transferredAt.Before(now.Add(-TransferWindow)) {
		return storage.Transfer{}, ErrTransferTime
	}
	forSale, err := s.store.CreditsForSale(ctx, settings.CreditPool, now)
	if err != nil {
		return storage.Transfer{}, err
	}
	if credits > forSale {
		return storage.Transfer{}, ErrSoldOut
	}
	t, err := s.store.CreateTransfer(ctx, storage.NewTransfer{
		MemberID: member.ID, Credits: credits, AmountSatang: int64(priceBaht) * 100,
		TransferredAt: transferredAt, CreatedAt: now,
	}, MaxPendingTransfers)
	if errors.Is(err, storage.ErrTooManyTransfers) {
		return t, ErrTooManyTransfers
	}
	return t, err
}

func (s *Service) MemberTransfers(ctx context.Context, memberID int64, limit int) ([]storage.Transfer, error) {
	return s.store.MemberTransfers(ctx, memberID, limit)
}

func (s *Service) PendingTransfers(ctx context.Context, limit int) ([]storage.Transfer, error) {
	return s.store.PendingTransfers(ctx, limit)
}

func (s *Service) CountPendingTransfers(ctx context.Context) (int, error) {
	return s.store.CountPendingTransfers(ctx, 0)
}

func (s *Service) ApproveTransfer(ctx context.Context, id, adminID int64) (storage.Transfer, error) {
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return storage.Transfer{}, err
	}
	now := s.now()
	t, err := s.store.ApproveTransfer(ctx, id, storage.NewLot{
		Source: SourceTransfer, AdminID: adminID, CreatedAt: now, ExpiresAt: s.expiry(now, settings),
	}, settings.CreditPool)
	return t, transferError(err)
}

func (s *Service) RejectTransfer(ctx context.Context, id, adminID int64) (storage.Transfer, error) {
	t, err := s.store.RejectTransfer(ctx, id, adminID, s.now())
	return t, transferError(err)
}

func transferError(err error) error {
	switch {
	case errors.Is(err, storage.ErrPoolExhausted):
		return ErrSoldOut
	case errors.Is(err, storage.ErrTransferResolved):
		return ErrTransferResolved
	case errors.Is(err, sql.ErrNoRows):
		return ErrUnknownTransfer
	}
	return err
}
