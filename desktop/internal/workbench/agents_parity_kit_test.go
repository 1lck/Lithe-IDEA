//go:build vivahead && lithevisual

package workbench

import (
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// The shared kit of the Agent UI prototype parity tests (agents_parity_*_visual_test.go). It opens
// a window whose Agent root is exactly as large as the prototype's #agent-root in the same host,
// and captures a scene as a screenshot and a JSON dump of everything the root painted: its texts
// with their font, weight and color, its hit targets and its filled boxes, each placed relative to
// the root's top-left corner, the way tools/probe.mjs reports the prototype. Comparing the two
// dumps is how a parity test checks a box, a gap or a color value for value.

// protoHost is where the Agent root stands, named as the prototype's hosts are.
type protoHost string

const (
	// protoHostSidebar is the Agent tool window on the right. Its root is the whole tool window,
	// the header with the conversation switcher included, as the prototype's root holds its
	// .agent-header.
	protoHostSidebar protoHost = "sidebar"
	// protoHostTab is a conversation in an editor tab. Its root is the tab's whole content.
	protoHostTab protoHost = "tab"
)

// protoLook is one theme and language a parity scene is captured in.
type protoLook struct{ theme, language string }

// protoLooks are the four looks every parity scene is captured in.
var protoLooks = [...]protoLook{{"dark", "zh-Hans"}, {"dark", "en"}, {"light", "zh-Hans"}, {"light", "en"}}

// protoWindowWidth and protoWindowHeight are the prototype page's viewport, the window a parity
// test opens before it sizes the root.
const (
	protoWindowWidth  = 1600
	protoWindowHeight = 1000
)

// protoParity is one parity test's window in one look.
type protoParity struct {
	t       *testing.T
	h       *harness
	session *headless.Session
	look    protoLook
	// project is the made-up project's directory, holding src/order.go.
	project string
	// out is where captures go: LITHE_VISUAL_OUTPUT_DIR/native.
	out string
	// catalog is the two made-up agents the window offers, "Sample Agent" and "Other Agent".
	catalog []agents.CatalogAgent
}

// protoParityLooks runs scene once per look, each in a fresh window, as a subtest named
// "<theme>-<language>". It skips the test unless LITHE_VISUAL_OUTPUT_DIR is set.
func protoParityLooks(t *testing.T, scene func(pp *protoParity)) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	for _, look := range protoLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			scene(newProtoParity(t, look, filepath.Join(out, "native")))
		})
	}
}

