// Package marketplace fetches plugin indexes and delegates their interpretation to Core.
package marketplace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

const (
	// OfficialIndexURL follows the current main repository, rather than the
	// retired organization URL that redirects to a temporary repository (#1781).
	OfficialIndexURL = "https://raw.githubusercontent.com/1lck/Lithe-IDEA/HEAD/Plugins/marketplace/index.json"
	// CommunityRepositoryURL is the community store, a GitHub repository whose index Core
	// resolves to the file the repository keeps at its root.
	CommunityRepositoryURL = "https://github.com/Lithe-IDEA/Lithe-store"
	// MaxIndexBytes matches the existing macOS market's index budget.
	MaxIndexBytes = 5 << 20
	fetchTimeout  = 20 * time.Second
	maxRedirects  = 10
	// commitLookupTimeout bounds the newest-commit lookup, so an unreachable GitHub API costs
	// a few seconds before the canonical index is read instead of the whole fetch budget.
	commitLookupTimeout = 5 * time.Second
	// officialFallbackGrace bounds how long Auto mode waits for GitHub after the CNB mirror
	// answered HTTP 404 for the official source, so a reachable GitHub still wins without
	// blocking All Repositories for the full fetch timeout when GitHub is unreachable.
	officialFallbackGrace = 2 * time.Second
)

var (
	ErrIndexTooLarge         = errors.New("marketplace index exceeds the size limit")
	ErrInvalidJSON           = errors.New("marketplace index is not valid JSON")
	ErrUnsafeRedirect        = errors.New("marketplace redirect is not a safe HTTPS URL")
	errOfficialMirrorMissing = errors.New("official marketplace mirror does not publish this file")
	emptyOfficialIndexJSON   = json.RawMessage(`{"schemaVersion":0,"plugins":[]}`)
)

// Evaluator is the shared Core marketplace contract, supplied by core.Client.
type Evaluator interface {
	ResolveMarketplaceSource(context.Context, string) (core.MarketplaceSource, error)
	PinMarketplaceSource(ctx context.Context, url, commit string) (core.MarketplaceSource, error)
	ValidateMarketplaceIndex(ctx context.Context, files core.MarketplaceFiles, kind core.MarketplaceSourceKind, platform string, capabilities map[string][]int) (core.MarketplaceIndex, error)
}

// CommitLookup returns the newest commit of ref in repository as a full SHA.
type CommitLookup func(ctx context.Context, repository core.GitHubRepo, ref string) (string, error)

// Service holds a reusable HTTP client. It stores no index inside application resources.
type Service struct {
	core Evaluator
	http *http.Client
	// latest and fallback are set by PinToLatestCommit; with latest nil every file is read
	// from its canonical URL.
	latest   CommitLookup
	fallback func(context.Context, error)

	mirror         MirrorOptions
	mirrorMu       sync.RWMutex
	resolvedOrigin string
	iconMirrors    map[string]string
	// icons is the disk cache ReadIcon uses; the zero value disables it. iconFallback receives
	// the cache's failures and fallbacks.
	icons        IconCache
	iconFallback func(context.Context, error)
}

// New creates a marketplace service. A nil client uses Go's default transport;
// a client can be supplied to apply product network policy or test offline.
func New(evaluator Evaluator, client *http.Client) *Service {
	return &Service{core: evaluator, http: marketplaceHTTPClient(client, fetchTimeout)}
}

// PinToLatestCommit makes s read a GitHub-hosted source at the newest commit latest reports
// rather than at its branch URL, which raw.githubusercontent.com serves from a cache for up to
// five minutes after a push. When the lookup or the pinned read fails, s reads the canonical URL
// and hands the failure to fallback with the fetch's context; fallback must be safe to call from
// any goroutine.
func (s *Service) PinToLatestCommit(latest CommitLookup, fallback func(context.Context, error)) *Service {
	s.latest, s.fallback = latest, fallback
	return s
}

