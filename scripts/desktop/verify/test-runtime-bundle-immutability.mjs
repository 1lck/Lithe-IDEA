import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { resolve } from "node:path";
import test from "node:test";

const verifyScriptPath = resolve(import.meta.dirname, "verify-runtime-bundle-immutability.sh");

// Derive the workflow list directly from verify-runtime-bundle-immutability.sh so
// adding or renaming an installed-package test never drifts from its test fixture.
function parseInstalledPackageWorkflows(scriptSource) {
  const matches = [...scriptSource.matchAll(/^installed_package_workflows=\([ \t]*\r?\n([\s\S]*?)(?:^|\r?\n)[ \t]*\)[ \t]*$/gm)];
  assert.equal(matches.length, 1, "expected exactly one installed_package_workflows block in verify-runtime-bundle-immutability.sh");
  const entries = matches[0][1].trim().split(/\s+/).filter(Boolean);
  assert.ok(entries.length > 0, "installed_package_workflows must not be empty");
  const seen = new Set();
  const byFile = new Map();
  for (const entry of entries) {
    const match = /^((?:desktop|module)\/[A-Za-z0-9_./-]+_test\.go):(Test[A-Za-z0-9_]+)$/.exec(entry);
    assert.ok(match, `unexpected installed_package_workflows entry: ${entry}`);
    assert.ok(!seen.has(entry), `duplicate installed_package_workflows entry: ${entry}`);
    seen.add(entry);
    const [, file, name] = match;
    if (!byFile.has(file)) byFile.set(file, []);
    byFile.get(file).push(name);
  }
  return Array.from(byFile.entries(), ([file, names]) => [file, ...names]);
}

const verifyScript = readFileSync(verifyScriptPath, "utf8");

function workflowFile(names, body = "\tif !installedpackagetest.Run(t) {\n\t\treturn\n\t}\n") {
  const functions = names.map((name) => `func ${name}(t *testing.T) {\n${body}}\n`);
  return `package sample\n\n${functions.join("\n")}`;
}

function fixture(t, source = verifyScript) {
  const root = mkdtempSync(resolve(tmpdir(), "lithe-bundle-check-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const script = "scripts/desktop/verify/verify-runtime-bundle-immutability.sh";
  mkdirSync(resolve(root, "scripts/desktop/verify"), { recursive: true });
  writeFileSync(resolve(root, script), source);
  const workflows = parseInstalledPackageWorkflows(source);
  for (const dir of ["desktop/internal", "desktop/cmd", "module/agent-manager/internal"]) mkdirSync(resolve(root, dir), { recursive: true });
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
  for (const [file, ...names] of workflows) write(file, workflowFile(names));
  const run = () => {
    const result = spawnSync("zsh", [script], { cwd: root, encoding: "utf8", timeout: 5000 });
    assert.ifError(result.error);
    assert.equal(result.signal, null, result.stderr);
    return result;
  };
  return { root, write, run, workflows };
}

// Keep checking every real entry, even when the current list happens to have
// only one layout. Declare both layouts in the disposable copy of the script.
function workflowFixture(t) {
  return fixture(t, verifyScript.replace(/^installed_package_workflows=\([ \t]*$/m, [
    "installed_package_workflows=(",
    "    desktop/internal/fixture/single_test.go:TestSingle",
    "    desktop/internal/fixture/shared_test.go:TestFirst",
    "    desktop/internal/fixture/shared_test.go:TestSecond",
  ].join("\n")));
}

test("checks both desktop platforms and fails closed on executable-derived paths", { timeout: 15000 }, (t) => {
  for (const file of ["desktop/internal/resource_windows.go", "module/agent-manager/internal/resource.go"]) {
    const f = fixture(t);
    const initial = f.run();
    assert.equal(initial.status, 0, initial.stderr);
    f.write(file, "package sample\nvar path = os.Executable()\n");
    const result = f.run();
    assert.notEqual(result.status, 0, file);
    assert.match(result.stderr, /Desktop runtime must locate its installed package only through/);
  }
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

test("requires each listed workflow to keep its installed-package test", { timeout: 30000 }, (t) => {
  const f = workflowFixture(t);
  const singleWorkflows = f.workflows.filter(([, ...names]) => names.length === 1);
  assert.ok(singleWorkflows.length > 0, "expected at least one single-test workflow");
  const [file, name] = singleWorkflows[0];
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

  for (const [otherFile, otherName] of singleWorkflows.slice(1)) {
    f.write(otherFile, workflowFile([`${otherName}Renamed`]));
    const otherResult = f.run();
    assert.notEqual(otherResult.status, 0);
    assert.match(otherResult.stderr, new RegExp(`must keep ${otherName}`));
    f.write(otherFile, workflowFile([otherName]));
  }
  assert.equal(f.run().status, 0);
});

test("reports the missing workflow when two tests share a file", { timeout: 15000 }, (t) => {
  const f = workflowFixture(t);
  const multiWorkflows = f.workflows.filter(([, ...names]) => names.length > 1);
  assert.ok(multiWorkflows.length > 0, "expected at least one file with multiple workflow tests");
  for (const [file, ...names] of multiWorkflows) {
    for (const missing of names) {
      f.write(file, workflowFile(names.filter((name) => name !== missing)));
      const result = f.run();
      assert.notEqual(result.status, 0);
      assert.match(result.stderr, new RegExp(`must keep ${missing}`));
    }
    f.write(file, workflowFile(names));
  }
  assert.equal(f.run().status, 0);
});

test("parses installed_package_workflows and rejects malformed declarations", { timeout: 5000 }, () => {
  const grouped = parseInstalledPackageWorkflows([
    "# comment",
    "installed_package_workflows=(",
    "    desktop/internal/a_test.go:TestAlpha",
    "    desktop/internal/b_test.go:TestBetaOne",
    "    desktop/internal/b_test.go:TestBetaTwo",
    ")",
    "",
  ].join("\n"));
  assert.deepEqual(grouped, [
    ["desktop/internal/a_test.go", "TestAlpha"],
    ["desktop/internal/b_test.go", "TestBetaOne", "TestBetaTwo"],
  ]);

  assert.throws(
    () => parseInstalledPackageWorkflows("echo ok\n"),
    /expected exactly one installed_package_workflows block/,
  );
  assert.throws(
    () => parseInstalledPackageWorkflows("installed_package_workflows=(\n)\n"),
    /installed_package_workflows must not be empty/,
  );
  assert.throws(
    () => parseInstalledPackageWorkflows("installed_package_workflows=(\n  desktop/internal/a_test.go\n)\n"),
    /unexpected installed_package_workflows entry/,
  );
  assert.throws(
    () => parseInstalledPackageWorkflows("installed_package_workflows=(\n  # desktop/internal/a_test.go:TestAlpha\n)\n"),
    /unexpected installed_package_workflows entry/,
  );
  assert.throws(
    () => parseInstalledPackageWorkflows("installed_package_workflows=(\n  desktop/internal/a_test.go:TestAlpha\n  desktop/internal/a_test.go:TestAlpha\n)\n"),
    /duplicate installed_package_workflows entry/,
  );
});