// newProtoParity opens a prototype-sized window in look over a made-up project, with the two
// made-up agents installed and no conversation yet.
func newProtoParity(t *testing.T, look protoLook, out string) *protoParity {
	t.Helper()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(filepath.Join(project, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "src", "order.go"), []byte("package shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var session *headless.Session
	h := newHarnessWithDriver(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language},
		AgentKernel: agents.NewClient(&agentCore{}),
	}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = protoWindowWidth, protoWindowHeight
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.openTree(t, project)
	h.settleChain()
	pp := &protoParity{t: t, h: h, session: session, look: look, project: project, out: out}
	pp.catalog = []agents.CatalogAgent{
		{PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample Agent", Tool: "sample-cli",
			Modes: []string{"native"}, Forms: []string{"conversation", "terminal"}, ReadsSessions: true, MayRun: true,
			MayReadSessions: true},
		{PluginID: "dev.lithe.test.other", AgentID: "other", DisplayName: "Other Agent", Tool: "other-cli",
			Modes: []string{"native"}, Forms: []string{"conversation"}, ReadsSessions: true, MayRun: true, MayReadSessions: true},
	}
	v := &h.app.agentsView
	v.catalog = pp.catalog
	v.configured = true
	return pp
}

// frame asks for a frame and lets every chained frame run, after a scene changed state directly.
func (pp *protoParity) frame() {
	pp.h.redraw()
	pp.h.settleChain()
}

// agentsWindow opens or closes the Agent tool window.
func (pp *protoParity) agentsWindow(open bool) {
	a := pp.h.app
	if a.chrome.isOpen(catalogIndex[itemAgents]) != open {
		a.reduceChrome(core.ToggleChrome(itemAgents))
	}
	pp.frame()
}

// show makes conversation the one the Agent root shows in host: selected in the open Agent tool
// window, or in an editor tab with the Agent tool window closed, as the prototype's tab host has
// no sidebar beside it. The conversation joins the window's list if it is not in it yet. The
// pointer is parked at the window's top-left corner, so no hover look or tooltip shows.
func (pp *protoParity) show(conversation *agentConversation, host protoHost) {
	pp.t.Helper()
	a := pp.h.app
	v := &a.agentsView
	known := false
	for _, shown := range v.conversations {
		known = known || shown == conversation
	}
	if !known {
		v.conversations = append(v.conversations, conversation)
	}
	v.tab = agentsTabChat
	switch host {
	case protoHostSidebar:
		if conversation.tab != 0 {
			a.dockAgentTab(a.project, conversation)
		}
		a.selectConversation(conversation)
		pp.agentsWindow(true)
	case protoHostTab:
		if conversation.tab == 0 {
			a.openAgentTab(a.project, conversation)
		}
		pp.agentsWindow(false)
	default:
		pp.t.Fatalf("unknown host %q", host)
	}
	pp.park()
}

// park moves the pointer to the window's top-left corner, over nothing the Agent root draws.
func (pp *protoParity) park() {
	pp.t.Helper()
	if err := pp.h.driver.Move(1, 1); err != nil {
		pp.t.Fatal(err)
	}
	pp.frame()
}

// root is the native Agent root of conversation in host, in window points: in the sidebar the
// tool window from the top of its header to the bottom of its body, in a tab the tab's whole
// content (agentConversation.frameBox).
func (pp *protoParity) root(conversation *agentConversation, host protoHost) gfx.Rect {
	pp.t.Helper()
	frame := conversation.frameBox.Rect()
	if frame.Width <= 0 || frame.Height <= 0 {
		pp.t.Fatalf("the conversation was not painted in the %s host", host)
	}
	if host == protoHostTab {
		return frame
	}
	header := i18n.Shared(pp.h.app.language(), "desktop.panel.header")
	middle := frame.X + frame.Width/2
	for _, hit := range pp.h.driver.Snapshot().Hits {
		if hit.Label == header && hit.Bounds.X <= middle && middle <= hit.Bounds.X+hit.Bounds.Width && hit.Bounds.Y < frame.Y {
			return gfx.Rect{X: frame.X, Y: hit.Bounds.Y, Width: frame.Width, Height: frame.Y + frame.Height - hit.Bounds.Y}
		}
	}
	pp.t.Fatal("found no tool window header above the Agent tool window's body")
	return gfx.Rect{}
}

// fit sizes the window and the tool window so the Agent root of conversation in host is want,
// the prototype's agentRoot size (probe.mjs prints it), within half a point. It fails the test
// when the workbench cannot be laid out that way, rather than comparing roots of two sizes.
func (pp *protoParity) fit(conversation *agentConversation, host protoHost, want gfx.Size) gfx.Rect {
	pp.t.Helper()
	a := pp.h.app
	width, height := protoWindowWidth, protoWindowHeight
	var got gfx.Rect
	for i := range 4 {
		pp.frame()
		got = pp.root(conversation, host)
		dw, dh := want.Width-got.Width, want.Height-got.Height
		if math.Abs(float64(dw)) <= 0.5 && math.Abs(float64(dh)) <= 0.5 {
			return got
		}
		// The sidebar first takes the width from the editor, which keeps the window at the
		// prototype's 1600 points. A tool window never takes the editor's whole share, so when
		// the root is still short after that (the 1180 standalone scene), the window grows by
		// the rest too. The dump is measured against the root, so the window size never shows.
		if host == protoHostSidebar {
			a.layout.right += dw
		}
		if host != protoHostSidebar || i > 0 {
			width += int(math.Round(float64(dw)))
		}
		height += int(math.Round(float64(dh)))
		if err := pp.session.Resize(width, height); err != nil {
			pp.t.Fatal(err)
		}
	}
	pp.t.Fatalf("the %s host's Agent root is %gx%g, want %gx%g", host, got.Width, got.Height, want.Width, want.Height)
	return got
}

// capture paints the window and writes the scene's screenshot and dump to
// <out>/<scene>-<theme>-<language>.png and .json, the dump measured against the Agent root of
// conversation in host. It returns the dump, for a test to check values itself.
func (pp *protoParity) capture(scene string, conversation *agentConversation, host protoHost) protoDump {
	pp.t.Helper()
	pp.frame()
	base := filepath.Join(pp.out, scene+"-"+pp.look.theme+"-"+pp.look.language)
	if err := pp.session.Screenshot(base + ".png"); err != nil {
		pp.t.Fatal(err)
	}
	dump := protoDumpOf(pp.h.driver.Snapshot(), pp.root(conversation, host))
	dump.Scene, dump.Host, dump.Theme, dump.Language = scene, string(host), pp.look.theme, pp.look.language
	data, err := json.MarshalIndent(dump, "", "  ")
	if err != nil {
		pp.t.Fatal(err)
	}
	if err := os.WriteFile(base+".json", data, 0o644); err != nil {
		pp.t.Fatal(err)
	}
	return dump
}

// pixelsUniform checks whether an inset screenshot region has one nearly uniform color.
func (pp *protoParity) pixelsUniform(pngPath string, root, r protoRect) bool {
	pp.t.Helper()
	file, err := os.Open(pngPath)
	if err != nil {
		pp.t.Fatal(err)
	}
	defer file.Close()
	imageData, err := png.Decode(file)
	if err != nil {
		pp.t.Fatal(err)
	}
	frame := pp.h.driver.Frame()
	if frame.Width <= 0 {
		pp.t.Fatal("window frame has no width")
	}
	scale := float32(imageData.Bounds().Dx()) / frame.Width
	left := int(math.Ceil(float64((root.X+r.X)*scale))) + 1
	top := int(math.Ceil(float64((root.Y+r.Y)*scale))) + 1
	right := int(math.Floor(float64((root.X+r.X+r.Width)*scale))) - 1
	bottom := int(math.Floor(float64((root.Y+r.Y+r.Height)*scale))) - 1
	if left < 0 || top < 0 || right > imageData.Bounds().Dx() || bottom > imageData.Bounds().Dy() || left >= right || top >= bottom {
		pp.t.Fatalf("pixel region is outside screenshot: rect=%+v root=%+v image=%v", r, root, imageData.Bounds())
	}
	first := color.NRGBAModel.Convert(imageData.At(left, top)).(color.NRGBA)
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			got := color.NRGBAModel.Convert(imageData.At(x, y)).(color.NRGBA)
			if absByte(got.R, first.R) > 3 || absByte(got.G, first.G) > 3 || absByte(got.B, first.B) > 3 {
				return false
			}
		}
	}
	return true
}