// marketplaceHTTPClient preserves the supplied transport and redirect policy,
// while refusing redirects that would downgrade or embed credentials. A
// positive timeout bounds each request as a whole, keeping a shorter one the
// client sets; zero leaves the client's own.
func marketplaceHTTPClient(client *http.Client, timeout time.Duration) *http.Client {
	if client == nil {
		client = &http.Client{}
	}
	copy := *client
	if timeout > 0 && (copy.Timeout == 0 || copy.Timeout > timeout) {
		copy.Timeout = timeout
	}
	previous := copy.CheckRedirect
	copy.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if !strings.EqualFold(request.URL.Scheme, "https") || request.URL.Host == "" || request.URL.User != nil || len(via) >= maxRedirects {
			return ErrUnsafeRedirect
		}
		if previous != nil {
			return previous(request, via)
		}
		return nil
	}
	return &copy
}

// Snapshot pairs a validated catalog with the canonical source that produced it.
type Snapshot struct {
	Source core.MarketplaceSource
	Index  core.MarketplaceIndex
}

// RecommendationBundle holds a raw marketplace index and its companion workspace recommendations catalog.
type RecommendationBundle struct {
	Source          core.MarketplaceSource
	SourceKind      core.MarketplaceSourceKind
	Index           json.RawMessage
	Recommendations json.RawMessage
}

type httpStatusError int

func (e httpStatusError) Error() string {
	return fmt.Sprintf("marketplace HTTP status %d", int(e))
}

// Fetch resolves a source, downloads a bounded index, and asks Core to validate it.
// Caller supplies the actual host capabilities; Core alone determines availability.
func (s *Service) Fetch(ctx context.Context, input string, kind core.MarketplaceSourceKind, platform string, capabilities map[string][]int) (Snapshot, error) {
	if buildinfo.InstalledChannel() == buildinfo.ChannelAutoBuild && (kind == core.MarketplaceOfficial || input == OfficialIndexURL) {
		// The settings page merges this empty remote result with its offline catalog.
		return Snapshot{}, nil
	}
	source, err := s.core.ResolveMarketplaceSource(ctx, input)
	if err != nil {
		return Snapshot{}, err
	}
	files, err := s.fetchIndexFiles(ctx, input, source)
	if err != nil {
		return Snapshot{}, err
	}
	index, err := s.core.ValidateMarketplaceIndex(ctx, files.MarketplaceFiles, kind, platform, capabilities)
	if err != nil {
		return Snapshot{}, err
	}
	if input == CommunityRepositoryURL {
		s.rememberIcons(index.Plugins)
	}
	for i := range index.Plugins {
		if index.Plugins[i].Unreviewed {
			// The list a plugin was approved from is its own source, so nothing installed from it
			// counts as installed from the reviewed index. It publishes no deltas.
			index.Plugins[i].MarketplaceIndexURL = source.UnreviewedURL
			continue
		}
		index.Plugins[i].MarketplaceIndexURL = source.IndexURL
		index.Plugins[i].MarketplaceDeltasURL = files.deltasURL
	}
	return Snapshot{Source: source, Index: index}, nil
}

// CurrentPlatform is the identifier desktop marketplace indexes use.
func CurrentPlatform() string {
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	return runtime.GOOS + "-" + arch
}

// FetchRemoteVariant reads the installation's recorded index and leaves
// release selection to Core. The source kind comes from the built-in index identity.
func (s *Service) FetchRemoteVariant(ctx context.Context, indexURL string, request core.MarketplaceRemoteVariantRequest, selectVariant func(context.Context, core.MarketplaceRemoteVariantRequest) (core.MarketplaceAvailability, error)) (core.MarketplaceAvailability, error) {
	data, _, err := s.fetchJSON(ctx, indexURL)
	if err != nil {
		return core.MarketplaceAvailability{}, err
	}
	request.Index = data
	request.SourceKind = core.MarketplaceThirdParty
	if indexURL == OfficialIndexURL {
		request.SourceKind = core.MarketplaceOfficial
	}
	return selectVariant(ctx, request)
}

