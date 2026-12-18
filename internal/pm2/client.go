package pm2

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	cmdTimeout     = 5 * time.Second
	bulkCmdTimeout = 30 * time.Second // For operations that affect all processes
)

// Transport names how the last process list was fetched.
const (
	TransportRPC = "rpc" // native socket to the daemon
	TransportCLI = "cli" // `pm2 jlist` subprocess
)

// Client talks to pm2. Reads go over the daemon's RPC socket when possible
// and fall back to the CLI (which also starts the daemon if it is down);
// actions always use the CLI, which handles ecosystem files, env updates
// and watch bookkeeping.
type Client struct {
	rpc       *RPCClient
	home      string
	transport atomic.Value // string
}

// NewClient creates a client. useRPC enables the native socket client.
func NewClient(useRPC bool) *Client {
	c := &Client{home: Home()}
	if useRPC && RPCSupported() && c.home != "" {
		c.rpc = NewRPCClient(c.home)
	}
	c.transport.Store("")
	return c
}

// Home is the pm2 home directory this client reads from.
func (c *Client) Home() string { return c.home }

// RPCEnabled reports whether the native socket client is in use.
func (c *Client) RPCEnabled() bool { return c.rpc != nil }

// Transport reports how the last List call was served ("" before any).
func (c *Client) Transport() string { return c.transport.Load().(string) }

// List returns the process list, preferring the RPC socket.
func (c *Client) List() ([]Process, error) {
	var rpcErr error
	if c.rpc != nil {
		procs, err := c.rpc.List()
		if err == nil {
			c.transport.Store(TransportRPC)
			return procs, nil
		}
		rpcErr = err
	}
	procs, err := c.listCLI()
	if err != nil {
		if rpcErr != nil {
			return nil, fmt.Errorf("daemon socket: %v; %w", rpcErr, err)
		}
		return nil, err
	}
	c.transport.Store(TransportCLI)
	return procs, nil
}

// listCLI runs `pm2 jlist` and returns parsed processes.
func (c *Client) listCLI() ([]Process, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, "pm2", "jlist").Output()
	if err != nil {
		return nil, fmt.Errorf("pm2 jlist: %w", err)
	}
	return ParseJList(out)
}

// ParseJList decodes `pm2 jlist` output, keeping each entry's raw JSON.
func ParseJList(data []byte) ([]Process, error) {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return nil, fmt.Errorf("parse pm2 jlist: %w", err)
	}
	procs := make([]Process, 0, len(raws))
	for _, raw := range raws {
		var p Process
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("parse pm2 jlist: %w", err)
		}
		p.Raw = raw
		procs = append(procs, p)
	}
	return procs, nil
}

// Version returns the pm2 version, from the daemon when reachable.
func (c *Client) Version() (string, error) {
	if c.rpc != nil {
		if v, err := c.rpc.Version(); err == nil {
			return v, nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pm2", "-v").Output()
	if err != nil {
		return "", err
	}
	// pm2 may print daemon spawn banners first; the version is the last line.
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1]), nil
}

// Target is a pm2 process identifier: a pm_id, a name, or "all".
type Target string

// ID targets a single process instance by pm_id.
func ID(id int) Target { return Target(strconv.Itoa(id)) }

func (t Target) String() string { return string(t) }

// Restart restarts a target with --update-env to pick up env changes.
func (c *Client) Restart(t Target) error {
	return c.runWithTimeout(timeoutFor(t), "restart", string(t), "--update-env")
}

// Reload gracefully reloads a target (zero-downtime in cluster mode).
func (c *Client) Reload(t Target) error {
	return c.runWithTimeout(timeoutFor(t), "reload", string(t), "--update-env")
}

// Stop stops a target.
func (c *Client) Stop(t Target) error { return c.runWithTimeout(timeoutFor(t), "stop", string(t)) }

// Start starts a target.
func (c *Client) Start(t Target) error { return c.runWithTimeout(timeoutFor(t), "start", string(t)) }

// Delete deletes a target.
func (c *Client) Delete(t Target) error { return c.runWithTimeout(timeoutFor(t), "delete", string(t)) }

// Scale sets the number of instances of a cluster-mode app.
func (c *Client) Scale(name string, n int) error {
	return c.runWithTimeout(bulkCmdTimeout, "scale", name, strconv.Itoa(n))
}

// Save persists the process list to disk.
func (c *Client) Save() error { return c.runWithTimeout(cmdTimeout, "save") }

// Flush clears all log files.
func (c *Client) Flush() error { return c.runWithTimeout(cmdTimeout, "flush") }

func timeoutFor(t Target) time.Duration {
	if _, err := strconv.Atoi(string(t)); err == nil {
		return cmdTimeout
	}
	return bulkCmdTimeout // names can match many instances; "all" matches everything
}

func (c *Client) runWithTimeout(timeout time.Duration, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, "pm2", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("pm2 %s: %w\n%s", strings.Join(args, " "), err, lastLine(string(out)))
	}
	return nil
}

// lastLine trims pm2's banner-heavy output down to its final message.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
