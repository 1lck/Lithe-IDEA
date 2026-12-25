#!/bin/zsh
set -euo pipefail

ROOT_DIR="${0:A:h:h:h:h}"
cd "$ROOT_DIR"

# The unified client shares its production sources across macOS and Windows.
# Mutable data uses a platform user-data/cache directory. The installed package
# (app bundle or installation folder) is located in one place only:
# desktop/internal/installedpackage, which documents its read-only ownership;
# fixed resources such as the bundled fonts are compiled into the executable, so
# nothing reads the bundle for them. Fail closed if any other file derives a path
# from the executable or the bundle, or if that package ever writes to the file
# system.
if [[ ! -d desktop/internal || ! -d desktop/cmd ]]; then
    print -u2 -- "Desktop production sources are missing; cannot verify runtime resource paths."
    exit 1
fi
installed_package_dir=desktop/internal/installedpackage
if [[ ! -d "$installed_package_dir" ]]; then
    print -u2 -- "Missing $installed_package_dir; cannot verify where the installed package is located."
    exit 1
fi
desktop_path_pattern='os[.]Executable\(|os[.]Args\[0\]|GetModuleFileName|Contents/Resources|Bundle[.]main|resource_dir\('
desktop_violations=$(
    { find desktop/internal desktop/cmd -type f -name '*.go' ! -name '*_test.go' \
        ! -path "$installed_package_dir/*" -print0 \
        | xargs -0 /usr/bin/grep -En -- "$desktop_path_pattern"; } 2>&1 || true
)
if [[ -n "$desktop_violations" ]]; then
    print -u2 -- "Desktop runtime must locate its installed package only through $installed_package_dir:"
    print -u2 -- "$desktop_violations"
    exit 1
fi
installed_package_write_pattern='os[.](WriteFile|Create|CreateTemp|OpenFile|Mkdir|MkdirAll|MkdirTemp|Rename|Remove|RemoveAll|Chmod|Chown|Chtimes|Symlink|Link|Truncate)\(|ioutil[.]|os/exec|syscall[.]|golang[.]org/x/sys'
installed_package_writes=$(
    { find "$installed_package_dir" -type f -name '*.go' ! -name '*_test.go' -print0 \
        | xargs -0 /usr/bin/grep -En -- "$installed_package_write_pattern"; } 2>&1 || true
)
if [[ -n "$installed_package_writes" ]]; then
    print -u2 -- "$installed_package_dir must stay read-only:"
    print -u2 -- "$installed_package_writes"
    exit 1
fi

