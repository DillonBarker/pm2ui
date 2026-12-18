package pm2

// Native client for the pm2 daemon's sockets, so polling doesn't spawn a
// Node.js process (`pm2 jlist`) every refresh.
//
// The daemon speaks pm2-axon over two Unix sockets in $PM2_HOME:
//   - rpc.sock: request/reply. A request is the message
//     [{"type":"call","method":M,"args":[A]}, "<id>"]; the reply is
//     [{"args":[result]} | {"error":msg}, "<id>"].
//   - pub.sock: publish. Each message is ["<event>", data], e.g.
//     ["process:event", {"event":"restart","process":{...}}].
//
// Framing (amp): one meta byte (version<<4 | argc), then per argument a
// big-endian uint32 length and the bytes. Arguments are tagged: "s:" for a
// string, "j:" for JSON, otherwise a raw blob.

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"
)

const ampVersion = 1

// Home returns the pm2 home directory, resolved like pm2 itself does.
func Home() string {
	if h := os.Getenv("PM2_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".pm2")
}

// RPCSupported reports whether the native client can be used on this OS
// (pm2 uses named pipes on Windows, which this client doesn't speak).
func RPCSupported() bool { return runtime.GOOS != "windows" }

// encodeMessage frames args: strings are tagged "s:", everything else is
// JSON-encoded and tagged "j:".
func encodeMessage(args ...any) ([]byte, error) {
	if len(args) > 15 {
		return nil, fmt.Errorf("amp: too many args (%d)", len(args))
	}
	parts := make([][]byte, len(args))
	size := 1
	for i, a := range args {
		if s, ok := a.(string); ok {
			parts[i] = []byte("s:" + s)
		} else {
			j, err := json.Marshal(a)
			if err != nil {
				return nil, err
			}
			parts[i] = append([]byte("j:"), j...)
		}
		size += 4 + len(parts[i])
	}
	buf := make([]byte, 0, size)
	buf = append(buf, byte(ampVersion<<4|len(args)))
	for _, p := range parts {
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(p)))
		buf = append(buf, p...)
	}
	return buf, nil
}

// maxArgLen guards against a corrupt length prefix allocating gigabytes.
const maxArgLen = 256 << 20

// readMessage reads one framed message and returns its raw (still tagged)
// arguments.
func readMessage(r *bufio.Reader) ([][]byte, error) {
	meta, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	if meta>>4 != ampVersion {
		return nil, fmt.Errorf("amp: unsupported version %d", meta>>4)
	}
	args := make([][]byte, meta&0xf)
	var lenBuf [4]byte
	for i := range args {
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return nil, err
		}
		n := binary.BigEndian.Uint32(lenBuf[:])
		if n > maxArgLen {
			return nil, fmt.Errorf("amp: argument too large (%d bytes)", n)
		}
		args[i] = make([]byte, n)
		if _, err := io.ReadFull(r, args[i]); err != nil {
			return nil, err
		}
	}
	return args, nil
}

// argString returns a "s:"-tagged argument's text.
func argString(b []byte) (string, bool) {
	if len(b) >= 2 && b[0] == 's' && b[1] == ':' {
		return string(b[2:]), true
	}
	return "", false
}

// argJSON returns a "j:"-tagged argument's JSON.
func argJSON(b []byte) (json.RawMessage, bool) {
	if len(b) >= 2 && b[0] == 'j' && b[1] == ':' {
		return json.RawMessage(b[2:]), true
	}
	return nil, false
}

// RPCClient calls methods on the pm2 daemon over rpc.sock. Calls are
// serialized on one connection, which is re-dialled after any error.
type RPCClient struct {
	path    string
	timeout time.Duration

	mu   sync.Mutex
	conn net.Conn
	rd   *bufio.Reader
	ids  uint64
}

// NewRPCClient returns a client for the daemon under home ($PM2_HOME).
func NewRPCClient(home string) *RPCClient {
	return &RPCClient{path: filepath.Join(home, "rpc.sock"), timeout: cmdTimeout}
}

// Call invokes method with a single argument and returns the first result.
func (c *RPCClient) Call(method string, arg any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	res, err := c.call(method, arg)
	if err != nil {
		var rerr *RemoteError
		if !errors.As(err, &rerr) {
			c.closeLocked() // transport problem: start fresh next time
		}
	}
	return res, err
}

// rpcRequest mirrors pm2-axon-rpc's call message (field order kept so the
// bytes match pm2's own client).
type rpcRequest struct {
	Type   string `json:"type"`
	Method string `json:"method"`
	Args   []any  `json:"args"`
}

// RemoteError is an error returned by the daemon (the transport is fine).
type RemoteError struct{ Msg string }

