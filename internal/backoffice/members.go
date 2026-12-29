package backoffice

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/storage"
)

const (
	membersPerPage = 50
	eventsPerPage  = 50
)

type membersData struct {
	Query    string
	Sort     string
	Sorts    []string
	Rows     []storage.MemberCredits
	Total    int
	From     int
	To       int
	PrevHref string
	NextHref string
	Totals   members.Totals
	Stuck    int
}

type memberData struct {
	Code     string
	Raw      string
	Page     members.MemberPage
	Events   []storage.CreditEvent
	MoreHref string
	Older    bool
	Stuck    int
	Reasons  []string
	MaxNote  int
	Prefill  int
	Check    *storage.CreditEvent
}

func (d memberData) PageTitle() string {
	return d.Code
}

type logData struct {
	Filter   string
	Filters  []string
	Events   []storage.CreditEvent
	MoreHref string
	Older    bool
	Stuck    int
}

func (o *Office) membersList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	data := membersData{Query: strings.TrimSpace(q.Get("code")), Sort: q.Get("sort"), Sorts: storage.MemberSorts}
	if !slices.Contains(data.Sorts, data.Sort) {
		data.Sort = storage.MemberSortRecent
	}
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(page, 1)
	var err error
	data.Rows, data.Total, err = o.options.Members.MemberCredits(ctx, storage.MemberQuery{
		Code: data.Query, Sort: data.Sort, Limit: membersPerPage, Offset: (page - 1) * membersPerPage,
	})
	if err != nil {
		o.logger.Error("read member credits failed", "error", err)
	}
	if len(data.Rows) > 0 {
		data.From = (page-1)*membersPerPage + 1
		data.To = data.From + len(data.Rows) - 1
	}
	link := func(p int) string {
		v := url.Values{}
		if data.Query != "" {
			v.Set("code", data.Query)
		}
		if data.Sort != storage.MemberSortRecent {
			v.Set("sort", data.Sort)
		}
		if p > 1 {
			v.Set("page", strconv.Itoa(p))
		}
		if enc := v.Encode(); enc != "" {
			return o.base + "/members?" + enc
		}
		return o.base + "/members"
	}
	if page > 1 {
		data.PrevHref = link(page - 1)
	}
	if page*membersPerPage < data.Total {
		data.NextHref = link(page + 1)
	}
	if data.Totals, err = o.options.Members.Totals(ctx); err != nil {
		o.logger.Error("read credit totals failed", "error", err)
	}
	if data.Stuck, err = o.options.Members.CountStuckChecks(ctx); err != nil {
		o.logger.Error("count stuck checks failed", "error", err)
	}
	o.render(w, r, "members", http.StatusOK, data)
}

func (o *Office) member(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	code := config.NormalizeMemberCode(r.PathValue("code"))
	page, err := o.options.Members.MemberPage(ctx, code)
	if errors.Is(err, members.ErrUnknownMember) {
		o.redirect(w, r, "/members", "err", "unknown_member")
		return
	}
	if err != nil {
		o.logger.Error("read member failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	q := r.URL.Query()
	data := memberData{
		Code: members.FormatCode(page.Credits.Code), Raw: page.Credits.Code, Page: page,
		Reasons: members.CompensationReasons, MaxNote: members.MaxNoteLength,
	}
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	data.Older = before > 0
	data.Events, err = o.options.Members.CreditEvents(ctx, storage.EventQuery{MemberID: page.Credits.ID, BeforeID: before, Limit: eventsPerPage + 1})
	if err != nil {
		o.logger.Error("read credit events failed", "error", err)
	}
	if len(data.Events) > eventsPerPage {
		data.Events = data.Events[:eventsPerPage]
		data.MoreHref = o.base + "/members/" + data.Raw + "?before=" + strconv.FormatInt(data.Events[eventsPerPage-1].ID, 10) + "#log"
	}
	stuck, err := o.options.Members.CreditEvents(ctx, storage.EventQuery{MemberID: page.Credits.ID, Filter: storage.EventFilterStuck, Limit: 100})
	if err != nil {
		o.logger.Error("read stuck checks failed", "error", err)
	}
	data.Stuck = len(stuck)
	if n, err := strconv.Atoi(q.Get("credits")); err == nil && n > 0 {
		data.Prefill = n
	}
	if id, err := strconv.ParseInt(q.Get("check"), 10, 64); err == nil && id > 0 {
		if e, err := o.store.CreditEvent(ctx, id); err == nil && e.MemberID == page.Credits.ID && e.Kind == storage.EventCheck && e.Open {
			data.Check = &e
			if data.Prefill == 0 {
				data.Prefill = e.Charged()
			}
		}
	}
	o.render(w, r, "member", http.StatusOK, data)
}

var compensateErrors = []struct {
	err error
	key string
}{
	{members.ErrBadAmount, "bad_amount"},
	{members.ErrBadReason, "bad_reason"},
	{members.ErrNoteRequired, "note_required"},
	{members.ErrNoteTooLong, "note_too_long"},
	{members.ErrNoteNumbers, "note_numbers"},
	{members.ErrCheckSettled, "check_settled"},
}

func (o *Office) compensate(w http.ResponseWriter, r *http.Request) {
	code := config.NormalizeMemberCode(r.PathValue("code"))
	page := "/members/" + code
	if parseForm(w, r) != nil {
		o.redirect(w, r, page+"#compensate", "err", "bad_amount")
		return
	}
	ctx := r.Context()
	credits, errN := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("credits")))
	check, _ := strconv.ParseInt(r.PostForm.Get("check"), 10, 64)
	retry := url.Values{}
	if credits > 0 {
		retry.Set("credits", strconv.Itoa(credits))
	}
	if check > 0 {
		retry.Set("check", strconv.FormatInt(check, 10))
	}
	back := page
	if len(retry) > 0 {
		back += "?" + retry.Encode()
	}
	back += "#compensate"
	if errN != nil {
		o.redirect(w, r, back, "err", "bad_amount")
		return
	}
	admin := userFrom(ctx).ID
	lot, err := o.options.Members.Compensate(ctx, code, credits, r.PostForm.Get("reason"), r.PostForm.Get("note"), admin, check)
	if errors.Is(err, members.ErrUnknownMember) {
		o.redirect(w, r, "/members", "err", "unknown_member")
		return
	}
	for _, known := range compensateErrors {
		if errors.Is(err, known.err) {
			o.redirect(w, r, back, "err", known.key)
			return
		}
	}
	if err != nil {
		o.logger.Error("return credits failed", "error", err)
		o.redirect(w, r, back, "err", "unavailable")
		return
	}
	o.logger.Info("credits returned by admin", "admin", admin, "credits", credits, "lot", lot.ID)
	o.redirect(w, r, page+"#log", "ok", "compensated")
}

