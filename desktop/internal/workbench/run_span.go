package workbench

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// isStopped reports whether stop() has been requested on op. Selecting on the closed
// channel is safe from background goroutines without touching window-thread state.
func (o *buildOperation) isStopped() bool {
	if o == nil || o.stopped == nil {
		return false
	}
	select {
	case <-o.stopped:
		return true
	default:
		return false
	}
}

func runExplicitCancel(ctx context.Context, op *buildOperation) bool {
	return op.isStopped() || (ctx != nil && errors.Is(ctx.Err(), context.Canceled))
}

func runTimedOut(ctx context.Context, err error) bool {
	return (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) || errors.Is(err, context.DeadlineExceeded)
}

func runTimeoutCause(ctx context.Context, err, logErr error) error {
	switch {
	case errors.Is(logErr, context.DeadlineExceeded):
		return logErr
	case errors.Is(err, context.DeadlineExceeded):
		return err
	case ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		return ctx.Err()
	case logErr != nil && !errors.Is(logErr, context.Canceled):
		return logErr
	case err != nil && !errors.Is(err, context.Canceled):
		return err
	default:
		return context.DeadlineExceeded
	}
}

type runProcessSpan struct {
	span *core.LogSpan
}

func startRunProcessSpan(ctx context.Context, emitter core.LogEmitter, executable string) *runProcessSpan {
	return &runProcessSpan{
		span: core.StartLogSpan(ctx, emitter, core.EventRunProcessExecution, core.LevelInfo, core.LevelError, map[string]any{
			"executable": core.LogPathField(executable),
		}),
	}
}

func (s *runProcessSpan) finishStartError(ctx context.Context, op *buildOperation, err, logErr error) {
	if s == nil || s.span == nil {
		return
	}
	// Check explicit stop/context cancellation before deadline expiry, and deadline expiry
	// before a downstream context.Canceled produced when an AfterFunc aborts a remote launch.
	if runExplicitCancel(ctx, op) {
		s.span.Finish(map[string]any{"outcome": core.RunOutcomeCancelled})
		return
	}
	if runTimedOut(ctx, err) {
		s.span.Fail(runTimeoutCause(ctx, err, logErr), map[string]any{"outcome": core.RunOutcomeTimedOut})
		return
	}
	if errors.Is(err, context.Canceled) {
		s.span.Finish(map[string]any{"outcome": core.RunOutcomeCancelled})
		return
	}
	if logErr == nil {
		logErr = err
	}
	s.span.Fail(logErr, map[string]any{"outcome": core.RunOutcomeStartFailed})
}

func (s *runProcessSpan) finishExit(ctx context.Context, op *buildOperation, err, logErr error) {
	if s == nil || s.span == nil {
		return
	}
	if runExplicitCancel(ctx, op) {
		s.span.Finish(map[string]any{"outcome": core.RunOutcomeCancelled})
		return
	}
	if runTimedOut(ctx, err) {
		s.span.Fail(runTimeoutCause(ctx, err, logErr), map[string]any{"outcome": core.RunOutcomeTimedOut})
		return
	}
	if errors.Is(err, context.Canceled) {
		s.span.Finish(map[string]any{"outcome": core.RunOutcomeCancelled})
		return
	}
	if err == nil {
		s.span.Finish(map[string]any{"outcome": core.RunOutcomeExited, "exit_code": 0})
		return
	}
	if logErr == nil {
		logErr = err
	}
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) && exit.ExitCode() > 0 {
		s.span.Fail(logErr, map[string]any{"outcome": core.RunOutcomeNonZeroExit, "exit_code": exit.ExitCode()})
		return
	}
	s.span.Fail(logErr, map[string]any{"outcome": core.RunOutcomeFailed})
}

func remoteSpanError(err error) error {
	if err == nil {
		return nil
	}
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) {
		return err
	}
	return remoteLogError(err)
}
