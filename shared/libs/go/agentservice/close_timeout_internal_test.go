package agentservice

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/axsh/arctic-tern/shared/libs/go/codingagent"
)

type blockingCloseProbe struct {
	block  chan struct{}
	closed atomic.Bool
}

func (c *blockingCloseProbe) Send(context.Context, string) (<-chan codingagent.StreamEvent, error) {
	return nil, nil
}
func (c *blockingCloseProbe) ID() string { return "blocking-probe" }
func (c *blockingCloseProbe) Close() error {
	c.closed.Store(true)
	<-c.block
	return nil
}

func TestStopExecOnDrainTimeout_UnregistersWhenCloseBlocks(t *testing.T) {
	s := New(WithSessionCloseTimeout(200 * time.Millisecond))
	probe := &blockingCloseProbe{block: make(chan struct{})}
	t.Cleanup(func() { close(probe.block) })
	exec := &activeExecution{sessionID: "s1", agentSess: probe}
	if err := s.execRegistry.Register("s1", exec); err != nil {
		t.Fatal(err)
	}
	done := make(chan streamTerminal, 1)
	go func() { done <- s.stopExecOnDrainTimeout("s1", exec) }()
	select {
	case term := <-done:
		if term.content != drainTimeoutTerminalContent {
			t.Fatalf("content = %q, want drain timeout", term.content)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("drain timeout stop did not return while Close was blocked")
	}
	if !probe.closed.Load() {
		t.Fatal("Close was not entered")
	}
	if _, ok := s.execRegistry.Get("s1"); ok {
		t.Fatal("execution remained registered after drain timeout")
	}
}
