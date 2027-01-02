package i18n

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// These count-bearing English notices must read grammatically for 0, 1, and 2+
// items without introducing a second plural-selection rule in Go.
func TestCountNoticesUseNumberNeutralEnglish(t *testing.T) {
	tests := []struct {
		name, key string
		values    map[string]string
		want      string
	}{
		{"markdown one character", "desktop.markdown.statsSummary", map[string]string{"cjk": "1", "en": "0", "chars": "1", "paras": "1"}, "ZH 1 · EN 0 · Chars 1 · ¶ 1"},
		{"markdown multiple characters", "desktop.markdown.statsSummary", map[string]string{"cjk": "2", "en": "3", "chars": "17", "paras": "2"}, "ZH 2 · EN 3 · Chars 17 · ¶ 2"},
		{"one language", "desktop.languageServers.count", map[string]string{"count": "1"}, "Languages: 1"},
		{"multiple languages", "desktop.languageServers.count", map[string]string{"count": "3"}, "Languages: 3"},
		// New project
		{"one remote option", "desktop.newProject.optionLoaded", map[string]string{"count": "1", "server": "example.org"}, "1 available from example.org"},
		{"multiple remote options", "desktop.newProject.optionLoaded", map[string]string{"count": "3", "server": "example.org"}, "3 available from example.org"},

		// Agent launcher
		{"one available agent", "desktop.agents.launcher.availableHeading", map[string]string{"count": "1"}, "Available · 1"},
		{"multiple available agents", "desktop.agents.launcher.availableHeading", map[string]string{"count": "3"}, "Available · 3"},
		{"one unavailable agent", "desktop.agents.launcher.unavailableHeading", map[string]string{"count": "1"}, "Unavailable here · 1"},
		{"multiple unavailable agents", "desktop.agents.launcher.unavailableHeading", map[string]string{"count": "2"}, "Unavailable here · 2"},

		// Search
		{"one search match", "desktop.search.count", map[string]string{"count": "1", "files": "1"}, "Matches: 1 · Files: 1"},
		{"multiple search matches", "desktop.search.count", map[string]string{"count": "2", "files": "3"}, "Matches: 2 · Files: 3"},
		{"one loaded match", "desktop.search.loadedCount", map[string]string{"count": "1", "files": "1"}, "Loaded matches: 1 · Files: 1"},
		{"multiple loaded matches", "desktop.search.loadedCount", map[string]string{"count": "3", "files": "2"}, "Loaded matches: 3 · Files: 2"},
		{"one total occurrence", "desktop.search.totalCount", map[string]string{"count": "1", "files": "1"}, "Occurrences: 1 · Files: 1"},
		{"multiple total occurrences", "desktop.search.totalCount", map[string]string{"count": "5", "files": "2"}, "Occurrences: 5 · Files: 2"},
		{"one replace summary occurrence", "desktop.search.replaceSummary", map[string]string{"occurrences": "1", "files": "1"}, "Occurrences: 1 · Files: 1"},
		{"multiple replace summary occurrences", "desktop.search.replaceSummary", map[string]string{"occurrences": "4", "files": "2"}, "Occurrences: 4 · Files: 2"},
		{"replace done one file", "desktop.search.replaceDone", map[string]string{"files": "1"}, "Replaced · Files updated: 1"},
		{"replace done multiple files", "desktop.search.replaceDone", map[string]string{"files": "3"}, "Replaced · Files updated: 3"},
		{"replace skipped one file", "desktop.search.replaceSkipped", map[string]string{"changed": "1", "skipped": "1"}, "Replaced · Files updated: 1; unchanged (modified or not UTF-8): 1"},
		{"replace skipped multiple files", "desktop.search.replaceSkipped", map[string]string{"changed": "2", "skipped": "3"}, "Replaced · Files updated: 2; unchanged (modified or not UTF-8): 3"},
		{"replace partly failed one", "desktop.search.replacePartlyFailed", map[string]string{"changed": "1", "failed": "1", "reason": "read-only"}, "Replaced · Files updated: 1; failed (1): read-only"},
		{"replace partly failed multiple", "desktop.search.replacePartlyFailed", map[string]string{"changed": "0", "failed": "2", "reason": "conflict"}, "Replaced · Files updated: 0; failed (2): conflict"},

		// Editor & Semantics
		{"editor find replaced one", "desktop.editorFind.replaced", map[string]string{"count": "1"}, "Replaced occurrences: 1."},
		{"editor find replaced many", "desktop.editorFind.replaced", map[string]string{"count": "4"}, "Replaced occurrences: 4."},
		{"rename applied one file", "desktop.semantics.renameApplied", map[string]string{"count": "1"}, "Renamed · Files updated: 1."},
		{"rename applied many files", "desktop.semantics.renameApplied", map[string]string{"count": "3"}, "Renamed · Files updated: 3."},
		{"indent one space", "desktop.status.indentSpaces", map[string]string{"count": "1"}, "Spaces: 1"},
		{"indent four spaces", "desktop.status.indentSpaces", map[string]string{"count": "4"}, "Spaces: 4"},

		// Git, Console, Diff, History, Rebase, Worktrees & VCS
		{"commit checks single", "desktop.commitChecks.problemCounts", map[string]string{"errors": "1", "warnings": "1"}, "Errors: 1 · Warnings: 1"},
		{"commit checks multiple", "desktop.commitChecks.problemCounts", map[string]string{"errors": "2", "warnings": "3"}, "Errors: 2 · Warnings: 3"},
		{"branch tracking one commit", "desktop.branch.tracking", map[string]string{"incoming": "1", "outgoing": "1"}, "Incoming commits: 1, outgoing commits: 1"},
		{"branch tracking many commits", "desktop.branch.tracking", map[string]string{"incoming": "7", "outgoing": "0"}, "Incoming commits: 7, outgoing commits: 0"},
		{"git log limit one commit", "desktop.git.log.limitReached", map[string]string{"count": "1"}, "Commits read: 1; older commits are beyond the read limit"},
		{"git log limit many commits", "desktop.git.log.limitReached", map[string]string{"count": "200"}, "Commits read: 200; older commits are beyond the read limit"},
		{"git console one temporary setting", "desktop.git.console.expandConfiguration", map[string]string{"count": "1"}, "Show temporary settings (1)"},
		{"git console many temporary settings", "desktop.git.console.expandConfiguration", map[string]string{"count": "3"}, "Show temporary settings (3)"},
		{"git rebase one conflict", "desktop.rebase.conflicts", map[string]string{"count": "1"}, "Conflicted files: 1"},
		{"git rebase many conflicts", "desktop.rebase.conflicts", map[string]string{"count": "2"}, "Conflicted files: 2"},
		{"git rebase one output commit", "desktop.rebase.outputCommits", map[string]string{"count": "1"}, "Resulting commits: 1"},
		{"git rebase many output commits", "desktop.rebase.outputCommits", map[string]string{"count": "3"}, "Resulting commits: 3"},
		{"git console fold one line", "git.console.fold.lines", map[string]string{"count": "1"}, "Expand lines (1)"},
		{"git console fold many lines", "git.console.fold.lines", map[string]string{"count": "5"}, "Expand lines (5)"},
		{"git console one match", "git.console.matches", map[string]string{"count": "1"}, "Matches: 1"},
		{"git console many matches", "git.console.matches", map[string]string{"count": "7"}, "Matches: 7"},
		{"git console search limit one", "git.console.searchLimit", map[string]string{"count": "1"}, "First 1 shown"},
		{"git console search limit many", "git.console.searchLimit", map[string]string{"count": "200"}, "First 200 shown"},
		{"git diff zero differences", "git.diff.differences", map[string]string{"count": "0"}, "Differences: 0"},
		{"git diff one difference", "git.diff.differences", map[string]string{"count": "1"}, "Differences: 1"},
		{"git diff many differences", "git.diff.differences", map[string]string{"count": "2"}, "Differences: 2"},
		{"git history review one affected", "git.historyReview.affected", map[string]string{"count": "1"}, "Affected commits: 1 (oldest first)"},
		{"git history review many affected", "git.historyReview.affected", map[string]string{"count": "4"}, "Affected commits: 4 (oldest first)"},
		{"git history review squash one", "git.historyReview.squashCommits", map[string]string{"count": "1"}, "Combine selected commits into 1 (1). The message below includes every selected commit, from oldest to newest; later descendants receive new commit IDs."},
		{"git history review squash many", "git.historyReview.squashCommits", map[string]string{"count": "3"}, "Combine selected commits into 1 (3). The message below includes every selected commit, from oldest to newest; later descendants receive new commit IDs."},
		{"git branch rollback impossible one repo", "desktop.branch.rollbackImpossible", map[string]string{"repositories": "app"}, "Not on a branch before, so rollback is unavailable: app."},
		{"git branch rollback impossible many repos", "desktop.branch.rollbackImpossible", map[string]string{"repositories": "app, core"}, "Not on a branch before, so rollback is unavailable: app, core."},
		{"branch delete all protected one", "desktop.branch.deleteProtectedAllSkipped", map[string]string{"count": "1"}, "Selected branches protected against deletion: 1."},
		{"branch delete all protected many", "desktop.branch.deleteProtectedAllSkipped", map[string]string{"count": "3"}, "Selected branches protected against deletion: 3."},
		{"branch delete some protected one", "desktop.branch.deleteProtectedSomeSkipped", map[string]string{"protected": "1", "deletable": "1"}, "Protected (skipped): 1 · Unprotected (will be deleted): 1."},
		{"branch delete some protected many", "desktop.branch.deleteProtectedSomeSkipped", map[string]string{"protected": "2", "deletable": "3"}, "Protected (skipped): 2 · Unprotected (will be deleted): 3."},
		{"git sync diverged one commit", "desktop.sync.divergedPrompt", map[string]string{"name": "main", "upstream": "origin/main", "ahead": "1", "behind": "1"}, "main and origin/main have diverged (commits ahead: 1, behind: 1). Choose how to combine them."},
		{"git sync diverged many commits", "desktop.sync.divergedPrompt", map[string]string{"name": "main", "upstream": "origin/main", "ahead": "2", "behind": "3"}, "main and origin/main have diverged (commits ahead: 2, behind: 3). Choose how to combine them."},
		{"git rollback one path", "git.rollbackPathsConfirm", map[string]string{"count": "1"}, "Roll back changes in selected paths (1)? This cannot be undone."},
		{"git rollback many paths", "git.rollbackPathsConfirm", map[string]string{"count": "3"}, "Roll back changes in selected paths (3)? This cannot be undone."},
		{"git untracked directory one file", "git.untrackedDirectorySummary", map[string]string{"path": "tmp", "count": "1"}, "tmp — Untracked files: 1. Expand to list its contents."},
		{"git untracked directory many files", "git.untrackedDirectorySummary", map[string]string{"path": "tmp", "count": "9"}, "tmp — Untracked files: 9. Expand to list its contents."},
		{"git line history inserted one", "desktop.lineHistory.inserted", map[string]string{"lines": "5"}, "Not committed yet (new lines): 5."},
		{"git line history inserted many", "desktop.lineHistory.inserted", map[string]string{"lines": "5, 8"}, "Not committed yet (new lines): 5, 8."},
		{"git line history ambiguous one", "desktop.lineHistory.ambiguous", map[string]string{"lines": "5"}, "Similar to several original lines, or split or joined, so not matched to one: 5."},
		{"git line history ambiguous many", "desktop.lineHistory.ambiguous", map[string]string{"lines": "5, 8"}, "Similar to several original lines, or split or joined, so not matched to one: 5, 8."},
		{"git line history dissimilar one", "desktop.lineHistory.dissimilar", map[string]string{"lines": "5"}, "Too different from the code they replaced to be matched: 5."},
		{"git line history dissimilar many", "desktop.lineHistory.dissimilar", map[string]string{"lines": "5, 8"}, "Too different from the code they replaced to be matched: 5, 8."},
		{"vcs zero files selected", "native.arg1FilesSelected", map[string]string{"arg1": "0"}, "Files selected: 0"},
		{"vcs one file selected", "native.arg1FilesSelected", map[string]string{"arg1": "1"}, "Files selected: 1"},
		{"vcs many files selected", "native.arg1FilesSelected", map[string]string{"arg1": "3"}, "Files selected: 3"},
		{"worktree one changed file", "native.lldChangedFiles", map[string]string{"arg1": "1"}, "Changed files: 1"},
		{"worktree many changed files", "native.lldChangedFiles", map[string]string{"arg1": "4"}, "Changed files: 4"},
		{"shelf one file", "native.lldFileS", map[string]string{"arg1": "1", "arg2": "today"}, "Files: 1 · today"},
		{"shelf many files", "native.lldFileS", map[string]string{"arg1": "3", "arg2": "today"}, "Files: 3 · today"},
		{"diff one unchanged line", "native.lldUnchangedLines", map[string]string{"arg1": "1"}, "Unchanged lines: 1"},
		{"diff many unchanged lines", "native.lldUnchangedLines", map[string]string{"arg1": "12"}, "Unchanged lines: 12"},
		{"worktree one stale record", "native.lldWorktreeRecordsNeedAttention", map[string]string{"arg1": "1"}, "Worktree records needing attention: 1"},
		{"worktree many stale records", "native.lldWorktreeRecordsNeedAttention", map[string]string{"arg1": "2"}, "Worktree records needing attention: 2"},
		{"git merge resolve simple one", "desktop.gitMerge.resolveSimple", map[string]string{"count": "1"}, "Resolve Simple Conflicts (1)"},
		{"git merge resolve simple many", "desktop.gitMerge.resolveSimple", map[string]string{"count": "3"}, "Resolve Simple Conflicts (3)"},
		{"git merge summary one", "desktop.gitMerge.summary", map[string]string{"conflicts": "1", "resolvable": "1"}, "Conflicts: 1 · Simple: 1"},
		{"git merge summary many", "desktop.gitMerge.summary", map[string]string{"conflicts": "4", "resolvable": "2"}, "Conflicts: 4 · Simple: 2"},
		{"conflicts count one", "desktop.gitConflicts.count", map[string]string{"count": "1"}, "Conflicts: 1"},
		{"conflicts count many", "desktop.gitConflicts.count", map[string]string{"count": "3"}, "Conflicts: 3"},
		{"conflicts count at least one", "desktop.gitConflicts.countAtLeast", map[string]string{"count": "1"}, "Conflicts: 1 or more"},
		{"conflicts count at least many", "desktop.gitConflicts.countAtLeast", map[string]string{"count": "50"}, "Conflicts: 50 or more"},
		{"git tracking summary one", "desktop.gitTracking.summary", map[string]string{"total": "1", "stale": "1"}, "Branches: 1 · Stale upstreams: 1"},
		{"git tracking summary many", "desktop.gitTracking.summary", map[string]string{"total": "5", "stale": "2"}, "Branches: 5 · Stale upstreams: 2"},
		{"git tracking summary clean one", "desktop.gitTracking.summaryClean", map[string]string{"total": "1"}, "Branches: 1"},
		{"git tracking summary clean many", "desktop.gitTracking.summaryClean", map[string]string{"total": "4"}, "Branches: 4"},
		{"partial cherry pick one selected", "desktop.gitHistory.partialCherryPickCount", map[string]string{"selected": "1", "total": "3"}, "Selected files: 1 / 3"},
		{"partial cherry pick many selected", "desktop.gitHistory.partialCherryPickCount", map[string]string{"selected": "2", "total": "5"}, "Selected files: 2 / 5"},
		{"partial cherry pick applied one file", "desktop.gitHistory.partialCherryPicked", map[string]string{"hash": "abc1234", "count": "1"}, "Applied changes from abc1234 without committing (files: 1)."},
		{"partial cherry pick applied many files", "desktop.gitHistory.partialCherryPicked", map[string]string{"hash": "abc1234", "count": "4"}, "Applied changes from abc1234 without committing (files: 4)."},

		// Logs
		{"logs one new log", "desktop.logs.newLogs", map[string]string{"count": "1"}, "↓ New logs (1), jump to latest"},
		{"logs many new logs", "desktop.logs.newLogs", map[string]string{"count": "5"}, "↓ New logs (5), jump to latest"},
		{"logs operation one record", "desktop.logs.operation", map[string]string{"op": "abc", "count": "1", "duration": "4 ms"}, "Op abc · Records: 1 · 4 ms"},
		{"logs operation many records", "desktop.logs.operation", map[string]string{"op": "abc", "count": "7", "duration": "12 ms"}, "Op abc · Records: 7 · 12 ms"},
		{"logs repeated once", "desktop.logs.repeated", map[string]string{"count": "1", "last": "12:00"}, "Repeat count: 1 · last 12:00"},
		{"logs repeated many", "desktop.logs.repeated", map[string]string{"count": "6", "last": "12:00"}, "Repeat count: 6 · last 12:00"},
		{"logs export one file", "logs.exportV2.size", map[string]string{"size": "12 KB", "count": "1"}, "≈ 12 KB · Files: 1"},
		{"logs export many files", "logs.exportV2.size", map[string]string{"size": "1.2 MB", "count": "4"}, "≈ 1.2 MB · Files: 4"},
		{"logs visible one row", "logs.window.visibleCount", map[string]string{"visible": "1", "total": "1", "line": "1"}, "Rows: 1 / 1 · line 1"},
		{"logs visible many rows", "logs.window.visibleCount", map[string]string{"visible": "10", "total": "25", "line": "3"}, "Rows: 10 / 25 · line 3"},

		// Remote
		{"remote one core", "desktop.remote.host.cores", map[string]string{"count": "1"}, "Cores: 1"},
		{"remote many cores", "desktop.remote.host.cores", map[string]string{"count": "8"}, "Cores: 8"},
		{"one failed forward", "desktop.remote.ports.restoreFailed", map[string]string{"count": "1"}, "Forwards not restored after reconnecting: 1. See the affected rows for details."},
		{"multiple failed forwards", "desktop.remote.ports.restoreFailed", map[string]string{"count": "2"}, "Forwards not restored after reconnecting: 2. See the affected rows for details."},
		{"remote port limit one", "desktop.remote.ports.limit", map[string]string{"maximum": "1"}, "Forwarding limit reached for this connection (1). Stop an active forward first."},
		{"remote port limit many", "desktop.remote.ports.limit", map[string]string{"maximum": "8"}, "Forwarding limit reached for this connection (8). Stop an active forward first."},
		{"remote close running", "desktop.remote.close.running", map[string]string{"connection": "devbox"}, "Still running on devbox:"},
		{"remote kept text one", "desktop.remote.kept.text", map[string]string{"connection": "devbox", "count": "1"}, "Programs kept running on devbox from a closed window (1):"},
		{"remote kept text many", "desktop.remote.kept.text", map[string]string{"connection": "devbox", "count": "3"}, "Programs kept running on devbox from a closed window (3):"},
		{"remote connected one window", "desktop.remote.connectedWindows", map[string]string{"count": "1"}, "Open windows: 1"},
		{"remote connected many windows", "desktop.remote.connectedWindows", map[string]string{"count": "2"}, "Open windows: 2"},
		{"remote import one host", "desktop.remote.import.count", map[string]string{"count": "1"}, "Hosts to import: 1"},
		{"remote import many hosts", "desktop.remote.import.count", map[string]string{"count": "4"}, "Hosts to import: 4"},
		{"remote import done one", "desktop.remote.import.done", map[string]string{"count": "1"}, "Hosts imported: 1"},
		{"remote import done many", "desktop.remote.import.done", map[string]string{"count": "3"}, "Hosts imported: 3"},
		{"remote import footer one", "desktop.remote.import.footer", map[string]string{"count": "1"}, "Hosts to import: 1"},
		{"remote import footer many", "desktop.remote.import.footer", map[string]string{"count": "3"}, "Hosts to import: 3"},
		{"remote import footer groups one", "desktop.remote.import.footerGroups", map[string]string{"count": "1", "groupCount": "1", "groups": "Prod"}, "Hosts to import: 1 · New groups: 1 (Prod)"},
		{"remote import footer groups many", "desktop.remote.import.footerGroups", map[string]string{"count": "3", "groupCount": "2", "groups": "Prod, Staging"}, "Hosts to import: 3 · New groups: 2 (Prod, Staging)"},
		{"remote import motty one", "desktop.remote.import.mottyFound", map[string]string{"hosts": "1", "groups": "1", "format": "v2"}, "Hosts found: 1 · Groups: 1 · data format v2"},
		{"remote import motty many", "desktop.remote.import.mottyFound", map[string]string{"hosts": "5", "groups": "2", "format": "v2"}, "Hosts found: 5 · Groups: 2 · data format v2"},

		// Plugins, Settings, Run & Process Lifecycle
		{"marketplace auto updated one plugin", "desktop.marketplace.autoUpdated", map[string]string{"count": "1"}, "Automatically updated plugins: 1. Restart Lithe to finish updating."},
		{"marketplace auto updated many plugins", "desktop.marketplace.autoUpdated", map[string]string{"count": "3"}, "Automatically updated plugins: 3. Restart Lithe to finish updating."},
		{"keymap import summary ones", "desktop.keymapImport.summary", map[string]string{"imported": "1", "skipped": "1", "conflicts": "1"}, "Actions to import: 1 · Rules skipped: 1 · Conflicts: 1"},
		{"keymap import summary mixed", "desktop.keymapImport.summary", map[string]string{"imported": "4", "skipped": "0", "conflicts": "2"}, "Actions to import: 4 · Rules skipped: 0 · Conflicts: 2"},
		{"source settings one entry", "desktop.sourceSettings.fileCount", map[string]string{"count": "1"}, "1 configured"},
		{"source settings many entries", "desktop.sourceSettings.fileCount", map[string]string{"count": "3"}, "3 configured"},
		{"settings unknown kept one", "desktop.settings.unknownKept", map[string]string{"count": "1", "keys": "alpha"}, "Settings file items not recognized by this version: 1 (alpha). Kept untouched so compatible versions still read what was saved."},
		{"settings unknown kept many", "desktop.settings.unknownKept", map[string]string{"count": "2", "keys": "alpha, beta"}, "Settings file items not recognized by this version: 2 (alpha, beta). Kept untouched so compatible versions still read what was saved."},
		{"network ignored one exclusion", "desktop.settings.network.ignoredExclusions", map[string]string{"entries": "bad"}, "Ignored exclusions (unsupported format): bad"},
		{"network ignored many exclusions", "desktop.settings.network.ignoredExclusions", map[string]string{"entries": "*, a..b"}, "Ignored exclusions (unsupported format): *, a..b"},
		{"title hidden one run configuration", "desktop.title.hiddenRunConfigurations", map[string]string{"count": "1"}, "Saved configurations hidden (not runnable): 1"},
		{"title hidden many run configurations", "desktop.title.hiddenRunConfigurations", map[string]string{"count": "3"}, "Saved configurations hidden (not runnable): 3"},
		{"debug port timeout one second", "desktop.build.debugPortTimeout", map[string]string{"seconds": "1"}, "The run did not wait for a debugger within the 1 s timeout, so it was stopped. See the Run window for its output."},
		{"debug port timeout many seconds", "desktop.build.debugPortTimeout", map[string]string{"seconds": "15"}, "The run did not wait for a debugger within the 15 s timeout, so it was stopped. See the Run window for its output."},
		{"command install timeout one second", "desktop.plugins.commandInstallTimedOut", map[string]string{"seconds": "1"}, "The installation did not finish within the 1 s timeout and was stopped."},
		{"command install timeout many seconds", "desktop.plugins.commandInstallTimedOut", map[string]string{"seconds": "300"}, "The installation did not finish within the 300 s timeout and was stopped."},
		{"startup sweep one process", "desktop.startupSweep.body", map[string]string{"arg1": "1"}, "Processes still running from an earlier Lithe session: 1. Choosing End stops what is listed below."},
		{"startup sweep many processes", "desktop.startupSweep.body", map[string]string{"arg1": "2"}, "Processes still running from an earlier Lithe session: 2. Choosing End stops what is listed below."},
		{"exit body one process", "desktop.exit.body", map[string]string{"processes": "• Run “app”"}, "Programs started by Lithe (stopped on close):\n• Run “app”"},

		// Global AI providers
		{"global providers one model", "desktop.aiWindow.globalProviders.modelsCount", map[string]string{"count": "1"}, "Models: 1"},
		{"global providers many models", "desktop.aiWindow.globalProviders.modelsCount", map[string]string{"count": "4"}, "Models: 4"},
		{"global providers one key", "desktop.aiWindow.globalProviders.keysCount", map[string]string{"count": "1"}, "Keys: 1"},
		{"global providers many keys", "desktop.aiWindow.globalProviders.keysCount", map[string]string{"count": "3"}, "Keys: 3"},
		{"global providers one fetched model", "desktop.aiWindow.globalProviders.fetchedModels", map[string]string{"count": "1"}, "Models listed: 1"},
		{"global providers many fetched models", "desktop.aiWindow.globalProviders.fetchedModels", map[string]string{"count": "8"}, "Models listed: 8"},
		{"global providers one fetched model again", "desktop.aiWindow.globalProviders.fetchedModelsSame", map[string]string{"count": "1"}, "Models listed: 1 · Same as before"},
		{"global providers many fetched models again", "desktop.aiWindow.globalProviders.fetchedModelsSame", map[string]string{"count": "8"}, "Models listed: 8 · Same as before"},
		{"global providers one model came and one went", "desktop.aiWindow.globalProviders.fetchedModelsChanged", map[string]string{"count": "1", "added": "1", "gone": "1"}, "Models listed: 1 · New: 1 · Gone: 1"},
		{"global providers many models came and went", "desktop.aiWindow.globalProviders.fetchedModelsChanged", map[string]string{"count": "8", "added": "3", "gone": "2"}, "Models listed: 8 · New: 3 · Gone: 2"},
		{"global providers one disabled", "desktop.aiWindow.globalProviders.disabledFold", map[string]string{"count": "1"}, "Disabled providers (1)"},
		{"global providers many disabled", "desktop.aiWindow.globalProviders.disabledFold", map[string]string{"count": "5"}, "Disabled providers (5)"},
		{"global providers show remaining one", "desktop.aiWindow.globalProviders.showRemaining", map[string]string{"count": "1"}, "Show remaining (1)"},
		{"global providers show remaining many", "desktop.aiWindow.globalProviders.showRemaining", map[string]string{"count": "8"}, "Show remaining (8)"},
		{"global providers working summary one", "desktop.aiWindow.globalProviders.modelsSummary", map[string]string{"working": "1", "total": "1"}, "Working models: 1/1"},
		{"global providers working summary many", "desktop.aiWindow.globalProviders.modelsSummary", map[string]string{"working": "3", "total": "5"}, "Working models: 3/5"},
		{"global providers all available one", "desktop.aiWindow.globalProviders.allModelsAvailable", map[string]string{"count": "1"}, "All working · Models: 1"},
		{"global providers all available many", "desktop.aiWindow.globalProviders.allModelsAvailable", map[string]string{"count": "4"}, "All working · Models: 4"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := SharedFormat(English, test.key, test.values); got != test.want {
				t.Fatalf("format %s: got %q, want %q", test.key, got, test.want)
			}
		})
	}
}

