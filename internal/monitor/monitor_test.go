package monitor

import (
	"testing"
	"time"
)

func TestDelta(t *testing.T) {
	before := counters{time.Now(), 10, 100, parseNetwork("lo: 999 0 0 0 0 0 0 0 999\neth0: 100 0 0 0 0 0 0 0 200\neth1: 500 0 0 0 0 0 0 0 600")}
	after := counters{before.at.Add(time.Minute), 30, 180, parseNetwork("lo: 9999 0 0 0 0 0 0 0 9999\neth0: 160 0 0 0 0 0 0 0 320\neth1: 620 0 0 0 0 0 0 0 660\neth2: 900 0 0 0 0 0 0 0 900")}
	s := after.delta(before)
	if *s.CPU != 25 || *s.Receive != 3 || *s.Send != 3 {
		t.Fatal("incorrect interval rates")
	}
	before.at = after.at.Add(time.Minute)
	s = before.delta(after)
	if s.CPU != nil || s.Receive != nil || s.Send != nil {
		t.Fatal("counter reset reported as a rate")
	}
}

func TestMemory(t *testing.T) {
	m := memory("MemTotal: 500 kB\nMemFree: 50 kB\nMemAvailable: 200 kB\n")
	if m == nil || m.Available != 200*1024 || m.Total != 500*1024 {
		t.Fatal(m)
	}
	if memory("MemTotal: 500 kB") != nil {
		t.Fatal("missing metric reported as zero")
	}
}

func TestRetention(t *testing.T) {
	var h History
	for i := int64(0); i <= 1440; i++ {
		h.add(Sample{Time: i})
	}
	got := h.Samples()
	if len(got) != 1440 || got[0].Time != 1 || got[1439].Time != 1440 {
		t.Fatal("expected most recent 1440 samples")
	}
}
