package workbench

import (
	"context"
	"errors"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestPluginViewFeaturesRetryWithoutGrantingPartialResults(t *testing.T) {
	calls := 0
	failed := errors.New("transient probe failure")
	supported := core.PluginViewFeatures{AgentDrafts: true, ReleaseOnClose: true}
	features := pluginViewFeatures(func(ctx context.Context) (core.PluginViewFeatures, error) {
		calls++
		if calls == 1 {
			return core.PluginViewFeatures{AgentRelays: true}, failed
		}
		return supported, nil
	})
	if got, err := features(t.Context(), false); !errors.Is(err, failed) || got != (core.PluginViewFeatures{}) {
		t.Fatalf("failed probe = %+v, %v", got, err)
	}
	for _, closing := range []bool{false, false, true} {
		if got, err := features(t.Context(), closing); err != nil || got != supported {
			t.Fatalf("after retry (closing %v) = %+v, %v", closing, got, err)
		}
	}
	if calls != 2 {
		t.Fatalf("probe called %d times, want two", calls)
	}
}

func TestPluginViewFeaturesDoNotProbeOnClose(t *testing.T) {
	calls := 0
	features := pluginViewFeatures(func(context.Context) (core.PluginViewFeatures, error) {
		calls++
		return core.PluginViewFeatures{}, context.Canceled
	})
	if _, err := features(t.Context(), false); !errors.Is(err, context.Canceled) {
		t.Fatalf("open error = %v", err)
	}
	if got, err := features(t.Context(), true); err != nil || got != (core.PluginViewFeatures{}) || calls != 1 {
		t.Fatalf("close = %+v, %v after %d probes", got, err, calls)
	}
}

func TestPluginViewFeaturesRememberAnOlderCore(t *testing.T) {
	calls := 0
	features := pluginViewFeatures(func(context.Context) (core.PluginViewFeatures, error) {
		calls++
		return core.PluginViewFeatures{}, nil
	})
	for range 2 {
		if got, err := features(t.Context(), false); err != nil || got != (core.PluginViewFeatures{}) {
			t.Fatalf("zero capabilities = %+v, %v", got, err)
		}
	}
	if calls != 1 {
		t.Fatalf("probed an older Core %d times", calls)
	}
}