func TestNumberNeutralEnglishKeepsExistingChineseTranslations(t *testing.T) {
	for _, tc := range []struct {
		key    string
		values map[string]string
		want   string
	}{
		{"desktop.search.count", map[string]string{"count": "1", "files": "1"}, "1 个文件中有 1 行匹配"},
		{"desktop.search.loadedCount", map[string]string{"count": "1", "files": "1"}, "已加载 1 个文件的 1 行匹配"},
		{"desktop.search.totalCount", map[string]string{"count": "1", "files": "1"}, "1 个文件中有 1 处匹配"},
		{"desktop.search.replaceSummary", map[string]string{"occurrences": "1", "files": "1"}, "1 个文件中的 1 处"},
		{"desktop.search.replaceDone", map[string]string{"files": "1"}, "已在 1 个文件中替换"},
		{"desktop.search.replaceSkipped", map[string]string{"changed": "1", "skipped": "1"}, "已在 1 个文件中替换；1 个文件已变化或不是 UTF-8，未修改"},
		{"desktop.search.replacePartlyFailed", map[string]string{"changed": "1", "failed": "1", "reason": "错误"}, "已在 1 个文件中替换；1 个失败：错误"},
		{"desktop.editorFind.replaced", map[string]string{"count": "1"}, "已替换 1 处。"},
		{"desktop.semantics.renameApplied", map[string]string{"count": "1"}, "已在 1 个文件中重命名。"},
		{"desktop.status.indentSpaces", map[string]string{"count": "1"}, "1 个空格"},
		{"desktop.git.log.limitReached", map[string]string{"count": "1"}, "已读取 1 条提交，更早的提交超出可读取范围"},
		{"desktop.git.console.expandConfiguration", map[string]string{"count": "1"}, "显示 1 项临时配置"},
		{"desktop.rebase.conflicts", map[string]string{"count": "1"}, "1 个冲突文件"},
		{"git.console.fold.lines", map[string]string{"count": "1"}, "展开中间 1 行"},
		{"git.console.matches", map[string]string{"count": "1"}, "1 处匹配"},
		{"git.console.searchLimit", map[string]string{"count": "1"}, "前 1 个位置"},
		{"git.diff.differences", map[string]string{"count": "1"}, "1 处差异"},
		{"git.historyReview.affected", map[string]string{"count": "1"}, "受影响历史：1 个提交（从旧到新）"},
		{"git.historyReview.squashCommits", map[string]string{"count": "1"}, "将 1 个提交压缩为 1 个。下方消息已按从旧到新的顺序包含所有选中提交；后续提交也将获得新的提交 ID。"},
		{"desktop.branch.rollbackImpossible", map[string]string{"repositories": "app"}, "app 在操作前不在任何分支上，无法回滚。"},
		{"desktop.branch.deleteProtectedAllSkipped", map[string]string{"count": "1"}, "所选的 1 个分支均受保护，禁止删除。"},
		{"desktop.branch.deleteProtectedSomeSkipped", map[string]string{"protected": "1", "deletable": "2"}, "将跳过 1 个受保护分支，仅删除其余 2 个未受保护分支。"},
		{"desktop.sync.divergedPrompt", map[string]string{"name": "main", "upstream": "origin/main", "ahead": "1", "behind": "1"}, "“main”与“origin/main”已分叉：领先 1 个提交，落后 1 个。请选择合并方式。"},
		{"git.rollbackPathsConfirm", map[string]string{"count": "1"}, "确定回滚选中的 1 个路径吗？此操作无法撤销。"},
		{"git.untrackedDirectorySummary", map[string]string{"path": "tmp", "count": "1"}, "tmp — 1 个未跟踪文件，展开可查看内容。"},
		{"desktop.lineHistory.inserted", map[string]string{"lines": "5"}, "尚未提交：第 5 行是新增的。"},
		{"desktop.lineHistory.dissimilar", map[string]string{"lines": "5"}, "第 5 行与被替换的代码差别过大，无法对应。"},
		{"native.arg1FilesSelected", map[string]string{"arg1": "1"}, "已选择 1 个文件"},
		{"native.lldChangedFiles", map[string]string{"arg1": "1"}, "1 个文件有更改"},
		{"native.lldFileS", map[string]string{"arg1": "1", "arg2": "今天"}, "1 个文件 · 今天"},
		{"native.lldUnchangedLines", map[string]string{"arg1": "1"}, "1 行未更改"},
		{"native.lldWorktreeRecordsNeedAttention", map[string]string{"arg1": "1"}, "1 个工作树需要修复"},
		{"desktop.gitMerge.resolveSimple", map[string]string{"count": "1"}, "解决简单冲突（1）"},
		{"desktop.gitMerge.summary", map[string]string{"conflicts": "1", "resolvable": "1"}, "冲突 1 处 · 可自动解决 1 处"},
		{"desktop.gitConflicts.count", map[string]string{"count": "1"}, "冲突：1 处"},
		{"desktop.gitConflicts.countAtLeast", map[string]string{"count": "1"}, "冲突：至少 1 处"},
		{"desktop.gitTracking.summary", map[string]string{"total": "1", "stale": "1"}, "分支 1 个 · 失效上游 1 个"},
		{"desktop.gitTracking.summaryClean", map[string]string{"total": "1"}, "分支 1 个"},
		{"desktop.logs.newLogs", map[string]string{"count": "1"}, "↓ 1 条新日志，回到最新"},
		{"desktop.logs.operation", map[string]string{"op": "abc", "count": "1", "duration": "4 毫秒"}, "操作 abc · 1 条 · 共 4 毫秒"},
		{"desktop.logs.repeated", map[string]string{"count": "1", "last": "12:00"}, "重复 1 次 · 末次 12:00"},
		{"logs.exportV2.size", map[string]string{"size": "12 KB", "count": "1"}, "约 12 KB · 1 个文件"},
		{"logs.window.visibleCount", map[string]string{"visible": "1", "total": "1", "line": "1"}, "1 / 1 条 · 第 1 行"},
		{"desktop.remote.host.cores", map[string]string{"count": "1"}, "1 核"},
		{"desktop.remote.ports.restoreFailed", map[string]string{"count": "1"}, "重新连接后有 1 个转发无法恢复，原因见对应行。"},
		{"desktop.remote.ports.limit", map[string]string{"maximum": "1"}, "此连接已转发 1 个端口，达到上限，请先停止一个。"},
		{"desktop.remote.close.running", map[string]string{"connection": "devbox"}, "以下进程仍在 devbox 上运行："},
		{"desktop.remote.kept.text", map[string]string{"connection": "devbox", "count": "1"}, "上次关闭时保留在 devbox 上的 1 个进程仍在运行："},
		{"desktop.remote.connectedWindows", map[string]string{"count": "1"}, "1 个窗口已打开"},
		{"desktop.remote.import.count", map[string]string{"count": "1"}, "可导入 1 台主机"},
		{"desktop.remote.import.done", map[string]string{"count": "1"}, "已导入 1 台主机"},
		{"desktop.remote.import.footer", map[string]string{"count": "1"}, "将导入 1 个连接"},
		{"desktop.remote.import.footerGroups", map[string]string{"count": "1", "groupCount": "1", "groups": "Prod"}, "将导入 1 个连接、新建 1 个分组（Prod）"},
		{"desktop.remote.import.mottyFound", map[string]string{"hosts": "1", "groups": "1", "format": "v2"}, "找到 1 台主机、1 个分组 · 数据格式 v2"},
		{"desktop.marketplace.autoUpdated", map[string]string{"count": "1"}, "已自动更新 1 个插件。重启 Lithe 后生效。"},
		{"desktop.keymapImport.summary", map[string]string{"imported": "1", "skipped": "1", "conflicts": "1"}, "可导入 1 项操作 · 跳过 1 条规则 · 1 处冲突"},
		{"desktop.sourceSettings.fileCount", map[string]string{"count": "1"}, "1 项"},
		{"desktop.settings.unknownKept", map[string]string{"count": "1", "keys": "alpha"}, "设置文件中有 1 项此版本无法识别的设置（alpha）。此版本不会使用它们，但会原样保留，换回能识别它们的版本时仍然有效。"},
		{"desktop.settings.network.ignoredExclusions", map[string]string{"entries": "bad"}, "以下排除项不是支持的格式，已忽略：bad"},
		{"desktop.title.hiddenRunConfigurations", map[string]string{"count": "1"}, "已隐藏 1 条无法运行的已保存配置"},
		{"desktop.build.debugPortTimeout", map[string]string{"seconds": "1"}, "运行在 1 秒内没有等待调试器连接，已停止。输出见运行窗口。"},
		{"desktop.plugins.commandInstallTimedOut", map[string]string{"seconds": "1"}, "安装超过 1 秒仍未完成，已停止。"},
		{"desktop.startupSweep.body", map[string]string{"arg1": "1"}, "上次运行 Lithe 启动的 1 个进程仍在运行。结束它们会停止这些进程。"},
		{"desktop.exit.body", map[string]string{"processes": "• 运行“app”"}, "关闭后将结束下列由 Lithe 启动的程序：\n• 运行“app”"},
	} {
		if got := SharedFormat(Chinese, tc.key, tc.values); got != tc.want {
			t.Fatalf("Chinese %s: got %q, want %q", tc.key, got, tc.want)
		}
	}
}

