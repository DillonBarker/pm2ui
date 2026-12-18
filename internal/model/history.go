package model

import (
	"sync"

	"github.com/DillonBarker/pm2ui/internal/pm2"
)

// HistoryLen is how many samples are kept per instance (one per poll).
const HistoryLen = 60

// Sample is one poll's resource reading for an instance.
type Sample struct {
	CPU float64
	Mem int64
}

// History keeps recent CPU/memory samples per pm_id for the describe view's
// sparklines. Record runs on the poll goroutine, Get on the event loop.
type History struct {
	mu      sync.Mutex
	samples map[int][]Sample
}

// NewHistory creates an empty history.
func NewHistory() *History { return &History{samples: map[int][]Sample{}} }

// Record appends a sample for every process and forgets vanished ones.
func (h *History) Record(procs []pm2.Process) {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := make(map[int]bool, len(procs))
	for _, p := range procs {
		seen[p.PM2ID] = true
		s := append(h.samples[p.PM2ID], Sample{CPU: p.Monit.CPU, Mem: p.Monit.Memory})
		if len(s) > HistoryLen {
			s = s[len(s)-HistoryLen:]
		}
		h.samples[p.PM2ID] = s
	}
	for id := range h.samples {
		if !seen[id] {
			delete(h.samples, id)
		}
	}
}

// Get returns a copy of an instance's samples, oldest first.
func (h *History) Get(id int) []Sample {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Sample(nil), h.samples[id]...)
}
