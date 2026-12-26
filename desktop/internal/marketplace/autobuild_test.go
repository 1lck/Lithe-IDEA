//go:build !dev

package marketplace

import (
	"errors"
	"net/http"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestAutoBuildOfficialOffline(t *testing.T) {
	previous := buildinfo.Channel
	t.Cleanup(func() { buildinfo.Channel = previous })
	buildinfo.Channel = buildinfo.ChannelAutoBuild
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("unexpected network access")
	})}
	s := New(core.NewClient(), client)
	got, err := s.Fetch(t.Context(), OfficialIndexURL, core.MarketplaceOfficial, "darwin-arm64", nil)
	if err != nil || len(got.Index.Plugins) != 0 {
		t.Fatalf("remote official index: %v, %v", got, err)
	}
	if _, ok, err := s.FetchRecommendationBundle(t.Context(), OfficialIndexURL, core.MarketplaceOfficial); err != nil || ok {
		t.Fatalf("remote recommendations: %v, %v", ok, err)
	}
}
