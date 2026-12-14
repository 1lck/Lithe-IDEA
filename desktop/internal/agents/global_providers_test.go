package agents

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestGlobalProvidersRoundTrip(t *testing.T) {
	ctx := core.WithOrigin(context.Background(), core.Origin{Operation: "op-test", Trigger: "test.aiProviders"})
	client := NewClient(core.NewClient())
	root := t.TempDir()
	if err := client.ConfigureLibrary(ctx, LibraryConfig{Directory: filepath.Join(root, "library"), UserHome: filepath.Join(root, "home")}); err != nil {
		t.Fatal(err)
	}

	empty, err := client.ListGlobalProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("initial providers = %d, want 0", len(empty))
	}

	p := GlobalProvider{
		ID:            "relay-a",
		Name:          "Relay A",
		BaseURL:       "https://api.example.com/v1",
		Protocol:      WireProtocolResponses,
		Endpoints:     []GlobalEndpoint{{Protocol: WireProtocolAnthropicMessages, BaseURL: "https://api.example.com"}},
		Accounts:      []GlobalAccount{{ID: "primary", Label: "Work", Protocol: WireProtocolResponses}},
		ActiveAccount: "primary",
		Models:        []GlobalModel{{ID: "gpt-5", ContextWindow: 200000, Selected: true}},
	}
	saved, err := client.SaveGlobalProvider(ctx, p, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].ID != "relay-a" || !saved[0].IsEnabled() {
		t.Fatalf("saved = %+v", saved)
	}

	pngHeader := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	withIcon, err := client.SetGlobalProviderIcon(ctx, "relay-a", pngHeader)
	if err != nil {
		t.Fatal(err)
	}
	if withIcon[0].Icon == nil || withIcon[0].Icon.Kind != "file" || withIcon[0].IconPath == "" {
		t.Fatalf("withIcon = %+v", withIcon[0])
	}

	// Saving the returned provider (which carries read-only iconPath) must succeed.
	withIcon[0].Name = "Relay A Updated"
	updated, err := client.SaveGlobalProvider(ctx, withIcon[0], "")
	if err != nil {
		t.Fatal(err)
	}
	if updated[0].Name != "Relay A Updated" || updated[0].IconPath == "" {
		t.Fatalf("updated = %+v", updated[0])
	}

	reordered, err := client.ReorderGlobalProviders(ctx, []string{"relay-a"})
	if err != nil || len(reordered) != 1 {
		t.Fatalf("reordered = %+v, err = %v", reordered, err)
	}

	afterRemove, err := client.RemoveGlobalProvider(ctx, "relay-a")
	if err != nil || len(afterRemove) != 0 {
		t.Fatalf("afterRemove = %+v, err = %v", afterRemove, err)
	}
}
