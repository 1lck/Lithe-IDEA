package i18n

import "strconv"

// HistoryMessages are the words of the Local History dialog.
type HistoryMessages struct {
	Show, Title, Loading, Empty, Restore, Delete, Rename string
	LabelPlaceholder, Close                              string
	// TitleFor names the window of one file or folder. CurrentVersion names the current text as the
	// right side of the window's Diff; Identical says the selected snapshot matches it, and
	// Hide hides that banner.
	TitleFor                        func(file string) string
	CurrentVersion, Identical, Hide string
	// FolderEmpty, FolderEmptyDeleted, FilterAll, FilterDeleted, FilterDeletedCount,
	// DeletedBadge, FilesCount, EventsHeading, FilesHeading, Truncated and RestoredFile are used
	// by the directory/project Local History window.
	FolderEmpty, FolderEmptyDeleted string
	FilterAll, FilterDeleted        string
	FilterDeletedCount              func(count int) string
	DeletedBadge                    string
	FilesCount                      func(count int) string
	EventsHeading, FilesHeading     string
	Truncated                       string
	RestoredFile                    func(file string) string
	Failed                          func(reason string) string
	CreateEntry, NamePrompt         string
	OptionalName, EntryCreated      string
	NoChanges, TextFilesOnly        string
	ShowSelection                   string
	TitleForSelection               func(file string) string
	SelectionLines                  func(file string, start, end int) string
	SelectionIdentical              string
	RestoreSelection                string
	SelectionChanged                string
	SelectionOutOfRange             string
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
		CurrentVersion:     Shared(language, "native.currentVersion"),
		Identical:          Shared(language, "desktop.history.identical"),
		Hide:               Shared(language, "desktop.history.hide"),
		FolderEmpty:        Shared(language, "desktop.history.folderEmpty"),
		FolderEmptyDeleted: Shared(language, "desktop.history.folderEmptyDeleted"),
		FilterAll:          Shared(language, "desktop.history.filterAll"),
		FilterDeleted:      Shared(language, "desktop.history.filterDeleted"),
		FilterDeletedCount: func(count int) string {
			return SharedFormat(language, "desktop.history.filterDeletedCount", map[string]string{"count": strconv.Itoa(count)})
		},
		DeletedBadge: Shared(language, "desktop.history.deletedBadge"),
		FilesCount: func(count int) string {
			// One file has its own wording, because "1 files" is not English (#2783).
			if count == 1 {
				return SharedFormat(language, "desktop.history.filesCountOne", map[string]string{"count": strconv.Itoa(count)})
			}
			return SharedFormat(language, "desktop.history.filesCount", map[string]string{"count": strconv.Itoa(count)})
		},
		EventsHeading: Shared(language, "desktop.history.eventsHeading"),
		FilesHeading:  Shared(language, "desktop.history.filesHeading"),
		Truncated:     Shared(language, "desktop.history.truncated"),
		RestoredFile: func(file string) string {
			return SharedFormat(language, "desktop.history.restoredFile", map[string]string{"file": file})
		},
		Failed: func(reason string) string {
			return SharedFormat(language, "desktop.history.failed", map[string]string{"reason": reason})
		},
		CreateEntry:   Shared(language, "localHistory.createEntry"),
		NamePrompt:    Shared(language, "localHistory.namePrompt"),
		OptionalName:  Shared(language, "localHistory.optionalName"),
		EntryCreated:  Shared(language, "localHistory.entryCreated"),
		NoChanges:     Shared(language, "localHistory.noChanges"),
		TextFilesOnly: Shared(language, "native.localHistoryIsAvailableForTextFiles"),
		ShowSelection: Shared(language, "desktop.contextMenu.showSelectionHistory"),
		TitleForSelection: func(file string) string {
			return SharedFormat(language, "desktop.history.titleForSelection", map[string]string{"file": file})
		},
		SelectionLines: func(file string, start, end int) string {
			if start == end {
				return SharedFormat(language, "desktop.history.selectionLine", map[string]string{
					"file": file,
					"line": strconv.Itoa(start),
				})
			}
			return SharedFormat(language, "desktop.history.selectionLines", map[string]string{
				"file":  file,
				"start": strconv.Itoa(start),
				"end":   strconv.Itoa(end),
			})
		},
		SelectionIdentical:  Shared(language, "desktop.history.selectionIdentical"),
		RestoreSelection:    Shared(language, "desktop.history.restoreSelection"),
		SelectionChanged:    Shared(language, "desktop.history.selectionChanged"),
		SelectionOutOfRange: Shared(language, "desktop.history.selectionOutOfRange"),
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
