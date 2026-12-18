package pm2

import (
	"strings"
	"testing"
	"time"
)

func TestFormatMemory(t *testing.T) {
	cases := []struct {
		mem  int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1 KB"},
		{1536, "1.5 KB"},
		{10 * 1024 * 1024, "10 MB"},
		{4089446, "3.9 MB"},
		{2 << 30, "2 GB"},
		{int64(1.5 * float64(1<<30)), "1.5 GB"},
	}
	for _, c := range cases {
		p := Process{Monit: Monit{Memory: c.mem}}
		if got := p.FormatMemory(); got != c.want {
			t.Errorf("FormatMemory(%d) = %q, want %q", c.mem, got, c.want)
		}
	}
}

func TestParseJListKeepsRaw(t *testing.T) {
	procs, err := ParseJList([]byte(`[{"name":"api","pm_id":3,"pm2_env":{"status":"online","exec_mode":"cluster_mode","env":{"PORT":"80"}}}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(procs) != 1 || procs[0].Name != "api" || procs[0].PM2ID != 3 {
		t.Fatalf("parsed %+v", procs)
	}
	if !strings.Contains(string(procs[0].Raw), `"PORT":"80"`) {
		t.Errorf("raw JSON not kept: %s", procs[0].Raw)
	}
	if got := procs[0].ModeLabel(); got != "cluster" {
		t.Errorf("ModeLabel = %q, want cluster", got)
	}
}

func TestLogSources(t *testing.T) {
	mk := func(id int, name, out string) Process {
		p := Process{Name: name, PM2ID: id}
		p.PM2Env.PMOutLogPath = out
		p.PM2Env.PMErrLogPath = out + ".err"
		return p
	}
	procs := []Process{
		mk(0, "web", "/l/web.log"),
		// cluster with per-instance files
		mk(1, "api", "/l/api-1.log"),
		mk(2, "api", "/l/api-2.log"),
		// cluster with merge_logs: one shared file
		mk(3, "worker", "/l/worker.log"),
		mk(4, "worker", "/l/worker.log"),
	}
	srcs, labels := LogSources(procs)

	var got []string
	for _, s := range srcs {
		got = append(got, s.Label)
	}
	want := []string{"web", "api#1", "api#2", "worker"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("sources = %v, want %v", got, want)
	}
	for id, w := range map[int]string{0: "web", 1: "api#1", 2: "api#2", 3: "worker", 4: "worker"} {
		if labels[id] != w {
			t.Errorf("labels[%d] = %q, want %q", id, labels[id], w)
		}
	}
}

func TestFormatUptimeJustStarted(t *testing.T) {
	p := Process{}
	p.PM2Env.Status = StatusOnline
	p.PM2Env.PMUptime = time.Now().Add(500 * time.Millisecond).UnixMilli() // clock skew
	if got := p.FormatUptime(); got != "0m0s" {
		t.Errorf("FormatUptime = %q, want 0m0s", got)
	}
}

func TestStatusRank(t *testing.T) {
	order := []string{StatusErrored, StatusWaitingRestart, StatusStopping, StatusLaunching, StatusStopped, StatusOneLaunch, "weird", StatusOnline}
	for i := 1; i < len(order); i++ {
		if StatusRank(order[i-1]) >= StatusRank(order[i]) {
			t.Errorf("%s should rank before %s", order[i-1], order[i])
		}
	}
}
