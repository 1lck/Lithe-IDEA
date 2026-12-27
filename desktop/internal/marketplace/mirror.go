package marketplace

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

const (
	// CommunityUnreviewedURL is what Core resolves as the community store's unreviewed list, and
	// so the source recorded for a plugin installed from it.
	CommunityUnreviewedURL = "https://raw.githubusercontent.com/Lithe-IDEA/Lithe-store/HEAD/lithe-plugin-unreviewed.json"
	// CommunityCanonicalIndexURL is the canonical GitHub raw URL that Core resolves
	// CommunityRepositoryURL to; it stays the trust identity for installed plugins.
	CommunityCanonicalIndexURL = "https://raw.githubusercontent.com/Lithe-IDEA/Lithe-store/HEAD/lithe-plugin-index.json"
	// CNBCommunityIndexURL and its siblings mirror Lithe-IDEA/Lithe-store on CNB.
	CNBCommunityIndexURL           = "https://cnb.cool/lithe-idea/Lithe-store/-/git/raw/main/lithe-plugin-index.json"
	CNBCommunityDeltasURL          = "https://cnb.cool/lithe-idea/Lithe-store/-/git/raw/main/lithe-plugin-deltas.json"
	CNBCommunityRecommendationsURL = "https://cnb.cool/lithe-idea/Lithe-store/-/git/raw/main/lithe-plugin-recommendations.json"
	CNBCommunityUnreviewedURL      = "https://cnb.cool/lithe-idea/Lithe-store/-/git/raw/main/lithe-plugin-unreviewed.json"
	CNBCommunityDependenciesURL    = "https://cnb.cool/lithe-idea/Lithe-store/-/git/raw/main/lithe-plugin-dependencies.json"
	CNBCommunityReleaseBaseURL     = "https://cnb.cool/lithe-idea/Lithe-store/-/releases/download"
	// CNBOfficialIndexURL and CNBOfficialRecommendationsURL mirror 1lck/Lithe-IDEA's
	// official marketplace files on CNB. When the mirror repository only hosts release
	// assets without these files yet, HTTP 404 is treated as an empty remote official
	// index (bundled official plugins are merged separately by the settings page).
	CNBOfficialIndexURL           = "https://cnb.cool/lithe-idea/Lithe-IDEA/-/git/raw/main/Plugins/marketplace/index.json"
	CNBOfficialRecommendationsURL = "https://cnb.cool/lithe-idea/Lithe-IDEA/-/git/raw/main/Plugins/marketplace/lithe-plugin-recommendations.json"
)

// MirrorOptions controls built-in GitHub / CNB mirror selection for the community store.
// Empty Mode races GitHub and CNB and falls back automatically; "github" or "cnb" locks
// the preferred origin while still letting CNB fall back to GitHub for older pruned versions.
type MirrorOptions struct {
	Enabled    bool
	Mode       string
	Preferred  string
	Policy     func() (mode, preferred string)
	OnResolved func(string)
}

func (s *Service) mirrorPolicy() (mode, preferred string) {
	if s.mirror.Policy != nil {
		m, p := s.mirror.Policy()
		return buildinfo.KnownDownloadSource(m), buildinfo.KnownDownloadSource(p)
	}
	return s.mirror.Mode, s.mirror.Preferred
}

// WithMirror configures community-store mirror racing and fallback on s.
func (s *Service) WithMirror(opts MirrorOptions) *Service {
	opts.Mode = buildinfo.KnownDownloadSource(opts.Mode)
	opts.Preferred = buildinfo.KnownDownloadSource(opts.Preferred)
	s.mirror = opts
	return s
}

func (s *Service) setResolvedOrigin(origin string) {
	origin = buildinfo.KnownDownloadSource(origin)
	if origin == buildinfo.DownloadSourceAuto {
		return
	}
	s.mirrorMu.Lock()
	s.resolvedOrigin = origin
	cb := s.mirror.OnResolved
	s.mirrorMu.Unlock()
	if cb != nil {
		cb(origin)
	}
}

func (s *Service) currentResolvedOrigin() string {
	s.mirrorMu.RLock()
	resolved := s.resolvedOrigin
	s.mirrorMu.RUnlock()
	if resolved != "" {
		return resolved
	}
	_, preferred := s.mirrorPolicy()
	return preferred
}

func (s *Service) prefersCNB() bool {
	if !s.mirror.Enabled {
		return false
	}
	mode, _ := s.mirrorPolicy()
	switch mode {
	case buildinfo.DownloadSourceCNB:
		return true
	case buildinfo.DownloadSourceGitHub:
		return false
	default:
		return s.currentResolvedOrigin() == buildinfo.DownloadSourceCNB
	}
}

func (s *Service) rememberIcons(plugins []core.MarketplacePlugin) {
	if !s.mirror.Enabled || len(plugins) == 0 {
		return
	}
	s.mirrorMu.Lock()
	if s.iconMirrors == nil {
		s.iconMirrors = make(map[string]string, len(plugins))
	}
	for _, plugin := range plugins {
		// The mirror holds the files of reviewed plugins only.
		if !plugin.Unreviewed && plugin.Icon != nil && *plugin.Icon != "" && plugin.ID != "" {
			s.iconMirrors[*plugin.Icon] = CNBPluginIconURL(plugin.ID)
		}
	}
	s.mirrorMu.Unlock()
}

