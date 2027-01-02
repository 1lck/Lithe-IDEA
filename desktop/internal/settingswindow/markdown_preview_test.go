package settingswindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

func TestMarkdownBarsIndependent(t *testing.T) {
	var got [2]bool
	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English }, SystemLanguage: i18n.English,
		SetMarkdownBars: func(hide, top bool) { got = [2]bool{hide, top} },
	}), Values{Language: "en"})
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Height = 900 })
	d.selectTab(tabLabel("desktop.settings.tabs.markdown"))
	floating := i18n.Shared(i18n.English, "settings.editor.markdownFloatingBar")
	top := i18n.Shared(i18n.English, "settings.editor.markdownToolbar")
	if !d.hit(floating).Checked || d.hit(top).Checked {
		t.Fatal("incorrect defaults")
	}
	for i, label := range []string{top, floating, top, floating} {
		d.click(label)
		d.pump()
		if got != [2]bool{i == 1 || i == 2, i < 2} || d.hit(floating).Checked == got[0] || d.hit(top).Checked != got[1] {
			t.Fatalf("step %d: %v", i, got)
		}
	}
}

func TestMarkdownPreviewSettingsTogglesRemoteImages(t *testing.T) {
	var changes []bool
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		SetDisableMarkdownRemoteImages: func(disabled bool) {
			changes = append(changes, disabled)
		},
	}), Values{Language: "en"})
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Height = 900 })
	d.selectTab(tabLabel("desktop.settings.tabs.markdown"))

	remoteLabel := i18n.Shared(i18n.English, "settings.editor.markdownLoadRemoteImages")
	nativeLabel := i18n.Shared(i18n.English, "settings.editor.markdownNativePreview")
	helpText := i18n.Shared(i18n.English, "settings.editor.markdownLoadRemoteImagesHelp")
	if !d.has(nativeLabel) || !d.has(remoteLabel) {
		t.Fatalf("Markdown tab missing switches: native=%v remote=%v", d.has(nativeLabel), d.has(remoteLabel))
	}
	if !d.hit(remoteLabel).Checked {
		t.Fatal("network image loading should default to enabled")
	}

	d.click(remoteLabel)
	d.pump()
	if d.hit(remoteLabel).Checked || !w.sess.values.DisableMarkdownRemoteImages {
		t.Fatalf("toggling off failed: checked=%v disabled=%v", d.hit(remoteLabel).Checked, w.sess.values.DisableMarkdownRemoteImages)
	}
	if len(changes) != 1 || !changes[0] {
		t.Fatalf("expected callback [true], got %v", changes)
	}

	// Verify ⓘ info button exposes the network-image help copy on hover.
	infoHit := d.hintHit(helpText)
	if infoHit.Label != i18n.Shared(i18n.English, "native.moreInformation") {
		t.Fatalf("info accessibility = %+v", infoHit)
	}
	if d.showsHelp(helpText) {
		t.Fatal("help text should not be permanently visible")
	}
	ix, iy := infoHit.Bounds.X+infoHit.Bounds.Width/2, infoHit.Bounds.Y+infoHit.Bounds.Height/2
	if err := d.driver.Move(ix, iy); err != nil {
		t.Fatal(err)
	}
	if !d.showsHelp(helpText) {
		t.Fatalf("hovering info button did not display help text %q", helpText)
	}
	// Multi-line tooltips center vertically beside the glyph, so check right-side placement.
	foundRight := false
	for _, text := range d.driver.Snapshot().Texts {
		if len(text.Value) >= 8 && len(helpText) >= len(text.Value) && helpText[:len(text.Value)] == text.Value {
			if text.Bounds.X >= infoHit.Bounds.X+infoHit.Bounds.Width {
				foundRight = true
			}
		}
	}
	if !foundRight {
		t.Fatalf("hovering info button did not open help to the right of glyph %v", infoHit.Bounds)
	}

	// Re-open with persisted disabled state.
	var reopenedChanges []bool
	reopened := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		SetDisableMarkdownRemoteImages: func(disabled bool) {
			reopenedChanges = append(reopenedChanges, disabled)
		},
	}), Values{Language: "en", DisableMarkdownRemoteImages: true})
	reopened.sess.page = pageGeneral
	d2 := openWindow(t, reopened, func(c *app.Config) { c.Height = 900 })
	d2.selectTab(tabLabel("desktop.settings.tabs.markdown"))
	if d2.hit(remoteLabel).Checked {
		t.Fatal("persisted DisableMarkdownRemoteImages=true should render switch off")
	}
	d2.click(remoteLabel)
	d2.pump()
	if !d2.hit(remoteLabel).Checked || reopened.sess.values.DisableMarkdownRemoteImages {
		t.Fatalf("toggling on failed: checked=%v disabled=%v", d2.hit(remoteLabel).Checked, reopened.sess.values.DisableMarkdownRemoteImages)
	}
	if len(reopenedChanges) != 1 || reopenedChanges[0] {
		t.Fatalf("expected callback [false], got %v", reopenedChanges)
	}

	// Restore Defaults resets DisableMarkdownRemoteImages back to false (network images on).
	d2.click(remoteLabel)
	d2.pump()
	if !reopened.sess.values.DisableMarkdownRemoteImages {
		t.Fatal("expected DisableMarkdownRemoteImages=true before Restore Defaults")
	}
	d2.click(i18n.For(i18n.English).Settings.RestoreDefaults)
	d2.pump()
	if !d2.hit(remoteLabel).Checked || reopened.sess.values.DisableMarkdownRemoteImages {
		t.Fatalf("Restore Defaults did not re-enable remote images: checked=%v disabled=%v", d2.hit(remoteLabel).Checked, reopened.sess.values.DisableMarkdownRemoteImages)
	}
	if len(reopenedChanges) != 3 || reopenedChanges[2] {
		t.Fatalf("expected Restore Defaults callback [false true false], got %v", reopenedChanges)
	}
}

