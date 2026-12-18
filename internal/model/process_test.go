package model

import (
	"testing"

	"github.com/DillonBarker/pm2ui/internal/pm2"
)

func proc(name, ns string) pm2.Process {
	p := pm2.Process{Name: name}
	p.PM2Env.Namespace = ns
	return p
}

func names(procs []pm2.Process) []string {
	out := make([]string, len(procs))
	for i, p := range procs {
		out[i] = p.Name
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNamespaceFilter(t *testing.T) {
	pt := NewProcessTable()
	pt.Update([]pm2.Process{
		proc("api", "backend"),
		proc("web", "frontend"),
		proc("worker", "backend"),
	})

	pt.SetNamespace("backend")
	if got := names(pt.Processes()); !equal(got, []string{"api", "worker"}) {
		t.Errorf("namespace filter: got %v", got)
	}
	if pt.Namespace() != "backend" {
		t.Errorf("Namespace() = %q", pt.Namespace())
	}

	pt.SetNamespace("")
	if got := names(pt.Processes()); len(got) != 3 {
		t.Errorf("cleared namespace: got %v", got)
	}
}

func TestNamespaceFilter_CombinesWithNameFilter(t *testing.T) {
	pt := NewProcessTable()
	pt.Update([]pm2.Process{
		proc("api", "backend"),
		proc("api-gateway", "frontend"),
		proc("worker", "backend"),
	})

	pt.SetNamespace("backend")
	pt.SetFilter("api")
	if got := names(pt.Processes()); !equal(got, []string{"api"}) {
		t.Errorf("combined filters: got %v", got)
	}
}

func TestNamespaceFilter_SurvivesUpdate(t *testing.T) {
	pt := NewProcessTable()
	pt.SetNamespace("backend")
	pt.Update([]pm2.Process{
		proc("api", "backend"),
		proc("web", "frontend"),
	})
	if got := names(pt.Processes()); !equal(got, []string{"api"}) {
		t.Errorf("after update: got %v", got)
	}
}

func TestCompileFilter(t *testing.T) {
	cases := []struct {
		filter string
		name   string
		want   bool
	}{
		{"api", "my-API", true},   // case-insensitive substring
		{"^api", "my-api", false}, // regex anchors work
		{"^api", "api-gw", true},  //
		{"api|web", "web", true},  // alternation
		{"!api", "worker", true},  // inverse
		{"!api", "api", false},    //
		{"!^w", "web", false},     // inverse regex
		{"a(b", "xa(by", true},    // invalid regex -> literal
		{"a(b", "ab", false},      //
	}
	for _, c := range cases {
		m := CompileFilter(c.filter)
		if got := m(c.name); got != c.want {
			t.Errorf("filter %q on %q = %v, want %v", c.filter, c.name, got, c.want)
		}
	}
	if CompileFilter("") != nil || CompileFilter("!") != nil {
		t.Error("empty filter should match everything (nil)")
	}
}

func TestByIDWithDuplicateNames(t *testing.T) {
	pt := NewProcessTable()
	a, b := pm2.Process{Name: "api", PM2ID: 1}, pm2.Process{Name: "api", PM2ID: 2}
	pt.Update([]pm2.Process{a, b})
	got, ok := pt.ByID(2)
	if !ok || got.PM2ID != 2 {
		t.Fatalf("ByID(2) = %+v, %v", got, ok)
	}
	if len(pt.Processes()) != 2 {
		t.Fatalf("both instances should be listed")
	}
}

// SetSort runs on the UI event loop; notifying listeners there deadlocked
// the app (their QueueUpdateDraw blocks on the loop itself).
func TestSetSortDoesNotNotify(t *testing.T) {
	pt := NewProcessTable()
	pt.Update([]pm2.Process{{Name: "b", PM2ID: 0}, {Name: "a", PM2ID: 1}})
	called := false
	pt.OnChange(func([]pm2.Process) { called = true })
	pt.SetSort(SortByID)
	if called {
		t.Fatal("SetSort notified listeners")
	}
	if got := pt.Processes(); got[0].PM2ID != 0 || got[1].PM2ID != 1 {
		t.Fatalf("not sorted by ID: %v", names(got))
	}
	pt.SetSort(SortByID) // same column toggles direction
	if got := pt.Processes(); got[0].PM2ID != 1 {
		t.Fatalf("direction not toggled: %v", names(got))
	}
}

func TestHistory(t *testing.T) {
	h := NewHistory()
	for i := range HistoryLen + 5 {
		h.Record([]pm2.Process{{PM2ID: 1, Monit: pm2.Monit{CPU: float64(i)}}})
	}
	s := h.Get(1)
	if len(s) != HistoryLen || s[len(s)-1].CPU != float64(HistoryLen+4) {
		t.Fatalf("len %d last %v", len(s), s[len(s)-1])
	}
	h.Record([]pm2.Process{{PM2ID: 2}})
	if len(h.Get(1)) != 0 {
		t.Error("vanished process kept history")
	}
}

func TestSortByStatusSeverity(t *testing.T) {
	pt := NewProcessTable()
	mk := func(id int, status string) pm2.Process {
		p := pm2.Process{Name: status, PM2ID: id}
		p.PM2Env.Status = status
		return p
	}
	pt.Update([]pm2.Process{mk(0, "online"), mk(1, "stopped"), mk(2, "errored"), mk(3, "waiting restart")})
	pt.SetSort(SortByStatus)
	if got := names(pt.Processes()); !equal(got, []string{"errored", "waiting restart", "stopped", "online"}) {
		t.Errorf("status order = %v", got)
	}
}
