package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestApplyPluginViewResultContractFixtures(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/ui/view-panel.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(contractfixture.Path("fixtures/ui/view-results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string            `json:"name"`
			Surface  PluginViewSurface `json:"surface"`
			View     json.RawMessage   `json:"view"`
			Result   json.RawMessage   `json:"result"`
			Expected struct {
				Status  string          `json:"status"`
				Changed bool            `json:"changed"`
				Field   string          `json:"field"`
				View    json.RawMessage `json:"view"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) < 15 {
		t.Fatalf("view-results.json cases = %d, want at least 15", len(fixture.Cases))
	}

	client, ctx := NewClient(), testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			view, changed, err := client.ApplyPluginViewResult(ctx, manifest, tc.Surface, tc.View, tc.Result)
			switch tc.Expected.Status {
			case "ok":
				if err != nil {
					t.Fatalf("ApplyPluginViewResult returned error %v", err)
				}
				if changed != tc.Expected.Changed {
					t.Fatalf("changed = %v, want %v", changed, tc.Expected.Changed)
				}
				wantRaw := tc.Expected.View
				if string(wantRaw) == `"result.view"` {
					var resultMap map[string]json.RawMessage
					if err := json.Unmarshal(tc.Result, &resultMap); err != nil {
						t.Fatal(err)
					}
					wantRaw = resultMap["view"]
				}
				var gotVal, wantVal any
				if err := json.Unmarshal(view, &gotVal); err != nil {
					t.Fatalf("unmarshal got view %s: %v", view, err)
				}
				if err := json.Unmarshal(wantRaw, &wantVal); err != nil {
					t.Fatalf("unmarshal want view %s: %v", wantRaw, err)
				}
				if !reflect.DeepEqual(gotVal, wantVal) {
					t.Fatalf("view = %s, want %s", view, wantRaw)
				}
			case "rejected":
				var rejection *MarketplaceRejection
				if !errors.As(err, &rejection) {
					t.Fatalf("err = %v, want *MarketplaceRejection", err)
				}
				if rejection.Code != "plugin.ui.invalidView" {
					t.Fatalf("rejection.Code = %q, want plugin.ui.invalidView", rejection.Code)
				}
				if rejection.Field != tc.Expected.Field {
					t.Fatalf("rejection.Field = %q, want %q", rejection.Field, tc.Expected.Field)
				}
			default:
				t.Fatalf("unexpected fixture expected status %q", tc.Expected.Status)
			}
		})
	}
}

func TestCheckPluginViewReleasePolicy(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.Path("fixtures/ui/view-panel.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := NewClient()
	surface := PluginViewSurface{ToolWindowID: "dev.lithe.fixture.view-panel.explorer"}
	mixed, err := client.CheckPluginView(ctx, raw, surface)
	if err != nil || mixed.ReleaseOnClose {
		t.Fatalf("panel with settings: %+v, %v", mixed, err)
	}
	var source map[string]any
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"settings", "settingRegions", "settingActions", "requiresTools"} {
		delete(source, key)
	}
	source["requires"] = map[string]int{"backend": 0, "ui": 0}
	plain, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := client.CheckPluginView(ctx, plain, surface)
	if err != nil || !checked.ReleaseOnClose {
		t.Fatalf("view-only panel: %+v, %v", checked, err)
	}
	wrong, err := client.CheckPluginView(ctx, plain, PluginViewSurface{ToolWindowID: "dev.lithe.fixture.view-panel.missing"})
	if err == nil || wrong != (PluginViewFeatures{}) {
		t.Fatalf("unowned tool window: %+v, %v", wrong, err)
	}
}