func TestMarkdownNativePreviewRestoreDefaults(t *testing.T) {
	var changes []bool
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		SetMarkdownNativePreview: func(native bool) {
			changes = append(changes, native)
		},
	}), Values{Language: "en"})
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Height = 900 })
	d.selectTab(tabLabel("desktop.settings.tabs.markdown"))

	nativeLabel := i18n.Shared(i18n.English, "settings.editor.markdownNativePreview")
	nativeHelp := i18n.Shared(i18n.English, "settings.editor.markdownNativePreviewHelp")
	if d.hit(nativeLabel).Checked {
		t.Fatal("native Markdown preview should default to disabled")
	}

	d.click(nativeLabel)
	d.pump()
	if info := d.hintHit(nativeHelp); info.Label != i18n.Shared(i18n.English, "native.moreInformation") {
		t.Fatalf("native info accessibility = %+v", info)
	}
	if !d.hit(nativeLabel).Checked || !w.sess.values.MarkdownNativePreview {
		t.Fatalf("toggling on failed: checked=%v native=%v", d.hit(nativeLabel).Checked, w.sess.values.MarkdownNativePreview)
	}
	if len(changes) != 1 || !changes[0] {
		t.Fatalf("expected callback [true], got %v", changes)
	}

	d.click(i18n.For(i18n.English).Settings.RestoreDefaults)
	d.pump()
	if d.hit(nativeLabel).Checked || w.sess.values.MarkdownNativePreview {
		t.Fatalf("Restore Defaults did not reset native preview: checked=%v native=%v", d.hit(nativeLabel).Checked, w.sess.values.MarkdownNativePreview)
	}
	if len(changes) != 2 || changes[1] {
		t.Fatalf("expected Restore Defaults callback [true false], got %v", changes)
	}
}

