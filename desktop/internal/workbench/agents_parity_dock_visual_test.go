//go:build vivahead && lithevisual

package workbench

import (
	"math"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestAgentProtoParityDock(t *testing.T) {
	sidebar := gfx.Size{Width: 420, Height: 896}
	tab := gfx.Size{Width: 1314, Height: 860}
	openUsage := func(_ *protoParity, conv *agentConversation) {
		agentDockAddRate(conv)
		conv.contextOpen = true
	}
	for _, scene := range []struct {
		name  string
		host  protoHost
		size  gfx.Size
		build func(pp *protoParity) *agentConversation
		setup func(pp *protoParity)
		open  func(pp *protoParity, conv *agentConversation)
	}{
		{"01-sidebar-default", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, nil},
		{"02-sidebar-perm-diff-expanded", protoHostSidebar, sidebar, func(pp *protoParity) *agentConversation { return agentDockOrderFixture(pp, true) }, nil, nil},
		{"03-tab-host", protoHostTab, tab, agentDockDefaultFixture, nil, nil},
		{"11-trigger-at", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(pp *protoParity, conv *agentConversation) { agentDockTrigger(pp, conv, "file") }},
		{"12-trigger-slash", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(pp *protoParity, conv *agentConversation) { agentDockTrigger(pp, conv, "command") }},
		{"13-trigger-dollar", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(pp *protoParity, conv *agentConversation) { agentDockTrigger(pp, conv, "resource") }},
		{"14-perm-mode-popup", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(_ *protoParity, conv *agentConversation) {
			conv.settingsOpen, conv.settingsFrom, conv.settingsPage = true, "mode", "mode"
		}},
		{"15-model-popup", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(_ *protoParity, conv *agentConversation) {
			conv.settingsOpen, conv.settingsFrom = true, "settings"
		}},
		{"16-usage-ctx-popup", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, openUsage},
		{"17-usage-rate-popup", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, openUsage},
		{"18-conv-questions", protoHostSidebar, sidebar, agentDockQuestionFixture, nil, nil},
		{"19-conv-queue-working", protoHostSidebar, sidebar, agentDockQueueFixture, nil, nil},
		{"21-new-empty-conv", protoHostSidebar, sidebar, agentDockEmptyFixture, nil, nil},
		{"22-dormant-record", protoHostSidebar, sidebar, agentDockDormantFixture, nil, nil},
		{"23-plan-cap-open", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(_ *protoParity, conv *agentConversation) { conv.planOpen = true }},
		{"24-attachment", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, agentDockAttachImage},
		{"25-tab-conv-queue", protoHostTab, tab, func(pp *protoParity) *agentConversation {
			// The prototype tab has no session rail. Use the native hidden-rail state for this capture.
			pp.h.app.agentsView.railHidden = true
			return agentDockQueueFixture(pp)
		}, nil, nil},
		{"26-tab-conv-questions", protoHostTab, tab, agentDockQuestionFixture, nil, nil},
		// Standalone sizes use the measured agentRoot, which excludes the browser host's frame.
		{"30-standalone-340", protoHostSidebar, gfx.Size{Width: 338, Height: 886}, agentDockDefaultFixture, nil, nil},
		{"30-standalone-420", protoHostSidebar, gfx.Size{Width: 418, Height: 886}, agentDockDefaultFixture, nil, nil},
		{"30-standalone-600", protoHostSidebar, gfx.Size{Width: 598, Height: 886}, agentDockDefaultFixture, nil, nil},
		{"30-standalone-880", protoHostSidebar, gfx.Size{Width: 878, Height: 886}, agentDockDefaultFixture, nil, nil},
		{"30-standalone-1180", protoHostSidebar, gfx.Size{Width: 1178, Height: 886}, agentDockDefaultFixture, nil, nil},
	} {
		t.Run(scene.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := scene.build(pp)
				if scene.name == "01-sidebar-default" {
					for _, option := range conv.transcript.Pending[0].Options {
						t.Logf("kind=%s label=%q renders zh=%q en=%q", option.OptionKind, option.Label, permissionOptionLabel(i18n.Chinese, option), permissionOptionLabel(i18n.English, option))
					}
				}
				pp.show(conv, scene.host)
				if scene.setup != nil {
					scene.setup(pp)
				}
				if scene.setup == nil {
					pp.fit(conv, scene.host, scene.size)
				}
				if scene.open != nil {
					scene.open(pp, conv)
				}
				dump := pp.capture(scene.name, conv, scene.host)
				assertDockComposerParity(t, dump, scene.name)
				if scene.name == "18-conv-questions" || scene.name == "26-tab-conv-questions" {
					assertDockQuestionParity(t, dump)
				}
				if scene.name == "19-conv-queue-working" || scene.name == "25-tab-conv-queue" {
					assertDockQueueParity(t, dump, pp.h.app.agentTokens())
					if scene.name == "19-conv-queue-working" {
						conv.transcript.Interaction.Paused = true
						paused := pp.capture("19-conv-queue-paused", conv, scene.host)
						conv.transcript.Interaction.Paused = false
						assertDockQueuePausedParity(t, paused, pp.h.app.agentTokens())
					}
				}
				if scene.name == "23-plan-cap-open" || scene.name == "24-attachment" {
					assertDockPlanParity(t, dump, pp.h.app.agentTokens(), scene.name)
				}
				if scene.name == "01-sidebar-default" || scene.name == "02-sidebar-perm-diff-expanded" {
					assertDockPermissionParity(t, dump, false)
					if scene.name == "01-sidebar-default" {
						conv.answering = conv.transcript.Pending[0].Permission
						assertDockPermissionParity(t, pp.capture("01-permission-answering", conv, scene.host), true)
					}
				}
			})
		})
	}
}