// indexFiles is a source's index with the companions read or found beside it.
type indexFiles struct {
	core.MarketplaceFiles
	// deltasURL is beside the revision the index was read from.
	deltasURL string
}

func (s *Service) fetchIndexFiles(ctx context.Context, input string, source core.MarketplaceSource) (indexFiles, error) {
	fetchGitHub := func(callCtx context.Context) (indexFiles, error) {
		// An index that cannot be read ends the reads of its companions too.
		callCtx, cancel := context.WithCancel(callCtx)
		defer cancel()
		pinned := s.pin(callCtx, input, source)
		// Only the community store publishes these companions; asking every source a user adds
		// would cost each the requests that find nothing.
		unreviewed, dependencies := noCompanion, noCompanion
		if input == CommunityRepositoryURL {
			at := core.MarketplacePinned{}
			if pinned != nil {
				at = *pinned
			}
			unreviewed = s.startCompanion(callCtx, source.UnreviewedURL, at.UnreviewedURL)
			dependencies = s.startCompanion(callCtx, source.DependenciesURL, at.DependenciesURL)
		}
		data, atCommit, err := s.fetchPinnedVersion(callCtx, source.IndexURL, pinnedIndex(pinned))
		if err != nil {
			return indexFiles{}, err
		}
		files := indexFiles{core.MarketplaceFiles{Index: data, Unreviewed: unreviewed(), Dependencies: dependencies()}, source.DeltasURL}
		if atCommit {
			files.deltasURL = pinned.DeltasURL
		}
		return files, nil
	}
	if input == OfficialIndexURL {
		return s.fetchOfficialIndexFiles(ctx, source, fetchGitHub)
	}
	if input != CommunityRepositoryURL || !s.mirror.Enabled {
		return fetchGitHub(ctx)
	}
	fetchCNB := func(callCtx context.Context) (indexFiles, error) {
		callCtx, cancel := context.WithCancel(callCtx)
		defer cancel()
		unreviewed := s.startCompanion(callCtx, CNBCommunityUnreviewedURL, "")
		dependencies := s.startCompanion(callCtx, CNBCommunityDependenciesURL, "")
		data, _, err := s.fetchJSON(callCtx, CNBCommunityIndexURL)
		if err != nil {
			return indexFiles{}, err
		}
		return indexFiles{core.MarketplaceFiles{Index: data, Unreviewed: unreviewed(), Dependencies: dependencies()}, CNBCommunityDeltasURL}, nil
	}

	mode, _ := s.mirrorPolicy()
	switch mode {
	case buildinfo.DownloadSourceGitHub:
		files, err := fetchGitHub(ctx)
		if err == nil {
			s.setResolvedOrigin(buildinfo.DownloadSourceGitHub)
		}
		return files, err
	case buildinfo.DownloadSourceCNB:
		files, err := fetchCNB(ctx)
		if err == nil {
			s.setResolvedOrigin(buildinfo.DownloadSourceCNB)
			return files, nil
		}
		if ctx.Err() != nil {
			return indexFiles{}, ctx.Err()
		}
		s.reportFallback(ctx, fmt.Errorf("read %s: %w", CNBCommunityIndexURL, err))
		files, ghErr := fetchGitHub(ctx)
		if ghErr != nil {
			return indexFiles{}, errors.Join(err, ghErr)
		}
		s.setResolvedOrigin(buildinfo.DownloadSourceGitHub)
		return files, nil
	default:
		origin, files, err := raceMirrorFetch(ctx, fetchGitHub, fetchCNB, s.reportFallback)
		if err != nil {
			return indexFiles{}, err
		}
		s.setResolvedOrigin(origin)
		return files, nil
	}
}

