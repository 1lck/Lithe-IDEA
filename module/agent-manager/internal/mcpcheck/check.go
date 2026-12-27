// Package mcpcheck checks an MCP server the way an agent connects to it: it starts or reaches the
// server, initializes a session and lists the tools.
package mcpcheck

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Server is the server to check: Command and what follows for one that is started, URL and what
// follows for one that is reached.
type Server struct {
	Command     string
	Args        []string
	Directory   string
	Environment map[string]string

	URL string
	// EventStream says the server speaks the older transport, whose answers come on one stream.
	EventStream bool
	Headers     map[string]string
}

// Budgets are how long a server may take until its session is open, and to list its tools.
type Budgets struct{ Startup, Call time.Duration }

// Report is what a check found. The library adds what it knows of the server.
type Report struct {
	agents.ServerCheck
	// Stderr is the end of the standard error of a started server, StderrCut whether there was more.
	Stderr    []byte
	StderrCut bool
}

// The steps of a check.
const (
	stepStart      = "start"
	stepConnect    = "connect"
	stepEndpoint   = "endpoint"
	stepInitialize = "initialize"
	stepToolsList  = "toolsList"
)

// The reasons of agents.ServerCheckStartFailed and agents.ServerCheckUnsupported.
const (
	reasonNotFound         = "notFound"
	reasonRefused          = "refused"
	reasonRemoteAddress    = "remoteAddress"
	reasonSecureConnection = "secureConnection"
)

// Why an exchange with a server stopped, besides the end of its context.
var (
	errEnded       = errors.New("the server ended")
	errUnreachable = errors.New("the server is not reachable")
	errInvalid     = errors.New("the server sent something that is not MCP")
)

// statusError is an HTTP status that is not a success.
type statusError int

func (statusError) Error() string { return "the server refused the request" }

// Check checks a server. started is told the process of one it starts.
func Check(ctx context.Context, server Server, budgets Budgets, started func(pid int)) Report {
	begun := time.Now()
	report := Report{ServerCheck: agents.ServerCheck{Result: agents.ServerCheckOK, Tools: []agents.ServerTool{}}}
	if server.URL == "" {
		report.checkProcess(ctx, server, budgets, started)
	} else {
		report.checkWeb(ctx, server, budgets)
	}
	report.DurationMs = uint64(time.Since(begun).Milliseconds())
	return report
}

func (r *Report) fail(result, step, reason string) {
	r.Result, r.Step, r.Reason = result, step, reason
}

// stopped records why the server did not get past step.
func (r *Report) stopped(step string, err error) {
	var status statusError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		r.fail(agents.ServerCheckTimedOut, step, "")
	case errors.Is(err, errEnded):
		r.fail(agents.ServerCheckExited, step, "")
	case errors.Is(err, errUnreachable):
		r.fail(agents.ServerCheckUnreachable, step, "")
	case errors.As(err, &status):
		r.fail(agents.ServerCheckProtocolError, step, "")
		if step == stepConnect || step == stepInitialize {
			r.Result = agents.ServerCheckHandshakeFailed
		}
		code := int(status)
		r.HTTPStatus = &code
	default:
		r.fail(agents.ServerCheckProtocolError, step, "")
	}
}

// oneLine is text on one line with at most limit characters.
func oneLine(text string, limit int) string {
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return strings.TrimRightFunc(string([]rune(text)[:limit-1]), unicode.IsSpace) + "…"
}

// firstOf is the first text that is not blank.
func firstOf(texts ...string) string {
	for i := range texts {
		texts[i] = strings.TrimSpace(texts[i])
	}
	return cmp.Or(texts...)
}
