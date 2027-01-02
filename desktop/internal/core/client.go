package core

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync/atomic"
	"time"
)

// Client sends commands to the Rust kernel. The zero value is ready to use and a Client is safe
// for concurrent use. IDs are process-wide because Core's cancellation registry is shared by
// all clients, including independent Client instances. See #1803.
type Client struct{}

var nextCoreOperation atomic.Uint64

// NewClient returns a Client.
func NewClient() *Client {
	return &Client{}
}

// Version returns the kernel's C ABI version string, for diagnostics.
func (c *Client) Version() string {
	return coreVersion()
}

// requestEnvelope is the request the kernel decodes (CoreRequest in the Rust protocol).
type requestEnvelope struct {
	OperationID string `json:"operationId"`
	Command     string `json:"command"`
	Payload     any    `json:"payload"`
	// GitExecution is the request's Git policy, nil for Core's defaults.
	GitExecution *gitExecution `json:"gitExecution,omitempty"`
	// Origin is the user action the request belongs to, nil for none (see Origin).
	Origin *requestOrigin `json:"origin,omitempty"`
	// RemoteWorkspace is the host folder the request's workspace paths stand for, nil for a
	// local request (WithRemoteWorkspace).
	RemoteWorkspace *remoteWorkspace `json:"remoteWorkspace,omitempty"`
}

// gitExecution is the part of a request's Git policy the client sets (GitExecutionOptions in
// the Rust protocol); fields left empty keep Core's defaults.
type gitExecution struct {
	// ConsoleQueries are the query categories (GitQueryReferences and the rest) whose internal
	// read-only queries Core reports to the console, as it reports the commands the user
	// started. Empty reports none, as IntelliJ IDEA's console does.
	ConsoleQueries []GitQueryCategory `json:"consoleQueries,omitempty"`
	// QueryCategory names what the request reads when its command alone does not tell, such
	// as a reload after an operation; empty leaves it to the command.
	QueryCategory GitQueryCategory `json:"queryCategory,omitempty"`
	// Source is the request's provenance: "background" for an automatic refresh, whose
	// queries Core keeps silent unless QueryCategory names them; empty for unknown.
	Source string `json:"source,omitempty"`
	// ProjectCodeAllowed is false for a request of a workspace the user has not trusted
	// (WithProjectCodeAllowed): Core starts no Git process for it and answers
	// CodeGitUntrustedWorkspace. Nil keeps Core's default, which allows Git.
	ProjectCodeAllowed *bool `json:"projectCodeAllowed,omitempty"`
	// Interactive lets the Git processes the user sees ask for credentials through Lithe
	// (WithGitAuthentication). Core then requires the request to observe execution events,
	// which carry the questions.
	Interactive bool `json:"interactive,omitempty"`
	// Executable overrides the local Git binary Core runs when non-empty (WithGitExecutable).
	// Empty uses Git from the host PATH.
	Executable string `json:"executable,omitempty"`
}

// responseEnvelope is the response the kernel encodes (CoreResponse in the Rust protocol).
type responseEnvelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *wireError      `json:"error"`
}

// wireError is the failure object of a response (CoreError in the Rust protocol).
type wireError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	Details string    `json:"details"`
}

// Execute runs one kernel command and blocks until it answers.
//
// payload is encoded as the command's JSON payload; nil sends an empty object. When result is
// not nil, the command's data is decoded into it. Failures are returned as *Error, except:
//
//   - A context that is already done makes Execute return ctx.Err() without calling the kernel.
//   - If ctx is done while the kernel runs, the kernel is asked to cancel the request. When the
//     kernel then answers with the cancelled or timed_out code, Execute returns ctx.Err() so the
//     caller can compare with context.Canceled or context.DeadlineExceeded. Cancellation is
//     cooperative: a request that completes before it observes the cancellation returns its
//     result normally.
//
// Execute blocks the calling goroutine; see the package documentation for which callers must
// use a background goroutine.
func (c *Client) Execute(ctx context.Context, command string, payload, result any) error {
	_, err := c.execute(ctx, command, payload, result, nil)
	return err
}

// ExecuteWithEvents runs one request with Core's synchronous event observer.
// The observer runs on the request's goroutine, may retain its copied JSON, and
// must return promptly; it must not wait for a UI thread. Run the request off
// the UI thread. Core completes all callbacks before the request returns.
//
// observationErr and requestErr are independent: an observer panic or an
// oversized event invalidates observation, but the operation may have succeeded
// or changed state. Callers must inspect requestErr and refresh actual state,
// not automatically repeat a request after an observation failure. A nil
// observer is equivalent to Execute.
func (c *Client) ExecuteWithEvents(ctx context.Context, command string, payload, result any, observer func(json.RawMessage)) (observationErr error, requestErr error) {
	return c.execute(ctx, command, payload, result, observer)
}

