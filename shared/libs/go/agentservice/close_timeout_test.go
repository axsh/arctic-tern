package agentservice_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/axsh/arctic-tern/shared/libs/go/agentservice"
	"github.com/axsh/arctic-tern/shared/libs/go/codingagent"
	"github.com/axsh/arctic-tern/shared/libs/go/config"
)

type blockingCloseAgent struct {
	mu      sync.Mutex
	sess    *blockingCloseSession
	creates atomic.Int32
}

func (a *blockingCloseAgent) Name() string { return "codex" }
func (a *blockingCloseAgent) Close() error { return nil }
func (a *blockingCloseAgent) CreateSession(_ context.Context, _ ...codingagent.SessionOption) (codingagent.Session, error) {
	n := a.creates.Add(1)
	s := &blockingCloseSession{block: make(chan struct{}), hangSend: n == 1}
	a.mu.Lock()
	a.sess = s
	a.mu.Unlock()
	return s, nil
}

type blockingCloseSession struct {
	block    chan struct{}
	closed   atomic.Bool
	closeCh  sync.Once
	hangSend bool
}

func (s *blockingCloseSession) ID() string { return "blocking-close" }
func (s *blockingCloseSession) Close() error {
	s.closed.Store(true)
	<-s.block
	return nil
}
func (s *blockingCloseSession) release() {
	s.closeCh.Do(func() { close(s.block) })
}
func (s *blockingCloseSession) Send(ctx context.Context, _ string) (<-chan codingagent.StreamEvent, error) {
	ch := make(chan codingagent.StreamEvent, 4)
	go func() {
		defer close(ch)
		ch <- codingagent.StreamEvent{
			Type:     codingagent.EventToolUse,
			ToolName: "command_execution",
		}
		if !s.hangSend {
			ch <- codingagent.StreamEvent{Type: codingagent.EventResult}
			return
		}
		<-ctx.Done()
	}()
	return ch, nil
}

func startBlockingTurn(t *testing.T, timeout time.Duration) (*blockingCloseAgent, *httptest.Server, string) {
	t.Helper()
	agent := &blockingCloseAgent{}
	srv := agentservice.New(
		agentservice.WithProcessRetry(config.ProcessRetryConfig{MaxAttempts: 1}),
		agentservice.WithToolHeartbeatInterval(50*time.Millisecond),
		agentservice.WithSessionCloseTimeout(timeout),
	)
	srv.RegisterAgent(agent)
	ts := httptest.NewServer(srv.HTTPHandler())
	t.Cleanup(ts.Close)
	sessionID := createCodexSessionHTTP(t, srv.HTTPHandler())

	msgBody, _ := json.Marshal(map[string]any{
		"content": []map[string]string{{"type": "text", "text": "run long tool"}},
	})
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sessions/"+sessionID+"/messages", bytes.NewReader(msgBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		getResp, err := http.Get(ts.URL + "/api/v1/sessions/" + sessionID)
		if err == nil {
			var info map[string]any
			_ = json.NewDecoder(getResp.Body).Decode(&info)
			getResp.Body.Close()
			if followable, _ := info["followable"].(bool); followable {
				t.Cleanup(func() {
					agent.mu.Lock()
					sess := agent.sess
					agent.mu.Unlock()
					if sess != nil {
						sess.release()
					}
				})
				return agent, ts, sessionID
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("session did not become followable")
	return nil, nil, ""
}

func postWithTimeout(t *testing.T, url string, timeout time.Duration) (*http.Response, []byte) {
	t.Helper()
	client := &http.Client{Timeout: timeout}
	resp, err := client.Post(url, "application/json", nil)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, body
}

func getSessionJSON(t *testing.T, ts *httptest.Server, sessionID string) map[string]any {
	t.Helper()
	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + sessionID)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var info map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	return info
}

func TestHandleCancel_ReturnsWhenCloseBlocks(t *testing.T) {
	agent, ts, sessionID := startBlockingTurn(t, 200*time.Millisecond)
	resp, body := postWithTimeout(t, ts.URL+"/api/v1/sessions/"+sessionID+"/cancel", 2*time.Second)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel status=%d body=%s", resp.StatusCode, body)
	}
	if !bytes.Contains(body, []byte(`"cancelled"`)) {
		t.Fatalf("cancel body=%s", body)
	}
	if !agent.sess.closed.Load() {
		t.Fatal("Close was not entered")
	}
	info := getSessionJSON(t, ts, sessionID)
	if status, _ := info["status"].(string); status == codingagent.StatusClosed {
		t.Fatal("cancel must not close the session")
	}
	if followable, _ := info["followable"].(bool); followable {
		t.Fatal("session still followable after cancel")
	}
}

func TestHandleTerminate_ReturnsWhenCloseBlocks(t *testing.T) {
	_, ts, sessionID := startBlockingTurn(t, 200*time.Millisecond)
	resp, body := postWithTimeout(t, ts.URL+"/api/v1/sessions/"+sessionID+"/terminate", 2*time.Second)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("terminate status=%d body=%s", resp.StatusCode, body)
	}
	info := getSessionJSON(t, ts, sessionID)
	if status, _ := info["status"].(string); status != codingagent.StatusClosed {
		t.Fatalf("status=%q, want closed", status)
	}
}

func TestHandleCancel_RecoversBusyAfterBlockedClose(t *testing.T) {
	_, ts, sessionID := startBlockingTurn(t, 200*time.Millisecond)
	resp, body := postWithTimeout(t, ts.URL+"/api/v1/sessions/"+sessionID+"/cancel", 2*time.Second)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel status=%d body=%s", resp.StatusCode, body)
	}

	patchBody, _ := json.Marshal(map[string]string{"config_dir": t.TempDir()})
	req, err := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/sessions/"+sessionID, bytes.NewReader(patchBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 2 * time.Second}
	patchResp, err := client.Do(req)
	if err != nil {
		t.Fatalf("PATCH after cancel: %v", err)
	}
	patchResp.Body.Close()
	if patchResp.StatusCode == http.StatusConflict {
		t.Fatal("PATCH still busy after cancel recovered the session")
	}

	msg := postSSE(t, ts.Config.Handler, sessionID, "next turn")
	if msg.Code == http.StatusConflict {
		t.Fatalf("next message still busy: %s", msg.Body.String())
	}
}

func TestHandleCancel_ReleasesTurnGateWhenCloseBlocks(t *testing.T) {
	_, ts, sessionID := startBlockingTurn(t, 200*time.Millisecond)
	resp, body := postWithTimeout(t, ts.URL+"/api/v1/sessions/"+sessionID+"/cancel", 2*time.Second)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel status=%d body=%s", resp.StatusCode, body)
	}
	done := make(chan int, 1)
	go func() {
		r, err := http.Post(ts.URL+"/api/v1/sessions/"+sessionID+"/cancel", "application/json", nil)
		if err != nil {
			done <- 0
			return
		}
		r.Body.Close()
		done <- r.StatusCode
	}()
	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Fatalf("second cancel status=%d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second cancel blocked; turn gate was not released")
	}
}
