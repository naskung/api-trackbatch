package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAdminUsersAndSessions(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

	owner, err := store.CreateAdmin(ctx, "Owner", "hash-1", "owner", now)
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	if _, err := store.CreateAdmin(ctx, "owner", "hash-2", "admin", now); !errors.Is(err, ErrDuplicateUsername) {
		t.Fatalf("usernames must be unique regardless of case, got %v", err)
	}
	if found, ok, _ := store.AdminByUsername(ctx, "OWNER"); !ok || found.ID != owner.ID {
		t.Fatalf("lookup should ignore case: %+v %v", found, ok)
	}
	staff, _ := store.CreateAdmin(ctx, "staff", "hash-3", "support", now)
	if n, _ := store.CountActiveAdmins(ctx, "owner"); n != 1 {
		t.Fatalf("owners = %d", n)
	}

	store.CreateAdminSession(ctx, "s1", staff.ID, now.Add(time.Hour))
	store.CreateAdminSession(ctx, "s2", staff.ID, now.Add(time.Hour))
	if user, ok, _ := store.AdminSession(ctx, "s1", now); !ok || user.Username != "staff" {
		t.Fatalf("session = %+v %v", user, ok)
	}
	store.DeleteAdminSessions(ctx, staff.ID, "s2")
	if _, ok, _ := store.AdminSession(ctx, "s1", now); ok {
		t.Fatal("other sessions should be signed out")
	}
	if err := store.UpdateAdmin(ctx, staff.ID, "support", true, now); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, ok, _ := store.AdminSession(ctx, "s2", now); ok {
		t.Fatal("a disabled admin must lose every session")
	}
	admins, _ := store.Admins(ctx)
	if len(admins) != 2 || admins[0].Username != "Owner" || !admins[1].Disabled {
		t.Fatalf("admins = %+v", admins)
	}
}

func TestSponsorAds(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	id, err := store.CreateSponsorAd(ctx, SponsorAd{Title: "Shop", LinkURL: "https://example.com", Image: []byte{1, 2}, ImageType: "image/png", Active: true, CreatedAt: now})
	if err != nil {
		t.Fatalf("create ad: %v", err)
	}
	store.CreateSponsorAd(ctx, SponsorAd{Title: "Off", LinkURL: "https://example.org", Image: []byte{3}, ImageType: "image/jpeg", CreatedAt: now})
	if active, _ := store.SponsorAds(ctx, true); len(active) != 1 || active[0].ID != id || active[0].Image != nil {
		t.Fatalf("active ads = %+v", active)
	}
	image, ok, _ := store.SponsorAdImage(ctx, id)
	if !ok || string(image.Image) != "\x01\x02" || image.ImageType != "image/png" || !image.Active {
		t.Fatalf("image = %+v", image)
	}
	store.SetSponsorAdActive(ctx, id, false, now)
	if active, _ := store.SponsorAds(ctx, true); len(active) != 0 {
		t.Fatalf("deactivated ad still listed: %+v", active)
	}
	store.DeleteSponsorAd(ctx, id)
	if all, _ := store.SponsorAds(ctx, false); len(all) != 1 {
		t.Fatalf("all ads = %+v", all)
	}
}

