package backoffice

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/naskung/api-trackbatch/internal/adzones"
	"github.com/naskung/api-trackbatch/internal/chat"
	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/web"
)

const maxAdImage = 1 << 20

var adImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true}

func (o *Office) showLogin(w http.ResponseWriter, r *http.Request) {
	if web.RedirectLanguage(w, r) {
		return
	}
	if user, _ := o.currentUser(r); user != nil {
		http.Redirect(w, r, o.base+"/", http.StatusSeeOther)
		return
	}
	o.renderLogin(w, r, "", http.StatusOK)
}

func (o *Office) renderLogin(w http.ResponseWriter, r *http.Request, problem string, status int) {
	o.render(w, r, "login", status, map[string]string{"Problem": problem})
}

type creditsData struct {
	Totals    members.Totals
	Quota     *providerQuotaTile
	Packages  []sitesettings.Package
	Query     string
	Detail    *members.MemberDetail
	NotFound  bool
	Recent    []storage.CreditLot
	Transfers []storage.Transfer
}

func (o *Office) credits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := creditsData{Query: strings.TrimSpace(r.URL.Query().Get("code"))}
	data.Totals, _ = o.options.Members.Totals(ctx)
	data.Quota = o.providerQuota(ctx, data.Totals.Outstanding)
	settings, _ := o.options.Settings.Get(ctx)
	data.Packages = settings.Packages
	if data.Query != "" {
		detail, err := o.options.Members.Lookup(ctx, data.Query)
		switch {
		case errors.Is(err, members.ErrUnknownMember):
			data.NotFound = true
		case err != nil:
			o.logger.Error("member lookup failed", "error", err)
		default:
			data.Detail = &detail
			data.Query = members.FormatCode(detail.Member.Code)
		}
	}
	var err error
	if data.Recent, err = o.options.Members.RecentLots(ctx, 50); err != nil {
		o.logger.Error("read recent lots failed", "error", err)
	}
	if data.Transfers, err = o.options.Members.PendingTransfers(ctx, 100); err != nil {
		o.logger.Error("read transfer reports failed", "error", err)
	}
	o.render(w, r, "credits", http.StatusOK, data)
}

func (o *Office) resolveTransfer(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if parseForm(w, r) != nil {
			o.redirect(w, r, "/credits", "err", "unavailable")
			return
		}
		ctx := r.Context()
		id, _ := strconv.ParseInt(r.PostForm.Get("transfer"), 10, 64)
		admin := userFrom(ctx).ID
		var err error
		if approve {
			_, err = o.options.Members.ApproveTransfer(ctx, id, admin)
		} else {
			_, err = o.options.Members.RejectTransfer(ctx, id, admin)
		}
		switch {
		case errors.Is(err, members.ErrUnknownTransfer):
			o.redirect(w, r, "/credits", "err", "unknown_transfer")
		case errors.Is(err, members.ErrTransferResolved):
			o.redirect(w, r, "/credits", "err", "transfer_resolved")
		case err != nil:
			o.logger.Error("resolve transfer report failed", "error", err)
			o.redirect(w, r, "/credits", "err", "unavailable")
		case approve:
			o.logger.Info("transfer report approved by admin", "admin", admin, "transfer", id)
			o.redirect(w, r, "/credits", "ok", "transfer_approved")
		default:
			o.logger.Info("transfer report rejected by admin", "admin", admin, "transfer", id)
			o.redirect(w, r, "/credits", "ok", "transfer_rejected")
		}
	}
}