func (c *Client) execute(ctx context.Context, command string, payload, result any, observer func(json.RawMessage)) (error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if payload == nil {
		payload = struct{}{}
	}
	remote, binding, session, err := remoteWorkspaceRequest(ctx, command)
	if err != nil {
		return nil, err
	}
	operationID := fmt.Sprintf("desktop-%d", nextCoreOperation.Add(1))
	execution := gitExecutionOf(ctx, command)
	request, err := json.Marshal(requestEnvelope{
		OperationID:     operationID,
		Command:         command,
		Payload:         payload,
		GitExecution:    execution,
		Origin:          requestOriginOf(ctx),
		RemoteWorkspace: remote,
	})
	if err != nil {
		return nil, &Error{
			Command: command,
			Code:    CodeInvalidRequest,
			Message: "request could not be encoded",
			Details: err.Error(),
		}
	}
	// Encoding may itself take time or call user-provided marshalers. Do not
	// start a kernel operation that was already cancelled during encoding.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A Git request of a context with a console is observed so its commands are recorded.
	observer = gitConsoleObserver(ctx, command, request, observer)
	if execution != nil && execution.Interactive {
		// The questions of an interactive request arrive as its events, and Core refuses one
		// that observes none. Closing returned tells each open question that no answer reaches
		// its request any more.
		returned := make(chan struct{})
		defer close(returned)
		observer = gitAuthenticationObserver(gitAuthenticationOf(ctx, command), returned, observer)
	}
	if observer == nil {
		err = decodeResponse(ctx, command, call(ctx, operationID, request), result)
		remoteWorkspaceAnswered(binding, session, err)
		return nil, err
	}
	stop := watchCancellation(ctx, operationID)
	defer stop()
	response, observationErr := executeJSONWithEvents(request, observer)
	err = decodeResponse(ctx, command, response, result)
	remoteWorkspaceAnswered(binding, session, err)
	return observationErr, err
}

// call sends one encoded request while a watcher forwards cancellation of ctx to the kernel.
func call(ctx context.Context, operationID string, request []byte) []byte {
	stop := watchCancellation(ctx, operationID)
	defer stop()
	return executeJSON(request)
}

// watchCancellation cancels the kernel operation operationID when ctx is done. The returned
// stop function ends the watch and must be called exactly once; it returns after the watcher
// goroutine has exited. A context that can never be done (ctx.Done() is nil) needs no watcher,
// so no goroutine is started for it.
func watchCancellation(ctx context.Context, operationID string) (stop func()) {
	done := ctx.Done()
	if done == nil {
		return func() {}
	}
	release := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-done:
			// The context can end after the last check but before Core has
			// registered this request. Retry only that unsuccessful lookup
			// until registration or request completion; IDs are process-wide
			// so a retry cannot cancel another Client's request. See #1804.
			ticker := time.NewTicker(5 * time.Millisecond)
			defer ticker.Stop()
			cancelUntilRegistered(release, ticker.C, func() bool { return cancelOperation(operationID) })
		case <-release:
		}
	}()
	return func() {
		close(release)
		<-exited
	}
}

// cancelUntilRegistered retries a cancellation that arrived before Core
// registered the request. A successful lookup or completion stops retries.
func cancelUntilRegistered(release <-chan struct{}, retry <-chan time.Time, cancel func() bool) {
	if cancel() {
		return
	}
	for {
		select {
		case <-release:
			return
		case <-retry:
			if cancel() {
				return
			}
		}
	}
}

// decodeSuccess decodes a successful reply into result in one pass. The envelope decoder copies
// the data out of the reply and reads it twice. It reports false, and leaves result as it was,
// for anything but data that decodes into a result without a value of its own: the envelope
// decoder answers those, so there is one place that describes what is wrong with a reply.
func decodeSuccess(response []byte, result any) bool {
	out := reflect.ValueOf(result)
	if out.Kind() != reflect.Pointer || out.IsNil() || !out.Elem().IsZero() {
		return false
	}
	// A pointer that stays nil tells data that is missing or null.
	data := reflect.New(out.Type())
	reply := struct {
		OK    bool       `json:"ok"`
		Data  any        `json:"data"`
		Error *wireError `json:"error"`
	}{Data: data.Interface()}
	if err := json.Unmarshal(response, &reply); err != nil || !reply.OK || data.Elem().IsNil() {
		return false
	}
	out.Elem().Set(data.Elem().Elem())
	return true
}

// decodeResponse turns the kernel's response into the result of a call. ctx is only consulted
// to translate a cancellation the kernel reports into the context's own error.
func decodeResponse(ctx context.Context, command string, response []byte, result any) error {
	if decodeSuccess(response, result) {
		return nil
	}
	return decodeEnvelope(ctx, command, response, result)
}

// decodeEnvelope decodes the envelope of a reply first and its data after that.
func decodeEnvelope(ctx context.Context, command string, response []byte, result any) error {
	if len(response) == 0 {
		return newParseError(command, "core returned no response", "")
	}
	var envelope responseEnvelope
	if err := json.Unmarshal(response, &envelope); err != nil {
		return newParseError(command, "core response is not a valid envelope", err.Error())
	}
	if !envelope.OK {
		if envelope.Error == nil {
			return newParseError(command, "core reported a failure without an error", "")
		}
		failure := &Error{
			Command: command,
			Code:    envelope.Error.Code,
			Message: envelope.Error.Message,
			Details: envelope.Error.Details,
		}
		if failure.Code == CodeCancelled || failure.Code == CodeTimedOut {
			if cause := ctx.Err(); cause != nil {
				return cause
			}
		}
		return failure
	}
	if result == nil {
		return nil
	}
	if len(envelope.Data) == 0 {
		return newParseError(command, "core reported success without data", "")
	}
	if err := json.Unmarshal(envelope.Data, result); err != nil {
		return newParseError(command, "core response data does not match the expected shape", err.Error())
	}
	return nil
}

// nonNil returns s, or an empty non-nil slice when s is nil, so that a slice encodes as a JSON
// array instead of null. The kernel rejects null for its list fields.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
