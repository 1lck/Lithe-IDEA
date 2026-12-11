package workbench

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

const (
	eventRunProcessExecution = "run.process.execution"
	runOutcomeExited         = "exited"
	runOutcomeNonZeroExit    = "non_zero_exit"
	runOutcomeCancelled      = "cancelled"
	runOutcomeStartFailed    = "start_failed"
	runOutcomeTimedOut       = "timed_out"
	runOutcomeFailed         = "failed"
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

func runCancelled(ctx context.Context, op *buildOperation, err error) bool {
	return op.isStopped() || errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled)
}

type runProcessSpan struct {
	span *core.LogSpan
}

func startRunProcessSpan(ctx context.Context, emitter core.LogEmitter, executable string) *runProcessSpan {
	return &runProcessSpan{
		span: core.StartLogSpan(ctx, emitter, eventRunProcessExecution, core.LevelInfo, core.LevelError, map[string]any{
			"executable": core.LogPathField(executable),
		}),
	}
}

func (s *runProcessSpan) finishStartError(ctx context.Context, op *buildOperation, err, logErr error) {
	if s == nil || s.span == nil {
		return
	}
	if runCancelled(ctx, op, err) {
		s.span.Finish(map[string]any{"outcome": runOutcomeCancelled})
		return
	}
	if logErr == nil {
		logErr = err
	}
	s.span.Fail(logErr, map[string]any{"outcome": runOutcomeStartFailed})
}

func (s *runProcessSpan) finishExit(ctx context.Context, op *buildOperation, err, logErr error) {
	if s == nil || s.span == nil {
		return
	}
	if runCancelled(ctx, op, err) {
		s.span.Finish(map[string]any{"outcome": runOutcomeCancelled})
		return
	}
	if err == nil {
		s.span.Finish(map[string]any{"outcome": runOutcomeExited, "exit_code": 0})
		return
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		cause := err
		if ctx.Err() != nil && !errors.Is(err, context.DeadlineExceeded) {
			cause = ctx.Err()
		}
		if logErr != nil && errors.Is(logErr, context.DeadlineExceeded) {
			cause = logErr
		}
		s.span.Fail(cause, map[string]any{"outcome": runOutcomeTimedOut})
		return
	}
	if logErr == nil {
		logErr = err
	}
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) && exit.ExitCode() > 0 {
		s.span.Fail(logErr, map[string]any{"outcome": runOutcomeNonZeroExit, "exit_code": exit.ExitCode()})
		return
	}
	s.span.Fail(logErr, map[string]any{"outcome": runOutcomeFailed})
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
