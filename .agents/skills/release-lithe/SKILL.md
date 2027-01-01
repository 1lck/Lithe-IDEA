---
name: release-lithe
description: Prepare or validate Lithe desktop releases, AutoBuild previews, app and plugin versions, bilingual stable release notes, packaging and publishing workflows. Check the Viva fork before a desktop release. Publishing requires explicit authorization.
---

# Release Lithe

Apply [develop-lithe](../develop-lithe/SKILL.md) first. For a preparation PR, follow the
[normal review and merge process](../../../CONTRIBUTING.md). Approval to prepare a
version or review a release does not authorize publication.

| Target | Source of truth | Apply |
| --- | --- | --- |
| Stable desktop | [Desktop Release](../../../.github/workflows/desktop-release.yml) publishes `desktop-vMAJOR.MINOR.PATCH` with `--prerelease=false` | All sections below |
| Rolling desktop preview | [Desktop AutoBuild](../../../.github/workflows/desktop-autobuild.yml) publishes `desktop-AutoBuild` with a timestamped package version | Check Viva before preparing a preview. The workflow derives the suffix automatically |
| Bundled plugins | [Official Plugins](../../../.github/workflows/official-plugins.yml) publishes them into the existing `official-plugins-N` when the user runs it | Publish the bundled plugins before a desktop release |
| Plugin | The plugin repository and Store rules | Choose the version number. Check the required host version and publication status |

For a manual Desktop Release preflight, explicitly set `publish=false` and
`feed_only=false`. The default publishes. `feed_only=true` with `publish=true`
signs and republishes an existing feed and patches. Each dispatch needs authorization.

## Prepare and review a stable desktop PR

Keep the `[app]` version in [desktop/viva.toml](../../../desktop/viva.toml)
and the new `docs/releases/v<version>.md` in the same PR. Run the publisher's
read-only checks on the exact tree intended for the tag. Set `version` to
the selected version without the tag prefix.

```sh
bash scripts/ci/desktop-release/resolve-release-version.sh "desktop-v$version"
```

Record the commit and output. Check that the tag will point to the reviewed,
merged commit with both files. Do not tag a PR head, a moving branch, or a
commit where release notes passed but the app still has its earlier version.
Recheck the resolved version and the main branch results before tagging.

