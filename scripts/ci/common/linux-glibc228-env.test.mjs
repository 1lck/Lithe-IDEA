import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, realpath, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { runProcess } from "../../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs";

const ENV_SCRIPT = fileURLToPath(new URL("./linux-glibc228-env.sh", import.meta.url));

async function createMockDockerEnv(root, { inspectCode = 0, reportedGlibc = "glibc 2.28" } = {}) {
  const binDir = path.join(root, "mock-bin");
  const goRoot = path.join(root, "toolchain/go");
  const goCache = path.join(root, "caches/gocache");
  const goModCache = path.join(root, "caches/gomodcache");
  const cargoBin = path.join(root, "home/.cargo/bin");
  const rustupHome = path.join(root, "home/.rustup");
  const sysroot = path.join(root, "toolchain/rust-sysroot");
  const remoteStage = path.join(root, "remote-stage");
  const homeDir = path.join(root, "home");

  for (const dir of [binDir, path.join(goRoot, "bin"), goCache, goModCache, cargoBin, rustupHome, sysroot, remoteStage, homeDir]) {
    await mkdir(dir, { recursive: true });
  }

  const dockerLog = path.join(root, "docker-calls.jsonl");
  await writeFile(path.join(binDir, "docker"), `#!${process.execPath}
const fs = require('node:fs');
const args = process.argv.slice(2);
const sub = args[0];
const entry = { sub, args, stdin: sub === 'build' ? fs.readFileSync(0, 'utf8') : null };
fs.appendFileSync(process.env.MOCK_DOCKER_LOG, JSON.stringify(entry) + '\\n');
if (sub === 'image' && args[1] === 'inspect') {
  process.exit(Number(process.env.MOCK_INSPECT_CODE || '0'));
}
if (sub === 'run' && args.includes('getconf') && args.includes('GNU_LIBC_VERSION')) {
  process.stdout.write(process.env.MOCK_GLIBC + '\\n');
}
`, { mode: 0o755 });

  await writeFile(path.join(goRoot, "bin/go"), `#!/usr/bin/env bash
if [[ "$1" == env && "$2" == GOROOT ]]; then printf '%s\\n' "${goRoot}"
elif [[ "$1" == env && "$2" == GOCACHE ]]; then printf '%s\\n' "${goCache}"
elif [[ "$1" == env && "$2" == GOMODCACHE ]]; then printf '%s\\n' "${goModCache}"
else exit 0
fi
`, { mode: 0o755 });

  await writeFile(path.join(cargoBin, "cargo"), "#!/usr/bin/env bash\nexit 0\n", { mode: 0o755 });
  await writeFile(path.join(cargoBin, "rustc"), `#!/usr/bin/env bash
if [[ "$1" == --print && "$2" == sysroot ]]; then printf '%s\\n' "${sysroot}"; fi
`, { mode: 0o755 });

  const env = {
    ...process.env,
    HOME: homeDir,
    PATH: `${binDir}${path.delimiter}${path.join(goRoot, "bin")}${path.delimiter}${cargoBin}${path.delimiter}/usr/bin${path.delimiter}/bin`,
    CARGO_HOME: path.join(root, "home/.cargo"),
    RUSTUP_HOME: rustupHome,
    GOROOT: goRoot,
    GOCACHE: goCache,
    GOMODCACHE: goModCache,
    GOARCH: "amd64",
    CARGO_INCREMENTAL: "0",
    LITHE_REMOTE_SERVER_STAGE: remoteStage,
    LITHE_TEST_FORWARDED: "yes",
    MOCK_DOCKER_LOG: dockerLog,
    MOCK_INSPECT_CODE: String(inspectCode),
    MOCK_GLIBC: reportedGlibc,
  };
  return { env, dockerLog, goRoot, goCache, goModCache, cargoBin, sysroot, remoteStage, homeDir };
}

test("glibc subcommand prints 2.28", { timeout: 15000 }, async () => {
  const result = await runProcess({
    command: "bash",
    args: [ENV_SCRIPT, "glibc"],
    timeoutMs: 10000,
    maxCapturedBytes: 16384,
  });
  assert.equal(result.timedOut, false);
  assert.equal(result.code, 0, result.stderr);
  assert.equal(result.stdout.trim(), "2.28");
});

