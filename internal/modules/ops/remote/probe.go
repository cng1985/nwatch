package remote

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
	"time"
)

// DiskUsage 是远程主机的一个挂载点。
type DiskUsage struct {
	Path    string  `json:"path"`
	FSType  string  `json:"fsType"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Percent float64 `json:"percent"`
}

// ProcessUsage 是远程主机上占用较高的进程。
type ProcessUsage struct {
	PID        int     `json:"pid"`
	User       string  `json:"user"`
	Name       string  `json:"name"`
	CPUPercent float64 `json:"cpuPercent"`
	MemPercent float64 `json:"memPercent"`
	MemBytes   uint64  `json:"memBytes"`
}

// Stats 是一次远程资源采样。采样在 SSH 上即时读取，不写入监控历史。
type Stats struct {
	Hostname    string         `json:"hostname"`
	CPUCount    int            `json:"cpuCount"`
	CPUPercent  float64        `json:"cpuPercent"`
	MemTotal    uint64         `json:"memTotal"`
	MemUsed     uint64         `json:"memUsed"`
	MemPercent  float64        `json:"memPercent"`
	SwapTotal   uint64         `json:"swapTotal"`
	SwapPercent float64        `json:"swapPercent"`
	Load1       float64        `json:"load1"`
	Load5       float64        `json:"load5"`
	Load15      float64        `json:"load15"`
	Uptime      float64        `json:"uptime"`
	Disks       []DiskUsage    `json:"disks"`
	Processes   []ProcessUsage `json:"processes"`
	SampledAt   time.Time      `json:"sampledAt"`
	Message     string         `json:"message,omitempty"`
}

const statsScript = `set +e
echo HOST $(hostname 2>/dev/null || uname -n 2>/dev/null)
echo NPROC $(getconf _NPROCESSORS_ONLN 2>/dev/null || nproc 2>/dev/null || echo 1)
if [ -r /proc/stat ]; then
  awk '/^cpu /{idle=$5; total=0; for(i=2;i<=NF;i++) total+=$i; print "CPU1", idle, total; exit}' /proc/stat
  sleep 0.2
  awk '/^cpu /{idle=$5; total=0; for(i=2;i<=NF;i++) total+=$i; print "CPU2", idle, total; exit}' /proc/stat
fi
if [ -r /proc/meminfo ]; then
  awk '/^MemTotal:/ {t=$2} /^MemAvailable:/ {a=$2} /^MemFree:/ {f=$2} /^Buffers:/ {b=$2} /^Cached:/ {c=$2} /^SwapTotal:/ {st=$2} /^SwapFree:/ {sf=$2} END { if (a==0) a=f+b+c; print "MEM", t+0, a+0, st+0, sf+0 }' /proc/meminfo
fi
if [ -r /proc/loadavg ]; then awk '{print "LOAD", $1, $2, $3}' /proc/loadavg; fi
if [ -r /proc/uptime ]; then awk '{print "UP", $1}' /proc/uptime; fi
df -PT -k 2>/dev/null | awk 'NR>1 && $3+0>0 {print "DISK", $7, $3, $4, $2}'
ps -eo pid=,user=,pcpu=,pmem=,rss=,comm= --sort=-pcpu 2>/dev/null | head -n 8 | awk '{print "PROC", $1, $2, $3, $4, $5, $6}'
exit 0
`

func (h *Hub) WorkingDir(ctx context.Context, id string) (string, error) {
	sess, err := h.Get(id)
	if err != nil {
		return "", err
	}
	out, err := sess.run(ctx, cwdScript(sess.id))
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(out)
	if i := strings.LastIndex(dir, "\n"); i >= 0 {
		dir = strings.TrimSpace(dir[i+1:])
	}
	if !strings.HasPrefix(dir, "/") {
		return "", ErrBadPath
	}
	return dir, nil
}

func (h *Hub) Stats(ctx context.Context, id string) (Stats, error) {
	sess, err := h.Get(id)
	if err != nil {
		return Stats{}, err
	}
	out, err := sess.run(ctx, statsScript)
	if err != nil {
		return Stats{}, err
	}
	view := parseStats(out)
	view.SampledAt = time.Now()
	return view, nil
}

func (s *live) run(ctx context.Context, cmd string) (string, error) {
	s.Touch()
	s.mu.Lock()
	client := s.client
	closed := s.closed
	s.mu.Unlock()
	if closed || client == nil {
		return "", ErrNotFound
	}
	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	var buf bytes.Buffer
	sess.Stdout = &buf
	sess.Stderr = io.Discard
	done := make(chan error, 1)
	go func() { done <- sess.Run(cmd) }()
	select {
	case <-ctx.Done():
		_ = sess.Close()
		return "", ctx.Err()
	case err := <-done:
		text := buf.String()
		if strings.TrimSpace(text) == "" && err != nil {
			return "", err
		}
		s.Touch()
		return text, nil
	}
}

func cwdScript(id string) string {
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "pwd"
		}
	}
	return `sid=` + id + `
hit=$(grep -l -z "NWATCH_SID=$sid" /proc/[0-9]*/environ 2>/dev/null | head -n 1)
if [ -n "$hit" ]; then
  readlink "${hit%/environ}/cwd" 2>/dev/null || pwd
else
  pwd
fi
`
}

func parseStats(raw string) Stats {
	view := Stats{Disks: []DiskUsage{}, Processes: []ProcessUsage{}}
	var idle1, total1, idle2, total2 float64
	has1, has2 := false, false
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "HOST":
			if len(fields) > 1 {
				view.Hostname = fields[1]
			}
		case "NPROC":
			view.CPUCount = atoi(field(fields, 1))
		case "CPU1":
			idle1, total1, has1 = atof(field(fields, 1)), atof(field(fields, 2)), true
		case "CPU2":
			idle2, total2, has2 = atof(field(fields, 1)), atof(field(fields, 2)), true
		case "MEM":
			total := kb(field(fields, 1))
			avail := kb(field(fields, 2))
			swapTotal := kb(field(fields, 3))
			swapFree := kb(field(fields, 4))
			view.MemTotal = total
			if total > avail {
				view.MemUsed = total - avail
			}
			view.MemPercent = percent(view.MemUsed, total)
			view.SwapTotal = swapTotal
			if swapTotal > swapFree {
				view.SwapPercent = percent(swapTotal-swapFree, swapTotal)
			}
		case "LOAD":
			view.Load1 = atof(field(fields, 1))
			view.Load5 = atof(field(fields, 2))
			view.Load15 = atof(field(fields, 3))
		case "UP":
			view.Uptime = atof(field(fields, 1))
		case "DISK":
			if len(fields) < 4 {
				continue
			}
			mount := fields[1]
			fsType := ""
			if len(fields) > 4 {
				fsType = fields[4]
			}
			if skipDisk(mount, fsType) {
				continue
			}
			total := kb(fields[2])
			used := kb(fields[3])
			view.Disks = append(view.Disks, DiskUsage{
				Path:    mount,
				FSType:  fsType,
				Total:   total,
				Used:    used,
				Percent: percent(used, total),
			})
		case "PROC":
			if len(fields) < 7 {
				continue
			}
			view.Processes = append(view.Processes, ProcessUsage{
				PID:        atoi(fields[1]),
				User:       fields[2],
				CPUPercent: atof(fields[3]),
				MemPercent: atof(fields[4]),
				MemBytes:   kb(fields[5]),
				Name:       strings.Join(fields[6:], " "),
			})
		}
	}
	if has1 && has2 && total2 > total1 {
		view.CPUPercent = clamp((1-(idle2-idle1)/(total2-total1))*100, 0, 100)
	}
	if view.CPUCount < 1 {
		view.CPUCount = 1
	}
	if view.MemTotal == 0 && view.Hostname == "" && len(view.Disks) == 0 {
		view.Message = "这台主机暂时读不到资源"
	}
	if len(view.Disks) > 12 {
		view.Disks = view.Disks[:12]
	}
	if len(view.Processes) > 8 {
		view.Processes = view.Processes[:8]
	}
	return view
}

func skipDisk(mount, fs string) bool {
	switch fs {
	case "tmpfs", "devtmpfs", "squashfs", "overlay", "udev", "proc", "sysfs", "cgroup", "cgroup2":
		return true
	}
	switch mount {
	case "/proc", "/sys", "/dev", "/run":
		return true
	}
	return strings.HasPrefix(mount, "/proc/") || strings.HasPrefix(mount, "/sys/") || strings.HasPrefix(mount, "/dev/") || strings.HasPrefix(mount, "/run/")
}

func field(fields []string, i int) string {
	if i < 0 || i >= len(fields) {
		return ""
	}
	return fields[i]
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func atof(s string) float64 {
	n, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return n
}

func kb(s string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(strings.TrimSuffix(s, "k")), 10, 64)
	return n * 1024
}

func percent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return clamp(float64(used)/float64(total)*100, 0, 100)
}

func clamp(n, lo, hi float64) float64 {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}
