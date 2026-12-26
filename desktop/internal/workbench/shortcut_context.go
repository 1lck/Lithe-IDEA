package workbench

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
)

type keymapContextKernel interface {
	ParseKeymapContext(ctx context.Context, expression string) (core.KeymapParseContextResponse, error)
}

// Declarative shortcut guard expressions compiled into truth tables by Rust Core's
// keymap.parseContext so dispatch reads only precomputed boolean outcomes.
const (
	shortcutContextToolWindow   = "projectOpen && (!documentOnly || documentCommandAllowed)"
	shortcutContextDebugControl = "debugActionEnabled && !terminalFocus"
	shortcutContextStartOrCont  = "projectOpen && !standalone && !terminalFocus"
	shortcutContextInlineEdit   = "projectOpen && !standalone && editorFocus"
	shortcutContextGoToLine     = "projectOpen && !terminalFocus && (macos || editorFocus)"
)

type shortcutContextPlans struct {
	toolWindow   core.KeymapParsedContext
	debugControl core.KeymapParsedContext
	startOrCont  core.KeymapParsedContext
	inlineEdit   core.KeymapParsedContext
	goToLine     core.KeymapParsedContext
}

type shortcutContextCache struct {
	kernel         keymapContextKernel
	loaded         bool
	failed         bool
	fallbackFailed bool
	plans          shortcutContextPlans
}

func compileShortcutContextPlans(kernel keymapContextKernel) (shortcutContextPlans, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	compile := func(expression string) (core.KeymapParsedContext, error) {
		resp, err := kernel.ParseKeymapContext(ctx, expression)
		if err != nil {
			return core.KeymapParsedContext{}, err
		}
		if resp.Error != nil {
			return core.KeymapParsedContext{}, fmt.Errorf("keymap.parseContext(%q): %s at byte %d", expression, resp.Error.Code, resp.Error.ByteOffset)
		}
		if resp.Parsed == nil || !resp.Parsed.Valid() {
			return core.KeymapParsedContext{}, fmt.Errorf("keymap.parseContext(%q): invalid truth table", expression)
		}
		return *resp.Parsed, nil
	}
	var plans shortcutContextPlans
	var err error
	if plans.toolWindow, err = compile(shortcutContextToolWindow); err != nil {
		return shortcutContextPlans{}, err
	}
	if plans.debugControl, err = compile(shortcutContextDebugControl); err != nil {
		return shortcutContextPlans{}, err
	}
	if plans.startOrCont, err = compile(shortcutContextStartOrCont); err != nil {
		return shortcutContextPlans{}, err
	}
	if plans.inlineEdit, err = compile(shortcutContextInlineEdit); err != nil {
		return shortcutContextPlans{}, err
	}
	if plans.goToLine, err = compile(shortcutContextGoToLine); err != nil {
		return shortcutContextPlans{}, err
	}
	return plans, nil
}

// defaultShortcutContextPlans compiles the static guard expressions once via Core for
// windows whose minimal test kernel does not implement keymapContextKernel.
var defaultShortcutContextPlans = sync.OnceValues(func() (shortcutContextPlans, error) {
	return compileShortcutContextPlans(core.NewClient())
})

func (a *App) shortcutContextPlans() (shortcutContextPlans, bool) {
	kernel, ok := a.kernel.(keymapContextKernel)
	if !ok {
		plans, err := defaultShortcutContextPlans()
		if err != nil {
			if !a.shortcutContexts.fallbackFailed {
				a.shortcutContexts.fallbackFailed = true
				a.operationFailed("keymap_context", err)
			}
			return shortcutContextPlans{}, false
		}
		return plans, true
	}
	c := &a.shortcutContexts
	if !c.loaded || c.kernel != kernel {
		c.kernel = kernel
		c.loaded = true
		plans, err := compileShortcutContextPlans(kernel)
		if err != nil {
			c.failed = true
			c.plans = shortcutContextPlans{}
			a.operationFailed("keymap_context", err)
			return shortcutContextPlans{}, false
		}
		c.failed = false
		c.plans = plans
	}
	if c.failed {
		return shortcutContextPlans{}, false
	}
	return c.plans, true
}

func (a *App) shortcutAppliesWith(id string, focused gfx.ID, enabledDebug []string) bool {
	if strings.HasPrefix(id, toolCommandPrefix) {
		plans, ok := a.shortcutContextPlans()
		if !ok {
			return false
		}
		projectOpen := a.project != nil
		documentOnly := a.documentOnly
		allowed := a.documentCommands[id]
		matched, valid := plans.toolWindow.Match(func(key string) bool {
			switch key {
			case "projectOpen":
				return projectOpen
			case "documentOnly":
				return documentOnly
			case "documentCommandAllowed":
				return allowed
			}
			return false
		})
		return valid && matched
	}
	if shortcuts.IsDebugControl(id) {
		plans, ok := a.shortcutContextPlans()
		if !ok {
			return false
		}
		enabled := slices.Contains(enabledDebug, id)
		terminalFocus := enabled && a.focusedTerminal(focused) != nil
		matched, valid := plans.debugControl.Match(func(key string) bool {
			switch key {
			case "debugActionEnabled":
				return enabled
			case "terminalFocus":
				return terminalFocus
			}
			return false
		})
		return valid && matched
	}
	switch id {
	case shortcuts.StartOrContinue:
		plans, ok := a.shortcutContextPlans()
		if !ok {
			return false
		}
		projectOpen := a.project != nil
		standalone := projectOpen && a.project.standalone
		terminalFocus := a.focusedTerminal(focused) != nil
		matched, valid := plans.startOrCont.Match(func(key string) bool {
			switch key {
			case "projectOpen":
				return projectOpen
			case "standalone":
				return standalone
			case "terminalFocus":
				return terminalFocus
			}
			return false
		})
		return valid && matched
	case shortcuts.InlineEdit:
		if !a.inlineEditReady() {
			return false
		}
		plans, ok := a.shortcutContextPlans()
		if !ok {
			return false
		}
		projectOpen := a.project != nil
		standalone := projectOpen && a.project.standalone
		editorFocus := a.focusedDocument(focused) != nil
		matched, valid := plans.inlineEdit.Match(func(key string) bool {
			switch key {
			case "projectOpen":
				return projectOpen
			case "standalone":
				return standalone
			case "editorFocus":
				return editorFocus
			}
			return false
		})
		return valid && matched
	case shortcuts.GoToLine:
		plans, ok := a.shortcutContextPlans()
		if !ok {
			return false
		}
		projectOpen := a.project != nil
		terminalFocus := a.focusedTerminal(focused) != nil
		macos := runtime.GOOS == "darwin"
		editorFocus := a.focusedDocument(focused) != nil
		matched, valid := plans.goToLine.Match(func(key string) bool {
			switch key {
			case "projectOpen":
				return projectOpen
			case "terminalFocus":
				return terminalFocus
			case "macos":
				return macos
			case "editorFocus":
				return editorFocus
			}
			return false
		})
		return valid && matched
	}
	return true
}
