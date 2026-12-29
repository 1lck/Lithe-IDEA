package workbench

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

type pluginPromptAnswer struct {
	choice *int
	err    error
}

// askInBackground asks a plugin prompt from another goroutine, as a plugin host
// call does, and waits until the window has queued it and painted its dialog.
func askInBackground(t *testing.T, h *harness, request pluginservice.PromptRequest) <-chan pluginPromptAnswer {
	t.Helper()
	answers := make(chan pluginPromptAnswer, 1)
	w := pluginWorkbench{app: h.app}
	ctx := t.Context()
	go func() {
		defer close(answers)
		choice, err := w.Prompt(ctx, request)
		answers <- pluginPromptAnswer{choice: choice, err: err}
	}()
	t.Cleanup(func() {
		waitFor(t, answers, "the prompt caller to stop")
	})
	h.await("the prompt queued", func() bool { return len(h.app.prompts.queue) > 0 })
	h.settle()
	return answers
}

// awaitPromptChoice handles window wakes and the reply from the plugin caller.
func awaitPromptChoice(t *testing.T, h *harness, answers <-chan pluginPromptAnswer) *int {
	t.Helper()
	answer := awaitValueWithin(t, h, 8*time.Second, answers, "the prompt answer")
	if answer.err != nil {
		t.Fatalf("prompt failed: %v", answer.err)
	}
	return answer.choice
}

func TestPluginPromptButtonsAnswerWithTheirIndex(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	answers := askInBackground(t, h, pluginservice.PromptRequest{PluginID: "p", Text: "go?", Actions: []string{"No", "Yes"}})
	if got := h.focusedName(); got != "Yes" {
		t.Fatalf("the prompt focused %q, want its last action", got)
	}
	h.clickNamed("Yes")
	if choice := awaitPromptChoice(t, h, answers); choice == nil || *choice != 1 {
		t.Fatalf("answer = %v, want the second action", choice)
	}
	h.settle()
	if len(h.app.prompts.queue) != 0 || h.overlayOpen() {
		t.Fatal("the answered prompt stayed on screen")
	}
}

func TestPluginPromptEscapeDismissesIt(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	answers := askInBackground(t, h, pluginservice.PromptRequest{PluginID: "p", Text: "go?", Actions: []string{"No", "Yes"}})
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if choice := awaitPromptChoice(t, h, answers); choice != nil {
		t.Fatalf("a dismissed prompt answered %d", *choice)
	}
}

func TestNoticeIsShownAsAToast(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.notify("Something to know")
	h.app.invalidator.Invalidate()
	h.settle()
	if !h.shows("Something to know") {
		t.Fatal("the notice is not on screen")
	}
}

// overlayOpen reports whether a dialog of the overlay page holds the window.
func (h *harness) overlayOpen() bool {
	return len(h.app.prompts.queue) > 0 || h.app.clone.open
}