test("prepare builds almalinux:8.10 container and verifies glibc 2.28", { timeout: 15000 }, async () => {
  const root = await mkdtemp(path.join(os.tmpdir(), "lithe-glibc228-prepare-"));
  try {
    const { env, dockerLog } = await createMockDockerEnv(root, { reportedGlibc: "glibc 2.28" });
    const pass = await runProcess({
      command: "bash",
      args: [ENV_SCRIPT, "prepare"],
      cwd: root,
      env,
      timeoutMs: 10000,
      maxCapturedBytes: 65536,
    });
    assert.equal(pass.timedOut, false);
    assert.equal(pass.code, 0, pass.stderr);

    const calls = (await readFile(dockerLog, "utf8")).trim().split("\n").map((line) => JSON.parse(line));
    const buildCall = calls.find((c) => c.sub === "build");
    assert.ok(buildCall, "expected docker build call");
    assert.match(buildCall.stdin, /FROM almalinux:8\.10/);
    assert.match(buildCall.stdin, /nodejs:22/);
    assert.match(buildCall.stdin, /gcc binutils git-core/);

    const failEnv = { ...env, MOCK_GLIBC: "glibc 2.35" };
    const fail = await runProcess({
      command: "bash",
      args: [ENV_SCRIPT, "prepare"],
      cwd: root,
      env: failEnv,
      timeoutMs: 10000,
      maxCapturedBytes: 65536,
    });
    assert.equal(fail.timedOut, false);
    assert.notEqual(fail.code, 0);
    assert.match(fail.stderr, /Expected glibc 2\.28.*got glibc 2\.35/);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test("exec mounts caches, excludes /usr/bin from prepended PATH, and forwards LITHE_* env", { timeout: 15000 }, async () => {
  const rawRoot = await mkdtemp(path.join(os.tmpdir(), "lithe-glibc228-exec-"));
  const rawExternal = await mkdtemp(path.join(os.tmpdir(), "lithe-glibc228-ext-"));
  const root = await realpath(rawRoot);
  const external = await realpath(rawExternal);
  try {
    const { env, dockerLog, goRoot, goCache, cargoBin, sysroot, homeDir } = await createMockDockerEnv(root, { inspectCode: 0 });
    const remoteStage = path.join(external, "remote-stage");
    const outDir = path.join(external, "custom-out");
    await mkdir(remoteStage, { recursive: true });
    const execEnv = { ...env, LITHE_REMOTE_SERVER_STAGE: remoteStage };
    const result = await runProcess({
      command: "bash",
      args: [ENV_SCRIPT, "exec", "bash", "-c", "true", "--out", outDir],
      cwd: path.join(root, "home"),
      env: execEnv,
      timeoutMs: 10000,
      maxCapturedBytes: 65536,
    });
    assert.equal(result.timedOut, false);
    assert.equal(result.code, 0, result.stderr);

    const calls = (await readFile(dockerLog, "utf8")).trim().split("\n").map((line) => JSON.parse(line));
    const runCall = calls.find((c) => c.sub === "run");
    assert.ok(runCall, "expected docker run call");
    const joined = runCall.args.join(" ");
    assert.match(joined, /--rm --init --user/);
    assert.ok(runCall.args.includes(`${homeDir}:${homeDir}`), "expected HOME mount");
    assert.ok(runCall.args.includes(`${goRoot}:${goRoot}:ro`), "expected GOROOT :ro mount");
    assert.ok(runCall.args.includes(`${goCache}:${goCache}`), "expected GOCACHE mount");
    assert.ok(runCall.args.includes(`${sysroot}:${sysroot}:ro`), "expected rust sysroot :ro mount");
    assert.ok(runCall.args.includes(`${remoteStage}:${remoteStage}:ro`), "expected remote stage :ro mount");
    assert.ok(runCall.args.includes(`${outDir}:${outDir}`), "expected --out rw mount");

    const pathArg = runCall.args.find((a) => a.startsWith("PATH="));
    assert.ok(pathArg, "expected PATH env");
    const [prefix] = pathArg.slice("PATH=".length).split("/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin");
    assert.ok(prefix.includes(path.join(goRoot, "bin")), "expected GOROOT/bin in PATH prefix");
    assert.ok(prefix.includes(cargoBin), "expected cargo bin in PATH prefix");
    assert.equal(prefix.split(":").includes("/usr/bin"), false, "host /usr/bin must not be prepended");

    assert.ok(runCall.args.includes("LITHE_TEST_FORWARDED"), "expected LITHE_* env forwarding");
    assert.ok(runCall.args.includes("GOARCH"), "expected GOARCH env forwarding");
    assert.ok(runCall.args.includes("CARGO_INCREMENTAL"), "expected CARGO_INCREMENTAL env forwarding");

    const missingCmd = await runProcess({
      command: "bash",
      args: [ENV_SCRIPT, "exec"],
      cwd: root,
      env: execEnv,
      timeoutMs: 10000,
      maxCapturedBytes: 16384,
    });
    assert.notEqual(missingCmd.code, 0);
  } finally {
    await rm(rawRoot, { recursive: true, force: true });
    await rm(rawExternal, { recursive: true, force: true });
  }
});
