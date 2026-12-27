package coreapi

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
)

// LogLevel is the severity of a log record, in the kernel's canonical disk spelling.
type LogLevel string

// The four severities, from least to most severe.
const (
	LevelDebug LogLevel = "DEBUG"
	LevelInfo  LogLevel = "INFO"
	LevelWarn  LogLevel = "WARN"
	LevelError LogLevel = "ERROR"
)

// LogLevels lists every severity, from most to least severe, the order the log window shows
// its level toggles in.
var LogLevels = []LogLevel{LevelError, LevelWarn, LevelInfo, LevelDebug}

// LogError is a structured logging failure. Code is the stable logging v2 code; Reason is a
// safe explanation that never echoes the rejected input.
type LogError struct {
	Code   int    `json:"code"`
	Reason string `json:"reason"`
}

func (e *LogError) Error() string {
	return fmt.Sprintf("log error %d: %s", e.Code, e.Reason)
}

// LogErrorFields encodes an error the way the event catalog asks for an error field: a bounded
// message without control characters, a code and the domain the code belongs to. The message
// is still redacted by the kernel before it reaches the disk.
func LogErrorFields(err error) map[string]any {
	message := cutText(strings.Map(visible, err.Error()), logTextLimit)
	code, domain := any("unknown"), "go"
	var logErr *LogError
	var coreErr *Error
	var errno syscall.Errno
	switch {
	case errors.As(err, &logErr):
		code, domain = logErr.Code, "lithe.logging"
	case errors.As(err, &coreErr):
		code, domain = string(coreErr.Code), "lithe.core"
	case errors.As(err, &errno):
		code, domain = int(errno), "posix"
	}
	return map[string]any{"error": message, "error_code": code, "error_domain": domain}
}
