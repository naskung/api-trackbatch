package backoffice

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/storage"
)

const monthLayout = "2006-01"

type salesData struct {
	Month    string
	From     time.Time
	Last     time.Time
	PrevHref string
	NextHref string
	Code     string
	Sales    []storage.CreditLot
	Total    int64
}

type receiptData struct {
	Lot           storage.CreditLot
	Number        string
	Month         string
	Seller        string
	Address       string
	TaxID         string
	Phone         string
	TransferredAt time.Time
}

func (d receiptData) PageTitle() string {
	return d.Number
}

func receiptNumber(n int64) string {
	return fmt.Sprintf("RC-%06d", n)
}

func (o *Office) sales(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	loc := o.options.Location
	now := o.now().In(loc)
	current := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	from := current
	if m, err := time.ParseInLocation(monthLayout, r.URL.Query().Get("month"), loc); err == nil && !m.After(current) {
		from = m
	}
	before := from.AddDate(0, 1, 0)
	data := salesData{Month: from.Format(monthLayout), From: from, Last: before.AddDate(0, 0, -1)}
	code := config.NormalizeMemberCode(strings.TrimSpace(r.URL.Query().Get("code")))
	if code != "" {
		data.Code = members.FormatCode(code)
	}
	link := func(month time.Time) string {
		q := url.Values{"month": {month.Format(monthLayout)}}
		if data.Code != "" {
			q.Set("code", data.Code)
		}
		return o.base + "/sales?" + q.Encode()
	}
	data.PrevHref = link(from.AddDate(0, -1, 0))
	if before.Before(current) || before.Equal(current) {
		data.NextHref = link(before)
	}
	var err error
	if data.Sales, err = o.store.Sales(ctx, from.UTC(), before.UTC(), code); err != nil {
		o.logger.Error("read sales failed", "error", err)
	}
	for _, lot := range data.Sales {
		data.Total += lot.AmountSatang
	}
	o.render(w, r, "sales", http.StatusOK, data)
}

func (o *Office) receipt(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		o.notFound(w)
		return
	}
	lot, err := o.store.Lot(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && lot.ReceiptNo == 0) {
		o.notFound(w)
		return
	}
	if err != nil {
		o.logger.Error("read receipt failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	settings, _ := o.options.Settings.Get(ctx)
	data := receiptData{
		Lot: lot, Number: receiptNumber(lot.ReceiptNo), Month: lot.CreatedAt.In(o.options.Location).Format(monthLayout),
		Seller: settings.ReceiptName, Address: settings.ReceiptAddress, TaxID: settings.ReceiptTaxID, Phone: settings.SupportPhone,
	}
	if data.Seller == "" {
		data.Seller = o.textView(r).T("site.name")
	}
	if lot.Source == members.SourceTransfer {
		if data.TransferredAt, _, err = o.store.LotTransferTime(ctx, lot.ID); err != nil {
			o.logger.Error("read transfer time failed", "error", err)
		}
	}
	o.render(w, r, "receipt", http.StatusOK, data)
}