// TestDesktopSharedCatalogHasNoUnguardedCountPluralMismatches guards the entire
// desktop en-US shared catalog against introducing unguarded "{count} <plural>"
// or "word(s)" templates when a count can be 1.
func TestDesktopSharedCatalogHasNoUnguardedCountPluralMismatches(t *testing.T) {
	// Keys that already have an explicit Go singular branch (n == 1) or are only
	// called when count > 1 (or use fixed plural values such as byte-width choices).
	guardedOrMultiOnly := map[string]bool{
		"desktop.agents.attachmentsFull":                     true, // agents_attachments.go: always agentAttachmentLimit (64)
		"desktop.agents.diff.truncated":                      true, // agents_diff.go: shown only when previewTruncated (totalChanged >= 25)
		"desktop.agents.history.daysAgo":                     true, // agents_history_view.go: n == 1 -> daysAgoOne
		"desktop.agents.history.hoursAgo":                    true, // agents_history_view.go: n == 1 -> hoursAgoOne
		"desktop.agents.history.messageCount":                true, // agents_history_view.go: count == 1 -> messageCountOne
		"desktop.agents.history.minutesAgo":                  true, // agents_history_view.go: n == 1 -> minutesAgoOne
		"desktop.agents.queue.attachments":                   true, // agents_interaction.go: len == 1 -> attachmentsOne
		"desktop.agents.history.subagentCount":               true, // agents_history_view.go: count == 1 -> subagentCountOne
		"desktop.agents.overview.reviewValue":                true, // agents_tab_view.go: files == 1 -> reviewValueOne
		"desktop.agents.picker.installedCount":               true, // agents_shell_picker.go: len(v.catalog) == 1 -> installedCountOne
		"desktop.agents.picker.searchPlaceholder":            true, // agents_shell_picker.go: len(v.catalog) == 1 -> searchPlaceholderOne
		"desktop.agents.switcher.searchPlaceholder":          true, // agents_chat_view.go: len(v.conversations) == 1 -> searchPlaceholderOne
		"desktop.aiWindow.sessions.count":                    true, // aiwindow/sessions_view.go: n == 1 -> countOne
		"desktop.aiWindow.sessions.messages":                 true, // aiwindow/sessions_view.go: n == 1 -> messagesOne
		"desktop.aiWindow.sessions.subagents":                true, // aiwindow/sessions_view.go: n == 1 -> subagentsOne
		"desktop.aiWindow.usage.callsCount":                  true, // aiwindow/usage_view.go: n == 1 -> callsCountOne
		"desktop.aiWindow.library.found.hooks":               true, // aiwindow/library_view.go: n == 1 -> found.hooksOne
		"desktop.aiWindow.library.found.servers":             true, // aiwindow/library_found_view.go: n == 1 -> found.serversOne
		"desktop.aiWindow.library.found.skills":              true, // aiwindow/library_view.go: n == 1 -> found.skillsOne
		"desktop.aiWindow.library.processes.children":        true, // aiwindow/servers_check_view.go: n == 1 -> childrenOne
		"desktop.aiWindow.library.servers.envCount":          true, // aiwindow/library_found_view.go, library_paste_view.go: len == 1 -> envCountOne
		"desktop.aiWindow.library.servers.headersCount":      true, // aiwindow/library_view.go: n == 1 -> headersCountOne
		"desktop.aiWindow.sessions.showMoreFolders":          true, // aiwindow/sessions_view.go: rest == 1 -> showMoreFoldersOne
		"desktop.aiWindow.providers.tokens":                  true, // aiwindow/providers_view.go: tokens == 1 -> tokensOne
		"desktop.aiWindow.providers.batch.removed":           true, // aiwindow/providers_pick.go: n == 1 -> batch.removedOne
		"desktop.aiWindow.providers.batch.removeTitle":       true, // aiwindow/providers_pick.go: n == 1 -> batch.removeTitleOne
		"desktop.aiWindow.usage.cardSamples":                 true, // aiwindow/usage_overview_view.go: n == 1 -> cardSamplesOne
		"desktop.aiWindow.usage.heatTipDay":                  true, // aiwindow/usage_heat_view.go: tokens == 1 -> heatTipDayOne
		"desktop.aiWindow.usage.messagesCount":               true, // aiwindow/usage_heat_view.go: n == 1 -> messagesOne
		"desktop.aiWindow.usage.tokensCount":                 true, // aiwindow/usage_ranks_view.go: n == 1 -> tokensCountOne
		"desktop.aiWindow.agents.update.titleAll":            true, // aiwindow/cli_view.go: one item -> update.titleOne
		"desktop.aiWindow.agents.hiddenCount":                true, // aiwindow/agents_detail_view.go: count == 1 -> hiddenCountOne
		"desktop.aiWindow.library.instructions.scope.many":   true, // aiwindow/library_view.go: only more than two agents
		"desktop.branch.deleteManyFailed":                    true, // len(results) > 1
		"desktop.branch.deleteManyTitle":                     true, // len(b.deleting) > 1
		"desktop.branch.deletedMany":                         true, // len(results) > 1
		"desktop.build.addProjectsBatch":                     true, // build_linked_roots.go: len(g.roots) > 1
		"desktop.build.unlinkProjectsBatch":                  true, // build_linked_roots.go: len(g.roots) > 1
		"desktop.buildSettings.debuggerCount":                true, // build_style.go: n == 1 -> debuggerCountOne
		"desktop.buildSettings.directoryDebuggers":           true, // build_style.go: n == 1 -> directoryDebuggersOne
		"desktop.buildSettings.directoryDebuggersCustomized": true, // build_style.go: n == 1 -> directoryDebuggersOneCustomized
		"desktop.buildSettings.directoryToolchains":          true, // build_style.go: tools==1 / plugins==1 branches
		"desktop.buildSettings.directoryToolchainsOnePlugin": true, // build_style.go: tools != 1
		"desktop.buildSettings.directoryToolchainsOneTool":   true, // build_style.go: plugins != 1
		"desktop.buildSettings.kindPageCount":                true, // build_style.go: n == 1 -> kindPageCountOne
		"desktop.buildSettings.listCount":                    true, // build_style.go: total == 1 -> listCountOne
		"desktop.buildSettings.trustBanner":                  true, // build_style.go: n == 1 -> trustBannerOne
		"desktop.contextMenu.commitFiles":                    true, // filetree_batch.go: count == 1 -> commitFile
		"desktop.debug.memoryRowBytes":                       true, // fixed choices: 8, 16, 32, 64 bytes
		"desktop.directoryMarks.settings.typeCount":          true, // directory_marks_view.go: builtinDirectoryTypes() alone is several types
		"desktop.files.batchDelete":                          true, // len(nodes) > 1
		"desktop.files.batchDeletePrompt":                    true, // len(r.paths) > 1
		"desktop.git.console.queryOutput":                    true, // console_messages.go: n == 1 -> queryOutputOne
		"desktop.git.repo.several":                           true, // walksSeveral() -> len > 1
		"desktop.git.settings.autoFetchHours":                true, // git_auto_fetch_view.go: 3600 -> autoFetchHour
		"desktop.git.settings.autoFetchMinutes":              true, // git_auto_fetch_view.go: 60 -> autoFetchMinute
		"desktop.git.settings.autoFetchSeconds":              true, // Core git.autoFetchPlan keeps the interval at 60 seconds or more
		"desktop.gitRemotes.testReachable":                   true, // git_remotes_view.go: branches == 1 -> testReachableOne
		"desktop.gitReflog.truncated":                        true, // git_reflog_view.go: count is gitReflogLimit (500)
		"desktop.history.filesCount":                         true, // history_messages.go: count == 1 -> filesCountOne
		"desktop.memory.processCount":                        true, // line.processes > 1
		"desktop.nested.discoveryTruncated":                  true, // nested_repos_view.go: Core workspace.repositories uses DEFAULT_REPOSITORY_SCAN_MAX_DIRECTORIES (4096)
		"desktop.notifications.meta":                         true, // entry.count > 1
		"desktop.references.resultCount":                     true, // references_view.go: n == 1 -> resultCountOne
		"desktop.references.usageCount":                      true, // references_view.go: n == 1 -> usageCountOne
		"desktop.status.problems":                            true, // runtime_messages.go: count == 1 -> oneProblem
		"desktop.worktree.batchPrompt":                       true, // gitworktree_batch.go: b.count == 1 -> batchPromptOne
		"desktop.worktree.selectedCount":                     true, // gitworktree_view.go: drawWorktreeSummary is only called when len(s.indices) > 1
		"footer.changes":                                     true, // runtime_messages.go: count == 1 -> footer.change
		"git.log.filesCount":                                 true, // runtime_messages.go: count == 1 -> fileCountOne; difftab_view > 1
		"git.worktreesCount":                                 true, // worktree_messages.go: count == 1 -> git.worktreeCount

		// Library batch bar: the removal titles have a singular key for one selected item; the
		// copies tag is only shown for more than one copy, the versions tag for more than one version.
		"desktop.aiWindow.library.found.copies":                   true,
		"desktop.aiWindow.library.found.variants":                 true,
		"desktop.aiWindow.library.hooks.confirmRemoveManyTitle":   true,
		"desktop.aiWindow.library.servers.confirmRemoveManyTitle": true,
		"desktop.aiWindow.library.skills.confirmRemoveManyTitle":  true,

		// Server checks and processes: a singular key for one tool, one process ended and one
		// process started (servers_check.go, servers_check_view.go).
		"desktop.aiWindow.library.check.ok":              true,
		"desktop.aiWindow.library.check.row.tools":       true,
		"desktop.aiWindow.library.processes.ended":       true,
		"desktop.aiWindow.library.processes.endTextTree": true,

		// Subagents, commands and rules: a singular key for one selected item, one found item, one
		// tool and one path (library_batch.go, library_found_view.go, documents_view.go).
		"desktop.aiWindow.library.subagents.confirmRemoveManyTitle": true,
		"desktop.aiWindow.library.commands.confirmRemoveManyTitle":  true,
		"desktop.aiWindow.library.rules.confirmRemoveManyTitle":     true,
		"desktop.aiWindow.library.found.subagents":                  true,
		"desktop.aiWindow.library.found.commands":                   true,
		"desktop.aiWindow.library.found.rules":                      true,
		"desktop.aiWindow.library.subagents.toolsCount":             true,
		"desktop.aiWindow.library.rules.pathsCount":                 true,

		// Environment variables: a singular key for one selected variable and one found variable
		// (library_batch.go, library_found_view.go).
		"desktop.aiWindow.library.environment.confirmRemoveManyTitle": true,
		"desktop.aiWindow.library.found.environment":                  true,

		// Idle minutes: the choices start at 5 (settingswindow/agents_model.go, agentIdleChoices).
		"desktop.agents.settings.idleMinutes":        true,
		"desktop.agents.settings.idleMinutesDefault": true,
	}

	enUS := sharedCatalogs["en-US"]
	for _, key := range findMissingCatalogKeys(guardedOrMultiOnly, enUS) {
		t.Errorf("guardedOrMultiOnly contains %q, which does not exist in sharedCatalogs[\"en-US\"]", key)
	}

	parenthesizedPlural := regexp.MustCompile(`[A-Za-z]\(s\)`)

	for key, text := range enUS {
		if parenthesizedPlural.MatchString(text) {
			t.Errorf("%s contains (s) workaround %q; use count-neutral wording", key, text)
		}
		if guardedOrMultiOnly[key] {
			continue
		}
		for _, match := range findUnguardedParamPlurals(text) {
			t.Errorf("%s has unguarded plural %q in %q", key, match, text)
		}
	}
}

