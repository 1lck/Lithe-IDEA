package termview

import "github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"

// Find asks the provider to present its own search field once. V1 does not
// expose a searchable buffer, match offsets, or a second search dispatcher.
func (v *View) Find() bool {
	if v.Features()&nativeplugin.TerminalFind == 0 {
		return false
	}
	err := v.native.Find()
	v.report("terminal_find", err)
	return err == nil
}
