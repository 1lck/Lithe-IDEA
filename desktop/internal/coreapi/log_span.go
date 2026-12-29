package coreapi

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"time"
)

const (
	// bufferedLogLimit caps startup records kept before the log store opens.
	bufferedLogLimit = 32
	// logPathLimit matches Core FieldType::Path's 4096-byte catalog bound.
	logPathLimit = 4096

	// EventRunProcessExecution and its outcome tokens are shared by workbench and
	// pluginservice when reporting run.process.execution spans.
	EventRunProcessExecution = "run.process.execution"
	RunOutcomeExited         = "exited"
	RunOutcomeNonZeroExit    = "non_zero_exit"
	RunOutcomeCancelled      = "cancelled"
	RunOutcomeStartFailed    = "start_failed"
	RunOutcomeTimedOut       = "timed_out"
	RunOutcomeFailed         = "failed"
)

// LogEmitter receives structured catalog events emitted by desktop packages.
// *logstore.Store and workbench.LogSink implement it.
type LogEmitter interface {
	Emit(level LogLevel, event, op string, fields map[string]any)
}

// LogSpan tracks a single catalog span operation from .started through its first terminal
// event (.finished or .failed), recording monotonic duration_ms and propagating the
// caller's operation id.
type LogSpan struct {
	emitter       LogEmitter
	event         string
	op            string
	finishedLevel LogLevel
	failedLevel   LogLevel
	baseFields    map[string]any
	startedAt     time.Time
	since         func(time.Time) time.Duration

	mu   sync.Mutex
	done bool
}

// StartLogSpan emits <event>.started at DEBUG under ctx's operation and returns a span whose
// first Finish or Fail emits the matching terminal event with duration_ms.
func StartLogSpan(ctx context.Context, emitter LogEmitter, event string, finishedLevel, failedLevel LogLevel, fields map[string]any) *LogSpan {
	if ctx == nil {
		ctx = context.Background()
	}
	op := OriginOf(ctx).Operation
	base := maps.Clone(fields)
	span := &LogSpan{
		emitter:       emitter,
		event:         event,
		op:            op,
		finishedLevel: finishedLevel,
		failedLevel:   failedLevel,
		baseFields:    base,
		startedAt:     time.Now(),
		since:         time.Since,
	}
	if emitter != nil {
		emitter.Emit(LevelDebug, event+".started", op, maps.Clone(base))
	}
	return span
}

// Finish emits <event>.finished once with base fields, extra fields, and monotonic
// duration_ms. Subsequent Finish or Fail calls are ignored.
func (s *LogSpan) Finish(fields map[string]any) {
	if s == nil || s.emitter == nil {
		return
	}
	duration, ok := s.complete()
	if !ok {
		return
	}
	merged := cloneOrNewFields(s.baseFields)
	maps.Copy(merged, fields)
	merged["duration_ms"] = duration
	s.emitter.Emit(s.finishedLevel, s.event+".finished", s.op, merged)
}

// Fail emits <event>.failed once with base fields, extra fields, LogErrorFields(err), and
// monotonic duration_ms. Subsequent Finish or Fail calls are ignored.
func (s *LogSpan) Fail(err error, fields map[string]any) {
	if s == nil || s.emitter == nil {
		return
	}
	duration, ok := s.complete()
	if !ok {
		return
	}
	if err == nil {
		err = errors.New("unknown failure")
	}
	merged := cloneOrNewFields(s.baseFields)
	maps.Copy(merged, fields)
	maps.Copy(merged, LogErrorFields(err))
	merged["duration_ms"] = duration
	s.emitter.Emit(s.failedLevel, s.event+".failed", s.op, merged)
}

func (s *LogSpan) complete() (uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return 0, false
	}
	s.done = true
	since := s.since
	if since == nil {
		since = time.Since
	}
	elapsed := since(s.startedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	return uint64(elapsed / time.Millisecond), true
}

func cloneOrNewFields(fields map[string]any) map[string]any {
	if len(fields) == 0 {
		return map[string]any{}
	}
	return maps.Clone(fields)
}

// LogTokenField normalizes value into a catalog Token field (<=64 bytes, ASCII alphanumeric
// and ._:/-$). When value reduces to nothing, it normalizes fallback before falling back to
// "unknown".
func LogTokenField(value, fallback string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed != "" {
		if token := LogToken(trimmed); token != "unknown" || strings.EqualFold(trimmed, "unknown") {
			return token
		}
	}
	if fbTrimmed := strings.TrimSpace(fallback); fbTrimmed != "" {
		if token := LogToken(fbTrimmed); token != "unknown" || strings.EqualFold(fbTrimmed, "unknown") {
			return token
		}
	}
	return "unknown"
}

// LogPathField prepares a path for a catalog Path field: control characters become spaces,
// the value is cut to 4096 bytes, and empty paths become "unknown". Core redacts user paths
// before persistence.
func LogPathField(path string) string {
	cleaned := cutText(strings.Map(visible, path), logPathLimit)
	if strings.TrimSpace(cleaned) == "" {
		return "unknown"
	}
	return cleaned
}

type bufferedLogRecord struct {
	level  LogLevel
	event  string
	op     string
	fields map[string]any
}

// BufferedLogEmitter buffers startup events emitted before logstore.Open finishes, then
// replays them in FIFO order to the attached emitter (or drops them if Attach(nil) is called).
type BufferedLogEmitter struct {
	mu       sync.Mutex
	attached bool
	target   LogEmitter
	pending  []bufferedLogRecord
}

// Emit queues a cloned record until Attach is called, or forwards directly afterwards.
func (b *BufferedLogEmitter) Emit(level LogLevel, event, op string, fields map[string]any) {
	if b == nil {
		return
	}
	cloned := maps.Clone(fields)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.attached {
		if b.target != nil {
			b.target.Emit(level, event, op, cloned)
		}
		return
	}
	if len(b.pending) < bufferedLogLimit {
		b.pending = append(b.pending, bufferedLogRecord{
			level:  level,
			event:  event,
			op:     op,
			fields: cloned,
		})
	}
}

// Attach sets the final emitter, replays any buffered startup records in order, and drops
// the buffer. Passing nil discards buffered records and turns subsequent emits into no-ops.
func (b *BufferedLogEmitter) Attach(target LogEmitter) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.attached {
		return
	}
	b.attached = true
	if target == LogEmitter(b) {
		target = nil
	}
	b.target = target
	pending := b.pending
	b.pending = nil
	if target == nil {
		return
	}
	for _, rec := range pending {
		target.Emit(rec.level, rec.event, rec.op, rec.fields)
	}
}
