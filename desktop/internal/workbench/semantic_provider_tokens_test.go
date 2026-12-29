package workbench

import (
	"encoding/json"
	"testing"
	"time"
)

const semanticTokenProviderRegistration = `{"semanticTokens":{"function":"fixture.complete","legend":{"tokenTypes":["class"],"tokenModifiers":[]}}}`

func providerClassAt(d *document, start int32) bool {
	for _, token := range d.view.SyntaxLine(nil, 0) {
		if token.Start == start && token.Name.String() == "class" {
			return true
		}
	}
	return false
}

// exerciseDisabledProviderTokensEdit shares the edit, synchronization and paint steps
// between the regression and its Viva screenshot.
func exerciseDisabledProviderTokensEdit(t *testing.T, f *semanticFixture, kernel *completionProviderKernel, capture func()) {
	t.Helper()
	app := f.h.app
	app.setDisableAutoCompletion(true)
	app.setDisableSemanticHighlight(true)

	f.d.view.SetSelection(0, 3)
	if err := f.h.driver.Type("uncolored"); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, f.h, 3*time.Second, "the edited document to synchronize", func() bool {
		return app.semanticDocumentReady(f.d)
	})
	// Sync completion resumes semantic requests synchronously. An admitted request
	// keeps a background task alive until it has received its reply.
	awaitStateWithin(t, f.h, 3*time.Second, "the provider invocation or completion of background work", func() bool {
		return len(kernel.requests) != 0 || app.tasks.running.Count() == 0
	})
	called := false
	select {
	case call := <-kernel.requests:
		called = true
		checkProviderSnapshot(t, f, call, "uncolored\n", true)
		kernel.replyValue(call, json.RawMessage(`{"data":[0,0,9,0,0]}`))
	default:
	}
	f.h.settle()
	if capture != nil {
		capture()
	}
	if called || providerClassAt(f.d, 0) {
		t.Errorf("with semantic highlighting disabled, editing invoked provider=%t and painted its class token=%t",
			called, providerClassAt(f.d, 0))
	}
}

func TestProviderSemanticHighlightDisabledDuringEdit(t *testing.T) {
	f, kernel := newRegisteredProviderFixture(t, json.RawMessage(semanticTokenProviderRegistration))
	exerciseDisabledProviderTokensEdit(t, f, kernel, nil)
}

func TestProviderSemanticHighlightDropsInFlightResult(t *testing.T) {
	for _, test := range []struct {
		name      string
		reenabled bool
	}{
		{name: "disabled"},
		{name: "reenabled", reenabled: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f, kernel := newRegisteredProviderFixture(t, json.RawMessage(semanticTokenProviderRegistration))
			app := f.h.app
			app.requestSemanticTokens(f.p, f.d)
			old := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "the original semantic tokens request")
			app.setDisableSemanticHighlight(true)
			if test.reenabled {
				app.setDisableSemanticHighlight(false)
				current := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "a fresh request after re-enabling")
				checkProviderSnapshot(t, f, current, "one\n", false)
				kernel.replyValue(current, json.RawMessage(`{"data":[0,1,2,0,0]}`))
				awaitStateWithin(t, f.h, 3*time.Second, "the fresh class token", func() bool {
					return providerClassAt(f.d, 1)
				})
			}

			// Deliver the old answer after disabling and, in the second case, after
			// the replacement has been painted at the same document revision.
			kernel.replyValue(old, json.RawMessage(`{"data":[0,0,3,0,0]}`))
			f.h.settle()
			if providerClassAt(f.d, 0) {
				t.Error("the old semantic tokens answer restored obsolete colors")
			}
			if test.reenabled && !providerClassAt(f.d, 1) {
				t.Error("the old answer replaced the colors from the fresh request")
			}
		})
	}
}

func TestSemanticTokensAfterDiscoveryWithoutServer(t *testing.T) {
	f, k := newRegisteredProviderFixture(t, json.RawMessage(semanticTokenProviderRegistration))
	exerciseStandaloneTokens(t, f, k)
}

func exerciseStandaloneTokens(t *testing.T, f *semanticFixture, k *completionProviderKernel) {
	t.Helper()
	prep := beginCompletionLanguageDiscovery(f)
	f.h.app.requestSemanticTokens(f.p, f.d)
	f.h.app.finishPluginServerPreparation(prep, f.d.languageID, "", "", nil, nil)
	call := awaitValueWithin(t, f.h, 3*time.Second, k.requests, "initial provider tokens")
	checkProviderSnapshot(t, f, call, "one\n", false)
	k.replyValue(call, json.RawMessage(`{"data":[0,0,3,0,0]}`))
	awaitStateWithin(t, f.h, 3*time.Second, "initial provider colors", func() bool { return providerClassAt(f.d, 0) })
	f.d.view.SetSelection(0, 3)
	if err := f.h.driver.Type("changed"); err != nil {
		t.Fatal(err)
	}
	call = awaitValueWithin(t, f.h, 3*time.Second, k.requests, "tokens after edit")
	checkProviderSnapshot(t, f, call, "changed\n", true)
	k.replyValue(call, json.RawMessage(`{"data":[0,1,3,0,0]}`))
	awaitStateWithin(t, f.h, 3*time.Second, "new provider colors", func() bool { return providerClassAt(f.d, 1) })
}