func TestChatThreadsTrackUnreadMessages(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	member, _ := store.CreateMember(ctx, "key", "CODE0001", now)
	admin, _ := store.CreateAdmin(ctx, "staff", "hash", "support", now)

	thread, err := store.CreateChatThread(ctx, "token", 0, now)
	if err != nil || thread.Status != ChatOpen {
		t.Fatalf("create thread = %+v, %v", thread, err)
	}
	first, _ := store.AddChatMessage(ctx, thread.ID, SenderVisitor, 0, member.ID, "hello", now)
	store.AddChatMessage(ctx, thread.ID, SenderVisitor, 0, 0, "anyone?", now.Add(time.Minute))
	if n, _ := store.UnreadChats(ctx); n != 1 {
		t.Fatalf("unread chats = %d", n)
	}
	threads, _ := store.ChatThreads(ctx, ChatOpen, 10)
	if len(threads) != 1 || threads[0].Unread != 2 || threads[0].LastMessage != "anyone?" || threads[0].MemberCode != "CODE0001" {
		t.Fatalf("threads = %+v", threads)
	}
	store.MarkChatRead(ctx, thread.ID, first.ID)
	if found, _, _ := store.ChatThread(ctx, thread.ID); found.Unread != 1 {
		t.Fatalf("unread after reading the first = %d", found.Unread)
	}
	reply, _ := store.AddChatMessage(ctx, thread.ID, SenderAdmin, admin.ID, 0, "hi, how can we help?", now.Add(2*time.Minute))
	if n, _ := store.UnreadChats(ctx); n != 0 {
		t.Fatalf("replying should mark the thread read, unread = %d", n)
	}
	messages, _ := store.ChatMessages(ctx, thread.ID, first.ID, 50)
	if len(messages) != 2 || messages[1].ID != reply.ID || messages[1].AdminName != "staff" || messages[0].AdminName != "" {
		t.Fatalf("messages = %+v", messages)
	}
	if latest, _ := store.ChatMessages(ctx, thread.ID, 0, 1); len(latest) != 1 || latest[0].ID != reply.ID {
		t.Fatalf("limit should keep the newest messages: %+v", latest)
	}

	store.SetChatStatus(ctx, thread.ID, ChatClosed, now)
	store.AddChatMessage(ctx, thread.ID, SenderVisitor, 0, 0, "one more thing", now.Add(time.Hour))
	if found, _, _ := store.ChatThreadByToken(ctx, "token"); found.Status != ChatOpen {
		t.Fatalf("a new visitor message should reopen the thread, got %q", found.Status)
	}
	store.PurgeChats(ctx, now.Add(2*time.Hour))
	if _, ok, _ := store.ChatThreadByToken(ctx, "token"); ok {
		t.Fatal("old threads should be purged")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.SaveSettings(ctx, map[string]string{"site.a": "1", "site.b": "two", "other": "x"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	store.SaveSettings(ctx, map[string]string{"site.a": "3"})
	values, err := store.Settings(ctx, "site.")
	if err != nil || len(values) != 2 || values["site.a"] != "3" || values["site.b"] != "two" {
		t.Fatalf("settings = %v, %v", values, err)
	}
}

func TestAdPlacementsListOnlyActiveAdsPerPage(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)
	shop, _ := store.CreateSponsorAd(ctx, SponsorAd{Title: "Shop", LinkURL: "https://example.com", Image: []byte{1}, ImageType: "image/png", Active: true, CreatedAt: now})
	off, _ := store.CreateSponsorAd(ctx, SponsorAd{Title: "Off", LinkURL: "https://example.org", Image: []byte{2}, ImageType: "image/png", CreatedAt: now})
	unit, err := store.CreateGoogleAd(ctx, GoogleAd{Title: "Home top", Slot: "1234567890", Active: true, CreatedAt: now})
	if err != nil {
		t.Fatalf("create google ad: %v", err)
	}
	for _, p := range []AdPlacement{
		{Kind: "sponsor", AdID: shop, Page: "*", Zone: "right"},
		{Kind: "sponsor", AdID: shop, Page: "*", Zone: "right"},
		{Kind: "sponsor", AdID: shop, Page: "home", Zone: "right"},
		{Kind: "sponsor", AdID: shop, Page: "guide", Zone: "top"},
		{Kind: "sponsor", AdID: off, Page: "*", Zone: "bottom"},
		{Kind: "google", AdID: unit, Page: "home", Zone: "top"},
	} {
		p.CreatedAt = now
		if err := store.AddAdPlacement(ctx, p); err != nil {
			t.Fatalf("add %+v: %v", p, err)
		}
	}
	if all, _ := store.AdPlacements(ctx); len(all) != 5 {
		t.Fatalf("placements = %+v, want the duplicate ignored", all)
	}
	home, err := store.PlacedAds(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(home) != 2 || home[0].Zone != "right" || home[0].LinkURL != "https://example.com" || home[1].Kind != "google" || home[1].Slot != "1234567890" {
		t.Fatalf("home = %+v, want one right banner and the Google unit", home)
	}
	store.SetGoogleAdActive(ctx, unit, false, now)
	if home, _ := store.PlacedAds(ctx, "home"); len(home) != 1 {
		t.Fatalf("paused Google unit still placed: %+v", home)
	}
	all, _ := store.AdPlacements(ctx)
	var guideTop int64
	for _, p := range all {
		if p.Page == "guide" {
			guideTop = p.ID
		}
	}
	store.MoveAdPlacement(ctx, guideTop, "right")
	if guide, _ := store.PlacedAds(ctx, "guide"); len(guide) != 1 || guide[0].Zone != "right" {
		t.Fatalf("guide after move = %+v", guide)
	}
	store.DeleteAdPlacement(ctx, guideTop)
	store.DeleteSponsorAd(ctx, shop)
	store.DeleteGoogleAd(ctx, unit)
	if left, _ := store.AdPlacements(ctx); len(left) != 1 || left[0].AdID != off {
		t.Fatalf("deleting ads should drop their placements: %+v", left)
	}
}

func TestExistingSponsorAdsKeepTheirRightSideSpot(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)
	for _, q := range []string{`DROP TABLE ad_placements`, `DROP TABLE google_ads`, `DELETE FROM schema_migrations WHERE version = 6`} {
		if _, err := store.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	id, _ := store.CreateSponsorAd(ctx, SponsorAd{Title: "Old", LinkURL: "https://example.com", Image: []byte{1}, ImageType: "image/png", Active: true, CreatedAt: now})
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	placed, _ := store.AdPlacements(ctx)
	if len(placed) != 1 || placed[0].AdID != id || placed[0].Page != "*" || placed[0].Zone != "right" || placed[0].Kind != "sponsor" {
		t.Fatalf("placements = %+v", placed)
	}
}