func (s *Service) fetchOfficialIndexFiles(
	ctx context.Context,
	source core.MarketplaceSource,
	fetchGitHub func(context.Context) (indexFiles, error),
) (indexFiles, error) {
	if !s.mirror.Enabled {
		return fetchGitHub(ctx)
	}
	empty := indexFiles{MarketplaceFiles: core.MarketplaceFiles{Index: emptyOfficialIndexJSON}}
	fetchCNB := func(callCtx context.Context) (indexFiles, error) {
		data, _, err := s.fetchJSON(callCtx, CNBOfficialIndexURL)
		if errors.Is(err, httpStatusError(http.StatusNotFound)) {
			// A reachable 404 means CNB does not publish the official index yet; do not
			// treat it as a resolved mirror origin or silently shadow a reachable GitHub.
			return indexFiles{}, errOfficialMirrorMissing
		}
		if err != nil {
			return indexFiles{}, err
		}
		return indexFiles{MarketplaceFiles: core.MarketplaceFiles{Index: data}}, nil
	}
	mode, _ := s.mirrorPolicy()
	switch mode {
	case buildinfo.DownloadSourceGitHub:
		files, err := fetchGitHub(ctx)
		if err == nil {
			s.setResolvedOrigin(buildinfo.DownloadSourceGitHub)
		}
		return files, err
	case buildinfo.DownloadSourceCNB:
		files, err := fetchCNB(ctx)
		if err == nil {
			s.setResolvedOrigin(buildinfo.DownloadSourceCNB)
			return files, nil
		}
		if errors.Is(err, errOfficialMirrorMissing) {
			return empty, nil
		}
		if ctx.Err() != nil {
			return indexFiles{}, ctx.Err()
		}
		s.reportFallback(ctx, fmt.Errorf("read %s: %w", CNBOfficialIndexURL, err))
		files, ghErr := fetchGitHub(ctx)
		if ghErr != nil {
			return indexFiles{}, errors.Join(err, ghErr)
		}
		s.setResolvedOrigin(buildinfo.DownloadSourceGitHub)
		return files, nil
	default:
		origin, files, missing, err := raceOfficialMirrorFetch(ctx, source.IndexURL, empty, fetchGitHub, fetchCNB, officialFallbackGrace, s.reportFallback)
		if err != nil {
			return indexFiles{}, err
		}
		if !missing {
			s.setResolvedOrigin(origin)
		}
		return files, nil
	}
}

