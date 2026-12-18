package model

import (
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/DillonBarker/pm2ui/internal/pm2"
)

// SortColumn identifies a column for sorting.
type SortColumn int

const (
	SortByName SortColumn = iota
	SortByStatus
	SortByPID
	SortByCPU
	SortByMem
	SortByRestarts
	SortByUptime
	SortByID
)

// ProcessTableListener is called when the filtered/sorted view changes.
type ProcessTableListener func([]pm2.Process)

// ProcessTable holds the process list state with filtering and sorting.
type ProcessTable struct {
	mu        sync.RWMutex
	raw       []pm2.Process
	filtered  []pm2.Process
	filter    string
	matcher   func(string) bool // compiled from filter; nil = match all
	namespace string
	sortCol   SortColumn
	sortAsc   bool
	listeners []ProcessTableListener
}

// NewProcessTable creates a new ProcessTable.
func NewProcessTable() *ProcessTable {
	return &ProcessTable{
		sortCol: SortByName,
		sortAsc: true,
	}
}

// OnChange registers a listener for view changes.
func (pt *ProcessTable) OnChange(fn ProcessTableListener) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	pt.listeners = append(pt.listeners, fn)
}

// Update replaces the raw process list and recomputes the view.
func (pt *ProcessTable) Update(procs []pm2.Process) {
	pt.mu.Lock()
	pt.raw = procs
	pt.recompute()
	filtered := make([]pm2.Process, len(pt.filtered))
	copy(filtered, pt.filtered)
	listeners := make([]ProcessTableListener, len(pt.listeners))
	copy(listeners, pt.listeners)
	pt.mu.Unlock()

	for _, fn := range listeners {
		fn(filtered)
	}
}

// SetFilter sets the name filter and recomputes. It does NOT notify listeners —
// callers on the event loop must update the UI directly after this call.
func (pt *ProcessTable) SetFilter(f string) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	pt.filter = f
	pt.matcher = CompileFilter(f)
	pt.recompute()
}

// CompileFilter turns a k9s-style filter into a name matcher: a
// case-insensitive regex, inverted by a leading "!". An invalid regex falls
// back to a literal substring match. Empty matches everything (nil).
func CompileFilter(f string) func(string) bool {
	invert := strings.HasPrefix(f, "!")
	if invert {
		f = f[1:]
	}
	if f == "" {
		return nil
	}
	re, err := regexp.Compile("(?i)" + f)
	if err != nil {
		re = regexp.MustCompile("(?i)" + regexp.QuoteMeta(f))
	}
	return func(name string) bool { return re.MatchString(name) != invert }
}

// ByID returns the process with the given pm_id from the unfiltered list.
func (pt *ProcessTable) ByID(id int) (pm2.Process, bool) {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	for _, p := range pt.raw {
		if p.PM2ID == id {
			return p, true
		}
	}
	return pm2.Process{}, false
}

// Namespaces returns the distinct non-empty namespaces, sorted.
func (pt *ProcessTable) Namespaces() []string {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	seen := map[string]bool{}
	var out []string
	for _, p := range pt.raw {
		if ns := p.PM2Env.Namespace; ns != "" && !seen[ns] {
			seen[ns] = true
			out = append(out, ns)
		}
	}
	sort.Strings(out)
	return out
}

// SetSort sets the sort column; toggles direction if same column. Like
// SetFilter it does NOT notify listeners: it is called from key handlers on
// the event loop, and the listener's QueueUpdateDraw would block forever
// there. Callers re-render directly.
func (pt *ProcessTable) SetSort(col SortColumn) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if pt.sortCol == col {
		pt.sortAsc = !pt.sortAsc
	} else {
		pt.sortCol = col
		pt.sortAsc = true
	}
	pt.recompute()
}

// Filter returns the current filter string.
func (pt *ProcessTable) Filter() string {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return pt.filter
}

// SetNamespace scopes the view to a pm2 namespace; empty clears the scope.
// Like SetFilter it does NOT notify listeners — event-loop callers must
// refresh the UI directly.
func (pt *ProcessTable) SetNamespace(ns string) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	pt.namespace = ns
	pt.recompute()
}

// Namespace returns the active namespace scope ("" = all).
func (pt *ProcessTable) Namespace() string {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return pt.namespace
}

// SortInfo returns the current sort column and direction.
func (pt *ProcessTable) SortInfo() (SortColumn, bool) {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return pt.sortCol, pt.sortAsc
}

// Processes returns the current filtered/sorted view.
func (pt *ProcessTable) Processes() []pm2.Process {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	result := make([]pm2.Process, len(pt.filtered))
	copy(result, pt.filtered)
	return result
}

// Raw returns the unfiltered process list.
func (pt *ProcessTable) Raw() []pm2.Process {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	result := make([]pm2.Process, len(pt.raw))
	copy(result, pt.raw)
	return result
}

// TotalCount returns the number of unfiltered processes without copying the slice.
func (pt *ProcessTable) TotalCount() int {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return len(pt.raw)
}

// recompute applies namespace scope, name filter and sort. Must be called
// with mu held.
func (pt *ProcessTable) recompute() {
	pt.filtered = pt.filtered[:0]
	for _, p := range pt.raw {
		if pt.namespace != "" && p.PM2Env.Namespace != pt.namespace {
			continue
		}
		if pt.matcher != nil && !pt.matcher(p.Name) {
			continue
		}
		pt.filtered = append(pt.filtered, p)
	}

	// Sort
	col := pt.sortCol
	asc := pt.sortAsc
	sort.SliceStable(pt.filtered, func(i, j int) bool {
		a, b := pt.filtered[i], pt.filtered[j]
		var less bool
		switch col {
		case SortByName:
			less = strings.ToLower(a.Name) < strings.ToLower(b.Name)
		case SortByStatus:
			ra, rb := pm2.StatusRank(a.PM2Env.Status), pm2.StatusRank(b.PM2Env.Status)
			less = ra < rb || (ra == rb && a.PM2Env.Status < b.PM2Env.Status)
		case SortByPID:
			less = a.PID < b.PID
		case SortByCPU:
			less = a.Monit.CPU < b.Monit.CPU
		case SortByMem:
			less = a.Monit.Memory < b.Monit.Memory
		case SortByRestarts:
			less = a.PM2Env.RestartTime < b.PM2Env.RestartTime
		case SortByUptime:
			less = a.Uptime() < b.Uptime()
		case SortByID:
			less = a.PM2ID < b.PM2ID
		}
		if !asc {
			return !less
		}
		return less
	})
}