func assertDockQueueParity(t *testing.T, dump protoDump, tokens agentTokens) {
	t.Helper()
	// The .queue-card, .queue-head, .queue-row, .queue-text and .queue-act-btn values
	// are from prototype.html 1151–1176 and the 19-conv-queue-working-dark-dock.json
	// and 25-tab-conv-queue-dark-dock.json probes.
	firstRow := dockQueueFirstRow(dump)
	card := dockQueueCard(dump, firstRow.Rect, tokens)
	var secondRow, down, steer protoHit
	var actions []string
	for _, hit := range dump.Hits {
		if hit.Role == "option" && strings.Contains(hit.Label, "空结果集") {
			secondRow = hit
		}
		if hit.Role != "button" || !rectContains(card, hit.Rect) {
			continue
		}
		if rectContains(firstRow.Rect, hit.Rect) {
			switch hit.Label {
			case "下移", "Move down":
				down = hit
			case "立即发送", "Send now":
				steer = hit
			}
		}
		switch hit.Label {
		case "编辑", "移除", "立即发送", "Edit", "Remove", "Send now", "上移", "下移", "Move up", "Move down":
			actions = append(actions, hit.Label)
		}
	}
	var queueText, steerText protoText
	for _, text := range dump.Texts {
		if rectContains(firstRow.Rect, text.Rect) && strings.HasPrefix(text.Text, "改造完成后顺手把 OrderExportDto") {
			queueText = text
		}
		if rectContains(steer.Rect, text.Rect) && text.Text == steer.Label {
			steerText = text
		}
	}
	if card.Width == 0 || firstRow.Rect.Width == 0 || secondRow.Rect.Width == 0 || down.Rect.Width == 0 || steer.Rect.Width == 0 {
		t.Fatalf("queue geometry missing: card=%+v first=%+v second=%+v down=%+v steer=%+v", card, firstRow, secondRow, down, steer)
	}
	wantX, wantWidth := float32(12), float32(396)
	wantTextX, wantDownX, wantSteerX := float32(36), float32(265.7), float32(331.1)
	if dump.Host == string(protoHostTab) {
		wantX, wantWidth = 237, 840
		wantTextX, wantDownX, wantSteerX = 261, 934.7, 1000.1
	}
	if math.Abs(float64(card.X-wantX)) > 1 || math.Abs(float64(card.Width-wantWidth)) > 1 {
		t.Errorf(".queue-card from 19/25 probes: got %+v within root %+v, want x=%g width=%g", card, dump.Root, wantX, wantWidth)
	}
	headHeight := firstRow.Rect.Y - card.Y - 1
	if math.Abs(float64(headHeight-30.3)) > 1 || math.Abs(float64(firstRow.Rect.Height-35)) > 1 || math.Abs(float64(secondRow.Rect.Y-firstRow.Rect.Y-35)) > 1 || math.Abs(float64(queueText.Rect.X-wantTextX)) > 1 {
		t.Errorf("queue head/rows from 19/25 probes: headHeight=%g first=%+v second=%+v text=%+v", headHeight, firstRow, secondRow, queueText)
	}
	if len(actions) != 8 || math.Abs(float64(steer.Rect.Height-22)) > 1 || steerText.Size != 11 || steerText.Weight != "500" || steerText.Color != protoColor(tokens.accentText) || steerText.Cut {
		t.Errorf("queue actions from 19/25 probes: actions=%v steer=%+v label=%+v", actions, steer, steerText)
	}
	if dump.Language != "en" {
		if math.Abs(float64(down.Rect.X-wantDownX)) > 1 || math.Abs(float64(steer.Rect.X-wantSteerX)) > 1 || math.Abs(float64(steer.Rect.Width-67.9)) > 1.5 {
			t.Errorf("Chinese queue actions from 19/25 probes: down=%+v steer=%+v row=%+v card=%+v", down.Rect, steer.Rect, firstRow.Rect, card)
		}
	} else {
		// The English label is wider. Check the probe's 8 pt trailing inset and the
		// 65.4 pt span of the three fixed-width actions and their gaps.
		if math.Abs(float64(steer.Rect.X+steer.Rect.Width-(firstRow.Rect.X+firstRow.Rect.Width-8))) > 1 || math.Abs(float64(steer.Rect.X-down.Rect.X-65.4)) > 1 {
			t.Errorf("English queue action alignment: down=%+v steer=%+v row=%+v card=%+v", down.Rect, steer.Rect, firstRow.Rect, card)
		}
	}
}

func dockQueueFirstRow(dump protoDump) protoHit {
	for _, hit := range dump.Hits {
		if hit.Role == "option" && strings.Contains(hit.Label, "OrderExportDto") {
			return hit
		}
	}
	return protoHit{}
}

