package settingswindow

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

type nativeRegionSource struct {
	regionSource
	t *testing.T
}

func (s *nativeRegionSource) Load(context.Context, string, i18n.Language) (pluginservice.SettingsEditor, error) {
	e := regionEditor()
	r := e.Snapshot.State.Region
	r.View = nil
	r.NativeView = &core.PluginNativeView{Library: "lib/region.so", SHA256: strings.Repeat("ab", 32)}
	return e, nil
}
func (s *nativeRegionSource) NativeCandidate(pluginservice.NativeSource) bool { return false }
func (s *nativeRegionSource) ResolveNative(context.Context, pluginservice.NativeSource, pluginservice.NativeConsent) (pluginservice.NativeAdmission, error) {
	s.t.Error("resolved before consent")
	return pluginservice.NativeAdmission{}, context.Canceled
}
func (s *nativeRegionSource) RecordOperation(context.Context, core.PluginOperation) {
	s.t.Error("recorded before consent")
}
func TestNativeSettingsRegionConsentAndClose(t *testing.T) {
	w, d := installedRegionWindow(t, &nativeRegionSource{t: t}, nil)
	displayPath := filepath.Join("lib", "region.so")
	d.until("native region consent", func() bool {
		return d.text(displayPath) && d.has(i18n.Shared(i18n.English, "desktop.nativeView.allow"))
	})
	if w.region == nil || w.region.native == nil || w.region.session != nil || w.region.images != nil {
		t.Fatal("expected only a native region")
	}
	w.closeRegion()
	w.closeRegion()
	if w.region != nil {
		t.Fatal("region retained after close")
	}
}
