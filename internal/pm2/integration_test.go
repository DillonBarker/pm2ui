package pm2

import (
	"os"
	"os/exec"
	"sort"
	"testing"
	"time"
)

// Runs against a real pm2 daemon with at least one process:
//
//	PM2UI_INTEGRATION=1 PM2_HOME=/some/scratch/home go test ./internal/pm2 -run Integration
//
// It restarts one process, so point PM2_HOME at a scratch daemon.
func TestIntegrationRPCMatchesCLI(t *testing.T) {
	if os.Getenv("PM2UI_INTEGRATION") == "" {
		t.Skip("set PM2UI_INTEGRATION=1 to run against a real pm2 daemon")
	}
	c := NewClient(true)
	cli, err := c.listCLI()
	if err != nil {
		t.Fatal(err)
	}
	rpc, err := c.rpc.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(cli) == 0 {
		t.Fatal("no processes; start some first")
	}
	key := func(ps []Process) []string {
		var out []string
		for _, p := range ps {
			out = append(out, p.Name+"/"+ID(p.PM2ID).String()+"/"+p.PM2Env.Status+"/"+p.PM2Env.PMOutLogPath)
		}
		sort.Strings(out)
		return out
	}
	a, b := key(cli), key(rpc)
	if len(a) != len(b) {
		t.Fatalf("cli %v\nrpc %v", a, b)
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("cli %v\nrpc %v", a, b)
		}
	}
	if v, err := c.rpc.Version(); err != nil || v == "" {
		t.Errorf("rpc version = %q, %v", v, err)
	}

	stop := make(chan struct{})
	defer close(stop)
	events := Subscribe(c.Home(), stop)
	time.Sleep(300 * time.Millisecond) // let the subscription connect

	target := rpc[0]
	if out, err := exec.Command("pm2", "restart", ID(target.PM2ID).String()).CombinedOutput(); err != nil {
		t.Fatalf("pm2 restart: %v\n%s", err, out)
	}
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.PM2ID == target.PM2ID && (ev.Event == "restart" || ev.Event == "online") {
				return
			}
		case <-deadline:
			t.Fatal("no process:event for the restart")
		}
	}
}

func benchList(b *testing.B, list func() ([]Process, error)) {
	if os.Getenv("PM2UI_INTEGRATION") == "" {
		b.Skip("set PM2UI_INTEGRATION=1")
	}
	for b.Loop() {
		if _, err := list(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkIntegrationListRPC(b *testing.B) { benchList(b, NewClient(true).rpc.List) }
func BenchmarkIntegrationListCLI(b *testing.B) { benchList(b, NewClient(false).listCLI) }
