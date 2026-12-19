package pluginview

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

type stubSettingsHost struct {
	bindings map[string]Binding
}

func (h *stubSettingsHost) Row(string, NodeKey) bool        { return false }
func (h *stubSettingsHost) Tool(string, bool, NodeKey) bool { return false }
func (h *stubSettingsHost) Action(string)                   {}
func (h *stubSettingsHost) ActionEnabled(string) bool       { return false }
func (h *stubSettingsHost) Binding(id string) (Binding, bool) {
	b, ok := h.bindings[id]
	return b, ok
}

func paintViewWithHost(t *testing.T, b *backend, s *Session, host *Host) *viewDriver {
	t.Helper()
	theme := ui.LightTheme()
	background := theme.Background
	invalidator := &app.Invalidator{}
	page := ui.NewPage(ui.PageConfig{
		View:             func() { Draw(s, host, true) },
		Theme:            &theme,
		Background:       &background,
		Invalidator:      invalidator,
		EllipsisTooltips: true,
	})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 480, Height: 480, Invalidator: invalidator}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return &viewDriver{t: t, b: b, s: s, driver: driver, invalidator: invalidator}
}

func hitByRoleAndLabel(t *testing.T, d *viewDriver, role gfx.Role, label string) gfx.Hit {
	t.Helper()
	hits := d.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if hit.Role == role && hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			return hit
		}
	}
	t.Fatalf("no hit with role=%v label=%q (hits=%d)", role, label, len(hits))
	return gfx.Hit{}
}

func clickCenter(t *testing.T, d *viewDriver, hit gfx.Hit) {
	t.Helper()
	if err := d.driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func assertNoPendingEvents(t *testing.T, d *viewDriver, what string) {
	t.Helper()
	if len(d.b.pending) != 0 {
		t.Fatalf("%s emitted %d calls, want 0", what, len(d.b.pending))
	}
}

func TestDrawDisabledSelectAndSegmentedUseNativeVivaControls(t *testing.T) {
	const view = `[
		{"type": "textField", "id": "query", "label": "Query", "info": "Query help", "value": "locked", "enabled": false},
		{"type": "select", "id": "mode", "label": "Mode", "value": "a", "enabled": false, "options": [
			{"value": "a", "label": "Alpha"},
			{"value": "b", "label": "Beta"}
		]},
		{"type": "segmented", "id": "scope", "label": "Scope", "value": "all", "enabled": false, "options": [
			{"value": "all", "label": "All"},
			{"value": "recent", "label": "Recent"}
		]},
		{"type": "button", "id": "other", "text": "Other"}
	]`

	var infoClicked string
	b := newBackend(t)
	b.answer = func(map[string]any) (json.RawMessage, bool, error) { return json.RawMessage(view), true, nil }
	s := b.session()
	show(s)
	b.answered(s)
	if !s.Drawn() {
		t.Fatalf("open answer was not drawn: %v", s.Err())
	}
	host := &Host{
		Palette:  testPalette(false),
		Language: i18n.English,
		Icon:     HostIcon,
		Info: func(text string) {
			if ui.Button("Help").Small().Ghost().Clicked() {
				infoClicked = text
			}
		},
	}
	d := paintViewWithHost(t, b, s, host)

	fieldHit := hitByRoleAndLabel(t, d, gfx.RoleTextField, "Query")
	if !fieldHit.Disabled || fieldHit.ReadOnly {
		t.Fatalf("disabled textField hit = disabled:%v readOnly:%v, want disabled:true readOnly:false", fieldHit.Disabled, fieldHit.ReadOnly)
	}
	clickCenter(t, d, fieldHit)
	if err := d.driver.Type("x"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("typing into disabled textField returned %v, want ErrNoTextInput", err)
	}
	assertNoPendingEvents(t, d, "disabled textField")

	selectHit := hitByRoleAndLabel(t, d, gfx.RoleCombobox, "Mode")
	if !selectHit.Disabled {
		t.Fatalf("disabled select hit = disabled:%v, want true", selectHit.Disabled)
	}
	clickCenter(t, d, selectHit)
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleOption {
			t.Fatalf("disabled select opened option %q", h.Label)
		}
	}
	assertNoPendingEvents(t, d, "disabled select")

	allHit := hitByRoleAndLabel(t, d, gfx.RoleRadio, "All")
	recentHit := hitByRoleAndLabel(t, d, gfx.RoleRadio, "Recent")
	if !allHit.Disabled || !allHit.Selected {
		t.Fatalf("disabled segmented selected hit = disabled:%v selected:%v, want true/true", allHit.Disabled, allHit.Selected)
	}
	if !recentHit.Disabled || recentHit.Selected {
		t.Fatalf("disabled segmented unselected hit = disabled:%v selected:%v, want true/false", recentHit.Disabled, recentHit.Selected)
	}
	clickCenter(t, d, recentHit)
	if err := d.driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := hitByRoleAndLabel(t, d, gfx.RoleRadio, "All"); !got.Selected {
		t.Fatal("disabled segmented control changed selection on click/key")
	}
	assertNoPendingEvents(t, d, "disabled segmented")

	// Info button next to a disabled control's label must remain interactive.
	helpHit := hitByRoleAndLabel(t, d, gfx.RoleButton, "Help")
	if helpHit.Disabled {
		t.Fatal("info button beside disabled control is disabled")
	}
	clickCenter(t, d, helpHit)
	if infoClicked != "Query help" {
		t.Fatalf("info callback got %q, want %q", infoClicked, "Query help")
	}
}

