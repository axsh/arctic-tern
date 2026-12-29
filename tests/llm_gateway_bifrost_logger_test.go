package llm_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/axsh/arctic-tern/server"
)

func TestLLMGateway_BifrostLoggerKeepsLogsOffStdout(t *testing.T) {
	log := &captureLogger{}
	stdout := captureProcessStdout(t, func() {
		startAndStopGatewayWithLogger(t, log)
	})

	if strings.Contains(stdout, `"message":"closing all request channels..."`) ||
		strings.Contains(stdout, `"message":"all request channels closed"`) ||
		strings.Contains(stdout, "closing all request channels...") ||
		strings.Contains(stdout, "all request channels closed") {
		t.Fatalf("Bifrost shutdown logs leaked to stdout: %s", stdout)
	}

	if _, ok := log.find("info", "shutting down tern server"); !ok {
		if _, ok := log.find("info", "tern server stopped"); !ok {
			t.Fatal("expected Tern shutdown logs to reach the custom logger")
		}
	}

	forwarded := false
	log.mu.Lock()
	entries := append([]captureLogEntry(nil), log.entries...)
	log.mu.Unlock()
	for _, e := range entries {
		if strings.Contains(e.msg, "closing all request channels") ||
			strings.Contains(e.msg, "all request channels closed") {
			forwarded = true
			if e.level != "debug" {
				t.Errorf("Bifrost shutdown message %q reached level %q, want debug", e.msg, e.level)
			}
		}
	}
	if !forwarded {
		t.Fatal("expected Bifrost shutdown messages to be forwarded to the custom logger")
	}
}

func startAndStopGatewayWithLogger(t *testing.T, log *captureLogger) {
	t.Helper()

	modelProfilesSrc, err := filepath.Abs(filepath.Join("testdata", "model_profiles.yaml"))
	if err != nil {
		t.Fatalf("model_profiles path: %v", err)
	}

	gwPort := freePort(t)
	wsPort := freePort(t)
	asPort := freePort(t)

	tmpDir := t.TempDir()
	tmpConfig := filepath.Join(tmpDir, "config.yaml")
	configContent := fmt.Sprintf(`llm_gateway:
  port: %d
  model_profiles_path: "%s"
log:
  level: "debug"
vault:
  backends: [keyring]
websocket:
  port: %d
agent_service:
  port: %d
  disable_sandbox: true
`, gwPort, filepath.ToSlash(modelProfilesSrc), wsPort, asPort)
	if err := os.WriteFile(tmpConfig, []byte(configContent), 0644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	srv, err := server.New(server.WithConfigPath(tmpConfig), server.WithLogger(log))
	if err != nil {
		t.Fatalf("server.New failed: %v", err)
	}
	if err := srv.Launch(context.Background()); err != nil {
		t.Fatalf("Launch failed: %v", err)
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
}

func captureProcessStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	old := os.Stdout
	os.Stdout = w

	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()

	fn()
	_ = w.Close()
	os.Stdout = old
	out := <-done
	_ = r.Close()
	return out
}
