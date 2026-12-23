package main

import (
	"encoding/json"
	"testing"
)

func TestSettingsConfigureAndShellChoices(t *testing.T) {
	s := newSettingsSession()
	if rc := s.configure([]byte("[]")); rc != invalid {
		t.Fatalf("non-object config returned %d, want %d", rc, invalid)
	}
	raw := []byte(`{
		"title": "Terminal",
		"badge": "Motty",
		"shellsLoaded": true,
		"shells": [{"path": "/bin/zsh", "label": "zsh"}, {"path": "/bin/bash", "label": "bash"}],
		"shellAutoLabel": "Automatic (zsh)",
		"shellMissingLabel": "/opt/missing (not found)",
		"shell": "/opt/missing",
		"scrollback": {"value": 10000, "min": 100, "max": 100000, "default": 10000, "step": 500},
		"cursor": {"shape": "bar", "thickness": "thin"}
	}`)
	if rc := s.configure(raw); rc != ok {
		t.Fatalf("configure failed: %d", rc)
	}
	values, labels, sel := s.shellOptions()
	if len(values) != 4 || sel != 3 || values[3] != "/opt/missing" || labels[3] != "/opt/missing (not found)" {
		t.Fatalf("unexpected shell options: values=%v labels=%v sel=%d", values, labels, sel)
	}
	patch := s.applyEvents(settingsEventState{shellChanged: true, shellIndex: 1})
	var p settingsPatch
	if err := json.Unmarshal(patch, &p); err != nil || p.Shell == nil || *p.Shell != "/bin/zsh" {
		t.Fatalf("unexpected shell patch: %s (%v)", patch, err)
	}
}

func TestSettingsBehaviorScrollbackAndCursorPatches(t *testing.T) {
	s := newSettingsSession()
	if rc := s.configure([]byte(`{"scrollback":{"value":2000,"min":500,"max":5000,"default":10000,"step":500},"optionAsMetaOffered":true}`)); rc != ok {
		t.Fatalf("configure failed: %d", rc)
	}
	if patch := s.applyEvents(settingsEventState{shellIntegrationChanged: true, shellIntegrationOn: false}); string(patch) != `{"behavior":{"disableShellIntegration":true}}` {
		t.Fatalf("unexpected behavior patch: %s", patch)
	}
	if patch := s.applyEvents(settingsEventState{scrollbackLessClicked: true}); string(patch) != `{"scrollback":1500}` {
		t.Fatalf("unexpected scrollback less patch: %s", patch)
	}
	if patch := s.applyEvents(settingsEventState{scrollbackMoreClicked: true}); string(patch) != `{"scrollback":2000}` {
		t.Fatalf("unexpected scrollback more patch: %s", patch)
	}
	if patch := s.applyEvents(settingsEventState{scrollbackTextChanged: true, scrollbackTextFocused: true, scrollbackText: "3200", scrollbackTextSubmitted: true}); string(patch) != `{"scrollback":3200}` {
		t.Fatalf("unexpected scrollback submit patch: %s", patch)
	}
	if patch := s.applyEvents(settingsEventState{scrollbackTextChanged: true, scrollbackTextFocused: false, scrollbackText: "not-a-number"}); patch != nil || s.scrollbackText != "3200" {
		t.Fatalf("invalid scrollback text should revert without patch: patch=%s text=%q", patch, s.scrollbackText)
	}
	if patch := s.applyEvents(settingsEventState{cursorShapeChanged: true, cursorShapeIndex: 2, cursorThicknessChanged: true, cursorThicknessIndex: 2}); string(patch) != `{"cursor":{"shape":"underline","thickness":"thick"}}` {
		t.Fatalf("unexpected cursor patch: %s", patch)
	}
}
