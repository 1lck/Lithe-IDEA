package settingswindow

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/vivaui/viva/app"
)

// TestPluginBackgroundUpdateSilentlyAppliesUnchangedGrants starts an update from the
// Installed tab and verifies it runs in the background without download or review modals,
// keeps running after switching pages, and reuses the installed approval.
func TestPluginBackgroundUpdateSilentlyAppliesUnchangedGrants(t *testing.T) {
	f := newUpdateAllFixture()
	w := f.window()
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabInstalled
	w.installed.selected = "dev.lithe.test.alpha"
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the marketplace index", func() bool { return w.market.status == marketReady })
	d.pump()

	updateLabel := i18n.SharedFormat(i18n.English, "native.updateTo.variant2", map[string]string{"arg1": "2.0.0"})
	d.click(updateLabel)
	fb := f.getFeedback(t, d, "dev.lithe.test.alpha")
	if !fb.ReuseInstalledApproval {
		t.Fatal("background update did not opt into reusing the installed approval")
	}
	if dialog := w.install; dialog == nil || !dialog.background || dialog.open {
		t.Fatalf("update dialog = %+v, want an unpresented background update", dialog)
	}
	d.pump()
	if d.text(i18n.Shared(i18n.English, "desktop.marketplace.downloadTitle")) ||
		d.text(i18n.Shared(i18n.English, "desktop.marketplace.reviewTitle")) {
		t.Fatal("background update presented a blocking download or review modal")
	}

	d.click(updateLabel)
	if fb.Context.Err() != nil {
		t.Fatal("a second update click cancelled the background update")
	}

	// Verification and download may continue while the user visits another settings page.
	w.selectSettingsPage(pageGeneral, "")
	d.pump()
	fb.Progress(marketplace.ArchiveProgress{Received: 10, Total: 100})
	fb.Preparing()
	d.pump()
	select {
	case <-fb.Context.Done():
		t.Fatal("switching pages cancelled the background update")
	default:
	}
	if d.text(i18n.Shared(i18n.English, "desktop.marketplace.downloadTitle")) ||
		d.text(i18n.Shared(i18n.English, "desktop.marketplace.reviewTitle")) {
		t.Fatal("progress presented a blocking modal")
	}

	decision := make(chan bool, 1)
	go func() {
		decision <- fb.Review("2.0.0", plugintrust.Review{
			Permissions: []string{"languageServer.launch"},
		}, true)
	}()
	select {
	case approved := <-decision:
		if !approved {
			t.Fatal("reused approval did not authorize the silent update")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("silent update waited for user authorization")
	}
	d.pump()
	if d.text(i18n.Shared(i18n.English, "desktop.marketplace.reviewTitle")) {
		t.Fatal("silent update presented a review modal")
	}
	fb.Finish(false)
	d.pump()
	if w.install != nil {
		t.Fatal("silent update left a finished install dialog behind")
	}
}

// TestPluginBackgroundUpdateRequiresAuthorizationForNewGrants verifies that an update
// adding permissions pauses for the review modal and hides again after confirmation.
func TestPluginBackgroundUpdateRequiresAuthorizationForNewGrants(t *testing.T) {
	for _, action := range []string{"confirm", "cancel"} {
		t.Run(action, func(t *testing.T) {
			f := newUpdateAllFixture()
			w := f.window()
			w.sess.page = pagePlugins
			w.pluginTab = pluginTabInstalled
			w.installed.selected = "dev.lithe.test.beta"
			d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
			d.until("the marketplace index", func() bool { return w.market.status == marketReady })
			d.pump()

			updateLabel := i18n.SharedFormat(i18n.English, "native.updateTo.variant2", map[string]string{"arg1": "2.0.0"})
			d.click(updateLabel)
			fb := f.getFeedback(t, d, "dev.lithe.test.beta")

			decision := make(chan bool, 1)
			done := make(chan struct{})
			go func() {
				defer close(done)
				decision <- fb.Review("2.0.0", plugintrust.Review{
					Permissions: []string{"example.beta.write"},
					Programs:    []json.RawMessage{json.RawMessage(`{"kind":"packagedBackend","path":"bin/beta"}`)},
				}, false)
			}()
			t.Cleanup(func() {
				w.dismissPluginInstall()
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Error("review worker did not exit")
				}
			})

			d.until("the new-permission review", func() bool {
				return d.text(i18n.Shared(i18n.English, "desktop.marketplace.reviewTitle")) && d.text("example.beta.write")
			})
			select {
			case <-decision:
				t.Fatal("update authorized without waiting for the user")
			default:
			}
			if action == "confirm" {
				d.click(i18n.Shared(i18n.English, "desktop.marketplace.confirmInstall"))
				select {
				case approved := <-decision:
					if !approved {
						t.Fatal("confirm did not authorize the update")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("confirm did not unblock the update")
				}
				d.pump()
				if d.text(i18n.Shared(i18n.English, "desktop.marketplace.reviewTitle")) ||
					d.text(i18n.Shared(i18n.English, "settings.general.installing")) {
					t.Fatal("confirmed background update kept a blocking modal open")
				}
				fb.Finish(false)
				d.pump()
				if w.install != nil {
					t.Fatal("confirmed background update left a finished install dialog behind")
				}
			} else {
				d.click(i18n.Shared(i18n.English, "desktop.marketplace.cancel"))
				select {
				case approved := <-decision:
					if approved {
						t.Fatal("cancel authorized the update")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("cancel did not unblock the review")
				}
			}
		})
	}
}

// TestPluginBackgroundUpdateFailureAllowsRetry checks that a failed background update
// surfaces its failure with a retry that starts another background attempt.
func TestPluginBackgroundUpdateFailureAllowsRetry(t *testing.T) {
	f := newUpdateAllFixture()
	w := f.window()
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabInstalled
	w.installed.selected = "dev.lithe.test.delta"
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the marketplace index", func() bool { return w.market.status == marketReady })
	d.pump()

	updateLabel := i18n.SharedFormat(i18n.English, "native.updateTo.variant2", map[string]string{"arg1": "2.0.0"})
	d.click(updateLabel)
	fb := f.getFeedback(t, d, "dev.lithe.test.delta")
	fb.Failure(errors.New("network"))
	fb.Finish(true)
	d.until("the failed update dialog", func() bool {
		return d.text(i18n.Shared(i18n.English, "desktop.marketplace.installFailed"))
	})
	d.click(i18n.Shared(i18n.English, "ui.retry"))
	retry := f.getFeedback(t, d, "dev.lithe.test.delta")
	if !retry.ReuseInstalledApproval {
		t.Fatal("retry did not start another background update")
	}
	if retry.Context == fb.Context {
		t.Fatal("retry reused the failed update context")
	}
	d.pump()
	if d.text(i18n.Shared(i18n.English, "desktop.marketplace.installFailed")) {
		t.Fatal("retry kept the old failure modal open")
	}
	retry.Finish(false)
	d.pump()
	if w.install != nil {
		t.Fatal("successful retry left an install dialog behind")
	}
}
