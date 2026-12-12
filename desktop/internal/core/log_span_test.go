package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedSpanEvent struct {
	level  LogLevel
	event  string
	op     string
	fields map[string]any
}

type recordingSpanEmitter struct {
	mu      sync.Mutex
	records []recordedSpanEvent
}

func (r *recordingSpanEmitter) Emit(level LogLevel, event, op string, fields map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, recordedSpanEvent{
		level:  level,
		event:  event,
		op:     op,
		fields: maps.Clone(fields),
	})
}

func (r *recordingSpanEmitter) snapshot() []recordedSpanEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedSpanEvent(nil), r.records...)
}

func encodeSpanRecordsWithKernel(t *testing.T, records []recordedSpanEvent) {
	t.Helper()
	if len(records) == 0 {
		t.Fatal("no span records emitted")
	}
	events := make([]LogEvent, len(records))
	for i, rec := range records {
		events[i] = LogEvent{
			Ts:     "2026-12-10T12:00:00.000Z",
			Level:  rec.level,
			Seq:    uint64(i + 1),
			Event:  rec.event,
			Op:     rec.op,
			Fields: rec.fields,
		}
	}
	batch, err := NewClient().EncodeLogBatch(context.Background(), LogBatch{
		Events:          events,
		ValidateCatalog: true,
	})
	if err != nil {
		t.Fatalf("EncodeLogBatch: %v", err)
	}
	if len(batch.Results) != len(events) {
		t.Fatalf("EncodeLogBatch returned %d results for %d events", len(batch.Results), len(events))
	}
	for i, res := range batch.Results {
		if res.Error != nil {
			t.Fatalf("kernel rejected %s (%s) with fields %v: %+v", records[i].event, records[i].level, records[i].fields, res.Error)
		}
	}
}

func TestLogSpanFinishEmitsStartedAndSingleFinishedWithMonotonicDuration(t *testing.T) {
	emitter := &recordingSpanEmitter{}
	baseFields := map[string]any{
		"shell":  "zsh",
		"source": "startup",
	}
	ctx := WithOrigin(context.Background(), Origin{Operation: "action-42", Trigger: "app.startup"})

	span := StartLogSpan(ctx, emitter, "app.shell.environment", LevelInfo, LevelWarn, baseFields)
	// Mutating the caller's map after StartLogSpan must not alter recorded fields.
	baseFields["shell"] = "mutated"
	baseFields["injected"] = "bad"
	span.since = func(time.Time) time.Duration { return 37 * time.Millisecond }

	span.Finish(map[string]any{"variables": 18})
	// Subsequent terminal calls must be ignored (first terminal wins).
	span.Finish(map[string]any{"variables": 99})
	span.Fail(errors.New("late failure"), nil)

	records := emitter.snapshot()
	if len(records) != 2 {
		t.Fatalf("got %d records, want 2: %+v", len(records), records)
	}
	if records[0].level != LevelDebug || records[0].event != "app.shell.environment.started" || records[0].op != "action-42" {
		t.Fatalf("started record = %+v", records[0])
	}
	if records[0].fields["shell"] != "zsh" || records[0].fields["source"] != "startup" || records[0].fields["injected"] != nil {
		t.Fatalf("started fields = %+v", records[0].fields)
	}
	if records[1].level != LevelInfo || records[1].event != "app.shell.environment.finished" || records[1].op != "action-42" {
		t.Fatalf("finished record = %+v", records[1])
	}
	if records[1].fields["duration_ms"] != uint64(37) || records[1].fields["variables"] != 18 || records[1].fields["shell"] != "zsh" {
		t.Fatalf("finished fields = %+v", records[1].fields)
	}
	encodeSpanRecordsWithKernel(t, records)
}

func TestLogSpanFailEmitsErrorFieldsAndClampsNegativeDuration(t *testing.T) {
	emitter := &recordingSpanEmitter{}
	ctx := WithOrigin(context.Background(), Origin{Operation: "action-9", Trigger: "run.start"})
	span := StartLogSpan(ctx, emitter, "run.process.execution", LevelInfo, LevelError, map[string]any{
		"executable": "/usr/bin/env",
	})
	span.since = func(time.Time) time.Duration { return -5 * time.Millisecond }

	span.Fail(&Error{Command: "run.start", Code: CodeInvalidRequest, Message: "bad launch"}, map[string]any{
		"outcome":   "non_zero_exit",
		"exit_code": 2,
	})
	span.Finish(map[string]any{"outcome": "exited", "exit_code": 0})

	records := emitter.snapshot()
	if len(records) != 2 {
		t.Fatalf("got %d records, want 2: %+v", len(records), records)
	}
	if records[1].level != LevelError || records[1].event != "run.process.execution.failed" || records[1].op != "action-9" {
		t.Fatalf("failed record = %+v", records[1])
	}
	if records[1].fields["duration_ms"] != uint64(0) ||
		records[1].fields["error"] != "lithe core: run.start: bad launch (invalid_request)" ||
		records[1].fields["error_code"] != string(CodeInvalidRequest) ||
		records[1].fields["error_domain"] != "lithe.core" ||
		records[1].fields["outcome"] != "non_zero_exit" ||
		records[1].fields["exit_code"] != 2 {
		t.Fatalf("failed fields = %+v", records[1].fields)
	}
	encodeSpanRecordsWithKernel(t, records)

	// Nil error on Fail still produces valid catalog error fields.
	nilEmitter := &recordingSpanEmitter{}
	nilSpan := StartLogSpan(context.Background(), nilEmitter, "app.shell.environment", LevelInfo, LevelWarn, map[string]any{
		"shell":  "zsh",
		"source": "manual",
	})
	nilSpan.since = func(time.Time) time.Duration { return 12 * time.Millisecond }
	nilSpan.Fail(nil, nil)
	encodeSpanRecordsWithKernel(t, nilEmitter.snapshot())
}

