package syntax

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

type countingTokenSource struct {
	lineSource
	calls atomic.Int32
}

func (s *countingTokenSource) tokenizeLine(t *lineTokenizer, text rope.Rope, line int, state lexState, long bool) (lexState, bool) {
	s.calls.Add(1)
	return s.lineSource.tokenizeLine(t, text, line, state, long)
}

func TestHighlighterForegroundNeverTokenizes(t *testing.T) {
	text := rope.FromString("package main\nvar answer = 42\n")
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{LineLimit: -1}, false)
	defer h.Close()
	ui := &countingTokenSource{lineSource: h.ui.src}
	h.ui.src = ui
	h.Prepare(0, 2)
	h.Line(nil, 1)
	next := text.Insert(0, []byte("// title\n"))
	h.Edit(next, 0, 0, 9)
	h.Prepare(0, 3)
	h.Line(nil, 0)
	if got := ui.calls.Load(); got != 0 {
		t.Fatalf("painting or editing synchronously tokenized %d lines", got)
	}
}

type gatedTokenSource struct {
	lineSource
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *gatedTokenSource) tokenizeLine(t *lineTokenizer, text rope.Rope, line int, state lexState, long bool) (lexState, bool) {
	s.once.Do(func() { close(s.started); <-s.release })
	return s.lineSource.tokenizeLine(t, text, line, state, long)
}

func TestHighlighterBlockedWorkerDoesNotBlockEditOrPublishStaleTokens(t *testing.T) {
	text := rope.FromString("var answer = 42\n")
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{LineLimit: -1}, false)
	gate := &gatedTokenSource{lineSource: h.ui.src, started: make(chan struct{}), release: make(chan struct{})}
	h.ui.src = gate
	h.Prepare(0, 1)
	done := make(chan struct{})
	go func() { defer close(done); h.step() }()
	t.Cleanup(func() {
		close(gate.release)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("worker did not exit after release")
		}
		h.Close()
	})
	select {
	case <-gate.started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not reach tokenizer")
	}

	// The worker is still inside the old snapshot. Foreground calls must finish before
	// it is released, and its result must never populate the new snapshot.
	foreground := make(chan struct{})
	next := text.Insert(0, []byte("// "))
	go func() {
		defer close(foreground)
		h.Prepare(0, 1)
		h.Line(nil, 0)
		h.Edit(next, 0, 0, 3)
		h.Line(nil, 0)
	}()
	select {
	case <-foreground:
	case <-time.After(5 * time.Second):
		t.Fatal("foreground waited for tokenizer")
	}
	if got := h.Line(nil, 0); !slices.Equal(got, []Token{{0, 0}}) {
		t.Fatalf("uncached edited line must be readable while pending: %v", got)
	}
}
