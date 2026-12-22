package i18n

// TerminalProvider labels host decisions, never a particular plugin.
func TerminalProvider(language Language) (choose, unavailable string) {
	return Shared(language, "desktop.terminalProvider.choose"),
		Shared(language, "desktop.terminalProvider.unavailable")
}
