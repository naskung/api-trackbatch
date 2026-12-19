package hoststats

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Usage struct {
	Total uint64
	Used  uint64
	Free  uint64
}

func (u Usage) Known() bool {
	return u.Used+u.Free > 0
}

func (u Usage) Percent() float64 {
	if !u.Known() {
		return 0
	}
	return float64(u.Used) * 100 / float64(u.Used+u.Free)
}

type Host struct {
	Disk      Usage
	Memory    Usage
	Load      float64
	LoadKnown bool
	CPUs      int
	Uptime    time.Duration
}

func Read(diskPath, procDir string) Host {
	host := Host{CPUs: runtime.NumCPU()}
	host.Disk, _ = Disk(diskPath)
	if raw, err := os.ReadFile(filepath.Join(procDir, "meminfo")); err == nil {
		host.Memory = ParseMeminfo(string(raw))
	}
	if raw, err := os.ReadFile(filepath.Join(procDir, "loadavg")); err == nil {
		host.Load, host.LoadKnown = ParseLoadavg(string(raw))
	}
	if raw, err := os.ReadFile(filepath.Join(procDir, "uptime")); err == nil {
		host.Uptime = ParseUptime(string(raw))
	}
	return host
}

func ParseMeminfo(text string) Usage {
	values := map[string]uint64{}
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		name, rest, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		n, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		if len(fields) > 1 && strings.EqualFold(fields[1], "kB") {
			n *= 1024
		}
		values[name] = n
	}
	total := values["MemTotal"]
	available, ok := values["MemAvailable"]
	if !ok || total == 0 || available > total {
		return Usage{}
	}
	return Usage{Total: total, Used: total - available, Free: available}
}

func ParseLoadavg(text string) (float64, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return 0, false
	}
	load, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || load < 0 {
		return 0, false
	}
	return load, true
}

func ParseUptime(text string) time.Duration {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return 0
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func DirSize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func FilesSize(paths ...string) (int64, bool) {
	var total int64
	found := false
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		total += info.Size()
		found = true
	}
	return total, found
}

type File struct {
	Name    string
	Size    int64
	ModTime time.Time
}

var ErrNoDir = errors.New("hoststats: directory not set")

func Backups(dir string) ([]File, error) {
	if dir == "" {
		return nil, ErrNoDir
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []File
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasPrefix(name, "trackbatch-") || !strings.HasSuffix(name, ".db.gz") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, File{Name: name, Size: info.Size(), ModTime: info.ModTime()})
	}
	slices.SortFunc(files, func(a, b File) int {
		return b.ModTime.Compare(a.ModTime)
	})
	return files, nil
}
