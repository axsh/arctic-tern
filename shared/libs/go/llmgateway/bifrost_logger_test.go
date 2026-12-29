package llmgateway

import (
	"sync"
	"testing"

	bifrostSchemas "github.com/maximhq/bifrost/core/schemas"

	"github.com/axsh/arctic-tern/shared/libs/go/logger"
)

type captureLogger struct {
	mu      sync.Mutex
	entries []captureEntry
}

type captureEntry struct {
	level  string
	msg    string
	fields []any
}

func (l *captureLogger) append(level, msg string, fields []any) {
	copied := append([]any(nil), fields...)
	l.mu.Lock()
	l.entries = append(l.entries, captureEntry{level: level, msg: msg, fields: copied})
	l.mu.Unlock()
}

func (l *captureLogger) Trace(msg string, fields ...any) { l.append("trace", msg, fields) }
func (l *captureLogger) Debug(msg string, fields ...any) { l.append("debug", msg, fields) }
func (l *captureLogger) Info(msg string, fields ...any)  { l.append("info", msg, fields) }
func (l *captureLogger) Warn(msg string, fields ...any)  { l.append("warn", msg, fields) }
func (l *captureLogger) Error(msg string, fields ...any) { l.append("error", msg, fields) }
func (l *captureLogger) WithFields(map[string]any) logger.Logger {
	return l
}
func (l *captureLogger) WithComponent(string) logger.Logger { return l }

func (l *captureLogger) snapshot() []captureEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]captureEntry, len(l.entries))
	copy(out, l.entries)
	return out
}

func (l *captureLogger) find(level, msg string) (captureEntry, bool) {
	for _, e := range l.snapshot() {
		if e.level == level && e.msg == msg {
			return e, true
		}
	}
	return captureEntry{}, false
}

func TestBifrostLoggerAdapter_MapsLevels(t *testing.T) {
	cap := &captureLogger{}
	adapter := newBifrostLoggerAdapter(cap)

	adapter.Debug("debug-msg")
	adapter.Info("info-msg")
	adapter.Warn("warn-msg")
	adapter.Error("error-msg")

	if _, ok := cap.find("debug", "debug-msg"); !ok {
		t.Error("expected Bifrost Debug to reach Tern Debug")
	}
	if _, ok := cap.find("debug", "info-msg"); !ok {
		t.Error("expected Bifrost Info to reach Tern Debug")
	}
	if _, ok := cap.find("info", "info-msg"); ok {
		t.Error("Bifrost Info must not reach Tern Info")
	}
	if _, ok := cap.find("warn", "warn-msg"); !ok {
		t.Error("expected Bifrost Warn to reach Tern Warn")
	}
	if _, ok := cap.find("error", "error-msg"); !ok {
		t.Error("expected Bifrost Error to reach Tern Error")
	}
}

func TestBifrostLoggerAdapter_FormatsArgs(t *testing.T) {
	cap := &captureLogger{}
	adapter := newBifrostLoggerAdapter(cap)

	adapter.Debug("n=%d", 3)

	if _, ok := cap.find("debug", "n=3"); !ok {
		t.Errorf("formatted message missing, entries=%v", cap.snapshot())
	}
}

func TestBifrostLoggerAdapter_FatalDoesNotExit(t *testing.T) {
	cap := &captureLogger{}
	adapter := newBifrostLoggerAdapter(cap)

	adapter.Fatal("boom")

	if _, ok := cap.find("error", "boom"); !ok {
		t.Error("expected Bifrost Fatal to reach Tern Error")
	}
}

func TestBifrostLoggerAdapter_NilLogDoesNotPanic(t *testing.T) {
	adapter := newBifrostLoggerAdapter(nil)
	adapter.Info("nil-log-info")
}

func TestBifrostLoggerAdapter_LogHTTPRequest(t *testing.T) {
	cap := &captureLogger{}
	adapter := newBifrostLoggerAdapter(cap)

	adapter.LogHTTPRequest(bifrostSchemas.LogLevelInfo, "GET /v1").
		Str("path", "/v1").
		Int("status", 200).
		Send()

	entry, ok := cap.find("debug", "GET /v1")
	if !ok {
		t.Fatalf("expected HTTP info request to reach Tern Debug, entries=%v", cap.snapshot())
	}
	gotPath := false
	gotStatus := false
	for i := 0; i+1 < len(entry.fields); i += 2 {
		key, _ := entry.fields[i].(string)
		switch key {
		case "path":
			if entry.fields[i+1] == "/v1" {
				gotPath = true
			}
		case "status":
			if entry.fields[i+1] == 200 {
				gotStatus = true
			}
		}
	}
	if !gotPath || !gotStatus {
		t.Errorf("HTTP fields missing: %v", entry.fields)
	}
}

func TestBifrostLoggerAdapter_SetLevelAndSetOutputTypeAreNoop(t *testing.T) {
	cap := &captureLogger{}
	adapter := newBifrostLoggerAdapter(cap)

	adapter.SetLevel(bifrostSchemas.LogLevelError)
	adapter.SetOutputType(bifrostSchemas.LoggerOutputTypeJSON)
	adapter.Debug("still-forwarded")

	if _, ok := cap.find("debug", "still-forwarded"); !ok {
		t.Error("SetLevel/SetOutputType must not drop later records")
	}
}
