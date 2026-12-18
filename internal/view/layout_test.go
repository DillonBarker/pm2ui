package view

import (
	"strings"
	"testing"
	"time"

	"github.com/DillonBarker/pm2ui/internal/model"
)

func TestThrottleRestart(t *testing.T) {
	l := &Layout{}
	t0 := time.Unix(1000, 0)

	msg, ok := l.throttleRestart(5, "crasher", 1, 1, t0)
	if !ok || msg != "crasher restarted (↺ 1)" {
		t.Fatalf("first restart: %q %v", msg, ok)
	}
	// Crash loop: restarts inside the window are folded, not flashed.
	for i, at := range []time.Duration{2, 4, 6} {
		if _, ok := l.throttleRestart(5, "crasher", 1, 2+i, t0.Add(at*time.Second)); ok {
			t.Fatalf("restart at +%ds flashed", at)
		}
	}
	msg, ok = l.throttleRestart(5, "crasher", 1, 5, t0.Add(11*time.Second))
	if !ok || !strings.Contains(msg, "4×") || !strings.Contains(msg, "↺ 5") {
		t.Fatalf("folded flash = %q %v", msg, ok)
	}
	// Other instances are throttled independently.
	if _, ok := l.throttleRestart(6, "api#6", 1, 1, t0.Add(12*time.Second)); !ok {
		t.Fatal("independent instance was throttled")
	}
	// A quiet instance flashes plainly again after the window.
	msg, ok = l.throttleRestart(5, "crasher", 1, 6, t0.Add(30*time.Second))
	if !ok || msg != "crasher restarted (↺ 6)" {
		t.Fatalf("after quiet period: %q %v", msg, ok)
	}
}

func TestTrendText(t *testing.T) {
	if trendText(nil) != "" || trendText([]model.Sample{{CPU: 1}}) != "" {
		t.Error("trend needs at least two samples")
	}
	got := trendText([]model.Sample{{CPU: 0, Mem: 10 << 20}, {CPU: 50, Mem: 20 << 20}, {CPU: 25, Mem: 15 << 20}})
	for _, want := range []string{"CPU trend", "now 25.0%, peak 50.0%", "MEM trend", "range 10 MB–20 MB", "last 3 polls"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
