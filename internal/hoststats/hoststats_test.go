package hoststats

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestParseMeminfoUsesAvailableMemory(t *testing.T) {
	text := "MemTotal:        4000000 kB\nMemFree:          500000 kB\nMemAvailable:    3000000 kB\nBuffers:           10000 kB\n"
	got := ParseMeminfo(text)
	want := Usage{Total: 4000000 * 1024, Used: 1000000 * 1024, Free: 3000000 * 1024}
	if got != want {
		t.Fatalf("meminfo = %+v, want %+v", got, want)
	}
	if got.Percent() != 25 {
		t.Fatalf("percent = %v", got.Percent())
	}
	for _, broken := range []string{"", "MemTotal: 100 kB\n", "MemTotal: x kB\nMemAvailable: 5 kB\n", "MemTotal: 10 kB\nMemAvailable: 20 kB\n"} {
		if u := ParseMeminfo(broken); u.Known() {
			t.Fatalf("broken meminfo %q gave %+v", broken, u)
		}
	}
}

func TestParseLoadAndUptime(t *testing.T) {
	if load, ok := ParseLoadavg("0.42 0.30 0.25 1/123 4567\n"); !ok || load != 0.42 {
		t.Fatalf("loadavg = %v %v", load, ok)
	}
	if _, ok := ParseLoadavg("busy"); ok {
		t.Fatal("bad loadavg must be unknown")
	}
	if got := ParseUptime("93784.56 180000.00\n"); got != 93784*time.Second {
		t.Fatalf("uptime = %v", got)
	}
	if got := ParseUptime(""); got != 0 {
		t.Fatalf("empty uptime = %v", got)
	}
}

func TestReadUsesProcFilesAndDisk(t *testing.T) {
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal: 2048 kB\nMemAvailable: 1024 kB\n")
	write(t, filepath.Join(proc, "loadavg"), "1.50 1.00 0.50 2/100 99\n")
	write(t, filepath.Join(proc, "uptime"), "3600.00 7000.00\n")
	host := Read(t.TempDir(), proc)
	if host.Memory.Percent() != 50 || !host.LoadKnown || host.Load != 1.5 || host.Uptime != time.Hour || host.CPUs < 1 {
		t.Fatalf("host = %+v", host)
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if !host.Disk.Known() || host.Disk.Total == 0 || host.Disk.Percent() <= 0 || host.Disk.Percent() > 100 {
			t.Fatalf("disk = %+v", host.Disk)
		}
	}
	empty := Read(filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "missing"))
	if empty.Disk.Known() || empty.Memory.Known() || empty.LoadKnown || empty.Uptime != 0 {
		t.Fatalf("missing paths must read as unknown: %+v", empty)
	}
}

func TestSizesOfFilesAndFolders(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.js"), "12345")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "assets", "b.wasm"), "1234567890")
	if size, err := DirSize(dir); err != nil || size != 15 {
		t.Fatalf("dir size = %d %v", size, err)
	}
	if _, err := DirSize(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing folder must fail")
	}
	db := filepath.Join(dir, "a.js")
	if size, ok := FilesSize(db, db+"-wal", filepath.Join(dir, "assets", "b.wasm")); !ok || size != 15 {
		t.Fatalf("files size = %d %v", size, ok)
	}
	if _, ok := FilesSize(filepath.Join(dir, "nothing"), filepath.Join(dir, "assets")); ok {
		t.Fatal("folders and missing files must not count")
	}
}

func TestBackupsListsOnlyBackupFilesNewestFirst(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 19, 3, 30, 0, 0, time.UTC)
	for i, name := range []string{"trackbatch-20261217-0330.db.gz", "trackbatch-20261219-0330.db.gz", "trackbatch-20261218-0330.db.gz"} {
		path := filepath.Join(dir, name)
		write(t, path, "backup")
		stamp := now.Add(-time.Duration([]int{2, 0, 1}[i]) * 24 * time.Hour)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(dir, "notes.txt"), "x")
	write(t, filepath.Join(dir, "trackbatch-20261219-0330.db"), "x")
	files, err := Backups(dir)
	if err != nil || len(files) != 3 {
		t.Fatalf("backups = %+v %v", files, err)
	}
	if files[0].Name != "trackbatch-20261219-0330.db.gz" || files[2].Name != "trackbatch-20261217-0330.db.gz" || files[0].Size != 6 || !files[0].ModTime.Equal(now) {
		t.Fatalf("order = %+v", files)
	}
	if _, err := Backups(""); !errors.Is(err, ErrNoDir) {
		t.Fatalf("unset folder = %v", err)
	}
	if _, err := Backups(filepath.Join(dir, "missing")); err == nil || errors.Is(err, ErrNoDir) {
		t.Fatalf("missing folder = %v", err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
