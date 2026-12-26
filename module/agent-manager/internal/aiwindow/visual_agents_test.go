//go:build vivahead && lithevisual

package aiwindow

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bgra"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// agentsShot is one state of the Agents page that the capture saves.
type agentsShot struct {
	id string
	// agents is the catalog, nil for the synthetic one.
	agents func() []Agent
	// setUp arranges the model before the first frame, act drives the headless session after it.
	setUp func(m *Model)
	act   func(t *testing.T, s *headless.Session, language i18n.Language)
}

// rasterIconAgents is the synthetic catalog with the first agent's icon a bitmap, as a plugin's
// original-color PNG icon compiles: a disc that fades from orange at the top to blue at the bottom.
func rasterIconAgents() []Agent {
	const size = 64
	picture := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x)-size/2+0.5, float64(y)-size/2+0.5
			if dx*dx+dy*dy > (size/2)*(size/2) {
				continue
			}
			fade := float64(y) / size
			picture.Set(x, y, color.RGBA{R: uint8(240 - 190*fade), G: uint8(140 - 6*fade), B: uint8(40 + 215*fade), A: 255})
		}
	}
	bitmap := bgra.Bitmap(picture, 0x5649736c00000001)
	list := testAgents()
	list[0].Icon = gfx.Icon{ViewBox: size, ViewHeight: size, Bitmap: &bitmap}
	return list
}

// hitOf is the first control named label in the session's frame, from the top.
func hitOf(t *testing.T, s *headless.Session, label string, role gfx.Role) gfx.Hit {
	t.Helper()
	var found *gfx.Hit
	for _, hit := range s.Snapshot().Hits {
		if hit.Label == label && (role == 0 || hit.Role == role) && (found == nil || hit.Bounds.Y < found.Bounds.Y) {
			h := hit
			found = &h
		}
	}
	if found == nil {
		t.Fatalf("no control named %q", label)
	}
	return *found
}

func clickAt(t *testing.T, s *headless.Session, hit gfx.Hit) {
	t.Helper()
	if err := s.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
}

// TestVisualAIWindowAgents renders the Agents page over the synthetic data in each state agentsShots
// names, in both palettes and both languages. Opt in with -tags 'vivahead lithevisual' and
// LITHE_VISUAL_OUTPUT_DIR.
func TestVisualAIWindowAgents(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the Agents page")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	shots := []agentsShot{
		// The two agents of the synthetic catalog: one row each, about two lines high.
		{id: "agents"},
		// Four agents: the rows stack closely and their fields start at the same place.
		{id: "agents-many", agents: moreAgents, setUp: withMoreAgents},
		// The provider of the first agent chosen from its menu, under the model in the row above.
		{id: "agents-field-menu", act: func(t *testing.T, s *headless.Session, language i18n.Language) {
			clickAt(t, s, hitOf(t, s, i18n.Shared(language, "desktop.aiWindow.providers.provider"), gfx.RoleButton))
		}},
		// A model typed that differs from the one in use shows the button that applies it.
		{id: "agents-field-typed", act: func(t *testing.T, s *headless.Session, language i18n.Language) {
			clickAt(t, s, hitOf(t, s, i18n.Shared(language, "desktop.aiWindow.providers.model"), 0))
			if err := s.Type("-next"); err != nil {
				t.Fatal(err)
			}
		}},
		// The first agent's details, opened with the button at its row's end; Lithe changed its
		// configuration, so the details end with the line that restores the original.
		{id: "agents-detail", setUp: withBackups, act: func(t *testing.T, s *headless.Session, language i18n.Language) {
			clickAt(t, s, hitOf(t, s, i18n.Shared(language, "desktop.aiWindow.agents.details"), 0))
		}},
		{id: "agents-menu", act: func(t *testing.T, s *headless.Session, language i18n.Language) {
			hit := hitOf(t, s, i18n.SharedFormat(language, "desktop.aiWindow.agents.open", map[string]string{"name": "Alpha Agent"}), 0)
			if err := s.RightClick(hit.Bounds.X+hit.Bounds.Width*0.4, hit.Bounds.Y+hit.Bounds.Height*0.5); err != nil {
				t.Fatal(err)
			}
		}},
		// The mode that hides and orders several agents at once, Delta hidden already and Gamma ticked.
		{id: "agents-manage", agents: moreAgents, setUp: func(m *Model) {
			withMoreAgents(m)
			m.hideAgents([]string{deltaKey}, true)
			m.manageAgents(true)
			m.tickAgent(gammaKey, true)
		}},
		// One agent hidden: the foot of the card folds it, and the button of the mode is at its end.
		{id: "agents-hidden", agents: moreAgents, setUp: func(m *Model) {
			withMoreAgents(m)
			m.hideAgents([]string{deltaKey}, true)
		}},
		{id: "agents-hidden-open", agents: moreAgents, setUp: func(m *Model) {
			withMoreAgents(m)
			m.hideAgents([]string{deltaKey}, true)
			m.agentsUI.unrolled = true
		}},
		{id: "agents-empty", agents: func() []Agent { return nil }},
		// The first agent's icon is a raster one, as a plugin's original-color PNG icon compiles: the
		// row draws it, not the generic agent icon.
		{id: "agents-raster-icon", agents: rasterIconAgents},
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			for _, shot := range shots {
				t.Run(shot.id+"-"+theme+"-"+language.Code(), func(t *testing.T) {
					host := &agentsHost{}
					w, log := openAgentsWindow(t, language, theme == "dark", host, shot.agents)
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					settle(t, w.model)
					if shot.setUp != nil {
						shot.setUp(w.model)
						settle(t, w.model)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if shot.act != nil {
						shot.act(t, session, language)
						settle(t, w.model)
						if err := session.Frame(); err != nil {
							t.Fatal(err)
						}
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
					name := "ai-window-" + shot.id + "-" + theme + "-" + language.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