func (o *Office) grantCredits(w http.ResponseWriter, r *http.Request) {
	if parseForm(w, r) != nil {
		o.redirect(w, r, "/credits", "err", "bad_amount")
		return
	}
	ctx := r.Context()
	code := r.PostForm.Get("code")
	back := "/credits?code=" + url.QueryEscape(code)
	var credits int
	var satang int64
	if pkg := r.PostForm.Get("package"); pkg != "" && pkg != "custom" {
		settings, _ := o.options.Settings.Get(ctx)
		n, _ := strconv.Atoi(pkg)
		p, ok := settings.Package(n)
		if !ok {
			o.redirect(w, r, back, "err", "bad_amount")
			return
		}
		credits, satang = p.Credits, int64(p.PriceBaht)*100
	} else {
		var err error
		credits, err = strconv.Atoi(strings.TrimSpace(r.PostForm.Get("credits")))
		baht, errB := strconv.ParseFloat(strings.TrimSpace(orZero(r.PostForm.Get("amount"))), 64)
		if err != nil || errB != nil || baht < 0 || baht > 10000000 || math.IsNaN(baht) {
			o.redirect(w, r, back, "err", "bad_amount")
			return
		}
		satang = int64(math.Round(baht * 100))
	}
	_, err := o.options.Members.Grant(ctx, code, credits, satang, userFrom(ctx).ID)
	switch {
	case errors.Is(err, members.ErrUnknownMember):
		o.redirect(w, r, back, "err", "unknown_member")
	case errors.Is(err, members.ErrBadAmount):
		o.redirect(w, r, back, "err", "bad_amount")
	case err != nil:
		o.logger.Error("grant credits failed", "error", err)
		o.redirect(w, r, back, "err", "unavailable")
	default:
		o.logger.Info("credits granted by admin", "admin", userFrom(ctx).ID, "credits", credits)
		o.redirect(w, r, back, "ok", "granted")
	}
}

func (o *Office) revokeCredits(w http.ResponseWriter, r *http.Request) {
	if parseForm(w, r) != nil {
		o.redirect(w, r, "/credits", "err", "unavailable")
		return
	}
	back := "/credits"
	code := r.PostForm.Get("code")
	if code != "" {
		back += "?code=" + url.QueryEscape(code)
	}
	if r.PostForm.Get("back") == "member" && code != "" {
		back = "/members/" + config.NormalizeMemberCode(code) + "#lots"
	}
	id, _ := strconv.ParseInt(r.PostForm.Get("lot"), 10, 64)
	if _, err := o.options.Members.Revoke(r.Context(), id, userFrom(r.Context()).ID); err != nil {
		o.redirect(w, r, back, "err", "unavailable")
		return
	}
	o.logger.Info("credits revoked by admin", "admin", userFrom(r.Context()).ID, "lot", id)
	o.redirect(w, r, back, "ok", "revoked")
}

type chatListData struct {
	Status  string
	Threads []storage.ChatThread
}

func (o *Office) chatThreads(r *http.Request, status string) []storage.ChatThread {
	threads, err := o.options.Chat.Threads(r.Context(), status)
	if err != nil {
		o.logger.Error("read chat threads failed", "error", err)
	}
	for i := range threads {
		threads[i].MemberCode = members.FormatCode(threads[i].MemberCode)
		threads[i].LastMessage = preview(threads[i].LastMessage, 90)
	}
	return threads
}

func (o *Office) chatList(w http.ResponseWriter, r *http.Request) {
	status := storage.ChatOpen
	if r.URL.Query().Get("status") == storage.ChatClosed {
		status = storage.ChatClosed
	}
	o.render(w, r, "chat", http.StatusOK, chatListData{Status: status, Threads: o.chatThreads(r, status)})
}

func (o *Office) chatInbox(w http.ResponseWriter, r *http.Request) {
	v := o.textView(r)
	type item struct {
		ID     int64  `json:"id"`
		Who    string `json:"who"`
		Last   string `json:"last"`
		Mine   bool   `json:"mine"`
		At     string `json:"at"`
		Unread int    `json:"unread"`
	}
	threads := o.chatThreads(r, storage.ChatOpen)
	out := make([]item, 0, len(threads))
	for _, th := range threads {
		who := v.T("admin.chat.visitor")
		if th.MemberCode != "" {
			who = v.T("admin.chat.member", "code", th.MemberCode)
		}
		out = append(out, item{
			ID: th.ID, Who: "#" + strconv.FormatInt(th.ID, 10) + " · " + who, Last: th.LastMessage,
			Mine: th.LastSender == storage.SenderAdmin, At: v.DateTime(th.UpdatedAt), Unread: th.Unread,
		})
	}
	unread, _ := o.options.Chat.Unread(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"unread": unread, "threads": out})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

