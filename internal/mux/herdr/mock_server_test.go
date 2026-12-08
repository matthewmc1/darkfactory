package herdr

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/mux"
)

type mockHerdrServer struct {
	mu        sync.Mutex
	terminals map[string]string // id -> state
	history   map[string]string
}

func newMockHerdrClient() (*Client, *mockHerdrServer) {
	m := &mockHerdrServer{
		terminals: map[string]string{},
		history:   map[string]string{},
	}
	cli := NewClient("in-memory")
	cli.DialContext = func(_ context.Context) (net.Conn, error) {
		clientConn, serverConn := net.Pipe()
		go m.handleConn(serverConn)
		return clientConn, nil
	}
	return cli, m
}

func (m *mockHerdrServer) handleConn(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	framed := false

	for {
		var raw []byte
		var err error
		if !framed {
			raw, err = r.ReadBytes('\n')
		} else {
			raw, err = readFrame(r)
		}
		if err != nil {
			return
		}
		var req struct {
			ID     uint64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return
		}

		writeReply := func(res any) {
			resp := map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res}
			if !framed {
				b, _ := json.Marshal(resp)
				_, _ = conn.Write(append(b, '\n'))
			} else {
				_ = writeFrame(conn, resp)
			}
		}

		switch req.Method {
		case "ping":
			writeReply(map[string]any{"pong": true})
		case "hello":
			writeReply(map[string]any{"framed": true})
			framed = true
		case "terminal.create":
			m.mu.Lock()
			id := "t1"
			m.terminals[id] = "working"
			m.history[id] = "booted agent session\n"
			m.mu.Unlock()
			writeReply(map[string]any{"id": id, "state": "working"})
		case "terminal.list":
			m.mu.Lock()
			var list []map[string]string
			for id, st := range m.terminals {
				list = append(list, map[string]string{"id": id, "state": st})
			}
			m.mu.Unlock()
			writeReply(map[string]any{"terminals": list})
		case "terminal.input":
			var p struct {
				ID   string `json:"id"`
				Data string `json:"data"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.history[p.ID] += p.Data
			m.mu.Unlock()
			if framed {
				_ = writeFrame(conn, map[string]any{
					"jsonrpc": "2.0",
					"method":  "terminal.output",
					"params":  map[string]string{"id": p.ID, "data": "echo:" + p.Data},
				})
			} else {
				writeReply(map[string]any{"ok": true})
			}
		case "terminal.snapshot":
			var p struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			txt := m.history[p.ID]
			m.mu.Unlock()
			writeReply(map[string]any{"text": txt})
		case "terminal.attach":
			writeReply(map[string]any{"attached": true})
			_ = writeFrame(conn, map[string]any{
				"jsonrpc": "2.0",
				"method":  "terminal.output",
				"params":  map[string]string{"id": "t1", "data": "welcome-frame\n"},
			})
		case "events.subscribe":
			writeReply(map[string]any{"subscribed": true})
			b, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"method":  "terminal.state",
				"params":  map[string]string{"id": "t1", "state": "blocked", "summary": "awaiting approval"},
			})
			_, _ = conn.Write(append(b, '\n'))
			return
		case "terminal.kill":
			var p struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			delete(m.terminals, p.ID)
			m.mu.Unlock()
			writeReply(map[string]any{"ok": true})
		}
	}
}

func TestHerdrClientPlainAndFramedPTY(t *testing.T) {
	cli, _ := newMockHerdrClient()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := cli.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	h, err := cli.CreateSession(ctx, mux.CreateSessionReq{Name: "billing", Workdir: "/tmp", Command: []string{"claude"}})
	if err != nil || h.SessionID != "t1" {
		t.Fatalf("CreateSession: %+v err=%v", h, err)
	}
	list, err := cli.ListSessions(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListSessions: %+v err=%v", list, err)
	}

	// Verify framed binary-safe PTY attach & echo.
	ptyRW, err := cli.AttachPTY(ctx, h.SessionID, 120, 40)
	if err != nil {
		t.Fatalf("AttachPTY: %v", err)
	}
	defer ptyRW.Close()

	buf := make([]byte, 64)
	n, err := ptyRW.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), "welcome-frame") {
		t.Fatalf("expected welcome-frame, got %q err=%v", string(buf[:n]), err)
	}
	if _, err := io.WriteString(ptyRW, "status\n"); err != nil {
		t.Fatalf("write PTY: %v", err)
	}
	n, err = ptyRW.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), "echo:status") {
		t.Fatalf("expected echoed output, got %q err=%v", string(buf[:n]), err)
	}

	// Verify live semantic state event stream.
	evCh, err := cli.SubscribeEvents(ctx)
	if err != nil {
		t.Fatalf("SubscribeEvents: %v", err)
	}
	select {
	case ev := <-evCh:
		if ev.SessionID != "t1" || ev.State != "blocked" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for herdr semantic event")
	}

	if err := cli.KillSession(ctx, h.SessionID); err != nil {
		t.Fatalf("KillSession: %v", err)
	}
}