func (e *RemoteError) Error() string { return "pm2: " + e.Msg }

func (c *RPCClient) call(method string, arg any) (json.RawMessage, error) {
	if c.conn == nil {
		conn, err := net.DialTimeout("unix", c.path, c.timeout)
		if err != nil {
			return nil, err
		}
		c.conn, c.rd = conn, bufio.NewReaderSize(conn, 64<<10)
	}
	c.ids++
	id := "pm2ui-" + strconv.Itoa(os.Getpid()) + ":" + strconv.FormatUint(c.ids, 10)
	req := rpcRequest{Type: "call", Method: method, Args: []any{arg}}
	msg, err := encodeMessage(req, id)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(c.timeout)
	if err := c.conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if _, err := c.conn.Write(msg); err != nil {
		return nil, err
	}

	for {
		args, err := readMessage(c.rd)
		if err != nil {
			return nil, err
		}
		if len(args) < 2 {
			return nil, fmt.Errorf("pm2 rpc: malformed reply (%d args)", len(args))
		}
		if got, _ := argString(args[len(args)-1]); got != id {
			continue // stale reply from an earlier, timed-out call
		}
		body, ok := argJSON(args[0])
		if !ok {
			return nil, fmt.Errorf("pm2 rpc: reply is not JSON")
		}
		var reply struct {
			Args  []json.RawMessage `json:"args"`
			Error json.RawMessage   `json:"error"`
		}
		if err := json.Unmarshal(body, &reply); err != nil {
			return nil, fmt.Errorf("pm2 rpc: %w", err)
		}
		if len(reply.Error) > 0 && string(reply.Error) != "null" {
			var s string
			if json.Unmarshal(reply.Error, &s) != nil {
				s = string(reply.Error)
			}
			return nil, &RemoteError{Msg: s}
		}
		if len(reply.Args) == 0 {
			return json.RawMessage("null"), nil
		}
		return reply.Args[0], nil
	}
}

// Close drops the connection.
func (c *RPCClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
}

func (c *RPCClient) closeLocked() {
	if c.conn != nil {
		c.conn.Close()
		c.conn, c.rd = nil, nil
	}
}

// List returns the process list (what `pm2 jlist` prints).
func (c *RPCClient) List() ([]Process, error) {
	raw, err := c.Call("getMonitorData", map[string]any{})
	if err != nil {
		return nil, err
	}
	return ParseJList(raw)
}

// Version returns the daemon's pm2 version.
func (c *RPCClient) Version() (string, error) {
	raw, err := c.Call("getVersion", map[string]any{})
	if err != nil {
		return "", err
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	return v, nil
}

// ProcessEvent is a `process:event` from the daemon's bus.
type ProcessEvent struct {
	Event  string // restart, exit, online, stop, delete, ...
	Name   string
	PM2ID  int
	Manual bool
}

// Subscribe streams process events from pub.sock until stop is closed,
// reconnecting with backoff when the daemon goes away. Log lines and other
// bus traffic are skipped without being decoded.
func Subscribe(home string, stop <-chan struct{}) <-chan ProcessEvent {
	out := make(chan ProcessEvent, 64)
	path := filepath.Join(home, "pub.sock")
	go func() {
		defer close(out)
		backoff := 500 * time.Millisecond
		for {
			conn, err := net.DialTimeout("unix", path, cmdTimeout)
			if err == nil {
				backoff = 500 * time.Millisecond
				done := make(chan struct{})
				go func() {
					select {
					case <-stop:
					case <-done:
					}
					conn.Close() // unblocks the read below
				}()
				readEvents(conn, out, stop)
				close(done)
			}
			select {
			case <-stop:
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 10*time.Second)
		}
	}()
	return out
}

func readEvents(conn net.Conn, out chan<- ProcessEvent, stop <-chan struct{}) {
	rd := bufio.NewReaderSize(conn, 64<<10)
	for {
		args, err := readMessage(rd)
		if err != nil {
			return
		}
		if len(args) < 2 {
			continue
		}
		if name, _ := argString(args[0]); name != "process:event" {
			continue
		}
		body, ok := argJSON(args[1])
		if !ok {
			continue
		}
		var pkt struct {
			Event    string `json:"event"`
			Manually bool   `json:"manually"`
			Process  struct {
				Name  string `json:"name"`
				PM2ID int    `json:"pm_id"`
			} `json:"process"`
		}
		if json.Unmarshal(body, &pkt) != nil {
			continue
		}
		ev := ProcessEvent{Event: pkt.Event, Name: pkt.Process.Name, PM2ID: pkt.Process.PM2ID, Manual: pkt.Manually}
		select {
		case out <- ev:
		case <-stop:
			return
		default: // consumer is behind; a refresh is already pending
		}
	}
}