// raceOfficialMirrorFetch races GitHub against CNB while keeping a CNB HTTP 404 from
// cancelling a reachable GitHub response or contaminating resolvedOrigin. If CNB answers
// 404 first, GitHub still gets a bounded grace period to return the real remote file before
// falling back to emptyValue.
func raceOfficialMirrorFetch[T any](
	ctx context.Context,
	label string,
	emptyValue T,
	githubFn func(context.Context) (T, error),
	cnbFn func(context.Context) (T, error),
	grace time.Duration,
	reportFallback func(context.Context, error),
) (origin string, value T, missing bool, err error) {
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
		return "", zero, false, ctx.Err()
	}

	if first.err == nil {
		if first.origin == buildinfo.DownloadSourceGitHub {
			cancelCNB()
		} else {
			cancelGH()
		}
		wg.Wait()
		return first.origin, first.value, false, nil
	}

	if first.origin == buildinfo.DownloadSourceCNB && errors.Is(first.err, errOfficialMirrorMissing) {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case second := <-ch:
			wg.Wait()
			if second.err == nil {
				return second.origin, second.value, false, nil
			}
			if ctx.Err() != nil {
				var zero T
				return "", zero, false, ctx.Err()
			}
			if reportFallback != nil && !errors.Is(second.err, context.Canceled) {
				reportFallback(ctx, fmt.Errorf("read %s after CNB 404: %w", label, second.err))
			}
			return "", emptyValue, true, nil
		case <-timer.C:
			cancelGH()
			wg.Wait()
			if ctx.Err() != nil {
				var zero T
				return "", zero, false, ctx.Err()
			}
			if reportFallback != nil {
				reportFallback(ctx, fmt.Errorf("read %s after CNB 404: %w", label, context.DeadlineExceeded))
			}
			return "", emptyValue, true, nil
		case <-ctx.Done():
			cancelGH()
			wg.Wait()
			var zero T
			return "", zero, false, ctx.Err()
		}
	}

	var second mirrorFetchResult[T]
	select {
	case second = <-ch:
	case <-ctx.Done():
		cancelGH()
		cancelCNB()
		wg.Wait()
		var zero T
		return "", zero, false, ctx.Err()
	}
	wg.Wait()

	if second.err == nil {
		if reportFallback != nil && !errors.Is(first.err, context.Canceled) {
			reportFallback(ctx, first.err)
		}
		return second.origin, second.value, false, nil
	}
	if second.origin == buildinfo.DownloadSourceCNB && errors.Is(second.err, errOfficialMirrorMissing) {
		if ctx.Err() != nil {
			var zero T
			return "", zero, false, ctx.Err()
		}
		if reportFallback != nil && !errors.Is(first.err, context.Canceled) {
			reportFallback(ctx, fmt.Errorf("read %s after CNB 404: %w", label, first.err))
		}
		return "", emptyValue, true, nil
	}
	var zero T
	return "", zero, false, errors.Join(first.err, second.err)
}

func noCompanion() json.RawMessage { return nil }

// startCompanion reads a list beside the index being read, so it adds no round trip, and returns
// a function that waits for it. The list is an extra: without it the reviewed plugins still show,
// so a failure is reported and yields nil.
func (s *Service) startCompanion(ctx context.Context, canonical, pinnedURL string) func() json.RawMessage {
	if canonical == "" {
		return noCompanion
	}
	done := make(chan json.RawMessage, 1)
	go func() {
		data, err := s.fetchPinned(ctx, canonical, pinnedURL)
		// A store that has not published the list answers 404.
		if err != nil && err != httpStatusError(http.StatusNotFound) && ctx.Err() == nil {
			s.reportFallback(ctx, fmt.Errorf("read %s: %w", canonical, err))
		}
		if err != nil {
			data = nil
		}
		done <- data
	}()
	return func() json.RawMessage { return <-done }
}

// FetchRecommendationBundle downloads the companion recommendations file first and returns
// ok=false without fetching the index when the marketplace publishes no recommendations (HTTP 404).
func (s *Service) FetchRecommendationBundle(ctx context.Context, input string, kind core.MarketplaceSourceKind) (RecommendationBundle, bool, error) {
	if buildinfo.InstalledChannel() == buildinfo.ChannelAutoBuild && (kind == core.MarketplaceOfficial || input == OfficialIndexURL) {
		return RecommendationBundle{}, false, nil
	}
	source, err := s.core.ResolveMarketplaceSource(ctx, input)
	if err != nil {
		return RecommendationBundle{}, false, err
	}
	if source.RecommendationsURL == "" {
		return RecommendationBundle{}, false, nil
	}
	if (input == CommunityRepositoryURL || input == OfficialIndexURL) && s.mirror.Enabled {
		return s.fetchMirroredRecommendationBundle(ctx, input, source, kind)
	}
	pinned := s.pin(ctx, input, source)
	recBody, err := s.fetchPinned(ctx, source.RecommendationsURL, pinnedRecommendations(pinned))
	if err != nil {
		if err == httpStatusError(http.StatusNotFound) {
			return RecommendationBundle{}, false, nil
		}
		return RecommendationBundle{}, false, err
	}
	indexBody, err := s.fetchPinned(ctx, source.IndexURL, pinnedIndex(pinned))
	if err != nil {
		return RecommendationBundle{}, false, err
	}
	return RecommendationBundle{
		Source:          source,
		SourceKind:      kind,
		Index:           json.RawMessage(indexBody),
		Recommendations: json.RawMessage(recBody),
	}, true, nil
}

