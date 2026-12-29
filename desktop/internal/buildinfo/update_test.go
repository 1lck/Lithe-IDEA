package buildinfo

import "testing"

func TestDownloadSourceHelpers(t *testing.T) {
	if got := KnownDownloadSource("  CNB "); got != DownloadSourceCNB {
		t.Fatalf("KnownDownloadSource(CNB) = %q, want %q", got, DownloadSourceCNB)
	}
	if got := KnownDownloadSource("github"); got != DownloadSourceGitHub {
		t.Fatalf("KnownDownloadSource(github) = %q, want %q", got, DownloadSourceGitHub)
	}
	if got := KnownDownloadSource("other"); got != DownloadSourceAuto {
		t.Fatalf("KnownDownloadSource(other) = %q, want empty", got)
	}
	if got := FeedURLForSource(ChannelStable, DownloadSourceCNB); got != CNBStableFeedURL {
		t.Fatalf("CNB stable feed = %q, want %q", got, CNBStableFeedURL)
	}
	if got := FeedURLForSource(ChannelAutoBuild, DownloadSourceCNB); got != CNBAutoBuildFeedURL {
		t.Fatalf("CNB autobuild feed = %q, want %q", got, CNBAutoBuildFeedURL)
	}
	if got := FeedURLForSource(ChannelStable, DownloadSourceGitHub); got != StableFeedURL {
		t.Fatalf("GitHub stable feed = %q, want %q", got, StableFeedURL)
	}
	if got := DownloadsURLForSource(DownloadSourceCNB); got != CNBDownloadsURL {
		t.Fatalf("CNB downloads URL = %q, want %q", got, CNBDownloadsURL)
	}
	if got := DownloadsURLForSource(DownloadSourceAuto); got != DownloadsURL {
		t.Fatalf("Auto downloads URL = %q, want %q", got, DownloadsURL)
	}
}
