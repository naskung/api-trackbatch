package members

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func withSession(session *http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/account/picture", nil)
	if session != nil {
		req.AddCookie(session)
	}
	return req
}

func TestSignInKeepsTheNameAndPictureUntilSignOut(t *testing.T) {
	e := newEnv(t)
	e.google.name, e.google.picture = "  Shop\u202e\n Owner\x00 ", e.google.server.URL+"/picture/ok"
	member, session := e.signIn(t)
	if member.Name != "Shop Owner" || member.PictureKey == "" {
		t.Fatalf("member = %+v", member)
	}
	picture, ok := e.svc.Picture(withSession(session))
	if !ok || picture.PictureType != "image/png" || !bytes.Equal(picture.Picture, pngPicture) {
		t.Fatalf("picture = %+v, %v", picture, ok)
	}
	if _, ok := e.svc.Picture(withSession(nil)); ok {
		t.Fatal("a picture needs the session it belongs to")
	}
	byCode, _, err := e.store.MemberByCode(t.Context(), member.Code)
	if err != nil || byCode.Name != "" || byCode.PictureKey != "" {
		t.Fatalf("staff lookups must not carry the name or picture: %+v, %v", byCode, err)
	}
	e.svc.SignOut(httptest.NewRecorder(), withSession(session))
	if _, ok := e.svc.Picture(withSession(session)); ok {
		t.Fatal("signing out should delete the picture")
	}
}

func TestSignInWorksWithoutAUsablePicture(t *testing.T) {
	e := newEnv(t)
	for _, picture := range []string{
		"", "::", "/picture/ok", "https://evil.example/a.png", "file:///etc/passwd", "http://user@" + strings.TrimPrefix(e.google.server.URL, "http://") + "/picture/ok",
		e.google.server.URL + "/picture/missing", e.google.server.URL + "/picture/html", e.google.server.URL + "/picture/huge", e.google.server.URL + "/picture/moved",
	} {
		e.google.name, e.google.picture = "Shop Owner", picture
		member, session := e.signIn(t)
		if member.Name != "Shop Owner" || member.PictureKey != "" {
			t.Errorf("%q: member = %+v", picture, member)
		}
		if _, ok := e.svc.Picture(withSession(session)); ok {
			t.Errorf("%q should not become a picture", picture)
		}
	}
}

func TestPicturesComeOnlyFromGoogle(t *testing.T) {
	svc := New(Options{})
	for raw, want := range map[string]bool{
		"https://lh3.googleusercontent.com/a/abc=s96-c":     true,
		"http://lh3.googleusercontent.com/a/abc":            false,
		"https://lh3.googleusercontent.com:8443/a/abc":      false,
		"https://googleusercontent.com.evil.example/a":      false,
		"https://evil.example/?x=.googleusercontent.com":    false,
		"https://user:pw@lh3.googleusercontent.com/a/abc":   false,
		"https://evilgoogleusercontent.com/a":               false,
		"https://169.254.169.254/latest/meta-data":          false,
		"//lh3.googleusercontent.com/a/abc":                 false,
		"https://lh3.googleusercontent.com@evil.example/a/": false,
	} {
		if got := svc.allowedPicture(raw); got != want {
			t.Errorf("allowedPicture(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestNamesAreCleanedAndCapped(t *testing.T) {
	for raw, want := range map[string]string{
		"Shop Owner":              "Shop Owner",
		"ร้านค้า  ทดสอบ":          "ร้านค้า ทดสอบ",
		"\u200b \t":               "",
		"a\xffb":                  "ab",
		strings.Repeat("ก", 100):  strings.Repeat("ก", maxNameLength),
		"<script>alert</script> ": "<script>alert</script>",
	} {
		if got := cleanName(raw); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", raw, got, want)
		}
	}
}
