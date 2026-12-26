//go:build darwin && vivahead

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// showPictures gives a conversation a run of tools that gave back pictures, and a
// reply that mentions the last of them.
func (d *DemoStore) showPictures(id string, paths []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	light, dark := call("p1", 20, "Screenshot", "", nil), call("p2", 40, "Screenshot", "", nil)
	light.Tool.Summary, light.Tool.ResultImages = "浅色主题", []core.ChatImage{{URL: paths[0]}}
	dark.Tool.Summary, dark.Tool.ResultImages = "深色主题", []core.ChatImage{{URL: paths[1]}}
	d.chats[id] = []core.ChatItem{
		at("u1", core.ItemUser, 0, "把主窗口的浅色和深色各截一张给我看看。"),
		light, dark,
		at("a1", core.ItemAssistant, 60, "两张都截好了。深色主题的图在 `"+paths[1]+"`，列表和消息区的对比度都正常。"),
	}
}

// showEverything gives a conversation one of each thing a chat can hold.
func (d *DemoStore) showEverything(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	question := call("ask", 262, "AskUserQuestion", "", map[string]any{"questions": []any{map[string]any{
		"question": "重试间隔用哪种策略？", "header": "策略",
		"options": []any{map[string]any{"label": "指数退避"}, map[string]any{"label": "固定间隔"}},
	}}})
	question.Tool.Result = `User has answered your questions: "重试间隔用哪种策略？"="指数退避".`
	agent := call("sub", 243, "Task", "", map[string]any{"description": "复查重试逻辑", "prompt": "Review the retry loop.", "subagent_type": "reviewer"})
	agent.Tool.Result = "没有发现问题。退避上限是 30 秒，抖动在 ±20% 以内。"
	failed := call("t6", 16, "Bash", "", map[string]any{"command": "go test ./relay"})
	failed.Tool.IsError, failed.Tool.Summary, failed.Tool.Result = true, "go test ./relay", "--- FAIL: TestBackoff (0.02s)\n    relay_test.go:41: waited 0s, want 1s\nFAIL"
	mate := at("mate", core.ItemTeammate, 270, "接口已经改好，可以合并。\n\n- 新增 `Delay`\n- 删除 `Wait`")
	mate.From, mate.Summary = "backend", "接口已经改好，可以合并"
	input := at("cmd", core.ItemNotice, 280, "/status")
	input.Command = "input"
	output := at("out", core.ItemNotice, 281, "Version 2.1.0\nModel sonnet\nAccount signed in")
	output.Command = "output"
	d.chats[id] = []core.ChatItem{
		at("u1", core.ItemUser, 0, "重连时不要立刻重试，加上退避。"),
		at("th1", core.ItemThinking, 9, "先看 `client.go` 里现在的重试循环，再决定退避放在哪一层。"),
		call("t1", 10, "Read", "relay/client.go", map[string]any{"file_path": "relay/client.go"}),
		call("t3", 12, "Grep", "", map[string]any{"pattern": "time.Sleep"}),
		call("t4", 14, "Edit", "relay/client.go", map[string]any{"file_path": "relay/client.go",
			"old_string": "for {\n\tif err := c.dial(); err == nil {\n\t\treturn\n\t}\n}",
			"new_string": "for n := 0; ; n++ {\n\tif err := c.dial(); err == nil {\n\t\treturn\n\t}\n\ttime.Sleep(backoff(n))\n}"}),
		failed,
		at("a1", core.ItemAssistant, 242, "重试循环已经改成**指数退避**，上限 30 秒：\n\n```go\nfunc backoff(n int) time.Duration {\n\treturn min(time.Second<<n, 30*time.Second)\n}\n```\n\n再让另一个代理复查一遍。"),
		agent,
		question,
		mate,
		at("n1", core.ItemNotice, 272, `Background command "go test ./..." completed (exit code 0)`),
		at("n2", core.ItemNotice, 274, `Background command "make lint" failed with exit code 2`),
		input,
		output,
		at("n3", core.ItemNotice, 285, "Context compacted"),
		at("r1", core.ItemRecap, 286, "给重连加上了退避，并让另一个代理复查过。"),
		at("a2", core.ItemAssistant, 290, "两处都改好了，测试通过。"),
	}
	for i := range d.sessions {
		if d.sessions[i].ID == id {
			d.sessions[i].Queued = []core.QueuedMessage{{ID: "q1", Text: "顺便把日志级别也降下来"}}
		}
	}
}