func dockQueueCard(dump protoDump, row protoRect, tokens agentTokens) protoRect {
	var card protoRect
	color := protoColor(tokens.border)
	consider := func(rect protoRect, ink string) {
		if ink == color && rect.Y < row.Y && rectContains(rect, row) && (card.Width == 0 || rect.Width*rect.Height < card.Width*card.Height) {
			card = rect
		}
	}
	for _, box := range dump.Boxes {
		consider(box.Rect, box.Color)
	}
	// The rounded border can be emitted as triangles when Viva clips the card.
	for _, shape := range dump.Shapes {
		consider(shape.Rect, shape.Color)
	}
	return card
}

func assertDockQueuePausedParity(t *testing.T, dump protoDump, tokens agentTokens) {
	t.Helper()
	// prototype.html 1002–1008 and 3721–3726 specify the 20 pt pill after the count
	// and the 22 pt resume button at the trailing edge of the 10 pt header inset.
	var count, pillText protoText
	var pill protoRect
	var resume protoHit
	for _, text := range dump.Texts {
		switch text.Text {
		case "已排队（2）", "Queued (2)":
			count = text
		case "已暂停", "Paused":
			pillText = text
		}
	}
	for _, box := range dump.Boxes {
		if box.Color == protoColor(tokens.warningSoft) && rectContains(box.Rect, pillText.Rect) {
			pill = box.Rect
			break
		}
	}
	for _, hit := range dump.Hits {
		if hit.Role == "button" && (hit.Label == "继续队列" || hit.Label == "Resume queue") {
			resume = hit
			break
		}
	}
	row := dockQueueFirstRow(dump).Rect
	card := dockQueueCard(dump, row, tokens)
	if card.Width == 0 || pill.Width == 0 || math.Abs(float64(pill.Height-20)) > 1 || math.Abs(float64(pill.X-(count.Rect.X+count.Rect.Width+6))) > 1 || math.Abs(float64(resume.Rect.Height-22)) > 1 || math.Abs(float64(resume.Rect.X+resume.Rect.Width-(card.X+card.Width-1-10))) > 1 {
		t.Errorf("paused queue from prototype.html 3721–3726: count=%+v pill=%+v resume=%+v row=%+v card=%+v", count.Rect, pill, resume.Rect, row, card)
	}
}

func assertDockPlanParity(t *testing.T, dump protoDump, tokens agentTokens, scene string) {
	t.Helper()
	// Plan cap geometry and text come from .plan-cap, .plan-cap-head, .plan-cap-list and
	// .plan-step in 23-plan-cap-open-dark-dock.json. The attachment tile values come from
	// .img-attach-tile, .img-attach-cap and .img-attach-rm in 24-attachment-dark-dock.json.
	if scene == "23-plan-cap-open" {
		var title, count, current protoText
		var rows []protoText
		for _, text := range dump.Texts {
			if text.Text == "计划" || text.Text == "Plan" {
				title = text
			}
			if text.Text == "3/4" {
				count = text
			}
			if strings.HasPrefix(text.Text, "运行 Gradle 单元测试") && text.Rect.Y < 661 {
				current = text
			}
			if text.Text == "梳理 OrderCheckoutService 与现有锁调用链" || text.Text == "Map OrderCheckoutService and the current lock chain" {
				rows = append(rows, text)
			}
		}
		var list protoRect
		var listFound bool
		for _, box := range dump.Boxes {
			if box.Kind == "rect" && box.Color == protoColor(tokens.elevated) && box.Rect.Width > 300 && box.Rect.Height > 60 {
				list = box.Rect
				listFound = true
			}
		}
		wantTitle := "计划"
		wantCountX, wantCurrentX := float32(68.46), float32(92.45)
		if dump.Language == "en" {
			wantTitle, wantCountX, wantCurrentX = "Plan", 69.71, 93.7
		}
		wantTitleX, wantTitleSize, wantTitleWeight := float32(39.62), float32(11.5), "600"
		if dump.Language == "zh" {
			wantTitleX, wantTitleSize, wantTitleWeight = 39.62, 11.5, "600"
		}
		if !listFound || math.Abs(float64(list.X-13)) > 1 || math.Abs(float64(list.Width-394)) > 1 || math.Abs(float64(list.Height-95)) > 1 || title.Text != wantTitle || math.Abs(float64(title.Rect.X-wantTitleX)) > 1 || math.Abs(float64(title.Size-wantTitleSize)) > .1 || title.Weight != wantTitleWeight || title.Color != protoColor(tokens.textPrimary) || count.Text != "3/4" || math.Abs(float64(count.Rect.X-wantCountX)) > 1 || math.Abs(float64(count.Size-11.5)) > .1 || count.Weight != "400" || count.Color != protoColor(tokens.textMuted) || math.Abs(float64(current.Rect.X-wantCurrentX)) > 1 || current.Size != 11.5 || current.Color != protoColor(tokens.textSecondary) || current.Weight != "400" || current.Cut || len(rows) != 1 || rows[0].Rect.X != 40 || math.Abs(float64(rows[0].Size-11.5)) > .1 || rows[0].Color != protoColor(tokens.textMuted) || rows[0].Weight != "400" || rows[0].Cut {
			t.Errorf("plan cap from 23-plan-cap-open-dark-dock.json .plan-cap-left/.plan-cap-cur/.plan-cap-list/.plan-step: list=%+v title=%+v count=%+v current=%+v rows=%+v", list, title, count, current, rows)
		}
		return
	}
	var tile protoRect
	var openHit protoHit
	var caption protoText
	var removeButton protoHit
	for _, hit := range dump.Hits {
		if hit.Role == "button" && hit.Label == "@paste-1.png" {
			openHit = hit
		}
		if hit.Role == "button" && (hit.Label == "移除 @paste-1.png" || hit.Label == "Remove @paste-1.png") {
			removeButton = hit
		}
	}
	for _, shape := range dump.Shapes {
		if shape.Color == protoColor(tokens.borderStrong) && rectContains(shape.Rect, openHit.Rect) &&
			math.Abs(float64(shape.Rect.Width-52)) <= 1 && math.Abs(float64(shape.Rect.Height-52)) <= 1 {
			tile = shape.Rect
			break
		}
	}
	for _, text := range dump.Texts {
		if text.Mono && text.Rect.X >= tile.X && text.Rect.Y >= tile.Y &&
			text.Rect.X+text.Rect.Width <= tile.X+tile.Width && text.Rect.Y+text.Rect.Height <= tile.Y+tile.Height &&
			text.Text != "×" {
			caption = text
		}
	}
	var textField protoHit
	for _, hit := range dump.Hits {
		if hit.Role == "textfield" {
			textField = hit
			break
		}
	}
	// Viva's 64 pt TextArea floor (base/textarea.go:371,857) puts the tile 4.1 pt above the
	// prototype attachment probe. Compare against its composer-relative position.
	wantTileY := textField.Rect.Y - 62 + 8
	if math.Abs(float64(tile.X-23)) > 1 || math.Abs(float64(tile.Y-wantTileY)) > 1 || math.Abs(float64(tile.Width-52)) > 1 || math.Abs(float64(tile.Height-52)) > 1 || caption.Text == "" || caption.Cut || math.Abs(float64(caption.Rect.X-tile.X-4)) > 1 || math.Abs(float64(caption.Rect.Y-tile.Y-35.3)) > 1 || math.Abs(float64(caption.Rect.Width-44)) > 1 || math.Abs(float64(caption.Size-8.5)) > .1 || !caption.Mono || caption.Color != "rgb(255, 255, 255)" || math.Abs(float64(removeButton.Rect.X-tile.X-34)) > 1 || math.Abs(float64(removeButton.Rect.Y-tile.Y-3)) > 1 || math.Abs(float64(removeButton.Rect.Width-15)) > 1 || math.Abs(float64(removeButton.Rect.Height-15)) > 1 {
		t.Errorf("image attachment from 24-attachment-dark-dock.json .img-attach-tile/.img-attach-cap/.img-attach-rm: tile=%+v wantY=%g textField=%+v caption=%+v button=%+v", tile, wantTileY, textField, caption, removeButton)
	}
}

func assertDockComposerParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
	assertDockButtonsParity(t, dump, scene)
	assertDockOpenButtonParity(t, dump, scene)
	if scene == "01-sidebar-default" || scene == "03-tab-host" || strings.HasPrefix(scene, "30-standalone-") {
		assertDockMeterParity(t, dump, scene)
	}
	if scene == "01-sidebar-default" || scene == "03-tab-host" || scene == "21-new-empty-conv" || strings.HasPrefix(scene, "30-standalone-") {
		assertDockBoundsParity(t, dump, scene)
	}
	if scene != "01-sidebar-default" && scene != "21-new-empty-conv" {
		return
	}
	var model protoText
	var effort protoText
	var modelButton protoHit
	var prompt protoHit
	modelName := "Sonnet 4.6"
	probeModelWidth := float32(142.812)
	if scene == "21-new-empty-conv" {
		modelName = "GPT-5.3 Codex"
		probeModelWidth = 166.852
	}
	modelFound := false
	effortFound := false
	modelButtonFound := false
	promptFound := false
	for _, text := range dump.Texts {
		if text.Text == modelName {
			model, modelFound = text, true
		}
		if text.Text == "High" {
			effort, effortFound = text, true
		}
	}
	for _, hit := range dump.Hits {
		if hit.Label == modelName+" · High" {
			modelButton, modelButtonFound = hit, true
		}
		if hit.Role == "textfield" {
			prompt, promptFound = hit, true
		}
	}

	probeName := "01-sidebar-default"
	if scene == "21-new-empty-conv" {
		probeName = "21-new-empty-conv"
	}
	if !modelFound {
		t.Fatalf(".model-pill-name from %s-dark-dock.json: %s text was not captured", probeName, modelName)
	}
	if !effortFound {
		t.Fatalf(".model-pill-effort from %s-dark-dock.json: High text was not captured", probeName)
	}
	if !modelButtonFound {
		t.Fatalf(".model-pill from %s-dark-dock.json: settings button was not captured", probeName)
	}
	if !promptFound {
		t.Fatalf("#composer-input from %s-dark-dock.json: textarea hit was not captured", probeName)
	}

	modelColor, effortColor := "rgb(225, 227, 232)", "rgb(111, 116, 127)"
	if dump.Theme == "light" {
		modelColor, effortColor = "rgb(24, 26, 31)", "rgb(134, 139, 152)"
	}
	// .model-pill-name values come from <scene>-dark-dock.json.
	if model.Size != 11.5 || model.Weight != "500" || model.Color != modelColor || model.Cut {
		t.Errorf(".model-pill-name from %s-%s-dock.json: got text=%q size=%v weight=%s color=%s cut=%t, want %q at 11.5px/500 %s cut=false", probeName, dump.Theme, model.Text, model.Size, model.Weight, model.Color, model.Cut, modelName, modelColor)
	}
	// .model-pill-effort values come from <scene>-dark-dock.json.
	if effort.Size != 10.5 || effort.Weight != "500" || effort.Color != effortColor || effort.Cut {
		t.Errorf(".model-pill-effort from %s-%s-dock.json: got size=%v weight=%s color=%s cut=%t, want 10.5px/500 %s cut=false", probeName, dump.Theme, effort.Size, effort.Weight, effort.Color, effort.Cut, effortColor)
	}
	// .model-pill geometry comes from <scene>-dark-dock.json. The allowed width delta is the model text-width delta.
	card := dockComposerRect(t, dump, probeCardWidth(scene))
	if math.Abs(float64(modelButton.Rect.X-81)) > 1 || math.Abs(float64(modelButton.Rect.Width-probeModelWidth)) > 2 || modelButton.Rect.Height != 26 || math.Abs(float64(card.Y+card.Height-(modelButton.Rect.Y+modelButton.Rect.Height)-9)) > 1 {
		t.Errorf(".model-pill from %s-dark-dock.json: got rect=%+v and card=%+v, want x=81 width near %v and 9 pt bottom inset", probeName, modelButton.Rect, card, probeModelWidth)
	}
	// #composer-input x and width come from <scene>-dark-dock.json. Its height and y are shifted by Viva's 64 pt textarea floor, so compare the stable 32 pt plan-cap offset from .composer-card.
	promptTopMatches := scene != "01-sidebar-default" || math.Abs(float64(prompt.Rect.Y-card.Y-32)) <= 1
	if math.Abs(float64(prompt.Rect.X-13)) > 1 || math.Abs(float64(prompt.Rect.Width-394)) > 1 || !promptTopMatches {
		t.Errorf("#composer-input from %s-dark-dock.json: got rect=%+v and card=%+v, want x=13 width=394 and 32 pt top inset", probeName, prompt.Rect, card)
	}
	if strings.HasPrefix(dump.Language, "en") {
		for _, text := range dump.Texts {
			if text.Rect.Y >= prompt.Rect.Y && text.Rect.Y < prompt.Rect.Y+prompt.Rect.Height && text.Cut {
				t.Errorf("#composer-input from %s-dark-en-dock.json: English text %q is cut", probeName, text.Text)
			}
		}
	}
}

func assertDockMeterParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
	var meter protoRect
	var rateFound bool
	for _, hit := range dump.Hits {
		switch hit.Label {
		case "上下文窗口", "Context window":
			meter = hit.Rect
		case "用量额度", "Usage limits":
			rateFound = true
		}
	}
	var percent protoText
	for _, text := range dump.Texts {
		if text.Text == "38%" {
			percent = text
			break
		}
	}
	// 01-sidebar-default-{dark,light}-dock.json #ctx-pct inherits .meter-btn ink.
	ink := "rgb(111, 116, 127)"
	if dump.Theme == "light" {
		ink = "rgb(134, 139, 152)"
	}
	if scene == "16-usage-ctx-popup" {
		ink = "rgb(225, 227, 232)"
		if dump.Theme == "light" {
			ink = "rgb(24, 26, 31)"
		}
	}
	// 01-sidebar-default-dark-dock.json .meter-btn and its wide counterparts in 03 and 30.
	if math.Abs(float64(meter.Height-24)) > 1 || math.Abs(float64(meter.Width-46.9)) > 1 {
		t.Errorf("%s .meter-btn: got rect=%+v, want 46.9×24 pt", scene, meter)
	}
	if scene == "01-sidebar-default" {
		// 01-sidebar-default-dark-dock.json #btn-usage-ctx. The textarea floor shifts y, so compare to the card bottom.
		card := dockComposerRect(t, dump, 396)
		if math.Abs(float64(meter.X-320.1)) > 1 || math.Abs(float64(card.Y+card.Height-meter.Y-meter.Height-10)) > 1 {
			t.Errorf(".meter-btn: got rect=%+v, want x=320.1 and bottom inset=10", meter)
		}
	}
	// 01-sidebar-default-dark-dock.json .meter-rate is hidden. 03-tab-host-dark-dock.json and
	// 30-standalone-{600,880,1180}-dark-dock.json .meter-rate has a 24 pt box.
	wantRate := scene == "03-tab-host" || scene == "30-standalone-600" || scene == "30-standalone-880" || scene == "30-standalone-1180"
	if rateFound != wantRate {
		t.Errorf("%s .meter-rate visible=%t, want %t", scene, rateFound, wantRate)
	}
	// 01-sidebar-default-{dark,light}-dock.json #ctx-pct is 10.5 pt, regular and monospace.
	if percent.Size != 10.5 || percent.Weight != "400" || percent.Color != ink || !percent.Mono || percent.Cut {
		t.Errorf("%s #ctx-pct: got %+v, want 10.5 pt regular monospace in %s", scene, percent, ink)
	}
	if scene == "16-usage-ctx-popup" {
		// CSS 1306 gives .meter-btn.pop-open the hover surface and primary ink.
		openSurface := "rgb(54, 57, 65)"
		if dump.Theme == "light" {
			openSurface = "rgb(230, 234, 240)"
		}
		foundSurface := false
		for _, box := range dump.Boxes {
			if box.Rect == meter && box.Color == openSurface {
				foundSurface = true
				break
			}
		}
		if !foundSurface {
			t.Errorf("CSS 1306 .meter-btn.pop-open: missing %s surface at %+v", openSurface, meter)
		}
	}
}

func assertDockButtonsParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
	label, selector := "Send", ".send-round-btn"
	if dump.Language != "en" {
		label = "发送"
	}
	var wantX, wantBottom float32
	switch scene {
	case "01-sidebar-default":
		// 01-sidebar-default-dark-dock.json .send-round-btn and .composer-card.
		wantX, wantBottom = 371, 8.0
	case "18-conv-questions":
		// 18-conv-questions-dark-dock.json .send-round-btn:disabled and .composer-card.
		wantX, wantBottom = 371, 8.0
	case "21-new-empty-conv":
		// 21-new-empty-conv-dark-dock.json .send-round-btn and .composer-card.
		wantX, wantBottom = 371, 8.0
	default:
		return
	}
	var button protoRect
	for _, hit := range dump.Hits {
		if hit.Label == label {
			button = hit.Rect
			break
		}
	}
	// Disabled Send has no hit target. Its translucent accent fill identifies the rendered button.
	if button.Width == 0 && scene == "18-conv-questions" {
		for _, box := range dump.Boxes {
			if box.Color == "rgba(53, 116, 240, 0.35)" && box.Radius == 14 {
				button = box.Rect
				break
			}
		}
	}
	// The dark dock probes above put the 28 pt circle 9 pt from the card's right edge.
	// Card-relative vertical geometry is unaffected by the Viva textarea's 64 pt floor.
	card := dockComposerRect(t, dump, 396)
	rightInset := card.X + card.Width - button.X - button.Width
	bottomInset := card.Y + card.Height - button.Y - button.Height
	if button.Width != 28 || button.Height != 28 || math.Abs(float64(button.X-wantX)) > 1 || math.Abs(float64(rightInset-9)) > 1 || math.Abs(float64(bottomInset-wantBottom)) > 1 {
		t.Errorf("%s from %s-dark-dock.json: got button=%+v card=%+v, want 28x28 at x=%v, right inset=9 and bottom inset=%v", selector, scene, button, card, wantX, wantBottom)
	}
}

func assertDockOpenButtonParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
	var x float32
	var selector string
	switch scene {
	case "14-perm-mode-popup":
		// 14-perm-mode-popup-{dark,light}-dock.json .round-tool-btn.pop-open.
		x, selector = 51, ".round-tool-btn.pop-open"
	case "15-model-popup":
		// 15-model-popup-{dark,light}-dock.json .model-pill.pop-open.
		x, selector = 81, ".model-pill.pop-open"
	default:
		return
	}
	// Both popup probes specify the accent border, fill and ink below.
	border, fill, ink := "rgba(53, 116, 240, 0.42)", "rgba(53, 116, 240, 0.15)", "rgb(116, 164, 255)"
	if dump.Theme == "light" {
		border, fill, ink = "rgba(53, 116, 240, 0.34)", "rgba(53, 116, 240, 0.1)", "rgb(37, 90, 200)"
	}
	card := dockComposerRect(t, dump, 396)
	var button protoRect
	for _, box := range dump.Boxes {
		if math.Abs(float64(box.Rect.X-x)) <= 1 && box.Rect.Height == 26 && box.Rect.Y > card.Y && box.Color == fill {
			button = box.Rect
			break
		}
	}
	var borderFound, inkFound bool
	for _, shape := range dump.Shapes {
		borderFound = borderFound || shape.Rect == button && shape.Color == border
		if scene == "14-perm-mode-popup" {
			inkFound = inkFound || shape.Color == ink && shape.Rect.X > button.X && shape.Rect.X+shape.Rect.Width < button.X+button.Width && shape.Rect.Y > button.Y && shape.Rect.Y+shape.Rect.Height < button.Y+button.Height
		}
	}
	if scene == "15-model-popup" {
		for _, text := range dump.Texts {
			inkFound = inkFound || text.Text == "Sonnet 4.6" && text.Color == ink && text.Rect.Y >= button.Y && text.Rect.Y < button.Y+button.Height
		}
	}
	if button.Width == 0 || !borderFound || !inkFound {
		t.Errorf("%s from %s-%s-dock.json: fill box=%+v border=%t ink=%t", selector, scene, dump.Theme, button, borderFound, inkFound)
	}
}

func probeCardWidth(scene string) float32 {
	switch scene {
	case "01-sidebar-default", "21-new-empty-conv":
		return 396
	case "03-tab-host", "30-standalone-1180":
		return 840
	case "30-standalone-600":
		return 562
	case "30-standalone-880":
		return 820
	default:
		return 0
	}
}

func assertDockBoundsParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
	width := probeCardWidth(scene)
	if width == 0 {
		return
	}
	card := dockComposerRect(t, dump, width)
	if math.Abs(float64(card.Width-width)) > 1 {
		t.Errorf(".composer-card from %s-dark-dock.json: got width=%v, want %v", scene, card.Width, width)
	}
	if scene == "30-standalone-880" && math.Abs(float64(card.X-29)) > 1 {
		t.Errorf(".composer-card from 30-standalone-880-dark-dock.json: got x=%v, want 29", card.X)
	}
	if scene == "30-standalone-1180" && math.Abs(float64(card.X-169)) > 1 {
		t.Errorf(".composer-card from 30-standalone-1180-dark-dock.json: got x=%v, want 169", card.X)
	}
	if scene == "01-sidebar-default" {
		footerY := float32(0)
		footerFound := false
		for _, text := range dump.Texts {
			if text.Text == "Sample Agent" {
				footerY, footerFound = text.Rect.Y, true
				footerColor := "rgb(111, 116, 127)"
				if dump.Theme == "light" {
					footerColor = "rgb(134, 139, 152)"
				}
				// 01-sidebar-default-dark-dock.json .composer-grounding #grounding-agent.
				if text.Size != 11 || text.Weight != "400" || text.Color != footerColor || text.Cut {
					t.Errorf(".composer-grounding #grounding-agent from 01-sidebar-default-%s-dock.json: got size=%v weight=%s color=%s cut=%t", dump.Theme, text.Size, text.Weight, text.Color, text.Cut)
				}
				break
			}
		}
		if !footerFound || math.Abs(float64(footerY-(card.Y+card.Height)-9)) > 1.5 {
			t.Errorf(".composer-grounding from 01-sidebar-default-dark-dock.json: footer y=%v card=%+v, want the 7 pt .composer-grounding gap after accounting for its 2 pt line-box offset", footerY, card)
		}
	}
}

func dockComposerRect(t *testing.T, dump protoDump, width float32) protoRect {
	t.Helper()
	for _, shape := range dump.Shapes {
		if math.Abs(float64(shape.Rect.Width-width)) <= 1 && shape.Rect.Y > 500 && shape.Rect.Y < 900 {
			return shape.Rect
		}
	}
	t.Fatalf(".composer-card from native capture: no border shape near %v pt width", width)
	return protoRect{}
}

func assertDockPermissionParity(t *testing.T, dump protoDump, disabled bool) {
	t.Helper()
	// The answer order and classes come from prototype.html:3670–3674 and
	// .btn-primary, .btn-secondary and .btn-danger-ghost in 01-sidebar-default-{dark,light}-dock.json.
	labels := [3]string{"✓ 允许", "始终允许", "× 拒绝"}
	if dump.Language == "en" {
		labels = [3]string{"✓ Allow", "Always Allow", "× Deny"}
	}
	inks := [3]string{"rgb(255, 255, 255)", "rgb(225, 227, 232)", "rgb(158, 162, 172)"}
	secondaryFill := "rgb(43, 46, 51)"
	if dump.Theme == "light" {
		inks[1], inks[2] = "rgb(24, 26, 31)", "rgb(88, 93, 107)"
		secondaryFill = "rgb(241, 243, 246)"
	}
	var title, command protoText
	var buttons []protoHit
	var box protoRect
	for _, text := range dump.Texts {
		if text.Text == "运行 Gradle 并发单元测试" {
			title = text
		}
		if strings.HasPrefix(text.Text, "$ ./gradlew :order-service:test --tests") {
			command = text
		}
	}
	for _, hit := range dump.Hits {
		if hit.Role == "button" {
			for _, label := range labels {
				if hit.Label == label {
					buttons = append(buttons, hit)
				}
			}
		}
	}
	for _, shape := range dump.Shapes {
		if shape.Rect.Width == 396 && shape.Rect.Y > 100 {
			box = shape.Rect
			break
		}
	}
	if title.Size != 12 || command.Size != 11.5 || !command.Mono || box.Width != 396 {
		t.Errorf("permission card from 01-sidebar-default-%s-dock.json differs: title=%+v command=%+v box=%+v", dump.Theme, title, command, box)
	}
	if len(buttons) != len(labels) {
		t.Fatalf("permission answers = %+v, want exactly %q", buttons, labels)
	}
	for i, hit := range buttons {
		if hit.Label != labels[i] || hit.Disabled != disabled || hit.Rect.Height != 27 {
			t.Errorf("permission answer %d = %+v, want %q at 27 pt, disabled=%t", i, hit, labels[i], disabled)
		}
		if i > 0 && math.Abs(float64(hit.Rect.X-buttons[i-1].Rect.X-buttons[i-1].Rect.Width-6)) > 1 {
			t.Errorf("permission answer %d does not follow the previous answer by 6 pt", i)
		}
		if disabled {
			continue
		}
		weight := [3]string{"500", "500", "400"}[i]
		var painted bool
		for _, text := range dump.Texts {
			if text.Text == hit.Label && text.Size == 12 && text.Weight == weight && text.Color == inks[i] && !text.Cut {
				painted = true
				break
			}
		}
		if !painted {
			t.Errorf("permission answer %q lacks its 12 pt, %s, %s text", hit.Label, weight, inks[i])
		}
		fill := [3]string{"rgb(53, 116, 240)", secondaryFill, ""}[i]
		var hasFill bool
		for _, paint := range dump.Boxes {
			if paint.Kind == "rect" && math.Abs(float64(paint.Rect.X-hit.Rect.X)) <= 1 &&
				math.Abs(float64(paint.Rect.Y-hit.Rect.Y)) <= 1 && math.Abs(float64(paint.Rect.Width-hit.Rect.Width)) <= 3 {
				hasFill = hasFill || paint.Color == fill || fill == ""
			}
		}
		if hasFill != (fill != "") {
			t.Errorf("permission answer %q has unexpected fill, want %q", hit.Label, fill)
		}
	}
}