type communityRecFetch struct {
	found bool
	index []byte
	recs  []byte
}

func (s *Service) fetchMirroredRecommendationBundle(ctx context.Context, input string, source core.MarketplaceSource, kind core.MarketplaceSourceKind) (RecommendationBundle, bool, error) {
	isOfficial := input == OfficialIndexURL
	cnbRecURL, cnbIndexURL := CNBCommunityRecommendationsURL, CNBCommunityIndexURL
	if isOfficial {
		cnbRecURL, cnbIndexURL = CNBOfficialRecommendationsURL, CNBOfficialIndexURL
	}
	fetchGitHub := func(callCtx context.Context) (communityRecFetch, error) {
		pinned := s.pin(callCtx, input, source)
		recBody, err := s.fetchPinned(callCtx, source.RecommendationsURL, pinnedRecommendations(pinned))
		if err != nil {
			if errors.Is(err, httpStatusError(http.StatusNotFound)) {
				return communityRecFetch{found: false}, nil
			}
			return communityRecFetch{}, err
		}
		indexBody, err := s.fetchPinned(callCtx, source.IndexURL, pinnedIndex(pinned))
		if err != nil {
			return communityRecFetch{}, err
		}
		return communityRecFetch{found: true, index: indexBody, recs: recBody}, nil
	}
	fetchCNB := func(callCtx context.Context) (communityRecFetch, error) {
		recBody, _, err := s.fetchJSON(callCtx, cnbRecURL)
		if err != nil {
			if errors.Is(err, httpStatusError(http.StatusNotFound)) {
				if isOfficial {
					// Keep a CNB 404 from cancelling a reachable GitHub recommendation bundle
					// or marking CNB as the resolved origin.
					return communityRecFetch{}, errOfficialMirrorMissing
				}
				return communityRecFetch{found: false}, nil
			}
			return communityRecFetch{}, err
		}
		indexBody, _, err := s.fetchJSON(callCtx, cnbIndexURL)
		if err != nil {
			return communityRecFetch{}, err
		}
		return communityRecFetch{found: true, index: indexBody, recs: recBody}, nil
	}

	var origin string
	var res communityRecFetch
	var missing bool
	var err error
	mode, _ := s.mirrorPolicy()
	switch mode {
	case buildinfo.DownloadSourceGitHub:
		origin = buildinfo.DownloadSourceGitHub
		res, err = fetchGitHub(ctx)
	case buildinfo.DownloadSourceCNB:
		origin = buildinfo.DownloadSourceCNB
		res, err = fetchCNB(ctx)
		if isOfficial && errors.Is(err, errOfficialMirrorMissing) {
			return RecommendationBundle{}, false, nil
		}
		if err != nil && ctx.Err() == nil {
			s.reportFallback(ctx, fmt.Errorf("read %s: %w", cnbRecURL, err))
			var ghErr error
			res, ghErr = fetchGitHub(ctx)
			if ghErr == nil {
				origin = buildinfo.DownloadSourceGitHub
				err = nil
			} else {
				err = errors.Join(err, ghErr)
			}
		}
	default:
		if isOfficial {
			origin, res, missing, err = raceOfficialMirrorFetch(ctx, source.RecommendationsURL, communityRecFetch{found: false}, fetchGitHub, fetchCNB, officialFallbackGrace, s.reportFallback)
		} else {
			origin, res, err = raceMirrorFetch(ctx, fetchGitHub, fetchCNB, s.reportFallback)
		}
	}
	if err != nil {
		return RecommendationBundle{}, false, err
	}
	if !missing {
		s.setResolvedOrigin(origin)
	}
	if !res.found {
		return RecommendationBundle{}, false, nil
	}
	return RecommendationBundle{
		Source:          source,
		SourceKind:      kind,
		Index:           json.RawMessage(res.index),
		Recommendations: json.RawMessage(res.recs),
	}, true, nil
}

