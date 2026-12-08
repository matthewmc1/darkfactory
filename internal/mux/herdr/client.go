package herdr

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/matthewmc1/darkfactory/internal/mux"
)

type rpcReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data,omitempty"`
	} `json:"error,omitempty"`
}

// Client speaks herdr-core's OpenRPC JSON-RPC 2.0 protocol over its Unix domain socket,
// supporting both line-delimited RPC and binary-safe framed mode (`hello {"framed": true}`) for terminal.attach.
type Client struct {
	SocketPath  string
	Timeout     time.Duration
	DialContext func(ctx context.Context) (net.Conn, error) // optional override for hermetic testing
	nextID      atomic.Uint64
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	if c.DialContext != nil {
		return c.DialContext(ctx)
	}
	dialer := net.Dialer{Timeout: c.Timeout}
	return dialer.DialContext(ctx, "unix", c.SocketPath)
}

// NewClient constructs a herdr-core Unix socket client.
func NewClient(socketPath string) *Client {
	return &Client{
		SocketPath: socketPath,
		Timeout:    5 * time.Second,
	}
}

func (c *Client) Name() string { return "herdr" }

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	conn, err := c.dial(ctx)
	if err != nil {
		return fmt.Errorf("dial herdr-core %s: %w", c.SocketPath, err)
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(c.Timeout))
	}

	id := c.nextID.Add(1)
	raw, err := json.Marshal(rpcReq{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if _, err := conn.Write(raw); err != nil {
		return err
	}

	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("read herdr-core response (%s): %w", method, err)
	}
	var resp rpcResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("parse herdr-core response (%s): %w", method, err)
	}
	if resp.Error != nil {
		return fmt.Errorf("herdr-core %s error (%d): %s", method, resp.Error.Code, resp.Error.Message)
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("decode herdr-core result (%s): %w", method, err)
		}
	}
	return nil
}

func (c *Client) Ping(ctx context.Context) error {
	return c.call(ctx, "ping", map[string]any{}, nil)
}

func (c *Client) CreateSession(ctx context.Context, req mux.CreateSessionReq) (mux.SessionHandle, error) {
	var res struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	params := map[string]any{
		"name":    req.Name,
		"cwd":     req.Workdir,
		"command": req.Command,
		"env":     req.Env,
	}
	if req.Cols > 0 {
		params["cols"] = req.Cols
	}
	if req.Rows > 0 {
		params["rows"] = req.Rows
	}
	if err := c.call(ctx, "terminal.create", params, &res); err != nil {
		return mux.SessionHandle{}, err
	}
	if res.State == "" {
		res.State = "working"
	}
	return mux.SessionHandle{
		Backend:   "herdr",
		SessionID: res.ID,
		State:     res.State,
	}, nil
}

// CreateWorktree invokes herdr-core's native worktree.create RPC when running on a herdr host.
func (c *Client) CreateWorktree(ctx context.Context, repoPath, branch, targetDir string) error {
	return c.call(ctx, "worktree.create", map[string]any{
		"repo":   repoPath,
		"branch": branch,
		"path":   targetDir,
	}, nil)
}

func (c *Client) ListSessions(ctx context.Context) ([]mux.SessionHandle, error) {
	var res struct {
		Terminals []struct {
			ID    string `json:"id"`
			State string `json:"state"`
		} `json:"terminals"`
	}
	if err := c.call(ctx, "terminal.list", map[string]any{}, &res); err != nil {
		return nil, err
	}
	out := make([]mux.SessionHandle, 0, len(res.Terminals))
	for _, item := range res.Terminals {
		st := item.State
		if st == "" {
			st = "idle"
		}
		out = append(out, mux.SessionHandle{
			Backend:   "herdr",
			SessionID: item.ID,
			State:     st,
		})
	}
	return out, nil
}

func (c *Client) SendInput(ctx context.Context, sessionID string, text string) error {
	return c.call(ctx, "terminal.input", map[string]any{
		"id":   sessionID,
		"data": text,
	}, nil)
}

func (c *Client) Interrupt(ctx context.Context, sessionID string) error {
	return c.call(ctx, "terminal.input", map[string]any{
		"id":   sessionID,
		"data": "\x03",
	}, nil)
}

func (c *Client) CaptureSnapshot(ctx context.Context, sessionID string, lines int) (string, error) {
	var res struct {
		Text string `json:"text"`
	}
	if err := c.call(ctx, "terminal.snapshot", map[string]any{
		"id":    sessionID,
		"lines": lines,
	}, &res); err != nil {
		return "", err
	}
	return res.Text, nil
}

func (c *Client) KillSession(ctx context.Context, sessionID string) error {
	return c.call(ctx, "terminal.kill", map[string]any{"id": sessionID}, nil)
}

