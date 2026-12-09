package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"github.com/matthewmc1/darkfactory/internal/harness/failover"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// UnixClient connects dfd gateway to an engineer's isolated /run/user/<uid>/darkfactory/broker.sock.
type UnixClient struct {
	SocketPath string
	HTTPClient *http.Client
}

// NewUnixClient creates a broker RPC client over a Unix domain socket.
func NewUnixClient(socketPath string) *UnixClient {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", socketPath)
		},
	}
	return &UnixClient{
		SocketPath: socketPath,
		HTTPClient: &http.Client{Transport: tr, Timeout: 30 * time.Second},
	}
}

func (c *UnixClient) postJSON(ctx context.Context, path string, in any, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://broker.unix"+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("broker rpc %s (%s): %w", path, c.SocketPath, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("broker %s status %d: %s", path, resp.StatusCode, string(msg))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func (c *UnixClient) SpawnRun(ctx context.Context, req SpawnRunReq) (store.Run, error) {
	var run store.Run
	err := c.postJSON(ctx, "/rpc/spawn", req, &run)
	return run, err
}

func (c *UnixClient) SendInput(ctx context.Context, runID, text string) error {
	return c.postJSON(ctx, "/rpc/input", map[string]string{"run_id": runID, "text": text}, nil)
}

func (c *UnixClient) InterruptRun(ctx context.Context, runID string) error {
	return c.postJSON(ctx, "/rpc/interrupt", map[string]string{"run_id": runID}, nil)
}

func (c *UnixClient) ResumeRun(ctx context.Context, runID string) error {
	return c.postJSON(ctx, "/rpc/resume", map[string]string{"run_id": runID}, nil)
}

func (c *UnixClient) StopRun(ctx context.Context, runID string) error {
	return c.postJSON(ctx, "/rpc/stop", map[string]string{"run_id": runID}, nil)
}

func (c *UnixClient) SwitchModel(ctx context.Context, req SwitchModelReq) (failover.SwitchResult, error) {
	var res failover.SwitchResult
	err := c.postJSON(ctx, "/rpc/switch", req, &res)
	return res, err
}

func (c *UnixClient) SquashWIP(ctx context.Context, req SquashReq) (string, error) {
	var res struct{ SHA string `json:"sha"` }
	err := c.postJSON(ctx, "/rpc/squash", req, &res)
	return res.SHA, err
}

func (c *UnixClient) CreateCheckpoint(ctx context.Context, runID, note string) (CheckpointResp, error) {
	var res CheckpointResp
	err := c.postJSON(ctx, "/rpc/checkpoint", map[string]string{"run_id": runID, "note": note}, &res)
	return res, err
}

func (c *UnixClient) TeardownRun(ctx context.Context, runID string, force bool) (TeardownResp, error) {
	var res TeardownResp
	err := c.postJSON(ctx, "/rpc/teardown", map[string]any{"run_id": runID, "force": force}, &res)
	return res, err
}

func (c *UnixClient) EvaluateCommand(ctx context.Context, runID, command string, enforceGate bool) (PolicyCheckResp, error) {
	var res PolicyCheckResp
	err := c.postJSON(ctx, "/rpc/policy-check", map[string]any{
		"run_id":       runID,
		"command":      command,
		"enforce_gate": enforceGate,
	}, &res)
	return res, err
}

func (c *UnixClient) CheckRunDrift(ctx context.Context, runID string) (DriftCheckResp, error) {
	var res DriftCheckResp
	err := c.postJSON(ctx, "/rpc/drift-check", map[string]string{"run_id": runID}, &res)
	return res, err
}

func (c *UnixClient) InspectRun(ctx context.Context, runID string) (SessionInspectResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://broker.unix/rpc/inspect?run_id="+url.QueryEscape(runID), nil)
	if err != nil {
		return SessionInspectResp{}, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return SessionInspectResp{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return SessionInspectResp{}, fmt.Errorf("broker inspect status %d: %s", resp.StatusCode, string(msg))
	}
	var out SessionInspectResp
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, err
}

func (c *UnixClient) AttachPTY(ctx context.Context, runID string, _, _ int) (io.ReadWriteCloser, error) {
	wsURL := "ws://broker.unix/rpc/pty?run_id=" + url.QueryEscape(runID)
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: c.HTTPClient})
	if err != nil {
		return nil, err
	}
	return websocket.NetConn(ctx, conn, websocket.MessageBinary), nil
}
