package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naskung/api-trackbatch/internal/backoffice"
	"github.com/naskung/api-trackbatch/internal/storage"
)

func fixed(password string) passwordSource {
	return func(string) (string, error) { return password, nil }
}

func TestAdminCommandsManageBackOfficeUsers(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var out bytes.Buffer
	cmd := func(password string, args ...string) error {
		out.Reset()
		return run(ctx, store, args, fixed(password), &out)
	}

	if err := cmd("long enough password", "add-user", "-username", "Boss", "-role", "owner"); err != nil {
		t.Fatal(err)
	}
	user, ok, _ := store.AdminByUsername(ctx, "boss")
	if !ok || user.Role != backoffice.RoleOwner || !backoffice.CheckPassword(user.PasswordHash, "long enough password") {
		t.Fatalf("user = %+v", user)
	}
	if strings.Contains(out.String(), "long enough password") {
		t.Fatal("the password must never be printed")
	}
	if err := cmd("long enough password", "add-user", "-username", "boss", "-role", "owner"); err == nil {
		t.Fatal("duplicate user should fail")
	}
	if err := cmd("short", "add-user", "-username", "helper"); err == nil {
		t.Fatal("short password should fail")
	}
	if err := cmd("long enough password", "add-user", "-username", "helper", "-role", "root"); err == nil {
		t.Fatal("unknown role should fail")
	}
	if err := cmd("", "disable", "-username", "boss"); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Fatalf("disabling the last owner = %v", err)
	}
	if err := cmd("another password!", "set-password", "-username", "BOSS"); err != nil {
		t.Fatal(err)
	}
	user, _, _ = store.AdminByUsername(ctx, "boss")
	if !backoffice.CheckPassword(user.PasswordHash, "another password!") {
		t.Fatal("password not changed")
	}
	if err := cmd("helper password", "add-user", "-username", "helper"); err != nil {
		t.Fatal(err)
	}
	if err := cmd("", "set-role", "-username", "helper", "-role", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := cmd("", "list-users"); err != nil || !strings.Contains(out.String(), "helper") || !strings.Contains(out.String(), "admin") {
		t.Fatalf("list = %q, %v", out.String(), err)
	}
	if err := cmd("", "nope"); err == nil {
		t.Fatal("unknown command should fail")
	}
}
