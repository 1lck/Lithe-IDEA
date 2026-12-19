package workbench

import (
	"context"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// The marketplace uses Core's public request plans and the default HTTP transport,
// independently of the window's GitHub account and its credentials.
func marketplaceGitHubClient(kernel Kernel) *githubapi.Client {
	planner, ok := kernel.(githubapi.Planner)
	if !ok {
		return nil
	}
	return githubapi.New(planner)
}

// pinnedMarketplace is the marketplace service of the reads a user waits on: the plugin page
// and the automatic updates. It reads a GitHub-hosted index at the newest commit, which a
// one-request anonymous lookup finds, so a release that has just reached the store shows at
// once rather than after raw.githubusercontent.com's branch cache expires. A failed lookup or
// pinned read is logged and the canonical index read instead.
func (a *App) pinnedMarketplace() *marketplace.Service {
	service := marketplace.New(a.kernel, nil).WithMirror(a.marketplaceMirrorOptions())
	client := marketplaceGitHubClient(a.kernel)
	if client == nil {
		return service
	}
	return service.PinToLatestCommit(func(ctx context.Context, repository core.GitHubRepo, ref string) (string, error) {
		// latestCommit needs no account: Core plans it without the token, so none is passed.
		raw, err := client.Do(ctx, core.GitHubRequest{Operation: "latestCommit", Repository: &repository, Ref: ref}, "")
		if err != nil {
			return "", err
		}
		return githubapi.DecodeLatestCommit(raw)
	}, func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "plugin_marketplace_pin", err)
	})
}

// useMarketplaceIconCache lets service keep the icons of the plugin lists in the user cache, so
// they show on the next start without a request. The directory is resolved here, once per
// window, and never lies in the installed package. When the system has no cache directory the
// service reads the network on every visit and the cause is logged.
func (a *App) useMarketplaceIconCache(service *marketplace.Service) *marketplace.Service {
	cache, err := marketplace.UserIconCache()
	if err != nil {
		a.backgroundFailed("plugin_icon_cache", err)
		return service
	}
	// The settings window reads icons from its own jobs, which run no action of this window,
	// so the cache's fallbacks are written under no operation, as the icon errors are.
	return service.UseIconCache(cache, func(_ context.Context, err error) {
		a.backgroundFailedIn(context.Background(), "plugin_icon_cache", err)
	})
}

// pluginReleases lists the releases source names for the Installed tab's changelog, newest
// first: Core filters them by the source's tag prefix. A repository GitHub does not host is not
// an error: supported is false and the tab links to the repository instead. The request is
// anonymous, like the index pin, so it works signed out.
func (a *App) pluginReleases(ctx context.Context, source settingswindow.PluginReleaseSource) ([]settingswindow.PluginRelease, bool, error) {
	kernel, ok := a.kernel.(interface {
		GitHubParseRemote(ctx context.Context, remoteURL string) (core.GitHubRepo, error)
	})
	client := marketplaceGitHubClient(a.kernel)
	if !ok || client == nil {
		return nil, false, nil
	}
	repo, err := kernel.GitHubParseRemote(ctx, source.Repository)
	var refused *core.Error
	// log-exempt: 预期的缺失：Core 认不出的地址不是 GitHub 仓库，没有可读的 Releases，页面改为给出仓库链接。
	if errors.As(err, &refused) && refused.Code == core.CodeInvalidRequest {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	request := core.GitHubRequest{Operation: "listReleases", Repository: &repo}
	if source.Filtered {
		request.TagPrefix = &source.TagPrefix
	}
	raw, err := client.Do(ctx, request, "")
	if err != nil {
		return nil, true, err
	}
	items, err := githubapi.DecodeReleases(raw)
	if err != nil {
		return nil, true, err
	}
	releases := make([]settingswindow.PluginRelease, len(items))
	for i, item := range items {
		// An unreadable time leaves the date out; the release is still listed.
		published, _ := time.Parse(time.RFC3339, item.PublishedAt)
		releases[i] = settingswindow.PluginRelease{
			Tag: item.TagName, Version: item.Version, Name: item.Name, Notes: item.Body,
			Published: published, Prerelease: item.Prerelease, URL: item.URL,
		}
	}
	return releases, true, nil
}