// pin asks for the newest commit of a GitHub-hosted source and has Core place the source's files
// at it. It returns nil, after reporting why, when the lookup or Core fails, and nil without a
// report when s does not pin or the source follows no GitHub branch.
func (s *Service) pin(ctx context.Context, input string, source core.MarketplaceSource) *core.MarketplacePinned {
	if s.latest == nil || source.Revision == nil {
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, commitLookupTimeout)
	commit, err := s.latest(lookupCtx, source.Revision.Repository, source.Revision.Ref)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			s.reportFallback(ctx, fmt.Errorf("look up the newest commit of %s/%s %s: %w", source.Revision.Repository.Owner, source.Revision.Repository.Name, source.Revision.Ref, err))
		}
		return nil
	}
	pinned, err := s.core.PinMarketplaceSource(ctx, input, commit)
	if err == nil && pinned.Pinned == nil {
		err = errors.New("Core placed no file at the commit")
	}
	if err != nil {
		if ctx.Err() == nil {
			s.reportFallback(ctx, fmt.Errorf("pin %s at %s: %w", source.IndexURL, commit, err))
		}
		return nil
	}
	return pinned.Pinned
}

// fetchPinned reads the file at pinnedURL when there is one and at canonical otherwise. A pinned
// read that fails is reported and retried at canonical, except a 404: the commit is the
// repository's newest, so the file is absent from it.
func (s *Service) fetchPinned(ctx context.Context, canonical, pinnedURL string) ([]byte, error) {
	data, _, err := s.fetchPinnedVersion(ctx, canonical, pinnedURL)
	return data, err
}

// fetchPinnedVersion identifies the revision actually read, so optional companions
// can use that exact revision without falling back independently.
func (s *Service) fetchPinnedVersion(ctx context.Context, canonical, pinnedURL string) ([]byte, bool, error) {
	if pinnedURL != "" {
		data, _, err := s.fetchJSON(ctx, pinnedURL)
		if err == nil || err == httpStatusError(http.StatusNotFound) || ctx.Err() != nil {
			return data, true, err
		}
		s.reportFallback(ctx, fmt.Errorf("read %s: %w", pinnedURL, err))
	}
	data, _, err := s.fetchJSON(ctx, canonical)
	return data, false, err
}

func (s *Service) reportFallback(ctx context.Context, err error) {
	if s.fallback != nil {
		s.fallback(ctx, err)
	}
}

func pinnedIndex(pinned *core.MarketplacePinned) string {
	if pinned == nil {
		return ""
	}
	return pinned.IndexURL
}

func pinnedRecommendations(pinned *core.MarketplacePinned) string {
	if pinned == nil {
		return ""
	}
	return pinned.RecommendationsURL
}

func (s *Service) fetchJSON(ctx context.Context, rawURL string) (data []byte, status int, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	if !strings.EqualFold(request.URL.Scheme, "https") || request.URL.Host == "" || request.URL.User != nil {
		return nil, 0, ErrUnsafeRedirect
	}
	response, err := s.http.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, response.StatusCode, httpStatusError(response.StatusCode)
	}
	if response.ContentLength > MaxIndexBytes {
		return nil, response.StatusCode, ErrIndexTooLarge
	}
	data, err = io.ReadAll(io.LimitReader(response.Body, MaxIndexBytes+1))
	if err != nil {
		return nil, response.StatusCode, err
	}
	if len(data) > MaxIndexBytes {
		return nil, response.StatusCode, ErrIndexTooLarge
	}
	if !json.Valid(data) {
		return nil, response.StatusCode, ErrInvalidJSON
	}
	return data, response.StatusCode, nil
}