func TestDrawTransitionFromEnabledToDisabledBlocksEditsAndUpdatesValue(t *testing.T) {
	viewJSON := func(enabled bool, query, mode, scope string) json.RawMessage {
		raw, err := json.Marshal([]map[string]any{
			{"type": "textField", "id": "query", "label": "Query", "value": query, "enabled": enabled},
			{"type": "select", "id": "mode", "label": "Mode", "value": mode, "enabled": enabled, "options": []map[string]string{
				{"value": "a", "label": "Alpha"},
				{"value": "b", "label": "Beta"},
			}},
			{"type": "segmented", "id": "scope", "label": "Scope", "value": scope, "enabled": enabled, "options": []map[string]string{
				{"value": "all", "label": "All"},
				{"value": "recent", "label": "Recent"},
			}},
			{"type": "button", "id": "other", "text": "Other"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	b := newBackend(t)
	b.answer = func(map[string]any) (json.RawMessage, bool, error) {
		return viewJSON(true, "init", "a", "all"), true, nil
	}
	s := b.session()
	show(s)
	b.answered(s)
	d := paintView(t, b, s)

	// Focus query and type an unsubmitted draft, then lock while focused (no blur change event).
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleTextField, "Query"))
	if err := d.driver.Type("draft"); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertNoPendingEvents(t, d, "unsubmitted focused typing")

	b.answer = func(map[string]any) (json.RawMessage, bool, error) {
		return viewJSON(false, "locked-by-backend", "b", "recent"), true, nil
	}
	s.Refresh()
	d.repaint()
	b.answered(s)
	d.repaint()

	// Must reflect backend value immediately and must not fire blur change with stale draft.
	fieldHit := hitByRoleAndLabel(t, d, gfx.RoleTextField, "Query")
	if !fieldHit.Disabled || fieldHit.ReadOnly {
		t.Fatalf("locked textField hit = disabled:%v readOnly:%v, want disabled:true readOnly:false", fieldHit.Disabled, fieldHit.ReadOnly)
	}
	if fieldHit.Value != "locked-by-backend" {
		t.Fatalf("locked textField value = %q, want %q", fieldHit.Value, "locked-by-backend")
	}
	assertNoPendingEvents(t, d, "transition to disabled")

	clickCenter(t, d, fieldHit)
	if err := d.driver.Type("z"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("typing into locked textField returned %v, want ErrNoTextInput", err)
	}
	if err := d.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertNoPendingEvents(t, d, "locked textField interaction")

	selectHit := hitByRoleAndLabel(t, d, gfx.RoleCombobox, "Mode")
	if !selectHit.Disabled || selectHit.Value != "Beta" {
		t.Fatalf("locked select hit = disabled:%v value:%q, want true/Beta", selectHit.Disabled, selectHit.Value)
	}
	clickCenter(t, d, selectHit)
	if d.shows("Alpha") {
		t.Fatal("locked select opened its option list")
	}
	assertNoPendingEvents(t, d, "locked select interaction")

	recentHit := hitByRoleAndLabel(t, d, gfx.RoleRadio, "Recent")
	alphaRadio := hitByRoleAndLabel(t, d, gfx.RoleRadio, "All")
	if !recentHit.Disabled || !recentHit.Selected || !alphaRadio.Disabled || alphaRadio.Selected {
		t.Fatalf("locked segmented hits unexpected: recent=%+v all=%+v", recentHit, alphaRadio)
	}
	clickCenter(t, d, alphaRadio)
	assertNoPendingEvents(t, d, "locked segmented interaction")

	// Re-enable and confirm all three controls emit changes again.
	b.answer = func(map[string]any) (json.RawMessage, bool, error) {
		return viewJSON(true, "locked-by-backend", "b", "recent"), true, nil
	}
	s.Refresh()
	d.repaint()
	b.answered(s)
	d.repaint()

	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleTextField, "Query"))
	if err := d.driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if ev := d.sent(); ev["event"] != "change" || ev["node"] != "query" || ev["value"] != "locked-by-backend!" {
		t.Fatalf("re-enabled textField sent %v", ev)
	}
	d.repaint()

	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleCombobox, "Mode"))
	d.click("Alpha")
	if ev := d.sent(); ev["event"] != "change" || ev["node"] != "mode" || ev["value"] != "a" {
		t.Fatalf("re-enabled select sent %v", ev)
	}
	d.repaint()

	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleRadio, "All"))
	if ev := d.sent(); ev["event"] != "change" || ev["node"] != "scope" || ev["value"] != "all" {
		t.Fatalf("re-enabled segmented sent %v", ev)
	}
	d.repaint()

	// Open select popup while enabled, then lock via backend refresh and confirm popup closes cleanly.
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleCombobox, "Mode"))
	d.repaint()
	openOptions := 0
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleOption {
			openOptions++
		}
	}
	if openOptions != 2 {
		t.Fatalf("open select options before lock = %d, want 2", openOptions)
	}
	b.answer = func(map[string]any) (json.RawMessage, bool, error) {
		return viewJSON(false, "locked-again", "b", "all"), true, nil
	}
	s.Refresh()
	d.repaint()
	b.answered(s)
	d.repaint()
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleOption {
			t.Fatalf("open select popup option %q remained visible after lock", h.Label)
		}
	}
	assertNoPendingEvents(t, d, "locking while select popup open")
	// Verify re-enabling after popup-open lock keeps the popup closed rather than resurrecting it.
	b.answer = func(map[string]any) (json.RawMessage, bool, error) {
		return viewJSON(true, "locked-again", "b", "all"), true, nil
	}
	s.Refresh()
	d.repaint()
	b.answered(s)
	d.repaint()
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleOption {
			t.Fatalf("stale select popup option %q resurrected on re-enable", h.Label)
		}
	}
	// Verify sibling button remains clickable (no stale overlay/focus trap left behind).
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleButton, "Other"))
	if ev := d.sent(); ev["event"] != "click" || ev["node"] != "other" {
		t.Fatalf("sibling button after disabled select lock sent %v, want click on other", ev)
	}
	d.repaint()

	// Keep the backend value unchanged across enabled (unsubmitted draft) -> disabled -> enabled:
	// the draft must survive the lock and still emit change when re-focused and submitted with Enter.
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleTextField, "Query"))
	if err := d.driver.Type("-draft"); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertNoPendingEvents(t, d, "unsubmitted draft before disable")

	b.answer = func(map[string]any) (json.RawMessage, bool, error) {
		return viewJSON(false, "locked-again", "b", "all"), true, nil
	}
	s.Refresh()
	d.repaint()
	b.answered(s)
	d.repaint()
	if got := hitByRoleAndLabel(t, d, gfx.RoleTextField, "Query"); !got.Disabled || got.Value != "locked-again-draft" {
		t.Fatalf("disabled textField with unchanged backend value = disabled:%v value:%q, want true/locked-again-draft", got.Disabled, got.Value)
	}
	assertNoPendingEvents(t, d, "disable with unchanged backend value")

	b.answer = func(map[string]any) (json.RawMessage, bool, error) {
		return viewJSON(true, "locked-again", "b", "all"), true, nil
	}
	s.Refresh()
	d.repaint()
	b.answered(s)
	d.repaint()
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleTextField, "Query"))
	if err := d.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if ev := d.sent(); ev["event"] != "change" || ev["node"] != "query" || ev["value"] != "locked-again-draft" {
		t.Fatalf("re-enabled textField with unchanged value sent %v, want change query=locked-again-draft", ev)
	}
	d.repaint()
}

