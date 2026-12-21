package claudecode

import (
	"os/exec"
	"runtime"
	"testing"
	"time"
)

func startShortLivedPM(t *testing.T) *ProcessManager {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "exit", "0")
	} else {
		cmd = exec.Command("true")
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start short-lived process: %v", err)
	}
	pm := newTestPMFromCmd(t, cmd)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cmd.ProcessState != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return pm
}

func newTestPMFromCmd(t *testing.T, cmd *exec.Cmd) *ProcessManager {
	t.Helper()
	pm := &ProcessManager{
		cmd:    cmd,
		cancel: func() {},
		logger: newTestPM(t).logger,
	}
	t.Cleanup(func() { _ = pm.Stop() })
	return pm
}

func waitForStop(t *testing.T, stop func() error, timeout time.Duration) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- stop() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Stop/Close returned error: %v", err)
		}
	case <-time.After(timeout):
		t.Fatalf("Stop/Close did not return within %s", timeout)
	}
}

func TestProcessManager_StopAfterProcessExit(t *testing.T) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "exit", "0")
	} else {
		cmd = exec.Command("true")
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	pm := &ProcessManager{
		cmd:    cmd,
		cancel: func() {},
		logger: newTestPM(t).logger,
	}
	time.Sleep(200 * time.Millisecond)
	waitForStop(t, pm.Stop, 10*time.Second)
}

func TestProcessManager_ConcurrentStop(t *testing.T) {
	pm := newTestPM(t)
	done := make(chan error, 2)
	go func() { done <- pm.Stop() }()
	go func() { done <- pm.Stop() }()
	deadline := time.After(10 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("concurrent Stop: %v", err)
			}
		case <-deadline:
			t.Fatal("concurrent Stop did not return within 10s")
		}
	}
}

func TestProcessManager_StopWhileWaitInFlight(t *testing.T) {
	pm := newTestPM(t)
	waitDone := make(chan error, 1)
	go func() {
		err, _ := pm.waitResult(0)
		waitDone <- err
	}()
	waitForStop(t, pm.Stop, 10*time.Second)
	select {
	case <-waitDone:
	case <-time.After(10 * time.Second):
		t.Fatal("in-flight Wait did not return after Stop")
	}
}

func TestClaudeSession_ConcurrentClose(t *testing.T) {
	pm := newTestPM(t)
	s := &claudeSession{id: "close-1", pm: pm}
	done := make(chan error, 2)
	go func() { done <- s.Close() }()
	go func() { done <- s.Close() }()
	deadline := time.After(10 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("concurrent Close: %v", err)
			}
		case <-deadline:
			t.Fatal("concurrent Close did not return within 10s")
		}
	}
}