// showCommands gives a conversation commands with a long line, several lines and
// more output than fits.
func (d *DemoStore) showCommands(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	run := func(id string, second int, summary, command, result string) core.ChatItem {
		it := call(id, second, "Bash", "", map[string]any{"command": command})
		it.Tool.Summary, it.Tool.Result = summary, result
		return it
	}
	d.chats[id] = []core.ChatItem{
		at("u1", core.ItemUser, 0, "跑一下相关的测试，再把本地服务起起来。"),
		run("b1", 10, "Read the relay client and find the retry loop",
			`cd /Users/me/code/relay; sed -n 1,400p internal/client/reconnect_backoff.go; grep -n "time.Sleep" -r internal --include='*.go' | head -20`,
			"package client\n\nimport (\n\t\"context\"\n\t\"fmt\"\n\t\"time\"\n)\n\n// backoff is how long to wait before try n.\nfunc backoff(n int) time.Duration {\n\treturn min(time.Second<<n, 30*time.Second)\n}\n\nfunc (c *Client) reconnect(ctx context.Context) error {\n\tfor n := 0; ; n++ {\n\t\tif err := c.dial(ctx); err == nil {\n\t\t\treturn nil\n\t\t}\n\t}\n}\ninternal/client/reconnect_backoff.go:19:\ttime.Sleep(backoff(n))"),
		run("b2", 30, "Build old and new benchmark binaries in parallel",
			"T=$(mktemp -d); echo \"$T\" > /tmp/bench-dir\ngit worktree add -q --detach \"$T/base\" origin/main\n(go test -c -o \"$T/new.test\" ./client && echo new built) &\n(cd \"$T/base\" && go test -c -o \"$T/old.test\" ./client && echo old built) &\nwait # for both\nif [ -f \"$T/new.test\" ]; then \"$T/new.test\" -test.count=1 2>&1 | tail -5; fi",
			"new built\nold built\nok  \tgithub.com/me/relay/client\t0.523s"),
		run("b3", 50, "Start the dev server", "pnpm dev --port 5173", "  VITE v7.1  ready in 412 ms\n\n  Local:   http://localhost:5173/\n  Network: http://10.0.0.111:5173/"),
		at("a1", core.ItemAssistant, 60, "测试都过了，本地服务在 5173 端口。"),
	}
}

// showTurns gives a conversation enough turns for the rail beside it.
func (d *DemoStore) showTurns(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.chats[id] = nil
	for i, turn := range [][2]string{
		{"主机列表现在是一个 600 行的组件，帮我看看怎么拆。", "可以拆成三层：\n\n1. `HostsList` 只管分组和滚动\n2. `HostRow` 画一行\n3. `useHosts` 取数据、排序"},
		{"先拆 HostRow。", "`HostRow` 已经单独成文件，状态点、名称和延迟都在里面，列表只传一个 `host`。"},
		{"空状态也要有。", "没有主机时显示一句说明和「添加主机」按钮；搜索没有结果时只显示说明。"},
		{"延迟超过 200ms 的标成黄色，断开的标成灰色。", "**加好了**：颜色放在 `hostTone()` 里，行和详情页共用。\n\n| 状态 | 颜色 |\n| --- | --- |\n| 200ms 以内 | 绿 |\n| 超过 200ms | 黄 |\n| 断开 | 灰 |"},
		{"排序呢？", "在线的在前，其次按最近使用的时间。"},
		{"键盘能不能上下选？", "可以了：上下键移动，回车连接，`Esc` 回到搜索框。"},
		{"跑一下测试。", "42 个用例全部通过，新加的 6 个覆盖排序和空状态。"},
		{"再看一眼深色主题。", "灰色的点在深色底上太暗，改用了 `muted-foreground`。"},
		{"列表很长的时候滚动会卡。", "一次画了全部 800 行。现在只画看得见的，滚动时一帧 2 毫秒左右。"},
		{"好，提交吧。", "已提交到 `hosts-list` 分支，分成三个提交：拆组件、空状态、长列表。"},
		{"顺便更新一下文档。", "`docs/hosts.md` 补上了键盘操作和颜色的含义。"},
	} {
		d.chats[id] = append(d.chats[id], at(fmt.Sprint("u", i), core.ItemUser, i*100, turn[0]), at(fmt.Sprint("a", i), core.ItemAssistant, i*100+60, turn[1]))
	}
}

