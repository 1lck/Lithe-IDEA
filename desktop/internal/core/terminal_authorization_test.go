package core

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestInstalledTerminalProviderAuthorization(t *testing.T) {
	ctx, client := t.Context(), NewClient()
	data, err := os.ReadFile(contractfixture.CoreFixture("terminal/installed-provider-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var facts struct {
		Authorization AuthorizeTerminalProviderRequest
		Selected      TerminalProviderCandidate
		Observation   PluginOperation
	}
	if err := json.Unmarshal(data, &facts); err != nil {
		t.Fatal(err)
	}
	req := facts.Authorization
	req.Manifest, err = os.ReadFile(contractfixture.Path("fixtures/ui/native-terminal.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := client.InstalledContributionsOf(ctx, []InstalledPluginManifest{
		{PluginID: req.PluginID, Manifest: req.Manifest}, {PluginID: "org.example.other", Manifest: req.Manifest},
	})
	if err != nil || len(catalog.Rejected) != 1 || catalog.Rejected[0].Index != 1 ||
		len(catalog.Plugins[1].TerminalProviders) != 0 || len(catalog.Plugins[0].TerminalProviders) != 1 {
		t.Fatalf("provider catalog: %+v, %v", catalog, err)
	}
	provider := catalog.Plugins[0].TerminalProviders[0]
	result, err := client.ResolveTerminalProvider(ctx, ResolveTerminalProviderRequest{Authority: req.Authority, Candidates: provider.Candidates})
	if err != nil || result.Selected == nil || !facts.Selected.Equal(*result.Selected) || provider.ID != facts.Selected.ProviderID {
		t.Fatalf("resolution: %+v, %v", result, err)
	}
	req.NativeView, req.Selected = provider.NativeView, *result.Selected
	if _, err := client.AuthorizeTerminalProvider(ctx, req); err != nil {
		t.Fatal(err)
	}
	for field, change := range map[string]func(*AuthorizeTerminalProviderRequest){
		"enabled":            func(r *AuthorizeTerminalProviderRequest) { r.Enabled = false },
		"version":            func(r *AuthorizeTerminalProviderRequest) { r.Version = "9.0.0" },
		"grantedPermissions": func(r *AuthorizeTerminalProviderRequest) { r.GrantedPermissions = []string{"ui.contribute"} },
		"loadConsent":        func(r *AuthorizeTerminalProviderRequest) { r.LoadConsent = false },
		"nativeView":         func(r *AuthorizeTerminalProviderRequest) { r.NativeView.Library = "lib/other.so" },
		"selected":           func(r *AuthorizeTerminalProviderRequest) { r.Selected.Features = nil },
		"authority":          func(r *AuthorizeTerminalProviderRequest) { r.Selected = provider.Candidates[0] },
	} {
		bad := req
		change(&bad)
		_, err := client.AuthorizeTerminalProvider(ctx, bad)
		var denied *MarketplaceRejection
		if !errors.As(err, &denied) || denied.Code != "plugin.host.permissionDenied" || denied.Field != field {
			t.Errorf("%s: got %+v, %v", field, denied, err)
		}
	}
	if facts.Observation.Operation != OperationTerminalProviderOpen {
		t.Fatal("unexpected observation token")
	}
	if err := client.RecordPluginOperation(ctx, facts.Observation); err != nil {
		t.Fatal(err)
	}
}
