package i18n

// CommandMessages name the actions of the command catalog (Find Action).
type CommandMessages struct {
	Find, Replace, RecentFiles, RecentEdits, NewScratch, ScratchFiles, SaveAs                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    string
	AddNextOccurrence, UnselectOccurrence, SelectAllOccurrences, CloneCaretAbove, CloneCaretBelow                                                                                                                                                                                                                                                                                                                                                                                                                                                                string
	GroupEditor, GroupApp, GroupView, GroupProject, GroupToolWindows, GroupSearch, GroupGit, GroupRun, GroupTerminal, Settings, Plugins, Logs, ImportLegacy, ThemeSystem, ThemeLight, ThemeDark, LanguageEnglish, LanguageChinese, OpenProject, NewProject, Clone, CloseProject, SaveAll, SearchEverywhere, FindInFiles, ReplaceInFiles, Commit, CommitAndPush, Push, Fetch, UpdateBranch, Branches, GitConsole, Run, Debug, ToggleBreakpoint, NewTerminal, NoActions, FindAction, GitNextChange, GitPreviousChange, Fold, Unfold, FoldAll, UnfoldAll, ToggleVim string
	// ToggleTool is the action that toggles a tool window by its name.
	ToggleTool func(name string) string
}

func commandMessages(language Language) CommandMessages {
	return CommandMessages{
		Find: Shared(language, "desktop.editorFind.find"), Replace: Shared(language, "desktop.editorFind.replace"), RecentFiles: Shared(language, "desktop.recentFiles.title"), RecentEdits: Shared(language, "desktop.recentFiles.edited"), NewScratch: Shared(language, "desktop.drafts.new"), ScratchFiles: Shared(language, "desktop.drafts.list"), SaveAs: Shared(language, "desktop.drafts.saveAs"),
		GroupApp:             Shared(language, "desktop.command.groupApp"),
		GroupView:            Shared(language, "desktop.command.groupView"),
		GroupEditor:          Shared(language, "desktop.command.groupEditor"),
		GitNextChange:        Shared(language, "desktop.command.gitNextChange"),
		Fold:                 Shared(language, "desktop.command.fold"),
		Unfold:               Shared(language, "desktop.command.unfold"),
		FoldAll:              Shared(language, "desktop.command.foldAll"),
		AddNextOccurrence:    Shared(language, "desktop.command.addNextOccurrence"),
		UnselectOccurrence:   Shared(language, "desktop.command.unselectOccurrence"),
		SelectAllOccurrences: Shared(language, "desktop.command.selectAllOccurrences"),
		CloneCaretAbove:      Shared(language, "desktop.command.cloneCaretAbove"),
		CloneCaretBelow:      Shared(language, "desktop.command.cloneCaretBelow"),
		UnfoldAll:            Shared(language, "desktop.command.unfoldAll"),
		GitPreviousChange:    Shared(language, "desktop.command.gitPreviousChange"),
		GroupProject:         Shared(language, "desktop.command.groupProject"),
		GroupToolWindows:     Shared(language, "desktop.command.groupToolWindows"),
		GroupSearch:          Shared(language, "desktop.command.groupSearch"),
		GroupGit:             Shared(language, "desktop.command.groupGit"),
		GroupRun:             Shared(language, "desktop.command.groupRun"),
		GroupTerminal:        Shared(language, "desktop.command.groupTerminal"),
		Settings:             Shared(language, "desktop.command.settings"),
		Plugins:              Shared(language, "desktop.command.plugins"),
		Logs:                 Shared(language, "desktop.command.logs"),
		ImportLegacy:         Shared(language, "desktop.command.importLegacy"),
		ThemeSystem:          Shared(language, "desktop.command.themeSystem"),
		ThemeLight:           Shared(language, "desktop.command.themeLight"),
		ThemeDark:            Shared(language, "desktop.command.themeDark"),
		LanguageEnglish:      Shared(language, "desktop.command.languageEnglish"),
		LanguageChinese:      Shared(language, "desktop.command.languageChinese"),
		OpenProject:          Shared(language, "desktop.command.openProject"),
		NewProject:           Shared(language, "desktop.command.newProject"),
		Clone:                Shared(language, "desktop.command.clone"),
		CloseProject:         Shared(language, "desktop.command.closeProject"),
		SaveAll:              Shared(language, "desktop.command.saveAll"),
		SearchEverywhere:     Shared(language, "desktop.command.searchEverywhere"),
		FindInFiles:          Shared(language, "desktop.command.findInFiles"),
		ReplaceInFiles:       Shared(language, "desktop.command.replaceInFiles"),
		Commit:               Shared(language, "desktop.command.commit"),
		CommitAndPush:        Shared(language, "desktop.command.commitAndPush"),
		Push:                 Shared(language, "git.push"),
		Fetch:                Shared(language, "desktop.sync.fetchButton"),
		UpdateBranch:         Shared(language, "desktop.git.updateBranch"),
		Branches:             Shared(language, "desktop.command.branches"),
		GitConsole:           Shared(language, "desktop.command.gitConsole"),
		Run:                  Shared(language, "desktop.command.run"),
		Debug:                Shared(language, "desktop.command.debug"),
		ToggleBreakpoint:     Shared(language, "desktop.command.toggleBreakpoint"),
		ToggleVim:            Shared(language, "desktop.command.toggleVim"),
		NewTerminal:          Shared(language, "desktop.command.newTerminal"),
		NoActions:            Shared(language, "desktop.command.noActions"),
		FindAction:           Shared(language, "desktop.command.findAction"),
		ToggleTool: func(name string) string {
			return SharedFormat(language, "desktop.command.toggleTool", map[string]string{"name": name})
		},
	}
}