// findMissingCatalogKeys returns sorted keys in keys that do not exist in catalog.
func findMissingCatalogKeys(keys map[string]bool, catalog map[string]string) []string {
	var missing []string
	for key := range keys {
		if _, ok := catalog[key]; !ok {
			missing = append(missing, key)
		}
	}
	slices.Sort(missing)
	return missing
}

func TestFindMissingCatalogKeys(t *testing.T) {
	catalog := map[string]string{
		"desktop.existing": "2 items",
		"desktop.empty":    "",
	}
	keys := map[string]bool{
		"desktop.existing":      true,
		"desktop.empty":         true,
		"desktop.missing.zebra": true,
		"desktop.missing.alpha": true,
	}
	want := []string{"desktop.missing.alpha", "desktop.missing.zebra"}
	if got := findMissingCatalogKeys(keys, catalog); !slices.Equal(got, want) {
		t.Fatalf("findMissingCatalogKeys() = %q, want %q", got, want)
	}
	if got := findMissingCatalogKeys(map[string]bool{"desktop.existing": true}, catalog); len(got) != 0 {
		t.Fatalf("findMissingCatalogKeys(all present) = %q, want empty", got)
	}
}

var (
	paramPhrasePattern = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}((?:[ \t]+[a-zA-Z][a-zA-Z-]*){1,4})`)

	// Stop words that terminate a pre-modified noun phrase and never sit between a count and its
	// modified plural head noun.
	nounPhraseBoundaryWords = map[string]bool{
		// Prepositions & particles
		"in": true, "on": true, "at": true, "to": true, "of": true, "for": true,
		"from": true, "by": true, "with": true, "into": true, "onto": true,
		"upon": true, "over": true, "under": true, "through": true,
		"between": true, "within": true, "without": true, "about": true,
		"after": true, "before": true, "during": true, "until": true,
		"since": true, "against": true, "across": true, "around": true,
		// Determiners & pronouns
		"the": true, "a": true, "an": true, "this": true, "that": true,
		"these": true, "those": true, "its": true, "their": true, "your": true,
		"our": true, "my": true, "his": true, "her": true, "it": true,
		"they": true, "them": true, "we": true, "you": true,
		// Conjunctions
		"and": true, "or": true, "but": true, "nor": true, "if": true,
		"when": true, "while": true, "where": true, "as": true, "than": true,
		// Auxiliaries, negation, and clause-starting adverbs
		"not": true, "do": true, "does": true, "did": true, "be": true,
		"is": true, "are": true, "was": true, "were": true, "been": true,
		"being": true, "have": true, "has": true, "had": true, "will": true,
		"would": true, "can": true, "could": true, "cannot": true, "may": true,
		"might": true, "must": true, "shall": true, "should": true,
		"also": true, "already": true, "still": true, "only": true,
		"just": true, "now": true, "here": true, "there": true,
	}

	nonPluralSuffixWords = map[string]bool{
		"s": true, "ms": true, "is": true, "as": true, "was": true, "has": true,
		"does": true, "this": true, "its": true, "actions": true, "options": true,
		"requires": true, "wants": true, "installs": true, "listens": true,
		"shares": true, "conflicts": true, "holds": true, "starts": true, "tracks": true,
		"requests": true, // "{agent} requests permission": a verb after a name
		"needs":    true, // "{agent} needs your answer": a verb after a name
	}
)

func findUnguardedParamPlurals(text string) []string {
	var hits []string
	for _, match := range paramPhrasePattern.FindAllStringSubmatch(text, -1) {
		param := match[1]
		words := strings.Fields(match[2])
		for i, raw := range words {
			word := strings.ToLower(raw)
			if nounPhraseBoundaryWords[word] {
				break
			}
			if strings.HasSuffix(word, "s") {
				if !nonPluralSuffixWords[word] {
					hits = append(hits, "{"+param+"} "+strings.Join(words[:i+1], " "))
				}
				// A word ending in "s" either is the plural head noun or a unit/verb that ends the phrase.
				break
			}
		}
	}
	return hits
}

func TestUnguardedParamPluralDetector(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{text: "{count} files", want: []string{"{count} files"}},
		{text: "Search {count} open conversations…", want: []string{"{count} open conversations"}},
		{text: "Search {count} installed AI plugins…", want: []string{"{count} installed AI plugins"}},
		{text: "{count} installed plugins", want: []string{"{count} installed plugins"}},
		{text: "{count} read-only files", want: []string{"{count} read-only files"}},
		{text: "Showing first {shown} of {total} changed lines", want: []string{"{total} changed lines"}},
		{text: "Search 1 open conversation…", want: nil},
		{text: "View all {count} in Toolchains", want: nil},
		{text: "Branch name {name} already exists", want: nil},
		{text: "{agent} requests permission", want: nil},
		{text: "Install {engine} to enter its containers.", want: nil},
		{text: "{step} has invalid settings", want: nil},
		{text: "{count} ms", want: nil},
	} {
		got := findUnguardedParamPlurals(tc.text)
		if !slices.Equal(got, tc.want) {
			t.Errorf("findUnguardedParamPlurals(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestSingularBranchedCatalogHelpersKeepSingularForOne(t *testing.T) {
	en := For(English)
	if got := en.Status.Problems(1); got != "1 problem" {
		t.Fatalf("Status.Problems(1) = %q, want %q", got, "1 problem")
	}
	if got := en.Status.Problems(2); got != "2 problems" {
		t.Fatalf("Status.Problems(2) = %q, want %q", got, "2 problems")
	}
	if got := en.Console.QueryOutput(1); got != "Read output, 1 line" {
		t.Fatalf("Console.QueryOutput(1) = %q, want %q", got, "Read output, 1 line")
	}
	if got := en.Console.QueryOutput(2); got != "Read output, 2 lines" {
		t.Fatalf("Console.QueryOutput(2) = %q, want %q", got, "Read output, 2 lines")
	}
	if got := en.Worktrees.Count(1); got != "1 worktree" {
		t.Fatalf("Worktrees.Count(1) = %q, want %q", got, "1 worktree")
	}
	if got := en.Worktrees.Count(2); got != "2 worktrees" {
		t.Fatalf("Worktrees.Count(2) = %q, want %q", got, "2 worktrees")
	}
	// #2783: the Local History file count must not read "1 files".
	if got := en.History.FilesCount(1); got != "1 file" {
		t.Fatalf("History.FilesCount(1) = %q, want %q", got, "1 file")
	}
	if got := en.History.FilesCount(2); got != "2 files" {
		t.Fatalf("History.FilesCount(2) = %q, want %q", got, "2 files")
	}
	zh := For(Chinese)
	for count, want := range map[int]string{1: "1 个文件", 2: "2 个文件"} {
		if got := zh.History.FilesCount(count); got != want {
			t.Fatalf("Chinese History.FilesCount(%d) = %q, want %q", count, got, want)
		}
	}
	if got := en.History.SelectionLines("main.go", 5, 5); got != "main.go · Line 5" {
		t.Fatalf("English History.SelectionLines single = %q, want %q", got, "main.go · Line 5")
	}
	if got := en.History.SelectionLines("main.go", 3, 5); got != "main.go · Lines 3–5" {
		t.Fatalf("English History.SelectionLines range = %q, want %q", got, "main.go · Lines 3–5")
	}
	if got := zh.History.SelectionLines("main.go", 5, 5); got != "main.go · 第 5 行" {
		t.Fatalf("Chinese History.SelectionLines single = %q, want %q", got, "main.go · 第 5 行")
	}
	if got := zh.History.SelectionLines("main.go", 3, 5); got != "main.go · 第 3–5 行" {
		t.Fatalf("Chinese History.SelectionLines range = %q, want %q", got, "main.go · 第 3–5 行")
	}
	for count, want := range map[string]string{"1": "结果提交数：1", "2": "结果提交数：2"} {
		if got := SharedFormat(Chinese, "desktop.rebase.outputCommits", map[string]string{"count": count}); got != want {
			t.Fatalf("Chinese desktop.rebase.outputCommits(%s) = %q, want %q", count, got, want)
		}
	}
}
