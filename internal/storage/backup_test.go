package storage

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func runBackup(t *testing.T, db string) []byte {
	t.Helper()
	dest := t.TempDir()
	if out, err := exec.Command("bash", filepath.Join("..", "..", "deploy", "backup.sh"), db, dest).CombinedOutput(); err != nil {
		t.Fatalf("backup.sh: %v\n%s", err, out)
	}
	files, err := os.ReadDir(dest)
	if err != nil || len(files) != 1 || filepath.Ext(files[0].Name()) != ".gz" {
		t.Fatalf("one compressed backup should be left, got %v, %v", files, err)
	}
	packed, err := os.ReadFile(filepath.Join(dest, files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBackupKeepsMembersButNotTheirGoogleNamesAndPictures(t *testing.T) {
	for _, tool := range []string{"bash", "sqlite3", "gzip"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	ctx := context.Background()
	now := time.Now()
	path := filepath.Join(t.TempDir(), "live.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	member, err := store.CreateMember(ctx, "key-a", "AAAA1111", now)
	if err != nil {
		t.Fatal(err)
	}
	profile := SessionProfile{Name: "Backup Tester", PictureKey: "k1", PictureType: "image/png", Picture: bytes.Repeat([]byte("synthetic-picture"), 400)}
	for _, hash := range []string{"signed-out", "signed-in"} {
		if err := store.CreateSession(ctx, hash, member.ID, profile, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.DeleteSession(ctx, "signed-out"); err != nil {
		t.Fatal(err)
	}

	raw := runBackup(t, path)
	for _, private := range []string{"Backup Tester", "synthetic-picture"} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatalf("the backup still holds %q", private)
		}
	}
	restored := filepath.Join(t.TempDir(), "restored.db")
	if err := os.WriteFile(restored, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	copied, err := Open(ctx, restored)
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	if found, ok, err := copied.SessionMember(ctx, "signed-in", now); err != nil || !ok || found.Code != "AAAA1111" || found.Name != "" || found.PictureKey != "" {
		t.Fatalf("a restored member = %+v, %v, %v", found, ok, err)
	}
	if found, ok, _ := store.SessionMember(ctx, "signed-in", now); !ok || found.Name != "Backup Tester" {
		t.Fatalf("the live database must stay as it was: %+v, %v", found, ok)
	}

	for _, column := range []string{"name", "picture_key", "picture_type", "picture"} {
		if _, err := store.db.ExecContext(ctx, "ALTER TABLE member_sessions DROP COLUMN "+column); err != nil {
			t.Fatal(err)
		}
	}
	if raw := runBackup(t, path); !bytes.Contains(raw, []byte("AAAA1111")) {
		t.Fatal("a database from before the name and picture should still be backed up")
	}
}