type threadData struct {
	Thread   storage.ChatThread
	Messages []storage.ChatMessage
	LastID   int64
	Threads  []storage.ChatThread
}

func (o *Office) chatThread(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	thread, messages, err := o.options.Chat.Conversation(r.Context(), id, 0)
	if errors.Is(err, chat.ErrNoThread) {
		o.notFound(w)
		return
	}
	if err != nil {
		o.logger.Error("read chat failed", "error", err)
	}
	thread.MemberCode = members.FormatCode(thread.MemberCode)
	data := threadData{Thread: thread, Messages: messages, Threads: o.chatThreads(r, thread.Status)}
	if len(messages) > 0 {
		data.LastID = messages[len(messages)-1].ID
	}
	o.render(w, r, "thread", http.StatusOK, data)
}

func (o *Office) chatPoll(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	thread, messages, err := o.options.Chat.Conversation(r.Context(), id, max(after, 0))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	type body struct {
		ID    int64  `json:"id"`
		From  string `json:"from"`
		Admin string `json:"admin,omitempty"`
		Body  string `json:"body"`
		At    string `json:"at"`
	}
	out := make([]body, len(messages))
	v := view{Lang: web.LanguageFromRequest(r), catalog: o.options.Catalog, location: o.options.Location}
	for i, m := range messages {
		out[i] = body{ID: m.ID, From: m.Sender, Admin: m.AdminName, Body: m.Body, At: v.DateTime(m.CreatedAt)}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out, "status": thread.Status})
}

func (o *Office) chatReply(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	back := "/chat/" + strconv.FormatInt(id, 10)
	answer := func(status int, kind, key string) {
		if wantsJSON(r) {
			if key == "" {
				writeJSON(w, status, map[string]any{"ok": true})
			} else {
				writeJSON(w, status, map[string]any{"error": key})
			}
			return
		}
		if status == http.StatusNotFound {
			o.notFound(w)
			return
		}
		o.redirect(w, r, back, kind, key)
	}
	if parseForm(w, r) != nil {
		answer(http.StatusBadRequest, "err", "too_long")
		return
	}
	_, err := o.options.Chat.Reply(r.Context(), id, userFrom(r.Context()).ID, r.PostForm.Get("body"))
	switch {
	case errors.Is(err, chat.ErrEmpty):
		answer(http.StatusBadRequest, "err", "empty")
	case errors.Is(err, chat.ErrTooLong):
		answer(http.StatusBadRequest, "err", "too_long")
	case errors.Is(err, chat.ErrNoThread):
		answer(http.StatusNotFound, "err", "not_found")
	case err != nil:
		o.logger.Error("chat reply failed", "error", err)
		answer(http.StatusServiceUnavailable, "err", "unavailable")
	default:
		answer(http.StatusOK, "", "")
	}
}

func (o *Office) chatStatus(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	back := "/chat/" + strconv.FormatInt(id, 10)
	if parseForm(w, r) != nil || o.options.Chat.SetStatus(r.Context(), id, r.PostForm.Get("status")) != nil {
		o.redirect(w, r, back, "err", "unavailable")
		return
	}
	o.redirect(w, r, back, "ok", "status")
}

func (o *Office) adImage(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	ad, ok, err := o.store.SponsorAdImage(r.Context(), id)
	if err != nil || !ok {
		o.notFound(w)
		return
	}
	w.Header().Set("Content-Type", ad.ImageType)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Write(ad.Image)
}

