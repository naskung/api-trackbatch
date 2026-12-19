package backoffice

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/hoststats"
)

const (
	levelOK       = "ok"
	levelWarn     = "warn"
	levelCritical = "critical"
	levelUnknown  = "unknown"

	warnPercent      = 80
	criticalPercent  = 90
	backupStaleAfter = 36 * time.Hour
	recentBackups    = 7
	minBarWidth      = 0.6
)

var serverRoles = []string{RoleOwner, RoleAdmin}

var levelRank = map[string]int{levelUnknown: 0, levelOK: 1, levelWarn: 2, levelCritical: 3}

type gauge struct {
	Key     string
	Known   bool
	Percent float64
	Level   string
	Used    uint64
	Total   uint64
	Free    uint64
}

func newGauge(key string, known bool, percent float64) gauge {
	g := gauge{Key: key, Known: known, Percent: percent, Level: levelUnknown}
	switch {
	case !known:
	case percent >= criticalPercent:
		g.Level = levelCritical
	case percent >= warnPercent:
		g.Level = levelWarn
	default:
		g.Level = levelOK
	}
	return g
}

func usageGauge(key string, u hoststats.Usage) gauge {
	g := newGauge(key, u.Known(), u.Percent())
	g.Used, g.Total, g.Free = u.Used, u.Total, u.Free
	return g
}

func (g gauge) Width() string {
	return barWidth(g.Percent, 100)
}

func (g gauge) Label() string {
	if !g.Known {
		return "—"
	}
	return fmt.Sprintf("%.0f%%", g.Percent)
}

type storagePart struct {
	Key   string
	Size  int64
	Known bool
	Width string
}

type backupStatus struct {
	State  string
	Level  string
	Dir    string
	Latest hoststats.File
	Age    time.Duration
	Recent []hoststats.File
	Count  int
	Total  int64
}

type serverData struct {
	At         time.Time
	Level      string
	Attention  []string
	Disk       gauge
	Memory     gauge
	CPU        gauge
	Load       float64
	CPUs       int
	Uptime     time.Duration
	StartedAt  time.Time
	AppUptime  time.Duration
	Parts      []storagePart
	PartsTotal int64
	Backups    backupStatus
}

func (d serverData) Gauges() []gauge {
	return []gauge{d.Disk, d.Memory, d.CPU}
}

func (o *Office) server(w http.ResponseWriter, r *http.Request) {
	o.render(w, r, "server", http.StatusOK, o.serverStatus())
}

func (o *Office) serverStatus() serverData {
	now := o.now()
	host := o.options.Host()
	data := serverData{
		At:        now,
		Disk:      usageGauge("disk", host.Disk),
		Memory:    usageGauge("memory", host.Memory),
		Load:      host.Load,
		CPUs:      max(host.CPUs, 1),
		Uptime:    host.Uptime,
		StartedAt: o.options.StartedAt,
		AppUptime: max(now.Sub(o.options.StartedAt), 0),
		Backups:   o.backupStatus(now),
	}
	data.CPU = newGauge("cpu", host.LoadKnown, host.Load*100/float64(data.CPUs))
	data.Parts, data.PartsTotal = o.storageParts(data.Backups)
	data.Level = levelUnknown
	for _, item := range []struct{ key, level string }{
		{"disk", data.Disk.Level}, {"memory", data.Memory.Level}, {"cpu", data.CPU.Level}, {"backups", data.Backups.Level},
	} {
		if levelRank[item.level] > levelRank[data.Level] {
			data.Level = item.level
		}
		if item.level == levelWarn || item.level == levelCritical {
			data.Attention = append(data.Attention, item.key)
		}
	}
	return data
}

func (o *Office) backupStatus(now time.Time) backupStatus {
	status := backupStatus{Dir: o.options.BackupDir}
	files, err := hoststats.Backups(status.Dir)
	switch {
	case errors.Is(err, hoststats.ErrNoDir):
		status.State, status.Level = "unset", levelUnknown
	case err != nil:
		status.State, status.Level = "unreadable", levelWarn
	case len(files) == 0:
		status.State, status.Level = "none", levelWarn
	default:
		status.Latest = files[0]
		status.Age = max(now.Sub(files[0].ModTime), 0)
		status.State, status.Level = "fresh", levelOK
		if status.Age > backupStaleAfter {
			status.State, status.Level = "stale", levelWarn
		}
		status.Count = len(files)
		for _, f := range files {
			status.Total += f.Size
		}
		status.Recent = files[:min(len(files), recentBackups)]
	}
	return status
}

func (o *Office) storageParts(backups backupStatus) ([]storagePart, int64) {
	db := o.options.DatabasePath
	parts := make([]storagePart, 0, 4)
	if o.options.WebDir != "" {
		size, err := hoststats.DirSize(o.options.WebDir)
		parts = append(parts, storagePart{Key: "web", Size: size, Known: err == nil})
	} else {
		parts = append(parts, storagePart{Key: "web"})
	}
	size, ok := hoststats.FilesSize(o.options.ProgramPath)
	parts = append(parts, storagePart{Key: "program", Size: size, Known: ok})
	size, ok = hoststats.FilesSize(db, db+"-wal", db+"-shm")
	parts = append(parts, storagePart{Key: "database", Size: size, Known: ok})
	known := backups.State == "fresh" || backups.State == "stale" || backups.State == "none"
	parts = append(parts, storagePart{Key: "backups", Size: backups.Total, Known: known})

	var total, largest int64
	for _, p := range parts {
		if p.Known {
			total += p.Size
			largest = max(largest, p.Size)
		}
	}
	for i := range parts {
		if parts[i].Known && largest > 0 {
			parts[i].Width = barWidth(float64(parts[i].Size), float64(largest))
		}
	}
	slices.SortStableFunc(parts, func(a, b storagePart) int {
		if a.Known != b.Known {
			if a.Known {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Size, a.Size)
	})
	return parts, total
}

func barWidth(value, whole float64) string {
	if value <= 0 || whole <= 0 {
		return "0"
	}
	percent := min(value*100/whole, 100)
	return fmt.Sprintf("%.1f", max(percent, minBarWidth))
}

func (v view) Bytes(n any) string {
	var x float64
	switch t := n.(type) {
	case int64:
		x = float64(t)
	case uint64:
		x = float64(t)
	case int:
		x = float64(t)
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for x >= 1024 && i < len(units)-1 {
		x /= 1024
		i++
	}
	switch {
	case i == 0:
		return fmt.Sprintf("%.0f B", x)
	case x < 10:
		return fmt.Sprintf("%.1f %s", x, units[i])
	}
	return fmt.Sprintf("%.0f %s", x, units[i])
}

func (v view) Duration(d time.Duration) string {
	days := int(d / (24 * time.Hour))
	hours := int(d % (24 * time.Hour) / time.Hour)
	minutes := int(d % time.Hour / time.Minute)
	switch {
	case days > 0:
		return v.T("admin.server.dur_days", "d", days, "h", hours)
	case hours > 0:
		return v.T("admin.server.dur_hours", "h", hours, "m", minutes)
	case minutes > 0:
		return v.T("admin.server.dur_minutes", "m", minutes)
	}
	return v.T("admin.server.dur_moment")
}

func (v view) Items(keys []string) string {
	names := make([]string, len(keys))
	for i, key := range keys {
		names[i] = v.T("admin.server.item_" + key)
	}
	return strings.Join(names, v.T("admin.server.sep"))
}

func (v view) Load(load float64) string {
	return fmt.Sprintf("%.2f", load)
}