func (s *Service) iconMirror(canonical string) (string, bool) {
	s.mirrorMu.RLock()
	defer s.mirrorMu.RUnlock()
	mirrored, ok := s.iconMirrors[canonical]
	return mirrored, ok && mirrored != ""
}

// CNBPluginIconURL returns the CNB mirror SVG icon URL for a community plugin ID.
func CNBPluginIconURL(pluginID string) string {
	return CNBCommunityReleaseBaseURL + "/plugin-icons/" + pluginID + ".svg"
}

// CNBPluginAssetURL maps a community plugin GitHub asset URL to its CNB mirror asset URL.
func CNBPluginAssetURL(pluginID, downloadURL string) (string, bool) {
	if pluginID == "" || strings.ContainsAny(pluginID, "/\\") || strings.Contains(pluginID, "..") {
		return "", false
	}
	parsed, err := url.Parse(strings.TrimSpace(downloadURL))
	if err != nil || parsed.Host == "" {
		return "", false
	}
	name := path.Base(parsed.Path)
	if name == "" || name == "." || name == "/" || strings.Contains(name, "..") || strings.Contains(name, "\\") {
		return "", false
	}
	return CNBCommunityReleaseBaseURL + "/plugin-" + pluginID + "/" + name, true
}

// CandidateArchiveURLs returns ordered download URLs for plugin. Only entries from the
// canonical community index receive CNB mirror candidates; custom or official sources keep
// their declared downloadURL unchanged.
func CandidateArchiveURLs(plugin core.MarketplacePlugin, mode, resolved string) []string {
	return candidateCommunityAssetURLs(plugin.ID, plugin.MarketplaceIndexURL, plugin.Availability.DownloadURL, mode, resolved)
}

// CandidateDeltaURLs returns ordered download URLs for a community plugin delta patch.
func CandidateDeltaURLs(plugin core.MarketplacePlugin, patch core.MarketplaceDelta, mode, resolved string) []string {
	return candidateCommunityAssetURLs(plugin.ID, plugin.MarketplaceIndexURL, patch.DownloadURL, mode, resolved)
}

func candidateCommunityAssetURLs(pluginID, indexURL, primaryURL, mode, resolved string) []string {
	if primaryURL == "" {
		return nil
	}
	if indexURL != CommunityCanonicalIndexURL {
		return []string{primaryURL}
	}
	mode = buildinfo.KnownDownloadSource(mode)
	if mode == buildinfo.DownloadSourceGitHub {
		return []string{primaryURL}
	}
	cnbURL, ok := CNBPluginAssetURL(pluginID, primaryURL)
	if !ok || cnbURL == primaryURL {
		return []string{primaryURL}
	}
	if mode == buildinfo.DownloadSourceCNB || buildinfo.KnownDownloadSource(resolved) == buildinfo.DownloadSourceCNB {
		return []string{cnbURL, primaryURL}
	}
	return []string{primaryURL, cnbURL}
}

type mirrorFetchResult[T any] struct {
	origin string
	value  T
	err    error
}

// raceMirrorFetch runs githubFn and cnbFn concurrently, returning the first successful
// result and cancelling the slower branch without leaking goroutines. If the first branch
// fails, it waits for the second branch and reports the failure via reportFallback.
func raceMirrorFetch[T any](
	ctx context.Context,
	githubFn func(context.Context) (T, error),
	cnbFn func(context.Context) (T, error),
	reportFallback func(context.Context, error),
) (origin string, value T, err error) {
	ghCtx, cancelGH := context.WithCancel(ctx)
	cnbCtx, cancelCNB := context.WithCancel(ctx)
	defer cancelGH()
	defer cancelCNB()

	ch := make(chan mirrorFetchResult[T], 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		v, e := githubFn(ghCtx)
		ch <- mirrorFetchResult[T]{origin: buildinfo.DownloadSourceGitHub, value: v, err: e}
	}()
	go func() {
		defer wg.Done()
		v, e := cnbFn(cnbCtx)
		ch <- mirrorFetchResult[T]{origin: buildinfo.DownloadSourceCNB, value: v, err: e}
	}()

	var first mirrorFetchResult[T]
	select {
	case first = <-ch:
	case <-ctx.Done():
		cancelGH()
		cancelCNB()
		wg.Wait()
		var zero T
		return "", zero, ctx.Err()
	}

	if first.err == nil {
		if first.origin == buildinfo.DownloadSourceGitHub {
			cancelCNB()
		} else {
			cancelGH()
		}
		wg.Wait()
		return first.origin, first.value, nil
	}

	var second mirrorFetchResult[T]
	select {
	case second = <-ch:
	case <-ctx.Done():
		cancelGH()
		cancelCNB()
		wg.Wait()
		var zero T
		return "", zero, ctx.Err()
	}
	wg.Wait()

	if second.err == nil {
		if reportFallback != nil && !errors.Is(first.err, context.Canceled) {
			reportFallback(ctx, first.err)
		}
		return second.origin, second.value, nil
	}
	var zero T
	return "", zero, errors.Join(first.err, second.err)
}
