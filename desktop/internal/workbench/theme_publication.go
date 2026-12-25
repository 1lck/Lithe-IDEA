package workbench

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Note: .agents/notes/implemented/architecture/2026-12-19-theme-snapshots.md
// Only the window thread updates rendered. Auxiliary native windows load
// published directly, never from the mutable workbench palette.
type themeState struct {
	published     atomic.Pointer[appearance.Publication]
	rendered      *appearance.Snapshot
	base          gfx.Theme
	palette       palette
	previewSerial uint64
}

// Note: .agents/notes/implemented/bug-fix/2026-12-21-theme-selection-and-single-file.md
// Single-file mode skips startup installation and all project plugin services.
// Read the same enabled declarations as the CLI before resolving a saved
// plugin theme or a user theme that inherits from one.
func (a *App) singleFileThemeSource() func(context.Context) []core.ThemePlugin {
	if !a.documentOnly || a.sessions == nil || a.sessions.options.PluginKernel == nil {
		return nil
	}
	kernel, pluginRoot, prefs := a.sessions.options.PluginKernel, a.sessions.options.PluginRoot, a.store
	return func(parent context.Context) []core.ThemePlugin {
		ctx, cancel := context.WithTimeout(parent, pluginStateTimeout)
		defer cancel()
		root := pluginRoot
		if root == "" {
			resolved, err := pluginpkg.DefaultRoot()
			if err != nil {
				a.backgroundFailedIn(ctx, "plugin_root", err)
				return nil
			}
			root = resolved
		}
		themes, err := pluginservice.ReadThemes(ctx, kernel, prefs, root)
		if err != nil && !errors.Is(err, context.Canceled) {
			a.backgroundFailedIn(ctx, "theme_reload", err)
		}
		return themes
	}
}

func (a *App) themeSnapshot() *appearance.Snapshot {
	return a.themes.published.Load().Look(a.shared.dark.Load())
}

func (a *App) drainThemes(state *editorPreferencesPublication) {
	next := state.themes.Load()
	if next == nil || a.themes.published.Load() == next {
		return
	}
	a.themes.published.Store(next)
	if next.Failure != nil {
		a.backgroundFailed("theme_reload", next.Failure)
	}
	// Only this runtime validates the selected slots and mode. Do not let
	// an older disk read erase a local mode still waiting for a successful save.
	state.Lock()
	changed := false
	if next.Failure == nil && next == state.themes.Load() {
		latest := &state.appLatest
		mode := themeChoice(next.Catalog.Mode)
		if next.Revision > state.themeModeRevision && state.appDirty["Theme"] == 0 && latest.values.Theme != mode {
			latest.values.Theme = mode
			changed = true
		}
		// A mode save preserves the slots. Accept the newest validated
		// selection even when an identical reload produces no new revision.
		if latest.values.ThemeConfig != next.Saved {
			latest.values.ThemeConfig = next.Saved
			changed = true
		}
		if changed {
			latest.generation++
		}
	}
	state.Unlock()
	if changed {
		state.invalidate()
	}
	a.applyLook(a.settings.Theme)
	a.shared.dark.Store(a.colors.Dark)
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
	if a.aiWindow != nil {
		a.aiWindow.Invalidate()
	}
	a.pluginWindows.Invalidate()
	if a.logs != nil {
		a.logs.Invalidate()
	}
	for _, slot := range []*core.ThemeSlot{&next.Catalog.Light, &next.Catalog.Dark} {
		for _, issue := range slot.Diagnostics {
			if issue.Code == "default_contrast" {
				continue
			}
			a.emit(core.LevelWarn, "app.theme.diagnostic_received", map[string]any{"reason": issue.Code, "severity": issue.Severity})
			break
		}
	}
}

// commitTheme reads under the same lock as every settings writer. Core
// edits the latest selection, never a window's unrelated stale preferences.
// The caller sends success only after re-reading the committed value.
func commitTheme(ctx context.Context, dir string, plugins []core.ThemePlugin, systemDark bool, edit appearance.Edit) (result core.ThemeEdit, err error) {
	unlock, err := store.At(dir).LockSettings(ctx)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	source, err := appearance.Read(ctx, dir, plugins, appearance.NativeANSI(), systemDark)
	if err != nil {
		return result, err
	}
	if edit.Before != nil && !edit.Before.Matches(source) {
		return result, configfile.ErrConflict
	}
	result, err = core.NewClient().PlanThemeEdit(ctx, source.Input, edit.Command, nil)
	if err != nil || !result.OK || edit.Command.Operation == "preview" {
		return result, err
	}
	if result.Target != "" {
		if err := source.Write(ctx, result, nil); err != nil {
			return result, err
		}
		updated, err := appearance.Read(ctx, dir, plugins, appearance.NativeANSI(), systemDark)
		if err != nil {
			return result, err
		}
		if result.Target == source.Plan.Overrides {
			if updated.Input.Overrides == nil || *updated.Input.Overrides != result.Content {
				return result, configfile.ErrConflict
			}
		} else {
			id := strings.TrimSuffix(filepath.Base(filepath.FromSlash(result.Target)), ".json")
			if content, ok := updated.Input.Files[id]; !ok || content != result.Content {
				return result, configfile.ErrConflict
			}
		}
		return result, nil
	}
	if result.SyntaxOverrides == nil && edit.Command.Operation != "set" && edit.Command.Operation != "resetSelection" {
		return result, configfile.ErrTarget
	}
	disk := store.At(dir)
	var latest settings
	if _, err = disk.Load(settingsFile, &latest); err != nil {
		return result, err
	}
	if latest.ThemeConfig != source.Input.Config || !maps.Equal(latest.EditorPreferences.SyntaxColors, source.Input.SyntaxOverrides) {
		return result, configfile.ErrConflict
	}
	if result.SyntaxOverrides != nil {
		result.Config = latest.ThemeConfig
		latest.EditorPreferences.SyntaxColors = result.SyntaxOverrides
	}
	if latest.ThemeConfig != result.Config || result.SyntaxOverrides != nil {
		if err = ctx.Err(); err != nil {
			return result, err
		}
		latest.ThemeConfig = result.Config
		if err = disk.Save(settingsFile, latest); err != nil {
			return result, err
		}
	}
	var saved settings
	if _, err = disk.Load(settingsFile, &saved); err != nil {
		return result, err
	}
	if saved.ThemeConfig != result.Config || !maps.Equal(saved.EditorPreferences.SyntaxColors, latest.EditorPreferences.SyntaxColors) {
		return result, configfile.ErrConflict
	}
	return result, nil
}