// TestCaptureHerdrScreenshots renders Retina (2x) full-window PNG snapshots of
// the Herdr Viva UI in Light, Dark, SoftDark, Expanded Diff, and Terminal views
// when HERDR_SCREENSHOT_DIR is set (run with `go test -tags vivahead -run TestCaptureHerdrScreenshots`).
func TestCaptureHerdrScreenshots(t *testing.T) {
	dir, only := os.Getenv("HERDR_SCREENSHOT_DIR"), os.Getenv("HERDR_SCREENSHOT_ONLY")
	if dir == "" {
		t.Skip("set HERDR_SCREENSHOT_DIR to capture Retina PNG screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}

	capture := func(name string, mode theme.Mode, setup func(*App, *headless.Session)) {
		t.Helper()
		if !strings.Contains(name, only) {
			return
		}
		app := New(Options{
			Mode:   mode,
			Width:  1240,
			Height: 780,
			Title:  "alma-herdr",
		})
		defer app.Close()

		sess, err := headless.Open(app.Config(), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatalf("%s headless.Open: %v", name, err)
		}
		defer sess.Close()

		if setup != nil {
			setup(app, sess)
			if err := sess.Frame(); err != nil {
				t.Fatalf("%s Frame: %v", name, err)
			}
		}
		if err := sess.Rest(); err != nil {
			t.Fatalf("%s Rest: %v", name, err)
		}
		out := filepath.Join(dir, name)
		if err := sess.Screenshot(out); err != nil {
			t.Fatalf("%s Screenshot: %v", name, err)
		}
		t.Logf("captured %s", out)
	}

	// 1. Light hero view (Claude Relay backoff with PromptBanner & 5-agent sidebar)
	capture("alma-herdr-light.png", theme.ModeLight, nil)

	// 2. Dark hero view
	capture("alma-herdr-dark.png", theme.ModeDark, nil)

	// 3. SoftDark showing Codex Working Capsule + expanded frameless StepsGroup + Morandi red/green Diff
	capture("alma-herdr-diff-softdark.png", theme.ModeSoftDark, func(app *App, sess *headless.Session) {
		app.SelectSession("s-codex-settings")
		app.ExpandStepGroup("s-codex-settings", "cx-t1", true)
		app.ExpandToolCall("s-codex-settings", "tc-cx-patch", true)
		_ = sess.Frame()
		app.pane("s-codex-settings").scrollToEnd = false
		app.pane("s-codex-settings").scroller.Offset = 0
	})

	// 4. Codex Working Capsule + Terminal fallback view in Dark mode
	capture("alma-herdr-terminal-dark.png", theme.ModeDark, func(app *App, _ *headless.Session) {
		app.SelectSession("s-codex-settings")
		app.SetViewMode(ViewTerminal)
	})
	capture("alma-herdr-terminal-scrolled.png", theme.ModeDark, func(app *App, sess *headless.Session) {
		app.SelectSession("s-codex-settings")
		app.SetViewMode(ViewTerminal)
		_ = sess.Rest()
		app.pane("s-codex-settings").term.pages = -1
	})

	// The pictures of a chat, which are the two windows above.
	pictures := []string{filepath.Join(dir, "alma-herdr-light.png"), filepath.Join(dir, "alma-herdr-dark.png")}

	// In Chinese: the list with one at work open, the permission panel of a row,
	// and the past conversations with one of them open.
	i18n.Use(i18n.Chinese)
	defer i18n.Use(i18n.English)
	for name, mode := range map[string]theme.Mode{"light": theme.ModeLight, "dark": theme.ModeDark} {
		for part, setup := range map[string]func(*App){
			"top": func(app *App) {
				ps := app.pane("s-pi-diff")
				ps.scrollToEnd, ps.scroller.Offset = false, 0
				ps.folds["steps:th1"], ps.folds["tool:t4"], ps.folds["think:th1"] = true, true, true
			},
			"middle": func(app *App) {
				ps := app.pane("s-pi-diff")
				ps.scrollToEnd, ps.scroller.Offset = false, 330
				ps.folds["agent:sub"], ps.folds["mate:mate"] = true, true
			},
			"end": func(*App) {},
			"done": func(app *App) {
				store := app.Backend().(*DemoStore)
				for i := range store.sessions {
					if s := &store.sessions[i]; s.ID == "s-pi-diff" {
						s.Status, s.Queued = core.StatusDone, nil
					}
				}
				app.pane("s-pi-diff").folds["changes:a2"] = true
			},
		} {
			capture("zh-chat-"+part+"-"+name+".png", mode, func(app *App, _ *headless.Session) {
				app.Backend().(*DemoStore).showEverything("s-pi-diff")
				app.SelectSession("s-pi-diff")
				setup(app)
			})
		}
		capture("zh-commands-"+name+".png", mode, func(app *App, _ *headless.Session) {
			const id = "s-omp-hosts"
			app.Backend().(*DemoStore).showCommands(id)
			app.SelectSession(id)
			ps := app.pane(id)
			for _, key := range []string{"steps:b1", "tool:b1", "tool:b2", "tool:b3"} {
				ps.folds[key] = true
			}
		})
		capture("zh-rail-"+name+".png", mode, func(app *App, sess *headless.Session) {
			const id = "s-omp-hosts"
			app.Backend().(*DemoStore).showTurns(id)
			app.SelectSession(id)
			settle(t, sess)
			if err := sess.ClickLabel("键盘能不能上下选？"); err != nil {
				t.Fatal(err)
			}
			settle(t, sess)
			for _, hit := range sess.Snapshot().Hits {
				if strings.HasPrefix(hit.Label, "延迟超过") {
					rest(t, sess, hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2)
				}
			}
			settle(t, sess)
		})
		capture("zh-quota-"+name+".png", mode, func(app *App, sess *headless.Session) {
			app.SelectSession("s-codex-settings")
			ready := func(vapp.Snapshot) bool { return len(app.quota.accounts) > 0 }
			if err := sess.WaitFor(ready, 5*time.Second); err != nil {
				t.Fatal(err)
			}
			if name == "light" {
				app.quota.open = true
			}
			settle(t, sess)
		})
		capture("zh-limit-"+name+".png", mode, func(app *App, sess *headless.Session) {
			store := app.Backend().(*DemoStore)
			store.limit("s-codex-deploy", 2*time.Hour+15*time.Minute, true)
			store.limit("s-omp-hosts", 26*time.Hour, true)
			release, _ := store.Session("s-claude-notes")
			app.prefs.putOff(prefsKey(release), store.now.Add(11*time.Hour))
			app.SelectSession("s-codex-deploy")
			if name == "dark" {
				if err := sess.RightClickLabel("Hero images"); err != nil {
					t.Fatal(err)
				}
				if err := sess.Rest(); err != nil {
					t.Fatal(err)
				}
				if err := sess.ClickLabel("暂缓"); err != nil {
					t.Fatal(err)
				}
			}
		})
		for part, open := range map[string]string{"": "", "-large": "打开alma-herdr-dark.png"} {
			capture("zh-pictures"+part+"-"+name+".png", mode, func(app *App, sess *headless.Session) {
				const id = "s-omp-hosts"
				app.Backend().(*DemoStore).showPictures(id, pictures)
				app.SelectSession(id)
				ready := func(vapp.Snapshot) bool {
					ps := app.pane(id)
					return len(ps.shown) == 3 && !slices.ContainsFunc(ps.shown, func(pic shownPicture) bool { return app.pictures[pic.key].reading })
				}
				if err := sess.WaitFor(ready, 20*time.Second); err != nil {
					t.Fatal(err)
				}
				if open != "" {
					if err := sess.ClickLabel(open); err != nil {
						t.Fatal(err)
					}
					if err := sess.WaitFor(func(vapp.Snapshot) bool {
						return app.pictures["full:"+app.viewer.pictures[app.viewer.at].key].bitmap != nil
					}, 20*time.Second); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
		capture("zh-tip-"+name+".png", mode, func(app *App, sess *headless.Session) {
			store := app.Backend().(*DemoStore)
			for i := range store.sessions {
				if s := &store.sessions[i]; s.ID == "s-omp-hosts" {
					s.Title, s.TurnTitle = "把主机列表拆成可以复用的组件，并补上空状态", ""
				}
			}
			row := rowBounds(t, sess, "Hosts list refactor")
			rest(t, sess, row.X+60, row.Y+row.Height/2)
			rest(t, sess, row.X+61, row.Y+row.Height/2)
		})
		capture("zh-list-"+name+".png", mode, func(app *App, _ *headless.Session) {
			app.SelectSession("s-codex-settings")
			app.prefs.fold("earlier", false)
		})
		capture("zh-workspaces-"+name+".png", mode, func(app *App, _ *headless.Session) {
			app.SelectSession("s-codex-settings")
			store := app.backend.(*DemoStore)
			for _, folder := range []string{"billing-api", "blog", "design-tokens", "dotfiles", "home-server", "infra", "playground", "release-notes", "website"} {
				store.workspaces = append(store.workspaces, core.Workspace{ID: folder, Label: folder, Folder: "/Users/me/code/" + folder})
			}
			app.workspaces = workspacePicker{open: true, focus: true}
		})
		capture("zh-permission-"+name+".png", mode, func(app *App, _ *headless.Session) {
			app.SelectSession("s-omp-hosts")
			app.rowPermOpen, app.rowPermID = true, "s-omp-hosts"
		})
		capture("zh-past-"+name+".png", mode, func(app *App, _ *headless.Session) {
			app.openPast()
			app.SelectSession("s-codex-crash")
		})
		capture("zh-slash-"+name+".png", mode, func(app *App, _ *headless.Session) {
			app.SelectSession("s-omp-hosts")
			app.pane("s-omp-hosts").draft = "/re"
		})
		capture("zh-model-"+name+".png", mode, func(app *App, _ *headless.Session) {
			app.SelectSession("s-omp-hosts")
			app.picker = modelPicker{modelOpen: true, at: -1, reveal: true, focus: true}
		})
		capture("zh-effort-"+name+".png", mode, func(app *App, _ *headless.Session) {
			app.SelectSession("s-claude-docs")
			app.archiveSession("s-claude-docs", false)
			app.picker = modelPicker{effortOpen: true}
		})
		capture("zh-draft-"+name+".png", mode, func(app *App, _ *headless.Session) {
			app.SelectSession("s-omp-hosts")
			ps := app.pane("s-omp-hosts")
			ps.draft = "把这两处改成一样的写法：\n1. 列表里的权限图标\n2. 输入框下面的权限按钮"
			ps.attachedFiles = []string{"../assets/icon.png", "/Users/me/code/alma/docs/hosts-notes.md"}
			ps.fail("herdr did not answer in time")
			app.showNotice("模型：Sonnet 4.5")
		})
	}
}
