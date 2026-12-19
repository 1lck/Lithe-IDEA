package settingswindow

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

func nativeReviewWindow(opts Options, values Values) *window {
	w := newWindow(NewController(opts), values)
	w.startPluginInstall("dev.lithe.test.panel", false)
	digest := strings.Repeat("13ab", 16)
	review := newPluginInstallReview("1.0.0", plugintrust.Review{
		Permissions: []string{"ui.contribute"},
		Programs:    []json.RawMessage{json.RawMessage(`{"kind":"nativeView","library":"lib/panel.so","sha256":"` + digest + `"}`)},
	})
	w.install.review.Store(review)
	return w
}

func TestNativeInstallReviewShowsRiskBeforeExpansion(t *testing.T) {
	digest := strings.Repeat("13ab", 16)
	d := openWindow(t, nativeReviewWindow(Options{}, Values{}))
	var lines []string
	for _, label := range d.driver.Snapshot().Labels {
		lines = append(lines, strings.TrimSpace(label.Value))
	}
	if !strings.Contains(strings.Join(lines, " "), i18n.Shared(i18n.English, "desktop.nativeView.install")) || !d.textContaining("lib/panel.so") || !d.textContaining(digest) {
		t.Fatalf("native approval details hidden: %+v", d.driver.Snapshot().Labels)
	}
}