func (a *App) editTheme(edit appearance.Edit, receipt string) {
	sub := a.settingsSubscription
	if sub == nil {
		return
	}
	manager := sub.themes
	a.themes.previewSerial++
	serial := a.themes.previewSerial
	if edit.Command.Operation == "cancel" {
		manager.Preview(nil, "")
		return
	}
	dir := a.store.Dir()
	dark := app.SystemAppearance() == app.AppearanceDark
	plugins := manager.Plugins()
	a.background(nil, kernelCallTimeout, func(ctx context.Context) func(*App) {
		result, err := commitTheme(ctx, dir, plugins, dark, edit)
		if err != nil {
			code := "theme_save"
			if errors.Is(err, configfile.ErrConflict) {
				code = "settings_conflict"
			}
			result = core.ThemeEdit{Diagnostics: []core.ThemeDiagnostic{{Code: code, Severity: "error", Path: "themeConfig"}}}
		}
		if receipt != "" {
			err = errors.Join(err, cli.ReplyTheme(receipt, result))
		}
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("theme_save", err)
			}
			if !result.OK {
				code := "theme_save"
				if len(result.Diagnostics) > 0 {
					code = result.Diagnostics[0].Code
				}
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.theme.saveFailure", map[string]string{"code": code}))
				if edit.Done != nil {
					edit.Done(false)
				}
				return
			}
			if edit.Command.Operation == "preview" {
				if serial == a.themes.previewSerial {
					manager.Preview(&result.Config, edit.Command.Slot)
				}
			} else {
				manager.Preview(nil, "")
			}
			if edit.Done != nil {
				edit.Done(true)
			}
			if edit.Command.Operation == "create" && result.Target != "" && a.sessions != nil {
				a.sessions.openDocumentTab(filepath.Join(dir, filepath.FromSlash(result.Target)))
			}
		}
	})
}

func applyThemeSnapshot(t gfx.Theme, p palette, s *appearance.Snapshot) (gfx.Theme, palette) {
	p.Tab = s.Color("ui.tab", p.Tab)
	p.TabBorder = s.Color("ui.tabBorder", p.TabBorder)
	p.TabIdle = s.Color("ui.tabIdle", p.TabIdle)
	p.TabIdleBorder = s.Color("ui.tabIdleBorder", p.TabIdleBorder)
	p.Chrome = s.Color("ui.chrome", p.Chrome)
	p.Panel = s.Color("ui.panel", p.Panel)
	p.Editor = s.Color("ui.editor", p.Editor)
	p.Ground = s.Color("ui.ground", p.Ground)
	p.Line = s.Color("ui.line", p.Line)
	p.Hover = s.Color("ui.hover", p.Hover)
	p.Active = s.Color("ui.active", p.Active)
	p.Selection = s.Color("ui.selection", p.Selection)
	p.SelectionIdle = s.Color("ui.selectionIdle", p.SelectionIdle)
	p.Text = s.Color("ui.text", p.Text)
	p.Subtle = s.Color("ui.subtle", p.Subtle)
	p.Accent = s.Color("ui.accent", p.Accent)
	p.Success = s.Color("ui.success", p.Success)
	p.Warning = s.Color("ui.warning", p.Warning)
	p.Deleted = s.Color("ui.deleted", p.Deleted)
	p.GitModified = s.Color("git.modified", p.GitModified)
	p.GitModifiedStaged = s.Color("git.modifiedStaged", p.GitModifiedStaged)
	p.GitRenamed = s.Color("git.renamed", p.GitRenamed)
	p.GitAdded = s.Color("git.added", p.GitAdded)
	p.GitFileDeleted = s.Color("git.fileDeleted", p.GitFileDeleted)
	p.GitUntracked = s.Color("git.untracked", p.GitUntracked)
	p.GitIgnored = s.Color("git.ignored", p.GitIgnored)
	p.GitConflicted = s.Color("git.conflicted", p.GitConflicted)
	p.GutterAdded = s.Color("gutter.added", p.GutterAdded)
	p.GutterModified = s.Color("gutter.modified", p.GutterModified)
	p.GutterDeleted = s.Color("gutter.deleted", p.GutterDeleted)
	t.Background, t.Foreground = p.Editor, p.Text
	t.Card, t.CardForeground = p.Panel, p.Text
	t.Popover, t.PopoverForeground = s.Color("ui.popover", t.Popover), p.Text
	t.MutedForeground, t.Hover = p.Subtle, p.Hover
	t.Border, t.Input = s.Color("ui.border", t.Border), s.Color("ui.input", t.Input)
	t.Primary, t.PrimaryForeground = s.Color("ui.primary", t.Primary), s.Color("ui.primaryForeground", t.PrimaryForeground)
	t.Ring, t.Danger, t.Success = s.Color("ui.ring", t.Ring), s.Color("ui.danger", t.Danger), p.Success
	return t, p
}
