package workbench

import (
	"errors"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

func (l *locateCaptureLog) snapshot() []locateLogRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]locateLogRecord, len(l.events))
	copy(out, l.events)
	return out
}

func TestSettingsOpenLinkStartsOperationBeforeOpenURL(t *testing.T) {
	const targetURL = "https://example.invalid/docs"

	t.Run("success", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		h.settle()
		logger := &locateCaptureLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		var (
			called           bool
			openedAddress    string
			opDuringOpen     operation
			eventsDuringOpen []locateLogRecord
		)
		previous := openURL
		openURL = func(address string) error {
			called = true
			openedAddress = address
			opDuringOpen = h.app.op
			eventsDuringOpen = logger.snapshot()
			return nil
		}
		t.Cleanup(func() { openURL = previous })

		h.app.settingsWindowOptions().OpenURL(targetURL)
		h.settle()

		if !called || openedAddress != targetURL {
			t.Fatalf("openURL called=%v address=%q, want true %q", called, openedAddress, targetURL)
		}
		if opDuringOpen.id == "" || opDuringOpen.trigger != "settings.openLink" {
			t.Errorf("op during openURL = %+v, want non-empty id and trigger %q", opDuringOpen, "settings.openLink")
		}
		if !hasPerformedAction(eventsDuringOpen, opDuringOpen.id, "settings.openLink", string(surfaceButton)) {
			t.Errorf("events before openURL = %+v, want app.action.performed for settings.openLink with op %q", eventsDuringOpen, opDuringOpen.id)
		}
		events := logger.snapshot()
		if got := countEvent(events, "app.action.performed"); got != 1 {
			t.Errorf("app.action.performed count = %d, want 1: %+v", got, events)
		}
		if got := countEvent(events, operationFailedEvent); got != 0 {
			t.Errorf("%s count = %d, want 0: %+v", operationFailedEvent, got, events)
		}
		if h.app.op != (operation{}) {
			t.Errorf("h.app.op after settle = %+v, want empty", h.app.op)
		}
		if len(h.app.notifications.list) != 0 {
			t.Errorf("notifications = %+v, want none", h.app.notifications.list)
		}
	})

	for _, tc := range []struct {
		name     string
		lang     i18n.Language
		wantText string
	}{
		{name: "failure/en-US", lang: i18n.English, wantText: "Could not open the link: browser unavailable"},
		{name: "failure/zh-CN", lang: i18n.Chinese, wantText: "无法打开链接：browser unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			h.settle()
			h.app.settings.Language = tc.lang.Code()
			if got := h.app.language(); got != tc.lang {
				t.Fatalf("language = %v, want %v", got, tc.lang)
			}
			logger := &locateCaptureLog{}
			h.app.logSink = logger
			t.Cleanup(func() { h.app.logSink = nil })

			var (
				called           bool
				opDuringOpen     operation
				eventsDuringOpen []locateLogRecord
			)
			previous := openURL
			openURL = func(address string) error {
				called = true
				opDuringOpen = h.app.op
				eventsDuringOpen = logger.snapshot()
				return errors.New("browser unavailable")
			}
			t.Cleanup(func() { openURL = previous })

			h.app.settingsWindowOptions().OpenURL(targetURL)
			h.settle()

			if !called {
				t.Fatal("openURL was not called")
			}
			if opDuringOpen.id == "" || opDuringOpen.trigger != "settings.openLink" {
				t.Errorf("op during openURL = %+v, want non-empty id and trigger %q", opDuringOpen, "settings.openLink")
			}
			if !hasPerformedAction(eventsDuringOpen, opDuringOpen.id, "settings.openLink", string(surfaceButton)) {
				t.Errorf("events before openURL = %+v, want app.action.performed for settings.openLink with op %q", eventsDuringOpen, opDuringOpen.id)
			}
			events := logger.snapshot()
			if got := countEvent(events, "app.action.performed"); got != 1 {
				t.Errorf("app.action.performed count = %d, want 1: %+v", got, events)
			}
			var failed []locateLogRecord
			for _, ev := range events {
				if ev.event == operationFailedEvent {
					failed = append(failed, ev)
				}
			}
			if len(failed) != 1 {
				t.Fatalf("%s count = %d, want 1: %+v", operationFailedEvent, len(failed), events)
			}
			if failed[0].level != core.LevelError || failed[0].fields["operation"] != "settings_open_link" {
				t.Errorf("failed event = %+v, want level ERROR and operation settings_open_link", failed[0])
			}
			if failed[0].op == "" || failed[0].op != opDuringOpen.id {
				t.Errorf("failed event op = %q, want %q", failed[0].op, opDuringOpen.id)
			}
			if h.app.op != (operation{}) {
				t.Errorf("h.app.op after settle = %+v, want empty", h.app.op)
			}
			if len(h.app.notifications.list) != 1 {
				t.Fatalf("notifications count = %d, want 1: %+v", len(h.app.notifications.list), h.app.notifications.list)
			}
			notice := h.app.notifications.list[0]
			if notice.kind != ui.ToastError {
				t.Errorf("notice.kind = %v, want ToastError", notice.kind)
			}
			if notice.op == "" || notice.op != opDuringOpen.id {
				t.Errorf("notice.op = %q, want %q", notice.op, opDuringOpen.id)
			}
			wantLocalized := i18n.SharedFormat(tc.lang, "desktop.settings.openLinkFailed", map[string]string{"reason": "browser unavailable"})
			if wantLocalized != tc.wantText {
				t.Errorf("desktop.settings.openLinkFailed = %q, want %q", wantLocalized, tc.wantText)
			}
			if notice.text != tc.wantText {
				t.Errorf("notice.text = %q, want %q", notice.text, tc.wantText)
			}
		})
	}
}

func hasPerformedAction(events []locateLogRecord, op, action, surface string) bool {
	for _, ev := range events {
		if ev.event == "app.action.performed" && ev.level == core.LevelInfo &&
			ev.op == op && ev.fields["action"] == action && ev.fields["surface"] == surface {
			return true
		}
	}
	return false
}

func countEvent(events []locateLogRecord, name string) int {
	n := 0
	for _, ev := range events {
		if ev.event == name {
			n++
		}
	}
	return n
}
