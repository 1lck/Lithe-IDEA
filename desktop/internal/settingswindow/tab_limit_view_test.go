package settingswindow

import (
	"slices"
	"strconv"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func scrollToEditorControl(t *testing.T, d *windowDriver, label string) {
	t.Helper()
	for range 12 {
		if d.has(label) {
			return
		}
		if err := d.driver.Scroll(gfx.ScrollEvent{X: 700, Y: 400, DeltaY: 180, Precise: true}); err != nil {
			t.Fatal(err)
		}
		d.pump()
	}
	t.Fatalf("did not reach editor control %q after scrolling", label)
}

func TestTabLimitOfDefaultsAndClamps(t *testing.T) {
	pos := func(v int) *int { return &v }
	cases := []struct {
		name string
		in   *int
		want int
	}{
		{name: "nil uses default", in: nil, want: DefaultTabLimit},
		{name: "negative clamps to zero", in: pos(-5), want: 0},
		{name: "zero means unlimited", in: pos(0), want: 0},
		{name: "positive stays exact", in: pos(3), want: 3},
		{name: "custom positive stays exact", in: pos(12), want: 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TabLimitOf(tc.in); got != tc.want {
				t.Fatalf("TabLimitOf(%v) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestEditorTabLimitCardSelectsLimitPolicyAndDisablesPolicyWhenUnlimited(t *testing.T) {
	type call struct {
		limit  int
		policy string
	}
	var calls []call
	w := newWindow(NewController(Options{
		Language: func() i18n.Language { return i18n.English },
		SetTabLimit: func(limit int, policy string) {
			calls = append(calls, call{limit: limit, policy: policy})
		},
	}), Values{
		Language:       "en",
		EditorTabLimit: DefaultTabLimit,
	})
	w.sess.page = pageEditor
	d := openWindow(t, w)

	countLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabLimitCount")
	policyLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabPolicy")
	noneLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabLimitNone")
	recentLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabPolicyRecent")
	oldestLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabPolicyOldest")

	scrollToEditorControl(t, d, policyLabel)

	if len(calls) != 0 {
		t.Fatalf("opening Editor settings emitted SetTabLimit calls: %+v", calls)
	}
	if hit := d.hit(countLabel); hit.Role != gfx.RoleCombobox || hit.Value != "30" {
		t.Fatalf("initial tab limit control = %+v, want combobox value 30", hit)
	}
	if hit := d.hit(policyLabel); hit.Role != gfx.RoleCombobox || hit.Value != recentLabel || hit.Disabled {
		t.Fatalf("initial tab policy control = %+v, want enabled %q", hit, recentLabel)
	}

	d.click(countLabel)
	d.click("10")
	if len(calls) != 1 || calls[0] != (call{limit: 10, policy: ""}) {
		t.Fatalf("selecting limit 10 produced %+v", calls)
	}
	if w.sess.values.EditorTabLimit != 10 {
		t.Fatalf("stored EditorTabLimit = %d, want 10", w.sess.values.EditorTabLimit)
	}

	d.click(policyLabel)
	d.click(oldestLabel)
	if len(calls) != 2 || calls[1] != (call{limit: 10, policy: TabPolicyOldest}) {
		t.Fatalf("selecting oldest policy produced %+v", calls)
	}
	if w.sess.values.EditorTabPolicy != TabPolicyOldest {
		t.Fatalf("stored EditorTabPolicy = %q, want %q", w.sess.values.EditorTabPolicy, TabPolicyOldest)
	}

	d.click(countLabel)
	d.click(noneLabel)
	if len(calls) != 3 || calls[2] != (call{limit: 0, policy: TabPolicyOldest}) {
		t.Fatalf("selecting no limit produced %+v", calls)
	}
	if hit := d.hit(policyLabel); !hit.Disabled {
		t.Fatalf("policy combobox stayed enabled when limit=0: %+v", hit)
	}

	d.click(countLabel)
	d.click("15")
	if len(calls) != 4 || calls[3] != (call{limit: 15, policy: TabPolicyOldest}) {
		t.Fatalf("re-enabling limit 15 produced %+v", calls)
	}
	if hit := d.hit(policyLabel); hit.Disabled || hit.Value != oldestLabel {
		t.Fatalf("policy combobox after re-enabling limit = %+v, want enabled %q", hit, oldestLabel)
	}

	d.click(w.text.Settings.Cancel)
	w.setTabLimit(20, "")
	if len(calls) != 4 {
		t.Fatalf("finished window emitted another SetTabLimit call: %+v", calls)
	}
}

func TestEditorTabLimitCardPreservesCustomStoredLimit(t *testing.T) {
	var calls int
	w := newWindow(NewController(Options{
		Language:    func() i18n.Language { return i18n.English },
		SetTabLimit: func(int, string) { calls++ },
	}), Values{
		Language:        "en",
		EditorTabLimit:  12,
		EditorTabPolicy: TabPolicyOldest,
	})
	w.sess.page = pageEditor
	d := openWindow(t, w)

	countLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabLimitCount")
	policyLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabPolicy")
	oldestLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabPolicyOldest")

	scrollToEditorControl(t, d, policyLabel)

	if calls != 0 {
		t.Fatalf("opening with custom limit emitted %d calls", calls)
	}
	if hit := d.hit(countLabel); hit.Value != "12" {
		t.Fatalf("custom limit value = %q, want \"12\"", hit.Value)
	}
	if hit := d.hit(policyLabel); hit.Value != oldestLabel || hit.Disabled {
		t.Fatalf("policy control = %+v, want enabled %q", hit, oldestLabel)
	}
}

func TestEditorTabLimitRestoreDefaultsReachesOwnerAndPage(t *testing.T) {
	type call struct {
		limit  int
		policy string
	}
	countLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabLimitCount")
	policyLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabPolicy")
	noneLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabLimitNone")
	recentLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabPolicyRecent")
	oldestLabel := i18n.Shared(i18n.English, "desktop.settings.editor.tabPolicyOldest")
	defaultCount := strconv.Itoa(DefaultTabLimit)

	cases := []struct {
		name             string
		page             pageID
		values           Values
		wantInitCount    string
		wantInitPolicy   string
		wantInitDisabled bool
		checkAfterClose  bool
	}{
		{
			name:            "non-default",
			page:            pageEditor,
			values:          Values{Language: "en", EditorTabLimit: 10, EditorTabPolicy: TabPolicyOldest},
			wantInitCount:   "10",
			wantInitPolicy:  oldestLabel,
			checkAfterClose: true,
		},
		{
			name:             "unlimited-reenables-policy",
			page:             pageEditor,
			values:           Values{Language: "en", EditorTabLimit: 0, EditorTabPolicy: TabPolicyOldest},
			wantInitCount:    noneLabel,
			wantInitPolicy:   oldestLabel,
			wantInitDisabled: true,
		},
		{
			name:           "custom-limit",
			page:           pageEditor,
			values:         Values{Language: "en", EditorTabLimit: 12, EditorTabPolicy: TabPolicyOldest},
			wantInitCount:  "12",
			wantInitPolicy: oldestLabel,
		},
		{
			name:           "unknown-stored-policy",
			page:           pageEditor,
			values:         Values{Language: "en", EditorTabLimit: DefaultTabLimit, EditorTabPolicy: "future-policy"},
			wantInitCount:  defaultCount,
			wantInitPolicy: "",
		},
		{
			name:   "from-another-page",
			page:   pageAppearance,
			values: Values{Language: "en", EditorTabLimit: 10, EditorTabPolicy: TabPolicyOldest},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls []call
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
				Language:       func() i18n.Language { return i18n.English },
				SystemLanguage: i18n.English,
				SetTabLimit: func(limit int, policy string) {
					calls = append(calls, call{limit: limit, policy: policy})
				},
			}), tc.values)
			w.sess.page = tc.page
			d := openWindow(t, w)

			if tc.page == pageEditor {
				scrollToEditorControl(t, d, policyLabel)
				if hit := d.hit(countLabel); hit.Value != tc.wantInitCount {
					t.Fatalf("initial limit control = %+v, want %q", hit, tc.wantInitCount)
				}
				if hit := d.hit(policyLabel); hit.Value != tc.wantInitPolicy || hit.Disabled != tc.wantInitDisabled {
					t.Fatalf("initial policy control = %+v, want value %q disabled=%v", hit, tc.wantInitPolicy, tc.wantInitDisabled)
				}
			}
			if len(calls) != 0 {
				t.Fatalf("opening settings emitted SetTabLimit calls: %+v", calls)
			}

			d.click(w.text.Settings.RestoreDefaults)
			d.pump()

			want := []call{{limit: DefaultTabLimit, policy: ""}}
			if !slices.Equal(calls, want) {
				t.Fatalf("RestoreDefaults calls = %+v, want %+v", calls, want)
			}
			if w.sess.values.EditorTabLimit != DefaultTabLimit || w.sess.values.EditorTabPolicy != "" {
				t.Fatalf("stored values after restore = (%d, %q), want (%d, \"\")",
					w.sess.values.EditorTabLimit, w.sess.values.EditorTabPolicy, DefaultTabLimit)
			}

			if tc.page != pageEditor {
				w.sess.page = pageEditor
				d.pump()
			}
			scrollToEditorControl(t, d, policyLabel)
			if hit := d.hit(countLabel); hit.Role != gfx.RoleCombobox || hit.Value != defaultCount {
				t.Fatalf("restored limit control = %+v, want combobox value %q", hit, defaultCount)
			}
			if hit := d.hit(policyLabel); hit.Role != gfx.RoleCombobox || hit.Value != recentLabel || hit.Disabled {
				t.Fatalf("restored policy control = %+v, want enabled %q", hit, recentLabel)
			}

			if tc.checkAfterClose {
				d.pump()
				d.click(w.text.Settings.Cancel)
				if len(calls) != 1 {
					t.Fatalf("repaint/cancel emitted extra calls: %+v", calls)
				}
				w.setTabLimit(15, TabPolicyOldest)
				if len(calls) != 1 {
					t.Fatalf("closed window emitted late SetTabLimit call: %+v", calls)
				}
			}
		})
	}
}