# The static checks above cannot see where a workflow's writes land. Each
# workflow below writes local files while the client runs from its installed
# package, so it keeps a test that runs it from a copy of the client in a new
# installed package and fails unless every entry there keeps its kind,
# permission bits, size and SHA-256 (desktop/internal/installedpackagetest). Go
# tests run on the macOS, Windows and Linux CI, so each platform's production
# resolution of the package is covered.
# - Remote connection and upload (#2231): a connection installs the server
#   builds below the user's cache directory (remoteserver.Resolve), from where
#   Core reads and uploads them; opening a remote folder creates the placeholder
#   anchor there (remoteplaceholder.Ensure). Core's SSH identity evidence now
#   writes a private platform-temporary log; that additional production path
#   still needs installed-package workflow coverage. The tests listed below
#   do not establish coverage of that new path.
# - Embedded programs installed at run time: the IDE API helper (idehelp) and
#   the Windows ConPTY (localshell/conpty).
# - Plugin packages: extracting, installing and removing one (pluginpkg).
# - Agent library (#2512): the AI management window saves servers, hooks and
#   instructions and imports skills into the agent-library directory beside the
#   preferences (workbench agentLibraryConfig), which Core owns and creates on
#   the first save.
# - Agent usage data (#2654): the usage settings (usage-settings.json) and the
#   rate-limit history (rate-limit-history.json) Core keeps in the agent-usage
#   directory beside the preferences (workbench agentDataDirectory), and the
#   session record cache under the cache directory (agentRecordsConfig).
# - Patch exchange: native export/import writes the user's selected patch file
#   through documentio, without creating state or resources in the installed package.
# - VCS ChangeLists (#3068): per-working-copy plugin VCS ChangeLists persist
#   under the user store (vcs-changelists-*.json), outside the installed package.
# Fail closed if a listed test is missing or stops running through the copy.
# - Desktop themes: explicit create, override and delete publish only in
#   native preferences. No packaged theme or signed plugin resource is mutable.
# - Language server workspace state retention (#2651): per-workspace state
#   directories are touched, pruned, and reset inside plugin storage only,
#   never inside the installed plugin package or application bundle.
installed_package_workflows=(
    desktop/internal/nativeplugin/nativeplugin_test.go:TestSnapshotsLeaveInstalledPackageUnchanged
    desktop/internal/appearance/theme_test.go:TestThemeWritesLeaveInstalledPackageUnchanged
    desktop/internal/workbench/remote_devcontainer_form_test.go:TestRemoteDevcontainerConfigurationLeavesInstalledPackageUnchanged
    desktop/internal/remoteserver/remoteserver_test.go:TestResolveLeavesTheInstalledPackageUnchanged
    desktop/internal/remoteplaceholder/remoteplaceholder_test.go:TestEnsureLeavesTheInstalledPackageUnchanged
    desktop/internal/idehelp/idehelp_test.go:TestInstallLeavesTheInstalledPackageUnchanged
    desktop/internal/localshell/conpty/conpty_test.go:TestInstallLeavesTheInstalledPackageUnchanged
    desktop/internal/pluginpkg/install_test.go:TestInstallLeavesTheInstalledPackageUnchanged
    desktop/internal/marketplace/delta_test.go:TestMarketplaceDeltaLeavesInstalledPackageUnchanged
    desktop/internal/marketplace/icon_cache_test.go:TestIconCacheLeavesInstalledPackageUnchanged
    desktop/internal/plugininstall/pending_test.go:TestStageUpdateLeavesInstalledPackageUnchanged
    desktop/internal/pluginservice/package_lifecycle_test.go:TestUninstallWaitsForPackagePublicationInAnotherProcess
    desktop/internal/pluginservice/bundled_test.go:TestBundledPluginsLeaveInstalledPackageUnchanged
    desktop/internal/pluginservice/state_retention_test.go:TestLanguageServerStateRetentionLeavesInstalledPackageUnchanged
    desktop/internal/workbench/editor_preferences_publication_test.go:TestEditorPreferencesLeavesInstalledPackageUnchanged
    desktop/internal/workbench/file_type_mappings_test.go:TestFileTypeMappingsStayOutsideInstalledPackage
    desktop/internal/workbench/welcome_recent_test.go:TestRecentProjectsLeaveInstalledPackageUnchanged
    desktop/internal/workbench/workspace_session_test.go:TestWorkspaceSessionLeavesInstalledPackageUnchanged
    desktop/internal/workbench/layout_memory_installed_package_test.go:TestLayoutMemoryLeavesInstalledPackageUnchanged
    desktop/internal/workbench/ai_window_test.go:TestAgentLibraryLeavesInstalledPackageUnchanged
    desktop/internal/workbench/ai_window_test.go:TestAgentUsageDataLeavesInstalledPackageUnchanged
    desktop/internal/agents/prices_test.go:TestPricesCacheLeavesInstalledPackageUnchanged
    desktop/internal/aiwindow/usage_snapshot_test.go:TestUsageSnapshotLeavesInstalledPackageUnchanged
    desktop/internal/workbench/agent_catalog_test.go:TestAgentArchiveLeavesInstalledPackageUnchanged
    desktop/internal/workbench/git_patch_test.go:TestGitPatchNativePickersPreserveBytesAndFilters
    desktop/internal/workbench/settings_consumer_preferences_test.go:TestConsumerToolPreferencesWriteLeavesInstalledPackageUnchanged
    desktop/internal/buildconfig/store_test.go:TestBuildNativeConfigurationLeavesInstalledPackageUnchanged
    desktop/internal/workbench/vcs_changelists_test.go:TestVcsChangeListsLeaveInstalledPackageUnchanged
)
for workflow in $installed_package_workflows; do
    workflow_file=${workflow%%:*}
    workflow_test=${workflow#*:}
    if [[ ! -f "$workflow_file" ]] || ! /usr/bin/awk -v name="$workflow_test" '
        index($0, "func " name "(") == 1 { inside = 1; next }
        inside && /^}/ { exit }
        inside && index($0, "installedpackagetest.Run(t)") { found = 1; exit }
        END { exit !found }' "$workflow_file"; then
        print -u2 -- "$workflow_file must keep $workflow_test, which runs the workflow through installedpackagetest.Run(t)."
        exit 1
    fi
done

print -- "Runtime bundle immutability checks passed (shared desktop sources for macOS and Windows; ${#installed_package_workflows} workflows keep their installed-package tests)."