func absByte(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

// protoDump is what the Agent root painted in one frame, in the units and the formats probe.mjs
// prints the prototype in: points relative to the root's top-left corner, colors as the browser's
// computed style writes them ("rgb(r, g, b)" or "rgba(r, g, b, a)").
type protoDump struct {
	Scene    string `json:"scene"`
	Host     string `json:"host"`
	Theme    string `json:"theme"`
	Language string `json:"language"`
	// Root is the Agent root in window points; every other rect is relative to its corner.
	Root protoRect `json:"root"`
	// Texts are the texts painted inside the root, in paint order.
	Texts []protoText `json:"texts"`
	// Hits are the root's hit targets: its buttons, fields, rows and labelled regions.
	Hits []protoHit `json:"hits"`
	// Boxes are the filled rectangles and shadows painted inside the root, in paint order. A box
	// with a 1-point border shows as two boxes: the border's color over the whole box, then the
	// fill inset by one point. An outline with no fill is a shape.
	Boxes []protoBox `json:"boxes"`
	// Shapes are runs of triangles painted one after another in one color: an icon, an outline
	// with no fill, a divider drawn as a path. Each shows the bounds of its run.
	Shapes []protoShape `json:"shapes"`
}

// protoRect is a rectangle in points.
type protoRect struct {
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Width  float32 `json:"w"`
	Height float32 `json:"h"`
}

// protoText is one painted text.
type protoText struct {
	Text string    `json:"text"`
	Rect protoRect `json:"rect"`
	// Width is the width the text's glyphs take, which a hugging box is its padding wider than.
	Width  float32 `json:"width"`
	Size   float32 `json:"size"`
	Weight string  `json:"weight"`
	Mono   bool    `json:"mono,omitempty"`
	Italic bool    `json:"italic,omitempty"`
	Color  string  `json:"color"`
	// Cut reports that the text runs past the region it is clipped to, so part of it is hidden.
	Cut bool `json:"cut,omitempty"`
}

// protoHit is one hit target.
type protoHit struct {
	Label    string    `json:"label"`
	Value    string    `json:"value,omitempty"`
	Hint     string    `json:"hint,omitempty"`
	Role     string    `json:"role"`
	Rect     protoRect `json:"rect"`
	Disabled bool      `json:"disabled,omitempty"`
	Selected bool      `json:"selected,omitempty"`
	Checked  bool      `json:"checked,omitempty"`
}

// protoBox is one filled rectangle or shadow.
type protoBox struct {
	Kind   string    `json:"kind"`
	Rect   protoRect `json:"rect"`
	Color  string    `json:"color"`
	Radius float32   `json:"radius,omitempty"`
	// Shadow is the CSS box-shadow a shadow box casts, "x y blur spread color".
	Shadow string `json:"shadow,omitempty"`
}

// protoShape is a run of triangles in one color.
type protoShape struct {
	Rect      protoRect `json:"rect"`
	Color     string    `json:"color"`
	Triangles int       `json:"triangles"`
}

// protoDumpOf is what snapshot painted inside root.
func protoDumpOf(snapshot app.Snapshot, root gfx.Rect) protoDump {
	dump := protoDump{Root: protoRectOf(root, gfx.Point{})}
	origin := gfx.Point{X: root.X, Y: root.Y}
	for index, text := range snapshot.Texts {
		// A text drawn fully transparent (a hover action at rest) is not seen, so it is left out.
		if !protoInside(text.Bounds, root) || text.Style.Color.Alpha <= 0 {
			continue
		}
		width := text.Bounds.Width
		if index < len(snapshot.TextWidths) && snapshot.TextWidths[index] > 0 {
			width = snapshot.TextWidths[index]
		}
		cut := text.HasClip && (text.Bounds.X+width > text.ClipOf.X+text.ClipOf.Width+0.5 || text.Bounds.X < text.ClipOf.X-0.5 ||
			text.Bounds.Y < text.ClipOf.Y-0.5 || text.Bounds.Y+text.Bounds.Height > text.ClipOf.Y+text.ClipOf.Height+0.5)
		dump.Texts = append(dump.Texts, protoText{
			Text: text.Value, Rect: protoRectOf(text.Bounds, origin), Width: protoRound(width), Size: text.Style.Size,
			Weight: protoWeight(text.Style.Weight), Mono: text.Style.Mono, Italic: text.Style.Italic,
			Color: protoColor(text.Style.Color), Cut: cut,
		})
	}
	for _, hit := range snapshot.Hits {
		if !protoInside(hit.Bounds, root) {
			continue
		}
		dump.Hits = append(dump.Hits, protoHit{
			Label: hit.Label, Value: hit.Value, Hint: hit.Hint, Role: fmt.Sprint(hit.Role), Rect: protoRectOf(hit.Bounds, origin),
			Disabled: hit.Disabled, Selected: hit.Selected, Checked: hit.Checked,
		})
	}
	var shape *protoShape
	var shapeBounds gfx.Rect
	closeShape := func() {
		if shape != nil {
			shape.Rect = protoRectOf(shapeBounds, origin)
			dump.Shapes = append(dump.Shapes, *shape)
			shape = nil
		}
	}
	for _, primitive := range snapshot.Primitives {
		switch primitive.Kind {
		case app.RectanglePrimitive, app.ShadowPrimitive:
			closeShape()
			if !protoInside(primitive.Bounds, root) || primitive.Color.Alpha <= 0 {
				continue
			}
			box := protoBox{Kind: "rect", Rect: protoRectOf(primitive.Bounds, origin), Color: protoColor(primitive.Color),
				Radius: primitive.Radius}
			if primitive.Kind == app.ShadowPrimitive {
				s := primitive.Shadow
				box.Kind = "shadow"
				box.Shadow = fmt.Sprintf("%g %g %g %g %s", s.OffsetX, s.OffsetY, s.Blur, s.Spread, protoColor(primitive.Color))
			}
			dump.Boxes = append(dump.Boxes, box)
		case app.TrianglePrimitive:
			bounds := protoTriangleBounds(primitive.Points)
			if !protoInside(bounds, root) {
				closeShape()
				continue
			}
			color := protoColor(primitive.Color)
			if shape != nil && shape.Color == color {
				shape.Triangles++
				shapeBounds = protoUnion(shapeBounds, bounds)
				continue
			}
			closeShape()
			shape = &protoShape{Color: color, Triangles: 1}
			shapeBounds = bounds
		default:
			closeShape()
		}
	}
	closeShape()
	return dump
}

// protoInside reports that r lies at least partly inside root.
func protoInside(r, root gfx.Rect) bool {
	return r.Width > 0 && r.Height > 0 && r.X < root.X+root.Width && r.X+r.Width > root.X && r.Y < root.Y+root.Height && r.Y+r.Height > root.Y
}

// protoRectOf is r measured from origin, rounded to hundredths.
func protoRectOf(r gfx.Rect, origin gfx.Point) protoRect {
	return protoRect{X: protoRound(r.X - origin.X), Y: protoRound(r.Y - origin.Y), Width: protoRound(r.Width), Height: protoRound(r.Height)}
}

// protoRound rounds v to hundredths, so the dump does not carry float noise.
func protoRound(v float32) float32 {
	return float32(math.Round(float64(v)*100) / 100)
}

// protoTriangleBounds is the smallest rectangle holding the three points.
func protoTriangleBounds(points [3]gfx.Point) gfx.Rect {
	minX, minY := points[0].X, points[0].Y
	maxX, maxY := minX, minY
	for _, point := range points[1:] {
		minX, minY = min(minX, point.X), min(minY, point.Y)
		maxX, maxY = max(maxX, point.X), max(maxY, point.Y)
	}
	return gfx.Rect{X: minX, Y: minY, Width: maxX - minX, Height: maxY - minY}
}

// protoUnion is the smallest rectangle holding a and b.
func protoUnion(a, b gfx.Rect) gfx.Rect {
	x, y := min(a.X, b.X), min(a.Y, b.Y)
	return gfx.Rect{X: x, Y: y, Width: max(a.X+a.Width, b.X+b.Width) - x, Height: max(a.Y+a.Height, b.Y+b.Height) - y}
}

// protoColor writes c as the browser's computed style does: "rgb(r, g, b)" when opaque,
// "rgba(r, g, b, a)" otherwise, alpha with at most three decimals.
func protoColor(c gfx.Color) string {
	channel := func(v float32) int { return int(math.Round(float64(v) * 255)) }
	r, g, b := channel(c.Red), channel(c.Green), channel(c.Blue)
	if c.Alpha >= 1 {
		return fmt.Sprintf("rgb(%d, %d, %d)", r, g, b)
	}
	alpha := strconv.FormatFloat(math.Round(float64(c.Alpha)*1000)/1000, 'f', -1, 64)
	return fmt.Sprintf("rgba(%d, %d, %d, %s)", r, g, b, alpha)
}

// protoWeight names a Viva font weight by the CSS weight it stands for (gfx/theme.go), so it
// reads against the prototype's font-weight: "400", "500", "600", "700", or the number itself
// when it is none of them.
func protoWeight(weight float32) string {
	for _, named := range []struct {
		weight float32
		css    string
	}{
		{gfx.WeightLight, "300"}, {gfx.WeightRegular, "400"}, {gfx.WeightMedium, "500"}, {gfx.WeightSemibold, "600"}, {gfx.WeightBold, "700"},
	} {
		if math.Abs(float64(weight-named.weight)) < 0.001 {
			return named.css
		}
	}
	return strconv.FormatFloat(float64(weight), 'g', -1, 32)
}

// protoConversation is a conversation with agent the scene fills in: an empty transcript with
// the id given, so two conversations of one scene stay apart.
func protoConversation(agent agents.CatalogAgent, id string) *agentConversation {
	return &agentConversation{agent: agent, transcript: agents.NewTranscript(id, agent.PluginID, agent.AgentID)}
}

// TestProtoParityKitMeasuresTheRoot checks the kit itself: in both hosts the root it finds is the
// size fit asked for, and the dump places the conversation inside it.
func TestProtoParityKitMeasuresTheRoot(t *testing.T) {
	protoParityLooks(t, func(pp *protoParity) {
		conversation := sampleConversation(pp.catalog[0])
		for _, host := range []struct {
			host protoHost
			want gfx.Size
		}{
			{protoHostSidebar, gfx.Size{Width: 420, Height: 896}},
			{protoHostSidebar, gfx.Size{Width: 1178, Height: 886}},
			{protoHostTab, gfx.Size{Width: 1314, Height: 860}},
		} {
			pp.show(conversation, host.host)
			root := pp.fit(conversation, host.host, host.want)
			dump := pp.capture(fmt.Sprintf("kit-%s-%g", host.host, host.want.Width), conversation, host.host)
			if dump.Root.Width != protoRound(root.Width) || dump.Root.Height != protoRound(root.Height) {
				t.Fatalf("%s: dump root %+v, fitted %+v", host.host, dump.Root, root)
			}
			if len(dump.Texts) == 0 || len(dump.Boxes) == 0 {
				t.Fatalf("%s: dumped %d texts and %d boxes inside the root", host.host, len(dump.Texts), len(dump.Boxes))
			}
		}
	})
}
