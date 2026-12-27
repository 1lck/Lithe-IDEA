package core

import (
	"context"
	"errors"
	"testing"
)

type spanEvents struct{ events []LogEvent }

func (s *spanEvents) Emit(level LogLevel, event, op string, fields map[string]any) {
	s.events = append(s.events, LogEvent{
		Ts: "2026-12-10T12:00:00.000Z", Level: level, Seq: uint64(len(s.events) + 1), Event: event, Op: op, Fields: fields,
	})
}

// TestLogSpanRecordsAreAcceptedByTheKernel encodes the records a span emits, for each way it
// ends, with the catalog of the linked kernel.
func TestLogSpanRecordsAreAcceptedByTheKernel(t *testing.T) {
	ctx := WithOrigin(context.Background(), Origin{Operation: "action-42", Trigger: "app.startup"})
	shell := map[string]any{"shell": "zsh", "source": "startup"}
	var emitted spanEvents
	StartLogSpan(ctx, &emitted, "app.shell.environment", LevelInfo, LevelWarn, shell).Finish(map[string]any{"variables": 18})
	StartLogSpan(ctx, &emitted, "app.shell.environment", LevelInfo, LevelWarn, shell).Fail(nil, nil)
	StartLogSpan(ctx, &emitted, "run.process.execution", LevelInfo, LevelError, map[string]any{"executable": "/usr/bin/env"}).
		Fail(errors.Join(&Error{Command: "run.start", Code: CodeInvalidRequest, Message: "bad launch"}), map[string]any{"outcome": "non_zero_exit", "exit_code": 2})
	if len(emitted.events) != 6 {
		t.Fatalf("the spans emitted %d records, want 6", len(emitted.events))
	}
	batch, err := NewClient().EncodeLogBatch(context.Background(), LogBatch{Events: emitted.events, ValidateCatalog: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != len(emitted.events) {
		t.Fatalf("the kernel answered %d of %d records", len(batch.Results), len(emitted.events))
	}
	for i, result := range batch.Results {
		if result.Error != nil {
			t.Errorf("the kernel rejected %s with %v: %+v", emitted.events[i].Event, emitted.events[i].Fields, result.Error)
		}
	}
}