// AttachPTY negotiates framed mode (`hello {"framed": true}`) and attaches to terminal.attach,
// returning a streaming io.ReadWriteCloser bridged onto WebSockets.
func (c *Client) AttachPTY(ctx context.Context, sessionID string, cols, rows int) (io.ReadWriteCloser, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, fmt.Errorf("dial herdr-core attach: %w", err)
	}
	// Step 1: Plain line-delimited hello requesting framed mode.
	helloID := c.nextID.Add(1)
	helloRaw, _ := json.Marshal(rpcReq{
		JSONRPC: "2.0",
		ID:      helloID,
		Method:  "hello",
		Params:  map[string]any{"framed": true},
	})
	if _, err := conn.Write(append(helloRaw, '\n')); err != nil {
		_ = conn.Close()
		return nil, err
	}
	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("herdr hello failed: %w", err)
	}
	var helloResp rpcResp
	if err := json.Unmarshal(line, &helloResp); err != nil || helloResp.Error != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("herdr framed handshake rejected: %v", err)
	}

	// Step 2: Framed terminal.attach request (uint32 big-endian length prefix + JSON payload).
	attachID := c.nextID.Add(1)
	if err := writeFrame(conn, rpcReq{
		JSONRPC: "2.0",
		ID:      attachID,
		Method:  "terminal.attach",
		Params: map[string]any{
			"id":   sessionID,
			"cols": cols,
			"rows": rows,
		},
	}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	frameBytes, err := readFrame(reader)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("herdr attach ack failed: %w", err)
	}
	var attachResp rpcResp
	if err := json.Unmarshal(frameBytes, &attachResp); err != nil || attachResp.Error != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("herdr terminal.attach rejected: %s", string(frameBytes))
	}

	return &framedPTY{
		conn:      conn,
		reader:    reader,
		sessionID: sessionID,
		nextID:    &c.nextID,
	}, nil
}

// SubscribeEvents opens a persistent subscription connection to receive live agent state updates.
func (c *Client) SubscribeEvents(ctx context.Context) (<-chan mux.BackendEvent, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, fmt.Errorf("dial herdr-core events: %w", err)
	}
	subID := c.nextID.Add(1)
	raw, _ := json.Marshal(rpcReq{
		JSONRPC: "2.0",
		ID:      subID,
		Method:  "events.subscribe",
		Params:  map[string]any{},
	})
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		_ = conn.Close()
		return nil, err
	}

	ch := make(chan mux.BackendEvent, 64)
	go func() {
		defer close(ch)
		defer conn.Close()
		go func() {
			<-ctx.Done()
			_ = conn.Close()
		}()
		scanner := bufio.NewScanner(conn)
		scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
		for scanner.Scan() {
			var msg rpcResp
			if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
				continue
			}
			if msg.Method == "terminal.state" || msg.Method == "event" {
				var ev struct {
					ID      string `json:"id"`
					State   string `json:"state"`
					Summary string `json:"summary"`
				}
				if err := json.Unmarshal(msg.Params, &ev); err == nil && ev.ID != "" {
					select {
					case ch <- mux.BackendEvent{
						Backend:   "herdr",
						SessionID: ev.ID,
						State:     strings.ToLower(ev.State),
						Summary:   ev.Summary,
					}:
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()
	return ch, nil
}

type framedPTY struct {
	conn      net.Conn
	reader    *bufio.Reader
	sessionID string
	nextID    *atomic.Uint64
	writeMu   sync.Mutex
	buf       []byte
}

func (f *framedPTY) Read(p []byte) (int, error) {
	if len(f.buf) > 0 {
		n := copy(p, f.buf)
		f.buf = f.buf[n:]
		return n, nil
	}
	for {
		frame, err := readFrame(f.reader)
		if err != nil {
			return 0, err
		}
		var msg rpcResp
		if err := json.Unmarshal(frame, &msg); err != nil {
			continue
		}
		if msg.Method == "terminal.output" {
			var payload struct {
				Data string `json:"data"`
			}
			if err := json.Unmarshal(msg.Params, &payload); err == nil && len(payload.Data) > 0 {
				data := []byte(payload.Data)
				n := copy(p, data)
				if n < len(data) {
					f.buf = append(f.buf[:0], data[n:]...)
				}
				return n, nil
			}
		}
	}
}

func (f *framedPTY) Write(p []byte) (int, error) {
	f.writeMu.Lock()
	defer f.writeMu.Unlock()
	err := writeFrame(f.conn, rpcReq{
		JSONRPC: "2.0",
		ID:      f.nextID.Add(1),
		Method:  "terminal.input",
		Params: map[string]any{
			"id":   f.sessionID,
			"data": string(p),
		},
	})
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (f *framedPTY) Close() error {
	return f.conn.Close()
}

func writeFrame(w io.Writer, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(raw)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	length := binary.BigEndian.Uint32(hdr[:])
	if length > 8*1024*1024 {
		return nil, errors.New("herdr frame exceeds 8MB limit")
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}