[Desktop CI](../../../CONTRIBUTING.md#维护者在合入前核对) can skip expensive
jobs for a verified release preparation. Only a single app version line plus
matching new notes counts as unchanged platform behavior in the matrix gate.
A historical notes correction keeps its published version. A standalone
manifest change or a mixed change gets normal checks.

## Publish the bundled plugins before a desktop release

Desktop Release, including a preflight, only ships bundled plugins that are
already published. It stops in its first job and lists the missing packages
otherwise. [Official Plugins](../../../.github/workflows/official-plugins.yml)
builds new versions when they reach main, but does not make them public.
Running it by hand on main publishes every unpublished version: it signs the
packages and appends them to the existing `official-plugins-N` release with the
highest number. It reuses every package an earlier run built from the same
module sources and builds only the others.

1. Before tagging, compare the versions in
   [module/official-plugins.json](../../../module/official-plugins.json) at the
   target commit with the published `official-plugins-N` releases.
2. If any is missing, ask the user to run the workflow and wait until it
   succeeds. Publishing is the user's step: do not start it without explicit
   authorization. A published package can never be replaced, only followed by a
   higher version.
3. Then start Desktop Release. It bundles the published packages.

Never create the next `official-plugins-N` release. The user decides when to
switch, normally only when the current one nears GitHub's limit of 1000 files.

## Sync Viva before a desktop release

Desktop Release and AutoBuild link the latest commit on `main` of
[Lithe-IDEA/Lithe-viva](https://github.com/Lithe-IDEA/Lithe-viva), resolved once
per run by `scripts/desktop/follow-viva.sh`. Local builds and pull request
checks link the commit that the `replace` directive in `desktop/go.mod` pins, so
a pin behind the fork means the released combination was never checked by CI.
The run fails when the two commits have different `capi/viva.h` files. To ship
another commit, set the `viva_revision` input, or the repository variable
`LITHE_VIVA_REVISION` for a tag push, to a full commit or `pinned`; clear the
variable afterwards. The repository is the fork of
[vivaui/viva](https://github.com/vivaui/viva). `desktop/go.mod` still writes
the fork's former path `github.com/Lithe-IDEA/viva`, which GitHub redirects.
The procedure, with the exact commands, is the section "发版前同步上游" of
`.agents/notes/implemented/process/2026-11-11-viva-fork-maintenance-and-commit-pin.md`.

Before choosing the version or writing release notes, check these four
things:

1. Upstream commits missing from fork `main`.
2. Open pull requests in the fork. Each one is a patch of ours that fork
   `main` does not contain yet.
3. Whether the `replace` target in `desktop/go.mod` at the release target
   commit is the head of fork `main`. When it is behind, list the commits in
   between: the release ships them although Lithe CI has not checked them.
4. Lithe workarounds for Viva: the open items of issue
   [#1821](https://github.com/1lck/Lithe-IDEA/issues/1821), and comments or
   skipped tests under `desktop/` that cite a Viva pull request or issue.

Checks 1 to 3 decide whether the release waits. When any of them finds
something, stop and remind the user before going further: give the count and
the list for each check, add the list from check 4, and say that the release
waits for the sync. Check 4 alone does not stop the release, because a
workaround stays until upstream offers a replacement; the sync re-examines
every item on it.

Do not merge into or push to the fork, and do not change the pin, unless the
user asks for the sync. When the user asks, follow the Note:

- Merge upstream `main` into fork `main` with a merge commit, never a squash.
- Merge every one of our patches into fork `main`. Where a patch conflicts
  with upstream, or upstream solves the same problem differently, keep
  upstream's approach and drop ours.
- Bump the pin in one Lithe pull request that also replaces each Lithe
  workaround upstream now covers with the new approach and deletes the old
  logic.
- Deliver the sync report the Note specifies, in that pull request's
  description and to the user.

Continue the release only when one of these holds:

- Checks 1 to 3 find nothing.
- The pin bump from the sync is merged into main and the release target
  commit contains it. Choose the version and write the notes from that
  commit, because the sync changes what the release contains.
- The user explicitly decides to release without the sync. Tell the user
  what stays unsynced, and repeat it in the final release report.

## Choose the version number

Use a `MAJOR.MINOR.PATCH` base version for the app and plugins. Compare the
release with the previous published version of the same artifact, stable or
prerelease. Which rule applies depends on how the artifact ships:

| Artifact | Rule |
| --- | --- |
| The desktop app | The app and bundled plugins |
| Bundled plugin: registered in [module/official-plugins.json](../../../module/official-plugins.json) | The app and bundled plugins |
| Standalone plugin: released from its own repository, including community plugins in the Lithe-IDEA organization | Standalone plugins |

### The app and bundled plugins

Move in the smallest steps. Fixes and features both increment PATCH:

| Part | Increment when | Example |
| --- | --- | --- |
| PATCH | Every release that meets neither condition below, whether it contains fixes, features, or both | 0.8.39 → 0.8.40 |
| MINOR | PATCH would reach 100, or the release contains an exceptionally large architecture change or an Epic PR | 0.8.99 → 0.9.0, 0.8.39 → 0.9.0 |
| MAJOR | The user explicitly confirms this MAJOR version for the release being prepared | 0.9.12 → 1.0.0 |

- **Never release 1.0.0, or any other MAJOR increment, without that
  confirmation.** Nothing else justifies it: not a breaking change, not the
  number of features, not a high MINOR. Do not propose it yourself.
- The number of features does not justify MINOR. When you choose MINOR for an
  architecture change or an Epic, name the PR or Epic to the user and in the
  release PR.
- MINOR has no upper limit: 0.99.99 is followed by 0.100.0, not 1.0.0.
- Each bundled plugin has its own version, compared with its own previous
  published version. Do not increment it because the app's version changed.
- Increment a bundled plugin's version whenever its package changes. The
  Desktop Release reuses a published package with the same ID, version, and
  platform, so users never receive a change that keeps the version. A new
  bundled plugin keeps its first version until that version is published.

### Standalone plugins

A standalone plugin increments MINOR for features and PATCH for everything
else:

| Part | Increment when | From 1.2.3 |
| --- | --- | --- |
| PATCH | The release changes the package but adds no feature: bug fixes, performance, wording, refactoring, packaging | 1.2.4 |
| MINOR | The release adds at least one feature | 1.3.0 |
| MAJOR | The user asks for it because the release is a major overhaul of the plugin | 2.0.0 |

- A feature is a change committed as `feat`: something users can newly do or
  see, such as a command, task, run entry, run configuration type, setting,
  build option, language feature, or supported tool. A release with both
  features and fixes increments MINOR.
- A feature that needs a host capability or plugin contract version that no
  published host supports still increments MINOR. Publish that release as a
  prerelease.
- Increment MAJOR only when the user asks for it for the release being
  prepared; do not propose it yourself.
- PATCH and MINOR have no upper limit: 1.2.99 is followed by 1.2.100.

### Breaking changes

A breaking change never decides which part to increment. The release notes list
each one, with what users must do, in the upgrade or compatibility notes.

A change to the app is breaking when a user of the previous version cannot
upgrade without doing something, or loses something they relied on:

- Removing or renaming a user-visible feature, command, setting, or keyboard
  shortcut.
- Dropping a plugin contract or plugin API version that installed plugins use,
  so that those plugins stop loading.
- Changing the format of settings, project state, or other stored data without
  migrating the previous version's data automatically.
- Raising the minimum supported operating system version, or dropping a
  platform or CPU architecture.

These changes to a plugin, bundled or standalone, are breaking:

- Requiring a host or plugin contract version that hosts able to run the
  previous version do not support, so that those users can no longer install
  or update the plugin.
- Removing or renaming a feature, command, task, run entry, setting, or build
  option that the previous version declared.
- Changing a setting key or value format, so that values users saved are lost
  or read differently.
- Requiring an external program the previous version did not need, or a newer
  version of one it already ran.

### Every version number

- Compare each part as a number, as the desktop update check and the Lithe
  Store do: 0.8.9 is followed by 0.8.10, not 0.9.0.
- Incrementing MAJOR resets MINOR and PATCH to 0. Incrementing MINOR resets
  PATCH to 0.
- A **plugin** which no stable host can use yet is a prerelease. Keep its
  plain `v<version>` tag without a `-beta` suffix. The desktop channels above
  have separate publication rules.
- The desktop app shows its version without the preview label only when the
  Desktop Release built it for the commit of its `desktop-v<version>` tag:
  `scripts/ci/desktop-release/package-release.sh` packages with
  `package-desktop.sh --stable`, which adds the `lithe_stable` build tag, and
  fails when a packaged program lacks it. Every other build, including the
  daily `desktop-AutoBuild` and local packages, shows the version with the
  preview label. This label is independent of the GitHub prerelease flag. Pass
  `--stable` nowhere else.
- Never reuse a published version or publish a lower one. A published package
  is never modified; every change ships as a new version. The only exception
  is a version reset that the user explicitly requests for one artifact:
  delete all of its GitHub Releases and tags, remove all of its versions from
  the Lithe Store index, and publish again from 0.0.1. Never reset a version
  on your own initiative.

## Prepare the release notes first

- Create `docs/releases/v<version>.md` and commit it before creating the tag or
  manually dispatching Desktop Release. Use the [bilingual template](../../../docs/releases/TEMPLATE.md).
- Derive the content from the comparison in “Compare every merged pull request”,
  together with tests, packaging changes, and known limitations at the target
  commit. Do not invent features, compatibility claims, download assets, or
  fixes.
- Treat the release notes as a required release artifact. A missing or empty
  file blocks the release; never fall back to GitHub-generated notes.
- Keep the release description short, plain-language, and focused on what users
  can do or notice after updating. Write from the user's point of view: explain
  the problem solved or workflow improved before naming the implementation.
- Include all meaningful user-facing changes, grouping related changes when that
  makes the release easier to scan. Do not impose a fixed number of highlights.
  Each highlight should answer “What does this change mean for me?” in one
  sentence. Avoid internal names and jargon such as
  implementation class names, protocol phases, rendering backends, or test
  terminology. Mention a technical name only when a user must recognize it in
  the UI or follow a setup step, and explain it in plain language.
- Do not publish a raw commit or pull-request list as the release description.
- Every stable release description must include the macOS Gatekeeper recovery
  note below in both languages. Keep the command exactly as written and remind
  users to use it only for an app downloaded from a source they trust:

  Chinese:
  `xattr -dr com.apple.quarantine /Applications/Lithe.app`

  English:
  `xattr -dr com.apple.quarantine /Applications/Lithe.app`

## Compare every merged pull request

Every pull request merged since the previous stable release is either covered by
the notes or left out for a stated reason. Do not pick highlights from memory or
from titles alone.

1. List the pull requests from the previous tag to the target commit. Use the
   full list, not a sample:

   ```sh
   git log --first-parent --reverse --format='%h %s' "desktop-v$previous..$target"
   ```

2. List what the pinned dependencies bring in, because the desktop list shows
   only that a pin moved. Compare the two `PINNED_CORE_REVISION` values of
   `scripts/desktop/build-desktop-core.sh` in the Core repository, and the two
   Viva revisions of the `replace` line in `desktop/go.mod` in the Viva fork.
   When the release follows fork `main`, use the revision it will build.
3. Give each pull request one result:
   - **Covered**: name the bullet. Several pull requests may share one.
   - **Left out**: give the reason. Valid reasons are that users cannot notice
     it, that it fixes something introduced after the previous stable release,
     that a later pull request in the range reverted it, or that it is too
     small to mention.

   Read the pull request description, and the diff when the description is
   unclear, before leaving out a `feat`, a `fix`, or a `refactor` that touches
   the interface. A title that names only a Core command or an internal package
   often hides a visible change.
4. Compare the behavior of the previous release with the target for each pull
   request that removes or moves something, or changes a default, a permission,
   or which files Lithe reads. Put what users must know in “Compatibility and
   known issues”, even when the change is already listed as a feature.
5. Check in the other direction: every bullet traces to at least one pull
   request, and still describes the target commit after later pull requests.
6. Give the user the comparison together with the draft: the number of pull
   requests, the ones left out grouped by reason, and anything uncertain. Put
   it in the release pull request too, not in the published notes.
7. When the target commit moves, compare the added pull requests before
   tagging.

## Trace the host capabilities that plugins need

Most new host capabilities exist because a plugin needed them. Every desktop
release names the plugin versions that need a capability the release adds, so
users can see which Lithe version a plugin requires and every addition stays
traceable to the plugin that asked for it.

1. List what the release adds to the plugin API. Read `PINNED_CORE_REVISION`
   in `scripts/desktop/build-desktop-core.sh` at the previous release tag and
   at the target commit, and compare the two Core revisions in the Core
   repository:
   - `git diff <previous> <target> -- rust/crates/plugin-model/src/capabilities.rs`
     shows the capability versions added to `SUPPORTED_CAPABILITIES`.
   - The entries added to `shared/plugins/reference/protocol-changelog.md`
     between the two revisions show the new host methods and host
     notifications.
   - Count an addition only when the desktop app at the target commit also
     implements it; Core can accept a capability version before the desktop
     host declares it.
2. Find the plugin behind each addition. The Core and desktop pull requests
   that added it name the plugin that needs it. Confirm it in that plugin's
   repository: the `requires` object of its `plugin.json` names the capability
   version, or its backend calls the host method. Take the first plugin version
   that needs the addition, whether it is already published or is the version
   on the plugin's `main` that waits for this release.
3. Under `#### 🔌 插件需要的新宿主能力` and
   `#### 🔌 New host capabilities that plugins need`, write one bullet per
   plugin version: the repository link, the plugin name and version (mark a
   prerelease or an unpublished version), each capability with its version or
   each host method, what the plugin uses it for, and any fix in this release
   the plugin also relies on. Precede the bullets with one sentence that says
   what an older Lithe does with those plugin versions, as the contract states
   it: for example, Lithe refuses to install a plugin whose `requires` names a
   capability version it lacks.
4. Do not list additions that no plugin needs yet. When nothing qualifies,
   omit the category in both languages.

## Use the bilingual structure

Copy [TEMPLATE.md](../../../docs/releases/TEMPLATE.md). Keep its headings, order,
summary before the first category in each language, matching sections, upgrade
instructions, compatibility guidance, comparison links and contributor lists.
Remove empty categories from both languages, the authoring comment and all
placeholders. Previous releases are factual references only.
Check platform, signing and upgrade instructions against the target version.

Derive the links for macOS, Windows and Linux from `packageTargets` and
`packageNames` in [desktop-packages.mjs](../../../scripts/ci/common/desktop-packages.mjs).
Use the release's `desktop-v<version>` tag for downloads and both tagged
versions for the comparison. Run the notes tests after editing the template.

```sh
node --test --test-timeout=60000 scripts/release/notes/test-validate-stable-release-notes.mjs
```

## User-facing writing checklist

- Lead with the result: “启动项目更快”“终端输出更流畅”“打开文件不再反复报错”.
- Replace implementation descriptions with the visible effect on editing,
  running, debugging, Git, databases, or updates.
- Keep each bullet to one idea and one sentence; combine related fixes when the
  user impact is the same.
- Use everyday words. If a technical term is unavoidable, add a short
  explanation the first time it appears.
- Do not claim performance numbers, compatibility, security, or fixes unless
  the target commit and release checks verify them.
- Include the Gatekeeper recovery instructions as a small, actionable note:

  Chinese: “如果 macOS 提示无法打开 Lithe.app，请在‘应用程序’中按住 Control
  点按应用并选择‘打开’；如果仍被阻止，可在终端执行
  `xattr -dr com.apple.quarantine /Applications/Lithe.app`。仅对可信来源的应用使用。”

  English: “If macOS says it cannot open Lithe.app, Control-click it in
  Applications and choose Open. If it is still blocked, run
  `xattr -dr com.apple.quarantine /Applications/Lithe.app` in Terminal. Use
  this only for an app from a source you trust.”

Keep change bullets as single Markdown source lines with no nested lists. Aim
for roughly 40 Chinese characters or 20 English words when practical; this is
a writing target, not a display-width guarantee. Put the platform first only
when a change is platform-specific. Group by new capability, improvement, or
fix, not by implementation layer. Credit verified contributors together at
the bottom; optional per-item attribution must be verified and stay concise.
Do not copy another project's features, identities, or compatibility claims.
Run `node scripts/release/notes/validate-stable-release-notes.mjs docs/releases/v<version>.md`
before committing the notes.

## Contributors

- Add a contributor list at the bottom of every stable release description,
  after the English comparison link.
- Build the list from the commits and merged pull requests between the
  previous stable tag and the new tag. Verify names and profile links against
  GitHub before publishing; do not infer identities from an email address.
- Include human contributors who made code, documentation, design, testing, or
  release work relevant to the version. Exclude automation accounts such as
  `github-actions[bot]` unless the release explicitly needs to credit them.
- Keep the list short and readable. Do not include a raw commit log or every
  incidental merge author.
- Use the same people and links in the Chinese and English sections. If no
  human contribution can be verified for a release, write a brief equivalent
  sentence instead of leaving the section empty.

## Read the performance report

Desktop Release starts a separate workflow, [Desktop Release
Performance](../../../.github/workflows/desktop-release-performance.yml), which
measures the build it ships against the previous release on Linux. The release
does not wait for it or read its result, so the report usually arrives after the
release is published. Do not hold a release for it. Read the report when it is
done and tell the user the result. To read it before anything is published, run
an authorized preflight with `publish=false`.

1. Open the summary page or the job log of the run `Performance of Desktop
   <version>`; the report is printed in both
   and is not attached to the release. Tell the user the number of warnings
   of each source. Do not say performance is unchanged when the job failed or when
   scenarios are listed under "本版没有测到".
2. Follow each warning by its source:
   - 依赖: compare the two revisions under "依赖更新". Fix a Viva regression in
     the fork and a Core regression in Lithe-core-rust, or ship the previous
     Viva with `viva_revision`.
   - 实现: use the code link of the report and the scenario's name to find the
     change between the two versions.
   - 实现和依赖, 两者叠加 or 无法拆分: change one dependency at a time and
     measure the scenario again.
3. Tell the user which warnings remain and let the user decide whether to fix
   them in a following release. Do not raise a threshold or drop a scenario to clear one.

The method and thresholds are in
[CI builds](../../../docs/ci-builds.md#发版性能对比).

## Validate before publishing

- For a desktop release, confirm that "Sync Viva before a desktop release"
  allows continuing: the release target commit pins the head of fork `main`,
  and fork `main` contains upstream `main`, or the user's decision to skip
  the sync is recorded in the release report. After the run, report the Viva
  commit from its summary.
- For a desktop release, confirm that “Compare every merged pull request”
  covers the range up to the commit the tag will point to, with no pull request
  unaccounted for.
- For a desktop release, confirm that the plugin capability category follows
  “Trace the host capabilities that plugins need”: every capability version
  and host method the release adds for a plugin has a bullet naming the
  plugin repository and version.
- Confirm that the version follows “Choose the version number” when compared
  with the previous published version, that the filename is exactly
  `docs/releases/v<version>.md`, and that the file is non-empty.
- Check that Chinese and English describe the same release and that download
  filenames match the actual Desktop Release matrix and published file list.
- Check the comparison range, current platform requirements, bundled tools,
  signing status, updater availability, and known issues against the target
  commit and release configuration.
- For a desktop release, check the in-app update feed it publishes: the
  `update-feed` job of `desktop-release.yml` runs
  `scripts/ci/desktop-release/publish-update-feed.sh` once the release holds
  the packages. The repository needs the Actions secret `VIVA_UPDATE_KEY`, the
  Ed25519 private key from `viva update-keygen`, which goes only to the
  feed signing step in this job and the corresponding step of the AutoBuild
  `publish` job. Never commit it or give it to packaging jobs. Every package
  carries the matching comma-separated public keys from `LITHE_UPDATE_PUBLIC_KEYS`. One of those public keys belongs to a backup
  private key kept offline, outside GitHub. A lost key is replaced by the
  backup. A leaked key must be removed from the variable and followed by a
  release signed with the remaining key, because clients accept any key they
  carry and adding a key does not revoke one. Without the secret the job
  publishes nothing and installed copies are not offered the release; without
  the variable the packages cannot check for updates at all. The update dialog shows
  `docs/releases/v<version>.md` as what the update changes, so the notes must
  read well there too. A feed that already offers a later version is left as
  it is. When the feed rules change after a release (for example which clients
  get a patch), dispatch `desktop-release.yml` with that release's `version` and
  `feed_only` and `publish` on. It signs the feed again from
  the published packages with the current script. It is a publication like any
  other and needs the user's explicit request. See
  `.agents/notes/implemented/feature/2026-11-15-desktop-update-channels-and-dialog.md`.
- After publishing, verify whether this version should be Latest on GitHub. The `publish` job of `desktop-release.yml` marks it Latest
  unless a published desktop release has a higher version, so that
  `releases/latest` and the README download links lead to it. Never pass
  `--latest=false` for the release of the highest desktop version.
- For a desktop release, confirm before creating the tag that main already
  caches the staged release Core of all five targets for the
  `PINNED_CORE_REVISION` of the target commit:
  `gh cache list --repo 1lck/Lithe-IDEA --ref refs/heads/main --key desktop- --limit 100`
  lists `desktop-core-staged-` keys for Linux and Windows and `desktop-cross-`
  keys for both Apple targets and the Ubuntu packaging host. Match the revision
  inside each key and check [the signing inputs](../../../docs/ci-builds.md#macos-sdk-与签名). Desktop CI and Desktop Core
  cache save them after main changes the pin. A missing target is compiled by
  the release itself, which adds up to half an hour. When one is missing, wait
  for those runs to finish; if they failed, report it before tagging. See
  `.agents/notes/implemented/process/2026-09-13-ci-build-cache-and-artifact-strategy.md`.
- Run `actionlint` after changing a GitHub Actions workflow. Run any focused
  packaging or manifest checks required by `develop-lithe` for other release
  changes.

Creating tags, pushing commits, dispatching workflows, or editing a live GitHub
Release changes external state. Perform those actions only when the user has
explicitly requested them. Preparing and validating the local release artifact
does not authorize publication.
