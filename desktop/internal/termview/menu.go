package termview

import "github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"

func (v *View) Features() nativeplugin.TerminalFeatures {
	if !v.running {
		return 0
	}
	return v.native.Features()
}

// HasSelection is for explicit menu actions only. Do not export selection
// text from a draw loop merely to decide whether to show a Copy command.
func (v *View) HasSelection() bool { return v.SelectionText() != "" }

// SelectAll freezes only the provider-authorized display tail. V1 exposes
// no operation to select the native grid or access its full history.
func (v *View) SelectAll() { v.selectedSnapshot = v.RetainedText(nativeplugin.TerminalMaxTextBytes) }

func (v *View) SelectionText() string {
	if v.selectedSnapshot != "" {
		return v.selectedSnapshot
	}
	if v.Features()&nativeplugin.TerminalCopy == 0 {
		return ""
	}
	text, err := v.native.Copy(nativeplugin.TerminalMaxTextBytes)
	if err != nil {
		v.report("terminal_copy", err)
		return ""
	}
	return text
}

// Clear is a display operation. Never synthesize input for a particular
// shell: only the provider knows whether its current mode permits a clear.
func (v *View) Clear() bool {
	if v.Features()&nativeplugin.TerminalClear == 0 {
		return false
	}
	v.selectedSnapshot = ""
	err := v.native.Clear()
	v.report("terminal_clear", err)
	return err == nil
}