func (o *Office) deleteMember(w http.ResponseWriter, r *http.Request) {
	code := config.NormalizeMemberCode(r.PathValue("code"))
	if parseForm(w, r) != nil || config.NormalizeMemberCode(r.PostForm.Get("confirm")) != code {
		o.redirect(w, r, "/members/"+code+"#delete", "err", "confirm_code")
		return
	}
	err := o.options.Members.DeleteAccount(r.Context(), code)
	if errors.Is(err, members.ErrUnknownMember) {
		o.redirect(w, r, "/members", "err", "unknown_member")
		return
	}
	if err != nil {
		o.logger.Error("delete account failed", "error", err)
		o.redirect(w, r, "/members/"+code+"#delete", "err", "unavailable")
		return
	}
	o.logger.Info("member deleted by admin", "admin", userFrom(r.Context()).ID)
	o.redirect(w, r, "/members", "ok", "member_deleted")
}

func (o *Office) creditLog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	data := logData{Filter: q.Get("show"), Filters: storage.EventFilters}
	if !slices.Contains(data.Filters, data.Filter) {
		data.Filter = ""
	}
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	data.Older = before > 0
	var err error
	data.Events, err = o.options.Members.CreditEvents(ctx, storage.EventQuery{Filter: data.Filter, BeforeID: before, Limit: eventsPerPage + 1})
	if err != nil {
		o.logger.Error("read credit events failed", "error", err)
	}
	if len(data.Events) > eventsPerPage {
		data.Events = data.Events[:eventsPerPage]
		v := url.Values{"before": {strconv.FormatInt(data.Events[eventsPerPage-1].ID, 10)}}
		if data.Filter != "" {
			v.Set("show", data.Filter)
		}
		data.MoreHref = o.base + "/log?" + v.Encode()
	}
	if data.Stuck, err = o.options.Members.CountStuckChecks(ctx); err != nil {
		o.logger.Error("count stuck checks failed", "error", err)
	}
	o.render(w, r, "log", http.StatusOK, data)
}

type eventTable struct {
	V          view
	Rows       []eventRow
	ShowMember bool
}

type eventRow struct {
	E     storage.CreditEvent
	Stuck bool
}

func (v view) EventTable(events []storage.CreditEvent, showMember bool) eventTable {
	t := eventTable{V: v, ShowMember: showMember, Rows: make([]eventRow, len(events))}
	for i, e := range events {
		t.Rows[i] = eventRow{E: e, Stuck: e.Stuck(v.now)}
	}
	return t
}

func (v view) Signed(n int) string {
	switch {
	case n > 0:
		return "+" + v.Num(n)
	case n < 0:
		return "−" + v.Num(-n)
	}
	return "0"
}

func (v view) RefundReasons(e storage.CreditEvent) string {
	var parts []string
	for _, r := range e.Reasons() {
		key := "admin.refund." + r.Code
		label := v.T(key)
		if label == key {
			label = r.Code
		}
		parts = append(parts, label+" "+v.Num(r.Count))
	}
	return strings.Join(parts, " · ")
}

func (v view) Day(day string) string {
	t, err := time.ParseInLocation(time.DateOnly, day, v.location)
	if err != nil {
		return ""
	}
	return v.Date(t)
}