func (o *Office) createAd(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdImage+64*1024)
	if err := r.ParseMultipartForm(maxAdImage + 32*1024); err != nil {
		o.redirect(w, r, "/ads", "err", "bad_image")
		return
	}
	defer r.MultipartForm.RemoveAll()
	title := strings.TrimSpace(r.FormValue("title"))
	link := strings.TrimSpace(r.FormValue("link"))
	parsed, err := url.Parse(link)
	if title == "" || utf8.RuneCountInString(title) > 120 || err != nil || parsed.Scheme != "https" || parsed.Host == "" || len(link) > 500 {
		o.redirect(w, r, "/ads", "err", "bad_ad")
		return
	}
	file, _, err := r.FormFile("image")
	if err != nil {
		o.redirect(w, r, "/ads", "err", "bad_image")
		return
	}
	defer file.Close()
	image, err := io.ReadAll(io.LimitReader(file, maxAdImage+1))
	if err != nil || len(image) == 0 || len(image) > maxAdImage {
		o.redirect(w, r, "/ads", "err", "bad_image")
		return
	}
	kind := http.DetectContentType(image)
	if !adImageTypes[kind] {
		o.redirect(w, r, "/ads", "err", "bad_image")
		return
	}
	id, err := o.store.CreateSponsorAd(r.Context(), storage.SponsorAd{
		Title: title, LinkURL: parsed.String(), Image: image, ImageType: kind, Active: true, CreatedAt: o.now(),
	})
	if err != nil {
		o.logger.Error("create sponsor ad failed", "error", err)
		o.redirect(w, r, "/ads", "err", "unavailable")
		return
	}
	if zone := r.FormValue("zone"); adzones.ValidZone(zone) {
		if failure := o.place(r, adzones.KindSponsor, id, adzones.AllPages, zone); failure != "" {
			o.redirect(w, r, "/ads", "err", failure)
			return
		}
	}
	o.redirect(w, r, "/ads", "ok", "ad_created")
}

func (o *Office) toggleAd(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if parseForm(w, r) != nil || o.store.SetSponsorAdActive(r.Context(), id, r.PostForm.Get("active") == "1", o.now()) != nil {
		o.redirect(w, r, "/ads", "err", "unavailable")
		return
	}
	o.redirect(w, r, "/ads", "ok", "ad_updated")
}

func (o *Office) deleteAd(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if o.store.DeleteSponsorAd(r.Context(), id) != nil {
		o.redirect(w, r, "/ads", "err", "unavailable")
		return
	}
	o.redirect(w, r, "/ads", "ok", "ad_deleted")
}

type settingsData struct {
	Values           sitesettings.Values
	PackagesText     string
	Days             []string
	StripeConfigured bool
	NumberCost       string
	Members          string
	MembersCount     string
	MembersState     string
}

func (o *Office) settings(w http.ResponseWriter, r *http.Request) {
	values, err := o.options.Settings.Get(r.Context())
	if err != nil {
		o.logger.Error("read settings failed", "error", err)
	}
	total, _, err := o.store.MemberCounts(r.Context(), o.now())
	if err != nil {
		o.logger.Error("count members failed", "error", err)
	}
	count, shown := values.MemberCount(total)
	state := "waiting"
	switch {
	case !o.options.Members.Enabled():
		state = "no_members"
	case !values.ShowMembers:
		state = "off"
	case shown:
		state = "on"
	}
	o.render(w, r, "settings", http.StatusOK, settingsData{
		Values: values, PackagesText: sitesettings.FormatPackages(values.Packages),
		Days: sitesettings.SupportDays, StripeConfigured: o.options.StripeConfigured,
		NumberCost: sitesettings.FormatNumberCost(values.NumberCost),
		Members:    web.GroupDigits(int64(total)), MembersCount: web.GroupDigits(int64(count)), MembersState: state,
	})
}

