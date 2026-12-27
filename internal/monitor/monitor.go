// Package monitor samples Linux host counters without writing instance data.
package monitor

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Sample struct {
	Time               int64
	CPU, Receive, Send *float64
	Memory, Disk       *Capacity
}

type Capacity struct{ Available, Total uint64 }
type traffic struct{ rx, tx uint64 }
type counters struct {
	at          time.Time
	busy, total uint64
	interfaces  map[string]traffic
}

func readCounters() counters {
	c := counters{at: time.Now()}
	stat, _ := os.ReadFile("/proc/stat")
	line, _, _ := strings.Cut(string(stat), "\n")
	fields := strings.Fields(line)
	// Guest time is already included in user and nice.
	if len(fields) >= 9 && fields[0] == "cpu" {
		for i, f := range fields[1:9] {
			n, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				c.total = 0
				break
			}
			c.total += n
			if i != 3 && i != 4 {
				c.busy += n
			}
		}
	}
	dev, _ := os.ReadFile("/proc/net/dev")
	c.interfaces = parseNetwork(string(dev))
	return c
}

func parseNetwork(data string) map[string]traffic {
	result := make(map[string]traffic)
	for _, line := range strings.Split(data, "\n") {
		name, values, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "lo" {
			continue
		}
		fields := strings.Fields(values)
		if len(fields) < 9 {
			continue
		}
		rx, e1 := strconv.ParseUint(fields[0], 10, 64)
		tx, e2 := strconv.ParseUint(fields[8], 10, 64)
		if e1 == nil && e2 == nil {
			result[name] = traffic{rx, tx}
		}
	}
	return result
}

func (c counters) delta(prev counters) Sample {
	s := Sample{Time: c.at.UnixMilli()}
	if prev.total > 0 && c.total > prev.total && c.busy >= prev.busy && c.busy-prev.busy <= c.total-prev.total {
		percent := 100 * float64(c.busy-prev.busy) / float64(c.total-prev.total)
		s.CPU = &percent
	}
	seconds := c.at.Sub(prev.at).Seconds()
	if seconds <= 0 {
		return s
	}
	var receive, send float64
	for name, v := range c.interfaces {
		old, ok := prev.interfaces[name]
		if !ok || v.rx < old.rx || v.tx < old.tx {
			continue
		}
		receive += float64(v.rx-old.rx) / seconds
		send += float64(v.tx-old.tx) / seconds
		s.Receive, s.Send = &receive, &send
	}
	return s
}

func memory(data string) *Capacity {
	var m Capacity
	var found bool
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "kB" {
			continue
		}
		n, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			m.Total = n * 1024
		case "MemAvailable:":
			m.Available = n * 1024
			found = true
		}
	}
	if !found || m.Total == 0 {
		return nil
	}
	return &m
}

type History struct {
	mu      sync.Mutex
	samples []Sample
}

func (h *History) Samples() []Sample {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Sample{}, h.samples...)
}

func (h *History) add(s Sample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.samples) == 24*60 {
		h.samples = h.samples[1:]
	}
	h.samples = append(h.samples, s)
}

func (h *History) Run(ctx context.Context, dir string) {
	prev := readCounters()
	// Prime rate calculations quickly, then collect once per minute.
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(time.Minute)
			cur := readCounters()
			s := cur.delta(prev)
			prev = cur
			data, _ := os.ReadFile("/proc/meminfo")
			s.Memory = memory(string(data))
			var fs syscall.Statfs_t
			if syscall.Statfs(dir, &fs) == nil && fs.Blocks > 0 {
				s.Disk = &Capacity{fs.Bavail * uint64(fs.Bsize), fs.Blocks * uint64(fs.Bsize)}
			}
			h.add(s)
		}
	}
}