func assertDockQuestionParity(t *testing.T, dump protoDump) {
	t.Helper()
	// Values come from prototype.html CSS 1109–1117 and runs/dock/probe/18-conv-questions-dark-dock.json.
	var title, answer, description protoText
	var skip, submit, firstOption protoHit
	var block protoBox
	var radio protoShape
	var optionLabel protoText
	for _, text := range dump.Texts {
		if text.Text == "1. 流式 CSV 导出建议采用哪种修复方案？" {
			title = text
		}
		if strings.HasPrefix(text.Text, "独立只读事务 + try-with-resources") {
			answer = text
		}
		if strings.HasPrefix(text.Text, "改动最小，添加 @Transactional") {
			description = text
		}
	}
	skipLabel, submitLabel := "跳过提问", "✓ 提交回答"
	if strings.HasPrefix(dump.Language, "en") {
		skipLabel, submitLabel = "Skip question", "✓ Submit answer"
	}
	for _, hit := range dump.Hits {
		if hit.Label == skipLabel {
			skip = hit
		}
		if hit.Label == submitLabel {
			submit = hit
		}
		if hit.Role == "button" && strings.HasPrefix(hit.Label, "独立只读事务") {
			firstOption = hit
		}
	}
	for _, box := range dump.Boxes {
		if box.Kind == "rect" && box.Radius == agentRadiusMD && rectContains(box.Rect, title.Rect) &&
			(block.Rect.Width == 0 || box.Rect.Width < block.Rect.Width) {
			block = box
		}
	}
	for _, shape := range dump.Shapes {
		if shape.Rect.Width >= 13 && shape.Rect.Width <= 15 && rectContains(firstOption.Rect, shape.Rect) {
			radio = shape
			break
		}
	}
	for _, text := range dump.Texts {
		if strings.HasPrefix(text.Text, "独立只读事务") {
			optionLabel = text
			break
		}
	}
	if title.Text == "" || answer.Text == "" || description.Text == "" || skip.Rect.Width == 0 || submit.Rect.Width == 0 {
		t.Fatalf("question elements from 18-conv-questions-dark-dock.json: title=%+v answer=%+v description=%+v skip=%+v submit=%+v", title, answer, description, skip, submit)
	}
	wantX, wantTitleX, wantOptionX, wantRadioX, wantLabelX := float32(24), float32(35), float32(35), float32(44), float32(66)
	wantWidth, wantInnerWidth := float32(365), float32(343)
	if dump.Scene == "26-tab-conv-questions" {
		cardWidth := float32(0)
		for _, box := range dump.Boxes {
			if box.Radius == agentRadiusLG && box.Rect.Width > block.Rect.Width {
				cardWidth = box.Rect.Width
			}
		}
		wantX, wantTitleX, wantOptionX = block.Rect.X, block.Rect.X+11, block.Rect.X+11
		wantWidth = cardWidth - 2 - 22 - 7
		wantInnerWidth = wantWidth - 22
		wantRadioX, wantLabelX = wantOptionX+9, wantOptionX+31
		// Scene 26's content exceeds the 240 pt scroll maximum, so the 7 pt scrollbar gutter reduces the block width.
	}
	if math.Abs(float64(block.Rect.X-wantX)) > 1 || math.Abs(float64(block.Rect.Width-wantWidth)) > 1 || math.Abs(float64(title.Rect.X-wantTitleX)) > 1 || math.Abs(float64(title.Rect.Y-block.Rect.Y-10)) > 1 || math.Abs(float64(firstOption.Rect.X-wantOptionX)) > 1 || math.Abs(float64(firstOption.Rect.Width-wantInnerWidth)) > 1 || math.Abs(float64(radio.Rect.X-wantRadioX)) > 1 || math.Abs(float64(optionLabel.Rect.X-wantLabelX)) > 1 {
		t.Errorf(".q-block/.q-title/.q-opt/.q-radio/.q-opt-label from scene 18 probe: block=%+v title=%+v option=%+v radio=%+v label=%+v", block.Rect, title.Rect, firstOption.Rect, radio.Rect, optionLabel.Rect)
	}
	if dump.Scene == "18-conv-questions" {
		var unselectedLabel protoText
		selectedX := optionLabel.Rect.X
		for _, text := range dump.Texts {
			if text.Text == "改为游标分页批处理（无长事务）" {
				unselectedLabel = text
				break
			}
		}
		// The .q-opt CSS rule in prototype.html 1121–1125 gives selected and unselected rows identical padding.
		if unselectedLabel.Text == "" || math.Abs(float64(selectedX-unselectedLabel.Rect.X)) > 0.5 {
			t.Errorf(".q-opt selected/unselected label x positions differ: selected=%g unselected=%+v", selectedX, unselectedLabel)
		}
	}
	if title.Size != 12 || title.Weight != "600" || answer.Size != 12 || answer.Weight != "500" || description.Size != 11 || description.Weight != "400" || skip.Rect.Height != 27 || submit.Rect.Height != 27 {
		t.Errorf("question typography/buttons from 18/26 probes: title=%+v answer=%+v description=%+v skip=%+v submit=%+v", title, answer, description, skip, submit)
	}
	if strings.HasPrefix(dump.Language, "en") && (title.Cut || answer.Cut || description.Cut) {
		t.Errorf("question English text is cut: title=%+v answer=%+v description=%+v", title, answer, description)
	}
}

func rectContains(outer, inner protoRect) bool {
	return inner.X >= outer.X && inner.Y >= outer.Y && inner.X+inner.Width <= outer.X+outer.Width && inner.Y+inner.Height <= outer.Y+outer.Height
}
