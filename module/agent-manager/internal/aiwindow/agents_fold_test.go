package aiwindow

import (
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// A page with room for every field at its full width folds none. A narrower one folds the profile,
// then the speed, then the effort into the details, one at a time and only as many as it takes; the
// model and the provider stay in the row at any width.
func TestAgentColumnsFoldIntoTheDetailsByThePageWidth(t *testing.T) {
	model, effort, speed := agents.ProviderOpSetModel, agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed
	provider, profile := agents.ProviderOpSetCurrent, agents.ProviderOpSetProfile
	all := []string{model, effort, speed, provider, profile}
	defaultPage := pageWidthOf(windowWidth, sidebarWidth, false)
	narrowPage := pageWidthOf(windowMinWidth, sidebarWidth, false)
	// What a row with every field and the button that updates the CLI takes beside the name.
	full := agentColumns{fields: all, update: true}
	taken := narrowPage - full.nameRoom(narrowPage)

	for _, test := range []struct {
		name   string
		cols   agentColumns
		room   float32
		fields []string
		folded []string
	}{
		{"the default window", full, defaultPage, all, nil},
		{"the default window with release notes", agentColumns{fields: all, update: true, notes: true}, defaultPage, all, nil},
		{"the widest page", full, contentMaxWidth, all, nil},
		{"just enough", full, taken + agentNameMin, all, nil},
		{"one short", full, taken + agentNameMin - 1, []string{model, effort, speed, provider}, []string{profile}},
		{"a profile short", full, taken + agentNameMin - fieldWidth(profile) - agentFieldGap - 1, []string{model, effort, provider}, []string{profile, speed}},
		{"the narrowest window", full, narrowPage, []string{model, provider}, []string{profile, speed, effort}},
		{"the narrowest window, the sidebar folded", full, pageWidthOf(windowMinWidth, sidebarWidth, true), []string{model, effort, speed, provider}, []string{profile}},
		{"the narrowest window, no button at the end", agentColumns{fields: all}, narrowPage, []string{model, effort, provider}, []string{profile, speed}},
		{"nothing to fold", agentColumns{fields: []string{model, provider}, update: true}, 300, []string{model, provider}, nil},
		{"no speed", agentColumns{fields: []string{model, effort, provider, profile}, update: true}, narrowPage - 60, []string{model, provider}, []string{profile, effort}},
		{"no fields", agentColumns{update: true}, 200, nil, nil},
	} {
		before := slices.Clone(test.cols.fields)
		got := test.cols.fit(test.room)
		if !slices.Equal(got.fields, test.fields) || !slices.Equal(got.folded, test.folded) {
			t.Errorf("%s (%v wide): fields %v, folded %v, want %v and %v", test.name, test.room, got.fields, got.folded, test.fields, test.folded)
		}
		if got.update != test.cols.update || got.notes != test.cols.notes || !reflect.DeepEqual(before, test.cols.fields) {
			t.Errorf("%s: fit changed the columns it was given", test.name)
		}
	}
}

// At the window's narrowest the profile and the speed are not in the row: the details hold their
// controls, which change them as the row's do. Wide again, the row has them back.
func TestNarrowPageChangesAFoldedFieldInTheDetails(t *testing.T) {
	source := catalogSource(t, func(a *agents.ProvidersAgent) { a.Model = &agents.CurrentModel{ID: "model-b"} })
	w, driver, _ := modelsDriver(t, source, i18n.English, false)
	if !hasHit(driver, "Profile") || !hasHit(driver, "Speed") || !hasHit(driver, "Model") {
		t.Fatal("the row of the default window has no profile, speed or model")
	}

	if err := driver.Resize(windowMinWidth, windowHeight); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if hasHit(driver, "Profile") || hasHit(driver, "Speed") {
		t.Fatal("the row of the narrowest window still holds the profile or the speed")
	}
	// No row of this window has a button at its end, so the effort still fits.
	if !hasHit(driver, "Model") || !hasHit(driver, "Provider") || !hasHit(driver, "Reasoning effort") {
		t.Fatal("the row of the narrowest window lost the model, the provider or the effort")
	}

	w.model.toggleAgentDetail(alphaKey)
	paint(t, driver)
	if !hasHit(driver, "Profile") || !hasHit(driver, "Speed") {
		t.Fatal("the details of the narrowest window have no control for the profile or the speed")
	}
	pressed(t, driver, "Profile")
	if !hasHit(driver, "fast") || !hasHit(driver, "review") {
		t.Fatal("the profile of the details does not open its list")
	}
	pressed(t, driver, "review")
	settle(t, w.model)
	want := []appliedProviderChange{{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetProfile, Name: "review"}}}
	if got := providerChangesOf(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("Core was sent %+v, want %+v", got, want)
	}
	if w.model.agentsUI.picking != "" {
		t.Fatal("the list stayed open after a choice")
	}

	w.model.toggleAgentDetail(alphaKey)
	if err := driver.Resize(windowWidth, windowHeight); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if !hasHit(driver, "Profile") || !hasHit(driver, "Speed") {
		t.Fatal("the row of a wide window did not take the profile and the speed back")
	}
}
