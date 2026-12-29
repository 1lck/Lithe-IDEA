package main

import (
	"encoding/json"
	"testing"
)

func TestFontCardKeepsAutomaticValuesAndDraft(t *testing.T) {
	s := newSettingsSession()
	raw := []byte(`{"font":{"size":13,"weight":400},"fontFamilies":["","Example Mono"],"fontsLoaded":true,"fontPages":2}`)
	if s.configure(raw) != ok {
		t.Fatal("font configure failed")
	}
	apply := func(ev fontEvents) string { return string(s.applyEvents(settingsEventState{fontEvents: ev})) }
	if got := apply(fontEvents{weightChanged: true, weightFocused: true, weight: "535"}); got != "" {
		t.Fatal(got)
	}
	if s.configure(raw) != ok || !s.weightField.editing || s.weightField.text != "535" {
		t.Fatal("reconfigure lost the draft")
	}
	got := apply(fontEvents{familyChanged: true, familyIndex: 1, sizeChanged: true, sizeIndex: 10, ligaturesChanged: true, ligaturesOn: true})
	var p settingsPatch
	if err := json.Unmarshal([]byte(got), &p); err != nil {
		t.Fatal(err)
	}
	want := settingsFont{Family: "Example Mono", Size: 16, Weight: 535, Ligatures: true}
	if p.Font == nil || *p.Font != want {
		t.Fatalf("focus loss and other controls: %s", got)
	}
	if got := apply(fontEvents{pageDelta: 1}); got != `{"fontPage":1}` {
		t.Fatal(got)
	}
	for _, ev := range []fontEvents{{sizeChanged: true, sizeIndex: -1}, {spacingChanged: true, spacingIndex: 22}, {familyChanged: true, familyIndex: 2}, {weightChanged: true, weightSubmitted: true, weight: "901"}, {weightChanged: true, weightSubmitted: true, weight: "-"}} {
		if got := apply(ev); got != "" || s.cfg.Font != want {
			t.Fatalf("invalid edit %+v wrote %q", ev, got)
		}
	}
	for _, spacing := range []float32{1, 1.1, 2.5, 3, 0} {
		got := apply(fontEvents{spacingChanged: true, spacingIndex: spacingIndex(spacing)})
		if got == "" || s.cfg.Font.LineSpacing != spacing {
			t.Fatalf("spacing %g: %s", spacing, got)
		}
	}
	if got := apply(fontEvents{familyChanged: true}); got == "" || s.cfg.Font.Family != "" {
		t.Fatal("automatic family was saved as an explicit name")
	}
}
