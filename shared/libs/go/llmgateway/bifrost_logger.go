package llmgateway

import (
	"fmt"
	"strings"

	bifrostSchemas "github.com/maximhq/bifrost/core/schemas"

	"github.com/axsh/arctic-tern/shared/libs/go/logger"
)

// bifrostLoggerAdapter forwards Bifrost SDK logs to Tern's logger.Logger.
type bifrostLoggerAdapter struct {
	log logger.Logger
}

func newBifrostLoggerAdapter(log logger.Logger) bifrostSchemas.Logger {
	if log == nil {
		log = logger.NewDefault(logger.LevelInfo)
	}
	return &bifrostLoggerAdapter{log: log.WithComponent("bifrost")}
}

func formatBifrostMessage(msg string, args []any) (out string) {
	if len(args) == 0 {
		return msg
	}
	defer func() {
		if recover() != nil {
			out = strings.TrimSpace(msg + " " + fmt.Sprint(args...))
		}
	}()
	if strings.Contains(msg, "%") {
		return fmt.Sprintf(msg, args...)
	}
	return strings.TrimSpace(msg + " " + fmt.Sprint(args...))
}

func (a *bifrostLoggerAdapter) Debug(msg string, args ...any) {
	a.log.Debug(formatBifrostMessage(msg, args))
}

func (a *bifrostLoggerAdapter) Info(msg string, args ...any) {
	a.log.Debug(formatBifrostMessage(msg, args))
}

func (a *bifrostLoggerAdapter) Warn(msg string, args ...any) {
	a.log.Warn(formatBifrostMessage(msg, args))
}

func (a *bifrostLoggerAdapter) Error(msg string, args ...any) {
	a.log.Error(formatBifrostMessage(msg, args))
}

func (a *bifrostLoggerAdapter) Fatal(msg string, args ...any) {
	a.log.Error(formatBifrostMessage(msg, args))
}

func (a *bifrostLoggerAdapter) SetLevel(bifrostSchemas.LogLevel) {}

func (a *bifrostLoggerAdapter) SetOutputType(bifrostSchemas.LoggerOutputType) {}

func (a *bifrostLoggerAdapter) LogHTTPRequest(level bifrostSchemas.LogLevel, msg string) bifrostSchemas.LogEventBuilder {
	return &bifrostLogEvent{adapter: a, level: level, msg: msg}
}

type bifrostLogEvent struct {
	adapter *bifrostLoggerAdapter
	level   bifrostSchemas.LogLevel
	msg     string
	fields  []any
}

func (e *bifrostLogEvent) Str(key, val string) bifrostSchemas.LogEventBuilder {
	e.fields = append(e.fields, key, val)
	return e
}

func (e *bifrostLogEvent) Int(key string, val int) bifrostSchemas.LogEventBuilder {
	e.fields = append(e.fields, key, val)
	return e
}

func (e *bifrostLogEvent) Int64(key string, val int64) bifrostSchemas.LogEventBuilder {
	e.fields = append(e.fields, key, val)
	return e
}

func (e *bifrostLogEvent) Send() {
	switch e.level {
	case bifrostSchemas.LogLevelWarn:
		e.adapter.log.Warn(e.msg, e.fields...)
	case bifrostSchemas.LogLevelError:
		e.adapter.log.Error(e.msg, e.fields...)
	default:
		e.adapter.log.Debug(e.msg, e.fields...)
	}
}

var _ bifrostSchemas.Logger = (*bifrostLoggerAdapter)(nil)
var _ bifrostSchemas.LogEventBuilder = (*bifrostLogEvent)(nil)
