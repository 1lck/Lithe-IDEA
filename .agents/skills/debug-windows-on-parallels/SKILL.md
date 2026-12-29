---
name: debug-windows-on-parallels
description: Build, test, run, and diagnose the Viva Windows desktop client from macOS through a local Parallels Windows VM. Use for Windows native verification, guest toolchain and log diagnosis, or transferring validation inputs to the VM; not for host-only source inspection.
---

# Validate Windows in the local Parallels VM

Apply `develop-lithe` first. Local Windows builds, debugging, tests and native
interaction checks run in the local Parallels VM; GitHub Actions Windows checks
remain part of CI.

The product is Viva desktop Go/cgo linked to Rust Core. Host-only edits and
static checks do not require starting the VM.

## Discover the guest and build architecture

Before starting or resuming a guest, record its name and initial state:

```bash
prlctl list -a
```

Use `prlctl exec` for guest commands. Run builds, tests, Git operations and log
queries as the interactive user with `--current-user`; the default SYSTEM
context has different PATH, ownership and user data directories.

```bash
prlctl exec "<vm-name>" --current-user powershell.exe -NoProfile -Command 'whoami; Get-Command go,rustc,node,git; go env GOHOSTOS GOHOSTARCH GOOS GOARCH; rustc -vV'
```

- Record the guest OS/architecture, Go executable architecture, output target,
  toolchain and source revision. Discover paths; do not assume a username or VM
  name from a previous session.
- `scripts/desktop/desktop-go.sh` currently maps Windows `amd64` to
  `x86_64-pc-windows-gnu` and rejects Windows `arm64`. An ARM64 Windows guest on
  Apple Silicon must build and run the supported x64 client through Windows
  emulation; do not select ARM64/MSVC merely because the guest is ARM64.
- Verify x64 MinGW-w64 GCC with `gcc -dumpmachine`, the GNU Rust target, Go,
  Node.js and Git for Windows. Installer checks also need NSIS. Current build
  setup is documented by `.github/actions/setup-desktop-windows-build-tools/action.yml`
  and `.github/workflows/desktop-ci.yml`; inspect them before changing tools.
- An emulated x64 run verifies that configuration, not native AMD64 performance
  or native Windows ARM64 support. State the limit in the validation report.
- Use SYSTEM only for inspection that actually requires machine context. Do not
  globally relax Git ownership checks or change execution policy to conceal a
  wrong user context. Use `prlctl exec` rather than ad-hoc SSH/WinRM transports.

The desktop target mapping above does not constrain plugin backends. For a
plugin task, reuse the guest transport and lifecycle rules, and use the plugin
repository's own toolchain, targets and tests.

## Transfer a source snapshot and use guest-local build storage

Use an existing Parallels shared folder, commonly `\\psf\Home`, to transfer a
bounded source snapshot or archive into a guest-owned local checkout. Confirm
that the interactive user can read the actual source path. A visible share
does not guarantee access to hidden worktree directories. If necessary, stage
only the required files in a task-owned shared folder. Check that the guest
received the same bytes and remove both temporary copies after verification.

- Keep the source revision and any uncommitted task changes identifiable.
  Preserve guest work; do not overwrite an unrelated checkout or running app.
- Run builds and tests on the guest's local filesystem. Keep Windows caches and
  mutable Core build state separate from macOS and other worktrees; follow the
  repository resource-reuse rules where applicable.
- Never transfer files as repeated base64 chunks through guest shell calls.
  If shared transfer is unavailable, report the missing route and use another
  existing supported transfer method rather than spawning an unbounded loop.

## Use the current desktop build and timing entries

In the guest checkout, establish the interactive user's toolchain PATH and use
Git for Windows Bash, not a WSL `bash.exe`. Set `GOARCH=amd64` and select the
verified x64 MinGW compiler for cgo. From the repository root:

```powershell
$ErrorActionPreference = 'Stop'
$env:GOARCH = 'amd64'
$env:CC = 'gcc'
& '<Git for Windows>\bin\bash.exe' ./scripts/desktop/desktop-go.sh build -o ../.artifacts/desktop/bin/lithe.exe ./cmd/lithe
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
& ./.agents/skills/write-stable-tests/scripts/test-stability-windows.ps1 -Scope DesktopGo -GoPackages ./internal/core -GoTestPattern '<focused-test>'
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Check each native command's exit code immediately. A subsequent command
can replace it even when PowerShell stops on its own errors. For changes
limited to the timing wrappers, run the [script tests](../write-stable-tests/SKILL.md)
with a bounded timeout in the guest. Record skipped cases and the Node and
PowerShell versions. This verifies the wrappers only.

Use `scripts/desktop/package-desktop.sh --arch amd64` through the same Git Bash
when the task needs a packaged client; read its current options before running.
Run affected Rust tests inside the linked external Core checkout under that
repository's instructions.

For long commands, capture output and exit status in a task-owned log with a
suite deadline and process-tree cleanup. A detached `.cmd` wrapper must have an
owner, a completion/exit-code record and a bounded wait. Stop task-owned instances
before replacing their executable; do not terminate every matching app process.

## Collect evidence from the running client

- Default Windows application logs come from
  `desktop/internal/logstore/dir_windows.go`: `%LOCALAPPDATA%\Lithe Desktop\Logs`.
  Respect a user-configured log location, collect the task session's records as
  the same user that ran Lithe, and follow the linked Core logging contract.
- Plugin process logs and state come from that session's launch-provided
  writable directories and the plugin's own documentation.
- UI changes require the headless screenshots attached to the PR under
  `develop-lithe` section 五. Native Windows window, ConPTY, installer and update
  checks still run in the guest when relevant; headless output is not a
  substitute for them.
- Report source revision, commands, exit codes, per-test HTML/JUnit reports,
  screenshots, architectures/emulation and any unverified behavior. Separate a
  guest environment or staging failure from a product defect using evidence.

## Restore the initial VM lifecycle

Keep the VM stopped during host-only coding. If this task started or resumed it,
stop task-owned Lithe, tests, language servers and helpers, collect their logs,
then request normal guest shutdown at the end of the Windows validation session,
on failure/cancellation, or when returning to host-only coding:

```bash
prlctl stop "<vm-name>"
prlctl list -a
```

Confirm `stopped` with bounded observation. If shutdown stalls, report the
remaining state and attempt bounded cleanup; do not force power-off and risk
user data. Preserve a VM that was already running for the user, or an explicit
request to keep it running, while cleaning up only this task's processes.
