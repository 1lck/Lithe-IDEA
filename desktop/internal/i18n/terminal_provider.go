package i18n

// TerminalProvider labels host decisions, never a particular plugin.
func TerminalProvider(language Language) (choose, unavailable string) {
	if language == Chinese {
		return "选择终端提供者", "没有可用的终端提供者。请安装并启用兼容的原生终端插件。"
	}
	return "Choose a terminal provider", "No terminal provider is available. Install and enable a compatible native terminal plugin."
}
