package pm2

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fixtures encoded by pm2's own amp-message (Node.js).
const (
	nodeCallHex  = "12000000376a3a7b2274797065223a2263616c6c222c226d6574686f64223a226765744d6f6e69746f7244617461222c2261726773223a5b7b7d5d7d0000000b733a706d3275692d313a31"
	nodeReplyHex = "12000000276a3a7b2261726773223a5b5b7b226e616d65223a22617069222c22706d5f6964223a307d5d5d7d0000000b733a706d3275692d313a31"
	nodeEventHex = "120000000f733a70726f636573733a6576656e74000000486a3a7b226576656e74223a2272657374617274222c226d616e75616c6c79223a747275652c2270726f63657373223a7b226e616d65223a22776562222c22706d5f6964223a347d7d"
	nodeLogHex   = "1200000009733a6c6f673a6f7574000000356a3a7b2264617461223a2268656c6c6f222c2270726f63657373223a7b226e616d65223a22776562222c22706d5f6964223a347d7d"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEncodeMatchesNode(t *testing.T) {
	got, err := encodeMessage(rpcRequest{Type: "call", Method: "getMonitorData", Args: []any{map[string]any{}}}, "pm2ui-1:1")
	if err != nil {
		t.Fatal(err)
	}
	if want := mustHex(t, nodeCallHex); !bytes.Equal(got, want) {
		t.Fatalf("encoding differs from pm2's\n got %x\nwant %x", got, want)
	}
}

func TestReadMessageDecodesNode(t *testing.T) {
	stream := append(mustHex(t, nodeReplyHex), mustHex(t, nodeEventHex)...)
	rd := bufio.NewReader(bytes.NewReader(stream))

	args, err := readMessage(rd)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := argString(args[1]); !ok || id != "pm2ui-1:1" {
		t.Errorf("reply id = %q %v", id, ok)
	}
	if body, ok := argJSON(args[0]); !ok || !strings.Contains(string(body), `"name":"api"`) {
		t.Errorf("reply body = %s", body)
	}

	args, err = readMessage(rd) // back-to-back frames on one stream
	if err != nil {
		t.Fatal(err)
	}
	if ev, _ := argString(args[0]); ev != "process:event" {
		t.Errorf("event name = %q", ev)
	}
}

func TestReadMessageRejectsGarbage(t *testing.T) {
	for name, b := range map[string][]byte{
		"bad version": {0x22, 0, 0, 0, 0},
		"huge length": {0x11, 0xff, 0xff, 0xff, 0xff},
		"truncated":   {0x11, 0, 0, 0, 9, 's', ':'},
	} {
		if _, err := readMessage(bufio.NewReader(bytes.NewReader(b))); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

// shortDir returns a temp dir whose socket paths fit the ~104-byte Unix
// socket limit on macOS (t.TempDir is too long there).
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "p2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// fakeDaemon serves rpc.sock with a handler per request.
type fakeDaemon struct {
	ln      net.Listener
	handler func(req rpcRequest, id string, conn net.Conn)
	mu      sync.Mutex
	conns   []net.Conn
	accepts int
}

func startFakeDaemon(t *testing.T, home string, handler func(rpcRequest, string, net.Conn)) *fakeDaemon {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets")
	}
	ln, err := net.Listen("unix", filepath.Join(home, "rpc.sock"))
	if err != nil {
		t.Fatal(err)
	}
	d := &fakeDaemon{ln: ln, handler: handler}
	t.Cleanup(func() { ln.Close(); d.dropAll() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			d.mu.Lock()
			d.conns = append(d.conns, conn)
			d.accepts++
			d.mu.Unlock()
			go func() {
				rd := bufio.NewReader(conn)
				for {
					args, err := readMessage(rd)
					if err != nil {
						return
					}
					body, _ := argJSON(args[0])
					id, _ := argString(args[1])
					var req rpcRequest
					json.Unmarshal(body, &req)
					d.handler(req, id, conn)
				}
			}()
		}
	}()
	return d
}

func (d *fakeDaemon) dropAll() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.conns {
		c.Close()
	}
	d.conns = nil
}

func reply(conn net.Conn, body any, id string) {
	msg, _ := encodeMessage(body, id)
	conn.Write(msg)
}

func TestRPCClientList(t *testing.T) {
	home := shortDir(t)
	startFakeDaemon(t, home, func(req rpcRequest, id string, conn net.Conn) {
		if req.Type != "call" || req.Method != "getMonitorData" {
			reply(conn, map[string]any{"error": "unexpected " + req.Method}, id)
			return
		}
		reply(conn, map[string]any{"args": []any{[]any{
			map[string]any{"name": "api", "pm_id": 0, "pm2_env": map[string]any{"status": "online"}},
			map[string]any{"name": "api", "pm_id": 1, "pm2_env": map[string]any{"status": "errored"}},
		}}}, id)
	})

	c := NewRPCClient(home)
	defer c.Close()
	for range 3 { // several calls reuse one connection
		procs, err := c.List()
		if err != nil {
			t.Fatal(err)
		}
		if len(procs) != 2 || procs[1].PM2ID != 1 || procs[1].PM2Env.Status != "errored" || len(procs[0].Raw) == 0 {
			t.Fatalf("procs = %+v", procs)
		}
	}
}

func TestRPCClientRemoteError(t *testing.T) {
	home := shortDir(t)
	startFakeDaemon(t, home, func(req rpcRequest, id string, conn net.Conn) {
		reply(conn, map[string]any{"error": "method \"nope\" does not exist"}, id)
	})
	c := NewRPCClient(home)
	defer c.Close()
	_, err := c.Call("nope", map[string]any{})
	var rerr *RemoteError
	if !errors.As(err, &rerr) || !strings.Contains(rerr.Msg, "does not exist") {
		t.Fatalf("err = %v, want RemoteError", err)
	}
}

func TestRPCClientSkipsStaleReplyAndReconnects(t *testing.T) {
	home := shortDir(t)
	var d *fakeDaemon
	d = startFakeDaemon(t, home, func(req rpcRequest, id string, conn net.Conn) {
		reply(conn, map[string]any{"args": []any{"stale"}}, "someone-else:9") // must be ignored
		reply(conn, map[string]any{"args": []any{"5.4.3"}}, id)
	})
	c := NewRPCClient(home)
	defer c.Close()

	if v, err := c.Version(); err != nil || v != "5.4.3" {
		t.Fatalf("Version = %q, %v", v, err)
	}
	d.dropAll() // daemon restarts / connection lost
	if _, err := c.Version(); err == nil {
		// The first call after a drop may fail; the next must reconnect.
		t.Log("call survived the drop")
	}
	if v, err := c.Version(); err != nil || v != "5.4.3" {
		t.Fatalf("after reconnect: Version = %q, %v", v, err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.accepts < 2 {
		t.Errorf("accepts = %d, want a reconnect", d.accepts)
	}
}

func TestRPCClientTimeout(t *testing.T) {
	home := shortDir(t)
	startFakeDaemon(t, home, func(rpcRequest, string, net.Conn) {}) // never replies
	c := NewRPCClient(home)
	c.timeout = 200 * time.Millisecond
	defer c.Close()
	start := time.Now()
	if _, err := c.List(); err == nil {
		t.Fatal("expected timeout")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("timeout not honoured")
	}
}

func TestSubscribeFiltersAndReconnects(t *testing.T) {
	home := shortDir(t)
	ln, err := net.Listen("unix", filepath.Join(home, "pub.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	conns := make(chan net.Conn, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns <- c
		}
	}()

	stop := make(chan struct{})
	events := Subscribe(home, stop)

	conn := <-conns
	conn.Write(mustHex(t, nodeLogHex)) // log lines are skipped
	conn.Write(mustHex(t, nodeEventHex))
	select {
	case ev := <-events:
		if ev.Event != "restart" || ev.Name != "web" || ev.PM2ID != 4 || !ev.Manual {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no event")
	}

	conn.Close() // daemon goes away; Subscribe must redial
	select {
	case conn = <-conns:
	case <-time.After(5 * time.Second):
		t.Fatal("no reconnect")
	}
	conn.Write(mustHex(t, nodeEventHex))
	select {
	case <-events:
	case <-time.After(3 * time.Second):
		t.Fatal("no event after reconnect")
	}

	close(stop)
	select {
	case _, ok := <-events:
		for ok {
			_, ok = <-events
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Subscribe did not stop")
	}
}

func TestClientFallsBackToCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stub")
	}
	// A fake `pm2` on PATH and no daemon socket: List must fall back.
	bin := t.TempDir()
	script := "#!/bin/sh\necho '[{\"name\":\"from-cli\",\"pm_id\":7}]'\n"
	if err := os.WriteFile(filepath.Join(bin, "pm2"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PM2_HOME", shortDir(t))

	c := NewClient(true)
	procs, err := c.List()
	if err != nil || len(procs) != 1 || procs[0].Name != "from-cli" {
		t.Fatalf("List = %+v, %v", procs, err)
	}
	if c.Transport() != TransportCLI {
		t.Errorf("Transport = %q, want cli", c.Transport())
	}

	// Once the daemon socket appears, the same client switches to RPC.
	startFakeDaemon(t, c.Home(), func(req rpcRequest, id string, conn net.Conn) {
		reply(conn, map[string]any{"args": []any{[]any{map[string]any{"name": "from-rpc", "pm_id": 1}}}}, id)
	})
	procs, err = c.List()
	if err != nil || procs[0].Name != "from-rpc" || c.Transport() != TransportRPC {
		t.Fatalf("after daemon up: %+v, %v, transport %q", procs, err, c.Transport())
	}
}

func TestClientErrorMentionsBothPaths(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no pm2 CLI
	t.Setenv("PM2_HOME", shortDir(t))
	_, err := NewClient(true).List()
	if err == nil || !strings.Contains(err.Error(), "daemon socket") || !strings.Contains(err.Error(), "pm2 jlist") {
		t.Fatalf("err = %v", err)
	}
}
