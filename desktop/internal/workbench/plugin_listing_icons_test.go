package workbench

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/gfx"
)

func listingOf(plugins ...core.MarketplacePlugin) marketplace.Snapshot {
	return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: plugins}}
}

// The workbench and the settings window must show one icon for a plugin: the listing's, and
// the shipped one when it has none.
func TestPluginListingIcons(t *testing.T) {
	shippedAddress, listedAddress, movedAddress := "shipped", "listed", "moved"
	shipped := []core.MarketplacePlugin{{ID: "ours", Icon: &shippedAddress}}
	drawn := map[string]gfx.Icon{shippedAddress: icons.SquareTerminal, listedAddress: icons.Settings, movedAddress: icons.Info}
	var fetches int
	var asked []string
	var fetchErr, iconErr error
	snapshot := listingOf(core.MarketplacePlugin{ID: "listed", Icon: &listedAddress}, core.MarketplacePlugin{ID: "plain"})
	l := &pluginListings{
		reading: make(chan struct{}, 1), compiled: make(map[string]gfx.Icon),
		fetch: func(context.Context) (marketplace.Snapshot, error) { fetches++; return snapshot, fetchErr },
		icon: func(_ context.Context, address string) (gfx.Icon, error) {
			asked = append(asked, address)
			return drawn[address], iconErr
		},
	}
	check := func(stage string, want map[string]gfx.Icon, failed error, wantFetches int, ids ...string) {
		t.Helper()
		got, err := l.read(t.Context(), ids, shipped)
		if !errors.Is(err, failed) || !reflect.DeepEqual(got, want) || fetches != wantFetches {
			t.Fatalf("%s: %d icons, error %v, %d fetches", stage, len(got), err, fetches)
		}
	}
	ours := map[string]gfx.Icon{"ours": icons.SquareTerminal}
	check("a shipped plugin needs no index", ours, nil, 0, "ours")
	fetchErr = errors.New("offline")
	check("an unread index", ours, fetchErr, 1, "ours", "listed", "plain")
	fetchErr, iconErr = nil, errors.New("no picture")
	check("an unread icon", ours, iconErr, 2, "ours", "listed", "plain")
	iconErr = nil
	both := map[string]gfx.Icon{"ours": icons.SquareTerminal, "listed": icons.Settings}
	check("the next read", both, nil, 2, "ours", "listed", "plain")
	check("everything known", both, nil, 2, "ours", "listed", "plain")
	if want := []string{shippedAddress, listedAddress, listedAddress}; !slices.Equal(asked, want) {
		t.Fatalf("icons read = %q, want %q", asked, want)
	}

	// The settings window reads the index again and shows what it finds; so does the workbench.
	snapshot = listingOf(core.MarketplacePlugin{ID: "listed", Icon: &movedAddress}, core.MarketplacePlugin{ID: "ours", Icon: &listedAddress})
	if _, err := l.index(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("a newer index", map[string]gfx.Icon{"ours": icons.Settings, "listed": icons.Info}, nil, 3, "ours", "listed")
}