func TestLogSpanConcurrentTerminationsEmitExactlyOneTerminalRecord(t *testing.T) {
	emitter := &recordingSpanEmitter{}
	span := StartLogSpan(context.Background(), emitter, "run.process.execution", LevelInfo, LevelError, map[string]any{
		"executable": "/bin/echo",
	})
	span.since = func(time.Time) time.Duration { return 5 * time.Millisecond }

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%2 == 0 {
				span.Finish(map[string]any{"outcome": "exited", "exit_code": 0})
			} else {
				span.Fail(errors.New("boom"), map[string]any{"outcome": "failed"})
			}
		}(i)
	}
	wg.Wait()

	records := emitter.snapshot()
	if len(records) != 2 {
		t.Fatalf("got %d records, want 2 (1 started + 1 terminal): %+v", len(records), records)
	}
	encodeSpanRecordsWithKernel(t, records)
}

func TestLogSpanNilEmitterIsSafe(t *testing.T) {
	var nilSpan *LogSpan
	nilSpan.Finish(nil)
	nilSpan.Fail(errors.New("ignored"), nil)

	span := StartLogSpan(context.Background(), nil, "app.shell.environment", LevelInfo, LevelWarn, map[string]any{
		"shell": "zsh", "source": "manual",
	})
	span.Finish(map[string]any{"variables": 1})
	span.Fail(errors.New("ignored"), nil)
}

func TestLogScalarSanitizersRespectCatalogLimits(t *testing.T) {
	if got := LogTokenField("  zsh  ", "shell"); got != "zsh" {
		t.Fatalf("LogTokenField(zsh) = %q", got)
	}
	if got := LogTokenField("my shell (v2)", "shell"); got != "my-shell-v2" {
		t.Fatalf("LogTokenField(my shell) = %q", got)
	}
	if got := LogTokenField("!!!", "shell"); got != "shell" {
		t.Fatalf("LogTokenField(!!!) = %q, want fallback shell", got)
	}
	if got := LogTokenField("unknown", "shell"); got != "unknown" {
		t.Fatalf("LogTokenField(unknown) = %q", got)
	}
	if got := LogTokenField("", ""); got != "unknown" {
		t.Fatalf("LogTokenField empty = %q", got)
	}
	longTok := strings.Repeat("a", 100)
	if got := LogTokenField(longTok, "shell"); len(got) != 64 {
		t.Fatalf("LogTokenField length = %d, want 64", len(got))
	}

	if got := LogPathField("/tmp/hello\nworld\x00"); got != "/tmp/hello world " {
		t.Fatalf("LogPathField = %q", got)
	}
	if got := LogPathField(" \n\t "); got != "unknown" {
		t.Fatalf("LogPathField blank = %q", got)
	}
	longPath := "/" + strings.Repeat("a", 5000)
	if got := LogPathField(longPath); len(got) != logPathLimit {
		t.Fatalf("LogPathField length = %d, want %d", len(got), logPathLimit)
	}
}

func TestBufferedLogEmitterReplaysFIFOAndRespectsBoundsAndAttachNil(t *testing.T) {
	buf := &BufferedLogEmitter{}
	fields := map[string]any{"k": "v0"}
	for i := 0; i < bufferedLogLimit+5; i++ {
		fields["k"] = fmt.Sprintf("v%d", i)
		buf.Emit(LevelInfo, fmt.Sprintf("event.%d", i), fmt.Sprintf("op-%d", i), fields)
	}
	target := &recordingSpanEmitter{}
	buf.Attach(target)
	buf.Emit(LevelWarn, "event.after", "op-after", map[string]any{"k": "after"})

	records := target.snapshot()
	if len(records) != bufferedLogLimit+1 {
		t.Fatalf("got %d records, want %d", len(records), bufferedLogLimit+1)
	}
	for i := 0; i < bufferedLogLimit; i++ {
		wantEvent := fmt.Sprintf("event.%d", i)
		wantVal := fmt.Sprintf("v%d", i)
		if records[i].event != wantEvent || records[i].fields["k"] != wantVal {
			t.Fatalf("record %d = %+v, want event %s k=%s", i, records[i], wantEvent, wantVal)
		}
	}
	if records[bufferedLogLimit].event != "event.after" {
		t.Fatalf("last record = %+v", records[bufferedLogLimit])
	}

	// Attaching nil clears pending records and drops subsequent writes.
	dropped := &BufferedLogEmitter{}
	dropped.Emit(LevelInfo, "before.drop", "", nil)
	dropped.Attach(nil)
	dropped.Emit(LevelInfo, "after.drop", "", nil)
	if len(dropped.pending) != 0 {
		t.Fatalf("pending not cleared after Attach(nil): %+v", dropped.pending)
	}

	// Concurrent Emit + Attach stays race-free and preserves attached emissions.
	conc := &BufferedLogEmitter{}
	concTarget := &recordingSpanEmitter{}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			conc.Emit(LevelInfo, fmt.Sprintf("c.%d", idx), "", nil)
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		conc.Attach(concTarget)
	}()
	wg.Wait()
	if got := len(concTarget.snapshot()); got != 10 {
		t.Fatalf("concurrent target got %d records, want 10", got)
	}
}
