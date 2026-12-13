import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { cpSync, mkdtempSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { resolve } from "node:path";
import test from "node:test";

// The workflows the script requires to keep an installed-package test.
const installedPackageWorkflows = [
  ["desktop/internal/workbench/layout_memory_installed_package_test.go", "TestLayoutMemoryLeavesInstalledPackageUnchanged"],
  ["desktop/internal/workbench/remote_devcontainer_form_test.go", "TestRemoteDevcontainerConfigurationLeavesInstalledPackageUnchanged"],
  ["desktop/internal/remoteserver/remoteserver_test.go", "TestResolveLeavesTheInstalledPackageUnchanged"],
  ["desktop/internal/remoteplaceholder/remoteplaceholder_test.go", "TestEnsureLeavesTheInstalledPackageUnchanged"],
  ["desktop/internal/idehelp/idehelp_test.go", "TestInstallLeavesTheInstalledPackageUnchanged"],
  ["desktop/internal/localshell/conpty/conpty_test.go", "TestInstallLeavesTheInstalledPackageUnchanged"],
  ["desktop/internal/pluginpkg/install_test.go", "TestInstallLeavesTheInstalledPackageUnchanged"],
  ["desktop/internal/marketplace/delta_test.go", "TestMarketplaceDeltaLeavesInstalledPackageUnchanged"],
  ["desktop/internal/marketplace/icon_cache_test.go", "TestIconCacheLeavesInstalledPackageUnchanged"],
  ["desktop/internal/plugininstall/pending_test.go", "TestStageUpdateLeavesInstalledPackageUnchanged"],
  ["desktop/internal/pluginservice/package_lifecycle_test.go", "TestUninstallWaitsForPackagePublicationInAnotherProcess"],
  ["desktop/internal/workbench/editor_preferences_publication_test.go", "TestEditorPreferencesLeavesInstalledPackageUnchanged"],
  ["desktop/internal/workbench/file_type_mappings_test.go", "TestFileTypeMappingsStayOutsideInstalledPackage"],
  ["desktop/internal/workbench/welcome_recent_test.go", "TestRecentProjectsLeaveInstalledPackageUnchanged"],
  ["desktop/internal/workbench/workspace_session_test.go", "TestWorkspaceSessionLeavesInstalledPackageUnchanged"],
  [
    "desktop/internal/workbench/ai_window_test.go",
    "TestAgentLibraryLeavesInstalledPackageUnchanged",
    "TestAgentUsageDataLeavesInstalledPackageUnchanged",
  ],
  ["desktop/internal/workbench/agents_history_actions_test.go", "TestAgentArchiveLeavesInstalledPackageUnchanged"],
  ["desktop/internal/workbench/git_patch_test.go", "TestGitPatchNativePickersPreserveBytesAndFilters"],
];

function workflowFile(names, body = "\tif !installedpackagetest.Run(t) {\n\t\treturn\n\t}\n") {
  const functions = names.map((name) => `func ${name}(t *testing.T) {\n${body}}\n`);
  return `package sample\n\n${functions.join("\n")}`;
}

function fixture(t) {
  const root = mkdtempSync(resolve(tmpdir(), "lithe-bundle-check-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const script = "scripts/desktop/verify/verify-runtime-bundle-immutability.sh";
  mkdirSync(resolve(root, "scripts/desktop/verify"), { recursive: true });
  cpSync(resolve(import.meta.dirname, "verify-runtime-bundle-immutability.sh"), resolve(root, script));
  for (const dir of ["desktop/internal", "desktop/cmd"]) mkdirSync(resolve(root, dir), { recursive: true });
  writeFileSync(resolve(root, "desktop/cmd/main.go"), "package main\n");
  mkdirSync(resolve(root, "desktop/internal/installedpackage"), { recursive: true });
  writeFileSync(
    resolve(root, "desktop/internal/installedpackage/installedpackage.go"),
    "package installedpackage\nfunc Executable() (string, error) { return os.Executable() }\n",
  );
  const write = (name, content) => {
    const file = resolve(root, name);
    mkdirSync(resolve(file, ".."), { recursive: true });
    writeFileSync(file, content);
  };
  for (const [file, ...names] of installedPackageWorkflows) write(file, workflowFile(names));
  const run = () => spawnSync("zsh", [script], { cwd: root, encoding: "utf8", timeout: 5000 });
  return { root, write, run };
}

test("checks both desktop platforms and fails closed on executable-derived paths", { timeout: 15000 }, (t) => {
  const f = fixture(t);
  const initial = f.run();
  assert.equal(initial.status, 0, initial.stderr);
  f.write("desktop/internal/resource_windows.go", "package sample\nvar path = os.Executable()\n");
  const result = f.run();
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /Desktop runtime must locate its installed package only through/);
});

test("keeps the installed package locator read-only and required", { timeout: 15000 }, (t) => {
  const f = fixture(t);
  f.write("desktop/internal/installedpackage/write.go", "package installedpackage\nvar _ = os.WriteFile(\"x\", nil, 0)\n");
  const result = f.run();
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /must stay read-only/);
  rmSync(resolve(f.root, "desktop/internal/installedpackage"), { recursive: true });
  assert.notEqual(f.run().status, 0);
});

test("ignores test-only executable lookups but rejects missing desktop sources", { timeout: 15000 }, (t) => {
  const f = fixture(t);
  f.write("desktop/internal/resource_test.go", "package sample\nvar path = os.Executable()\n");
  assert.equal(f.run().status, 0);
  rmSync(resolve(f.root, "desktop/cmd"), { recursive: true });
  assert.notEqual(f.run().status, 0);
});

test("requires each listed workflow to keep its installed-package test", { timeout: 15000 }, (t) => {
  const f = fixture(t);
  const [file, name] = installedPackageWorkflows[0];
  // The call sits in another function, so the listed test no longer runs through the copy.
  f.write(file, `${workflowFile([name], "")}\nfunc other(t *testing.T) { installedpackagetest.Run(t) }\n`);
  let result = f.run();
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, new RegExp(`must keep ${name}`));
  f.write(file, workflowFile([`${name}Renamed`]));
  assert.notEqual(f.run().status, 0);
  rmSync(resolve(f.root, file));
  result = f.run();
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, new RegExp(`must keep ${name}`));
  f.write(file, workflowFile([name]));
  assert.equal(f.run().status, 0);
});

test("reports the missing workflow when two tests share a file", { timeout: 15000 }, (t) => {
  const f = fixture(t);
  const [file, ...names] = installedPackageWorkflows.find(([path]) => path === "desktop/internal/workbench/ai_window_test.go");
  for (const missing of names) {
    f.write(file, workflowFile(names.filter((name) => name !== missing)));
    const result = f.run();
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, new RegExp(`must keep ${missing}`));
  }
});