func (o *Office) saveSettings(w http.ResponseWriter, r *http.Request) {
	if parseForm(w, r) != nil {
		o.redirect(w, r, "/settings", "err", "bad_settings")
		return
	}
	f := r.PostForm
	packages, err := sitesettings.ParsePackages(f.Get("packages"))
	if err != nil {
		o.redirect(w, r, "/settings", "err", "bad_packages")
		return
	}
	pool, errPool := strconv.Atoi(strings.TrimSpace(orZero(f.Get("credit_pool"))))
	customMin, errCustom := strconv.Atoi(strings.TrimSpace(orZero(f.Get("custom_min"))))
	numberCost, errCost := sitesettings.ParseNumberCost(f.Get("number_cost"))
	freeNumbers, errFree := strconv.Atoi(strings.TrimSpace(orZero(f.Get("free_numbers"))))
	otherCosts, errOther := strconv.Atoi(strings.TrimSpace(orZero(f.Get("other_costs"))))
	membersMin, errMembers := strconv.Atoi(strings.TrimSpace(f.Get("members_min")))
	membersAdjust, errAdjust := strconv.Atoi(strings.TrimSpace(orZero(f.Get("members_adjust"))))
	months, errMonths := strconv.Atoi(strings.TrimSpace(f.Get("credit_expiry_months")))
	values := sitesettings.Values{
		AutoTopUp:          f.Get("auto_top_up") == "1",
		ChatEnabled:        f.Get("chat_enabled") == "1",
		PromptPayAccount:   f.Get("promptpay_account"),
		PromptPayName:      f.Get("promptpay_name"),
		Packages:           packages,
		CreditPool:         pool,
		CustomMinCredits:   customMin,
		CreditExpiryMonths: months,
		SupportPhone:       f.Get("support_phone"),
		SupportHours:       f.Get("support_hours"),
		SupportDays:        f.Get("support_days"),
		ReceiptName:        f.Get("receipt_name"),
		ReceiptAddress:     f.Get("receipt_address"),
		ReceiptTaxID:       f.Get("receipt_tax_id"),
		NumberCost:         numberCost,
		FreeNumbers:        freeNumbers,
		OtherCostsBaht:     otherCosts,
		ShowMembers:        f.Get("show_members") == "1",
		MembersMin:         membersMin,
		MembersAdjust:      membersAdjust,
	}
	if errPool != nil || errCost != nil || errFree != nil || errOther != nil || errCustom != nil || errMembers != nil || errAdjust != nil || errMonths != nil || values.Validate() != nil {
		o.redirect(w, r, "/settings", "err", "bad_settings")
		return
	}
	if err := o.options.Settings.Save(r.Context(), values); err != nil {
		o.logger.Error("save settings failed", "error", err)
		o.redirect(w, r, "/settings", "err", "unavailable")
		return
	}
	o.logger.Info("site settings changed", "admin", userFrom(r.Context()).ID)
	o.redirect(w, r, "/settings", "ok", "saved")
}

type usersData struct {
	Users []storage.AdminUser
	Roles []string
}

func (o *Office) users(w http.ResponseWriter, r *http.Request) {
	users, err := o.store.Admins(r.Context())
	if err != nil {
		o.logger.Error("read admins failed", "error", err)
	}
	o.render(w, r, "users", http.StatusOK, usersData{Users: users, Roles: Roles})
}

func (o *Office) createUser(w http.ResponseWriter, r *http.Request) {
	if parseForm(w, r) != nil {
		o.redirect(w, r, "/users", "err", "bad_username")
		return
	}
	username := strings.TrimSpace(r.PostForm.Get("username"))
	role := r.PostForm.Get("role")
	if !ValidUsername(username) {
		o.redirect(w, r, "/users", "err", "bad_username")
		return
	}
	if !ValidRole(role) {
		o.redirect(w, r, "/users", "err", "bad_role")
		return
	}
	hash, err := HashPassword(r.PostForm.Get("password"))
	if err != nil {
		o.redirect(w, r, "/users", "err", "weak_password")
		return
	}
	_, err = o.store.CreateAdmin(r.Context(), username, hash, role, o.now())
	switch {
	case errors.Is(err, storage.ErrDuplicateUsername):
		o.redirect(w, r, "/users", "err", "duplicate")
	case err != nil:
		o.logger.Error("create admin failed", "error", err)
		o.redirect(w, r, "/users", "err", "unavailable")
	default:
		o.logger.Info("admin user created", "by", userFrom(r.Context()).ID, "role", role)
		o.redirect(w, r, "/users", "ok", "user_created")
	}
}

