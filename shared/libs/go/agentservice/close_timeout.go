package agentservice

import (
	"time"

	"github.com/axsh/arctic-tern/shared/libs/go/codingagent"
)

// closeAgentSession closes sess without letting a stuck Close pin the caller.
// After the timeout the caller continues; a late Close must not restore registry state.
func (s *Server) closeAgentSession(sessionID string, sess codingagent.Session) {
	if sess == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_ = sess.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(s.closeTimeout()):
		if s.logger != nil {
			s.logger.Warn("agent session close timed out",
				"session_id", sessionID,
				"timeout", s.closeTimeout().String())
		}
	}
}