func TestMarkdownHeadingNumbersRestoreDefaults(t *testing.T) {
	var changes []bool
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		SetMarkdownHeadingNumbers: func(on bool) {
			changes = append(changes, on)
		},
	}), Values{Language: "en"})
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Height = 900 })
	d.selectTab(tabLabel("desktop.settings.tabs.markdown"))

	label := i18n.Shared(i18n.English, "settings.editor.markdownHeadingNumbers")
	help := i18n.Shared(i18n.English, "settings.editor.markdownHeadingNumbersHelp")
	if d.hit(label).Checked {
		t.Fatal("heading numbers should default to disabled")
	}
	d.click(label)
	d.pump()
	if info := d.hintHit(help); info.Label != i18n.Shared(i18n.English, "native.moreInformation") {
		t.Fatalf("heading numbers info accessibility = %+v", info)
	}
	if !d.hit(label).Checked || !w.sess.values.MarkdownHeadingNumbers {
		t.Fatalf("toggling heading numbers on failed: checked=%v val=%v", d.hit(label).Checked, w.sess.values.MarkdownHeadingNumbers)
	}
	d.click(i18n.For(i18n.English).Settings.RestoreDefaults)
	d.pump()
	if d.hit(label).Checked || w.sess.values.MarkdownHeadingNumbers {
		t.Fatalf("Restore Defaults did not reset heading numbers: checked=%v val=%v", d.hit(label).Checked, w.sess.values.MarkdownHeadingNumbers)
	}
	if len(changes) != 2 || !changes[0] || changes[1] {
		t.Fatalf("expected callbacks [true false], got %v", changes)
	}
}

func TestMarkdownWritingModesIndependentAndRestoreDefaults(t *testing.T) {
	var got [2]bool
	var calls [][2]bool
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		SetMarkdownWritingModes: func(focus, typewriter bool) {
			got = [2]bool{focus, typewriter}
			calls = append(calls, got)
		},
	}), Values{Language: "en"})
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Height = 900 })
	d.selectTab(tabLabel("desktop.settings.tabs.markdown"))

	focusLabel := i18n.Shared(i18n.English, "settings.editor.markdownFocusMode")
	focusHelp := i18n.Shared(i18n.English, "settings.editor.markdownFocusModeHelp")
	typewriterLabel := i18n.Shared(i18n.English, "settings.editor.markdownTypewriterMode")
	typewriterHelp := i18n.Shared(i18n.English, "settings.editor.markdownTypewriterModeHelp")

	if d.hit(focusLabel).Checked || d.hit(typewriterLabel).Checked {
		t.Fatal("focus and typewriter modes should default to off")
	}
	if info := d.hintHit(focusHelp); info.Label != i18n.Shared(i18n.English, "native.moreInformation") {
		t.Fatalf("focus mode info accessibility = %+v", info)
	}
	if info := d.hintHit(typewriterHelp); info.Label != i18n.Shared(i18n.English, "native.moreInformation") {
		t.Fatalf("typewriter mode info accessibility = %+v", info)
	}

	d.click(focusLabel)
	d.pump()
	if got != [2]bool{true, false} || !d.hit(focusLabel).Checked || d.hit(typewriterLabel).Checked {
		t.Fatalf("after enabling focus: got=%v focus=%v typewriter=%v", got, d.hit(focusLabel).Checked, d.hit(typewriterLabel).Checked)
	}

	d.click(typewriterLabel)
	d.pump()
	if got != [2]bool{true, true} || !d.hit(focusLabel).Checked || !d.hit(typewriterLabel).Checked {
		t.Fatalf("after enabling both: got=%v", got)
	}

	d.click(i18n.For(i18n.English).Settings.RestoreDefaults)
	d.pump()
	if got != [2]bool{false, false} || d.hit(focusLabel).Checked || d.hit(typewriterLabel).Checked {
		t.Fatalf("Restore Defaults did not reset writing modes: got=%v calls=%v", got, calls)
	}
}