func (o *Office) updateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if parseForm(w, r) != nil {
		o.redirect(w, r, "/users", "err", "unavailable")
		return
	}
	target, ok, err := o.store.AdminByID(ctx, id)
	if err != nil || !ok {
		o.notFound(w)
		return
	}
	role := r.PostForm.Get("role")
	disabled := r.PostForm.Get("disabled") == "1"
	if !ValidRole(role) {
		o.redirect(w, r, "/users", "err", "bad_role")
		return
	}
	if target.ID == userFrom(ctx).ID && (role != target.Role || disabled) {
		o.redirect(w, r, "/users", "err", "self")
		return
	}
	if target.Role == RoleOwner && !target.Disabled && (role != RoleOwner || disabled) {
		if owners, err := o.store.CountActiveAdmins(ctx, RoleOwner); err != nil || owners <= 1 {
			o.redirect(w, r, "/users", "err", "last_owner")
			return
		}
	}
	if err := o.store.UpdateAdmin(ctx, id, role, disabled, o.now()); err != nil {
		o.logger.Error("update admin failed", "error", err)
		o.redirect(w, r, "/users", "err", "unavailable")
		return
	}
	o.logger.Info("admin user updated", "by", userFrom(ctx).ID, "admin", id)
	o.redirect(w, r, "/users", "ok", "user_updated")
}

func (o *Office) resetPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if parseForm(w, r) != nil {
		o.redirect(w, r, "/users", "err", "weak_password")
		return
	}
	if _, ok, err := o.store.AdminByID(ctx, id); err != nil || !ok {
		o.notFound(w)
		return
	}
	hash, err := HashPassword(r.PostForm.Get("password"))
	if err != nil {
		o.redirect(w, r, "/users", "err", "weak_password")
		return
	}
	if err := o.store.SetAdminPassword(ctx, id, hash, o.now()); err != nil {
		o.redirect(w, r, "/users", "err", "unavailable")
		return
	}
	if err := o.store.DeleteAdminSessions(ctx, id, ""); err != nil {
		o.logger.Error("sign out admin failed", "error", err)
	}
	o.logger.Info("admin password reset", "by", userFrom(ctx).ID, "admin", id)
	if id == userFrom(ctx).ID {
		o.clearSession(w)
		http.Redirect(w, r, o.base+"/login", http.StatusSeeOther)
		return
	}
	o.redirect(w, r, "/users", "ok", "password_reset")
}

func (o *Office) passwordPage(w http.ResponseWriter, r *http.Request) {
	o.render(w, r, "password", http.StatusOK, nil)
}

func (o *Office) changePassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := userFrom(ctx)
	if parseForm(w, r) != nil {
		o.redirect(w, r, "/password", "err", "weak_password")
		return
	}
	if !CheckPassword(user.PasswordHash, r.PostForm.Get("current")) {
		o.redirect(w, r, "/password", "err", "wrong_password")
		return
	}
	next := r.PostForm.Get("password")
	if next != r.PostForm.Get("confirm") {
		o.redirect(w, r, "/password", "err", "mismatch")
		return
	}
	hash, err := HashPassword(next)
	if err != nil {
		o.redirect(w, r, "/password", "err", "weak_password")
		return
	}
	if err := o.store.SetAdminPassword(ctx, user.ID, hash, o.now()); err != nil {
		o.redirect(w, r, "/password", "err", "unavailable")
		return
	}
	_, current := o.currentUser(r)
	if err := o.store.DeleteAdminSessions(ctx, user.ID, current); err != nil {
		o.logger.Error("sign out other admin sessions failed", "error", err)
	}
	o.logger.Info("admin changed own password", "admin", user.ID)
	o.redirect(w, r, "/password", "ok", "password_changed")
}

func parseForm(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	return r.ParseForm()
}

func orZero(s string) string {
	if strings.TrimSpace(s) == "" {
		return "0"
	}
	return s
}

func preview(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	runes := []rune(text)
	return string(runes[:n]) + "…"
}
