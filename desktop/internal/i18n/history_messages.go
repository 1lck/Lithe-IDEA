package i18n

// HistoryMessages are the words of the Local History dialog.
type HistoryMessages struct {
	Show, Title, Loading, Empty, Restore, Delete, Rename string
	LabelPlaceholder, Close                              string
	// TitleFor names the window of one file. CurrentVersion names the current text as the
	// right side of the window's Diff; Identical says the selected snapshot matches it, and
	// Hide hides that banner.
	TitleFor                        func(file string) string
	CurrentVersion, Identical, Hide string
	Failed                          func(reason string) string
	// Reason names the event that took a snapshot.
	Reason func(reason string) string
	// Actor names who caused a snapshot by its kind; plugin is the plugin's display name or
	// identifier. A kind this build does not know, from a newer Core, is shown as it is.
	Actor func(kind, plugin string) string
}

func historyMessages(language Language) HistoryMessages {
	reasons := map[string]string{
		"projectBaseline":    Shared(language, "desktop.history.reasonBaseline"),
		"saved":              Shared(language, "desktop.history.reasonSaved"),
		"restored":           Shared(language, "desktop.history.reasonRestored"),
		"externalChange":     Shared(language, "desktop.history.reasonExternalChange"),
		"beforeRename":       Shared(language, "desktop.history.reasonBeforeRename"),
		"beforeDelete":       Shared(language, "desktop.history.reasonBeforeDelete"),
		"beforeBatchReplace": Shared(language, "desktop.history.reasonBatchReplace"),
		"unsavedDiscard":     Shared(language, "desktop.history.reasonUnsavedDiscard"),
		// The snapshots taken before a change on disk and, as one batch, before a Git
		// operation that rewrites files (#2631).
		"beforeExternalChange": Shared(language, "desktop.history.reasonBeforeExternalChange"),
		"beforeVcsUpdate":      Shared(language, "desktop.history.reasonBeforeVcsUpdate"),
		"beforeVcsCheckout":    Shared(language, "desktop.history.reasonBeforeVcsCheckout"),
		"beforeVcsReset":       Shared(language, "desktop.history.reasonBeforeVcsReset"),
		"beforeVcsRollback":    Shared(language, "desktop.history.reasonBeforeVcsRollback"),
	}
	return HistoryMessages{
		Show:             Shared(language, "desktop.history.show"),
		Title:            Shared(language, "desktop.history.title"),
		Loading:          Shared(language, "desktop.history.loading"),
		Empty:            Shared(language, "desktop.history.empty"),
		Restore:          Shared(language, "desktop.history.restore"),
		Delete:           Shared(language, "desktop.history.delete"),
		Rename:           Shared(language, "desktop.history.rename"),
		LabelPlaceholder: Shared(language, "desktop.history.labelPlaceholder"),
		Close:            Shared(language, "desktop.history.close"),
		TitleFor: func(file string) string {
			return SharedFormat(language, "desktop.history.titleForFile", map[string]string{"file": file})
		},
		CurrentVersion: Shared(language, "native.currentVersion"),
		Identical:      Shared(language, "desktop.history.identical"),
		Hide:           Shared(language, "desktop.history.hide"),
		Failed: func(reason string) string {
			return SharedFormat(language, "desktop.history.failed", map[string]string{"reason": reason})
		},
		Reason: func(reason string) string {
			if text, ok := reasons[reason]; ok {
				return text
			}
			return reason
		},
		Actor: func(kind, plugin string) string {
			switch kind {
			case "user":
				return Shared(language, "desktop.history.actorUser")
			case "autoSave":
				return Shared(language, "desktop.history.actorAutoSave")
			case "plugin":
				return SharedFormat(language, "desktop.history.actorPlugin", map[string]string{"name": plugin})
			case "externalProgram":
				return Shared(language, "desktop.history.actorExternalProgram")
			case "lithe", "":
				return Shared(language, "desktop.history.actorLithe")
			}
			return kind
		},
	}
}