func TestDrawBoundSettingsControlsDisabledWhileNotEditable(t *testing.T) {
	const view = `[
		{"type": "textField", "id": "host", "setting": "host", "label": "Host"},
		{"type": "select", "id": "mode", "setting": "mode", "label": "Mode"},
		{"type": "segmented", "id": "tier", "setting": "tier", "label": "Tier"},
		{"type": "button", "id": "other", "text": "Other"}
	]`

	hostVal := "localhost"
	modeVal := 0
	tierVal := 1
	editable := false
	editedCount := 0
	labels := []string{"Fast", "Safe"}
	onEdited := func() { editedCount++ }
	settings := &stubSettingsHost{
		bindings: map[string]Binding{
			"host": {
				Title:    "Host",
				Text:     &hostVal,
				Editable: editable,
				Value:    func() any { return hostVal },
				Edited:   onEdited,
			},
			"mode": {
				Title:       "Mode",
				Selected:    &modeVal,
				Options:     []int{0, 1},
				OptionLabel: func(i int) string { return labels[i] },
				Editable:    editable,
				Value:       func() any { return labels[modeVal] },
				Edited:      onEdited,
			},
			"tier": {
				Title:       "Tier",
				Selected:    &tierVal,
				Options:     []int{0, 1},
				OptionLabel: func(i int) string { return labels[i] },
				Editable:    editable,
				Value:       func() any { return labels[tierVal] },
				Edited:      onEdited,
			},
		},
	}
	setEditable := func(v bool) {
		for k, binding := range settings.bindings {
			binding.Editable = v
			settings.bindings[k] = binding
		}
	}

	b := newBackend(t)
	b.answer = func(map[string]any) (json.RawMessage, bool, error) { return json.RawMessage(view), true, nil }
	s := b.session()
	show(s)
	b.answered(s)
	host := &Host{
		Palette:  testPalette(false),
		Language: i18n.English,
		Icon:     HostIcon,
		Settings: settings,
	}
	d := paintViewWithHost(t, b, s, host)

	hostHit := hitByRoleAndLabel(t, d, gfx.RoleTextField, "Host")
	if !hostHit.Disabled || hostHit.ReadOnly {
		t.Fatalf("bound disabled textField hit = disabled:%v readOnly:%v, want disabled:true readOnly:false", hostHit.Disabled, hostHit.ReadOnly)
	}
	clickCenter(t, d, hostHit)
	if err := d.driver.Type("x"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("typing into bound disabled textField returned %v, want ErrNoTextInput", err)
	}

	modeHit := hitByRoleAndLabel(t, d, gfx.RoleCombobox, "Mode")
	if !modeHit.Disabled {
		t.Fatalf("bound disabled select hit = disabled:%v, want true", modeHit.Disabled)
	}
	clickCenter(t, d, modeHit)
	// Verify the combobox popup did not open (Safe is already drawn by the segmented control).
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleOption {
			t.Fatalf("bound disabled select opened option %q", h.Label)
		}
	}

	tierFast := hitByRoleAndLabel(t, d, gfx.RoleRadio, "Fast")
	tierSafe := hitByRoleAndLabel(t, d, gfx.RoleRadio, "Safe")
	if !tierFast.Disabled || tierFast.Selected || !tierSafe.Disabled || !tierSafe.Selected {
		t.Fatalf("bound disabled segmented hits unexpected: fast=%+v safe=%+v", tierFast, tierSafe)
	}
	clickCenter(t, d, tierFast)

	if editedCount != 0 || hostVal != "localhost" || modeVal != 0 || tierVal != 1 {
		t.Fatalf("disabled bound controls mutated drafts: edited=%d host=%q mode=%d tier=%d", editedCount, hostVal, modeVal, tierVal)
	}
	assertNoPendingEvents(t, d, "disabled bound controls")

	// Enable editing, type without submitting, then lock again to verify blur transition does not fire Edited or change.
	setEditable(true)
	d.repaint()
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleTextField, "Host"))
	if err := d.driver.Type(".local"); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if hostVal != "localhost.local" || editedCount == 0 {
		t.Fatalf("enabled bound textField did not edit draft: host=%q edited=%d", hostVal, editedCount)
	}
	prevEdited := editedCount

	setEditable(false)
	d.repaint()
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleButton, "Other"))
	if editedCount != prevEdited {
		t.Fatalf("locking bound controls triggered Edited: %d -> %d", prevEdited, editedCount)
	}
	if ev := d.sent(); ev["event"] != "click" || ev["node"] != "other" {
		t.Fatalf("expected only Other button click after locking, got %v", ev)
	}
	// Re-enable editing on a bound textField after it was locked with an unsent edit.
	// Focusing and blurring without editing further must still emit change for the unsent edit
	// without firing Edited again.
	setEditable(true)
	d.repaint()
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleTextField, "Host"))
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleButton, "Other"))
	if editedCount != prevEdited {
		t.Fatalf("blurring unchanged re-enabled bound field triggered Edited: %d -> %d", prevEdited, editedCount)
	}
	if ev := d.sent(); ev["event"] != "change" || ev["node"] != "host" || ev["setting"] != "host" || ev["value"] != "localhost.local" {
		t.Fatalf("blurring re-enabled bound field sent %v, want change host=localhost.local", ev)
	}
	if ev := d.sent(); ev["event"] != "click" || ev["node"] != "other" {
		t.Fatalf("button click after re-enable blur sent %v, want click on other", ev)
	}
	d.repaint()

	// Open bound select popup (same &modeVal pointer), then switch Editable=false and verify
	// the popup closes immediately with no TrapFocus/DismissID overlay left blocking Other.
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleCombobox, "Mode"))
	d.repaint()
	openOptions := 0
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleOption {
			openOptions++
		}
	}
	if openOptions != 2 {
		t.Fatalf("open bound select options before lock = %d, want 2", openOptions)
	}
	setEditable(false)
	d.repaint()
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleOption {
			t.Fatalf("open bound select option %q remained visible after Editable=false", h.Label)
		}
	}
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleButton, "Other"))
	if ev := d.sent(); ev["event"] != "click" || ev["node"] != "other" {
		t.Fatalf("sibling button blocked after bound select disabled: %v", ev)
	}
	// Verify segmented control cannot be clicked or navigated while locked after an enabled->disabled transition.
	clickCenter(t, d, hitByRoleAndLabel(t, d, gfx.RoleRadio, "Fast"))
	if err := d.driver.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertNoPendingEvents(t, d, "locked bound segmented transition")
	if editedCount != prevEdited || modeVal != 0 || tierVal != 1 {
		t.Fatalf("locking open bound select mutated state: edited=%d mode=%d tier=%d", editedCount, modeVal, tierVal)
	}
}
