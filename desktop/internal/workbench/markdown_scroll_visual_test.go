//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestVisualMarkdownSplitScroll(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en-US", "zh-Hans"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				h, session, shot := ellipsisVisual(t, &testKernel{Client: core.NewClient()}, theme, language, "markdown-split")
				h.app.setMarkdownNativePreview(true)
				const notes = "# Field notes · 观察笔记\n\n## Spring walk · 春日漫步\n\n" +
					"The first cherry blossoms opened in early April. The trees along the path by the river were still in bud.\n" +
					"河边小径上的樱花还在含苞待放。\n\n" +
					"```text\n08:15  East gate\n09:10  River bend\n```\n\n" +
					"## River bend · 河湾\n\nA pair of herons waited by the bridge.\n\n" +
					"> 两只苍鹭在桥下的浅滩里觅食。\n\n" +
					"### Birds · 鸟类\n\n- Grey heron · 苍鹭\n- Kingfisher · 翠鸟\n- Little egret · 白鹭\n\n" +
					"## Footpath · 小径\n\nRain left a line of petals along the path.\n雨后的小径上铺着一行花瓣。\n\n" +
					"### Weather · 天气\n\n- 08:00 Cloudy\n- 09:00 Light rain\n- 10:00 Clear\n\n" +
					"## Hilltop · 山顶\n\nThe wind picked up above the trees.\n\n" +
					"### Next visit · 下次观察\n\n- [ ] Photograph the trees\n- [ ] Count the nests\n- [ ] Sketch the bridge\n"
				d := openMarkdown(t, h, notes)
				const syncID = "desktop.markdown.syncScroll"
				const numbersID = "desktop.markdown.sourceLineNumbers"
				capture := func(scene, id string) {
					label := i18n.Shared(h.app.language(), id)
					if tip := hoverForTip(t, h, session, center(h.pageHit(label).Bounds)); tip != label {
						t.Fatalf("tooltip = %q, want %q", tip, label)
					}
					shot(scene)
				}
				capture("linked", syncID)
				clickMarkdownSwitch(t, h, syncID, false)
				clickMarkdownSwitch(t, h, numbersID, true)
				// A wheel event has its own coordinates. Move off the clicked
				// switch so returning to it starts a new tooltip delay.
				area := editorRect(h, d)
				if err := h.driver.Move(area.X+20, area.Y+40); err != nil {
					t.Fatal(err)
				}
				scrollMarkdown(t, h, area, 12*d.view.LineHeight())
				if editorTopLine(d) == 0 || pageTopLine(d.markdown) != 0 {
					t.Fatal("expected the source alone to scroll before capture")
				}
				capture("independent", numbersID)
			})
		}
	}
}
