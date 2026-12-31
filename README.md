<div align="center">
  <img src="./desktop/assets/icon.png" width="112" alt="Lithe app icon">

  <h1>Lithe</h1>

  <p><strong>An ultra-lightweight, low-latency, pluggable cross-platform native IDE — powered by Rust Core and Viva (Go)</strong></p>

  <p>
    <a href="./README.zh-CN.md"><strong>简体中文</strong></a> ·
    <a href="#performance-benchmarks">Benchmarks</a> ·
    <a href="#download-and-install">Download</a> ·
    <a href="https://github.com/Lithe-IDEA/Lithe-store">Plugin marketplace</a> ·
    <a href="https://github.com/Lithe-IDEA/Lithe-core-rust/tree/main/shared/plugins">Plugin development</a>
  </p>

  <p>
    <a href="https://hellogithub.com/repository/1lck/Lithe-IDEA" target="_blank"><img src="https://abroad.hellogithub.com/v1/widgets/recommend.svg?rid=633af067f07d4d16af010b9dc16c0b8d&amp;claim_uid=7NYd4yvRlGtqfgr" alt="Featured | HelloGitHub" style="width: 250px; height: 54px;" width="250" height="54"></a>
    <a href="https://trendshift.io/repositories/124763?utm_source=repository-badge&amp;utm_medium=badge&amp;utm_campaign=badge-repository-124763" target="_blank" rel="noopener noreferrer"><img src="https://trendshift.io/api/badge/repositories/124763" alt="1lck%2FLithe-IDEA | Trendshift" width="250" height="55"/></a>
    <a href="https://atomgit.com/lithe_IDEA/Lithe-IDEA"><img src="https://atomgit.com/lithe_IDEA/Lithe-IDEA/star/new_badge.svg" alt="AtomGit G-Star" style="width: 250px; height: 54px;" width="250" height="54"></a>
  </p>

  <p>
    <a href="https://github.com/1lck/Lithe-IDEA/releases/latest"><img src="https://img.shields.io/github/v/release/1lck/Lithe-IDEA?style=flat&label=release&logo=github&logoColor=white" alt="Latest release"></a>
    <a href="https://github.com/1lck/Lithe-IDEA/releases"><img src="https://img.shields.io/github/downloads/1lck/Lithe-IDEA/total?style=flat&label=downloads&logo=github&logoColor=white" alt="Total downloads"></a>
    <img src="https://img.shields.io/badge/macOS-13%2B-111827?style=flat&logo=apple&logoColor=white" alt="macOS 13+">
    <img src="https://img.shields.io/badge/Windows-x64-0078D4?style=flat&logo=windows&logoColor=white" alt="Windows x64">
    <img src="https://img.shields.io/badge/Linux-x64-FCC624?style=flat&logo=linux&logoColor=black" alt="Linux x64">
  </p>
</div>

https://github.com/user-attachments/assets/17e2325b-afed-4bbb-9926-a962f777269b

## Join the Community

Join the Lithe community to share feedback, discuss performance and plugins, and follow the latest updates.

<div align="center">
<table>
  <tr>
    <th>QQ group</th>
    <th>WeChat group</th>
  </tr>
  <tr>
    <td align="center"><a href="https://qm.qq.com/cgi-bin/qm/qr?k=&amp;group_code=163027877"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/contact/qq-group-qr.png" width="280" alt="QR code for the Lithe QQ group"></a></td>
    <td align="center"><a href="https://gcnctzuuwe9u.feishu.cn/wiki/HJFbwZ0hZirAPnkWF3xcPWkCnid?from=from_copylink"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/contact/wechat-group-qr-2026-12-30.png" width="280" alt="QR code for the Lithe WeChat group"></a></td>
  </tr>
</table>
</div>

If you cannot scan the WeChat QR code, [click here to join through Feishu](https://gcnctzuuwe9u.feishu.cn/wiki/HJFbwZ0hZirAPnkWF3xcPWkCnid?from=from_copylink).

## About Lithe

> **AI writes the code. Lithe helps you understand the project, run and debug it, and review every change.**

Lithe is a cross-platform native IDE built on **Viva (Go native workbench) + Rust Core**. Independent plugins provide language servers, build tools, run targets and debuggers on demand.

| Capability | Overview |
| --- | --- |
| **Native Editor & Search** | High-performance native editor, project tree, file tabs, and Search Everywhere (files, symbols, actions). |
| **Deep Git Review** | Changed files, split/inline diffs, commits, branch history, and first-class Git worktree management. |
| **On-Demand LSP, Build & Debug** | Independent plugins connect language servers, build tasks, and debuggers (DAP / native) only when needed—zero idle drain. |
| **AI Assist & Plugin Ecosystem** | AI commit messages, pull request descriptions, and inline edits, MCP, and live resource monitor; extensible via Rust, Go, Node, and Java plugin SDKs ([Lithe Store](https://github.com/Lithe-IDEA/Lithe-store)). |

> Track per-platform completeness on the [Feature Matrix & Decision Board](https://1lck.github.io/Lithe-IDEA/).

---

## Performance Benchmarks

### Lithe 0.9.2 · Nacos 3.3.2 (Java)

We ran release builds on one Mac (M4, 24 GiB), with three cold launches per configuration and fresh processes, profiles and project paths. All five IDEs launched **Eclipse JDT LS 1.61.0** with Temurin 25, Lombok 1.18.46 and a 2 GiB heap limit. IntelliJ IDEA also runs its built-in analysis alongside JDT LS. The second table shows its usual Java setup.

| Release | Window (ms) | JDT init (s) | Memory (MiB) | CPU (s) | Git (ms) | Reload (ms) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Lithe 0.9.2 + Java Support 4.5.2 | 473.9 | 8.968 | 709 | 32.42 | 778 | 424 |
| Zed 1.31.0 + Java 6.8.30 | 548.1 | 4.082 | 1264 | 27.16 | 271 | 234 |
| OpenIDEA 0.1.63 | 1384.7 | 5.689 | 2205 | 65.94 | 486 | 227 |
| IntelliJ IDEA 2026.2.4 + JDT LS | 2896.9 | 13.602 | 4479 | 279.21 | 703 | 541 |
| Winc 0.4.0 | 392.0 | 5.264 | 997 | 25.91 | 770 | 254 |

**IDEA with built-in Java and Lithe Lite** used their own engines with the same desktop workload.

| Release | Window (ms) | Memory (MiB) | CPU (s) | Git (ms) | Reload (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| IntelliJ IDEA 2026.2.4 (built-in Java) | 2652.2 | 3833 | 248.16 | 875 | 580 |
| Lithe 0.9.2 + Java Support Lite 0.2.3 | 486.8 | 363 | 7.59 | 444 | 84 |

All figures are medians. Window and JDT initialization times run from IDE launch to the first project title and the server receiving the handshake confirmation, respectively. Memory is process-tree physical footprint during seconds 15–45. CPU is cumulative core time over the first 45 seconds. Git and reload include the external branch switch or file write, switching back to the IDE and waiting for the new text to appear (15 trials each). These timings cannot isolate typing or rendering latency. Scrolling was unmeasured.

Zed displayed branch changes sooner than Lithe with Java Support in all three rounds. Reload medians differed by 10 ms in round one. Lithe took 190 and 374 ms longer in the next two rounds, both immediately after IDEA with built-in Java and under higher pre-launch system load. Run order and load may have widened the gap. CPU sampling ended before the interactions, so the cause is uncertain. Java imports may continue beyond 45 seconds, and a shared JDT LS cannot isolate the plugin's contribution to latency.

With **IDEA's built-in Java analysis**, the first correct cross-module definition took a median of 104.500 s from IDE launch. The first complete search for all 13 references took 106.509 s from launch, including a two-second pause between probes. Repeated in-process calls for that method took a median of 0.106 ms for definition, 3.548 ms for references and 10.780 ms for documentation.

A separate stdio client measured 171.134 s for JDT LS and 0.763 s for Lite to return that definition from server launch. Both found all 13 references. Lite did not advertise hover. The two probes have different starting points and call paths.

[Full report, samples and reproduction steps](docs/benchmarks/0.9.2.en.md) · [中文报告](docs/benchmarks/0.9.2.md) · [0.7.0 Go benchmark archive](docs/benchmarks/0.7.0.en.md)

---

## Download and Install

Starting from `0.8.1`, releases ship the unified Viva + Rust Core client as `Lithe Desktop.app` with built-in incremental self-updates:

- **macOS 13+ (Homebrew recommended):**

  ```bash
  brew tap lithe-idea/lithe https://github.com/1lck/Lithe-IDEA.git
  brew install --cask lithe-idea/lithe/lithe
  brew upgrade --cask lithe
  ```

  <details>
  <summary>Added the tap from the older repository URL? Click to migrate</summary>

  The previous tap at `https://github.com/Lithe-IDEA/Lithe-IDEA.git` is archived at `0.6.1`. Switch the tap to this repository before upgrading:

  ```bash
  brew tap --custom-remote lithe-idea/lithe https://github.com/1lck/Lithe-IDEA.git
  brew upgrade --cask lithe
  ```

  Upgrading from `0.6.x` automatically replaces the earlier `Lithe.app` with `Lithe Desktop.app`.

  </details>

- **macOS manual download:** Grab the `.dmg` from [GitHub Releases](https://github.com/1lck/Lithe-IDEA/releases/latest) (`arm64` for Apple Silicon, `amd64` for Intel).
- **Windows x64** users can download the installer ending in `-windows-amd64-setup.exe` from [GitHub Releases](https://github.com/1lck/Lithe-IDEA/releases/latest). To run Lithe without installing it, download the file ending in `-windows-amd64.zip`, extract the entire archive, and run `lithe.exe`.
- **Linux x64 / arm64:** Install for your user with one command (no `sudo`). It downloads the release from the update feed, checks its SHA-256, puts `lithe` in `~/.local/bin` and adds Lithe to the application menu; Lithe then updates itself with incremental patches:

  ```bash
  curl -fsSL https://raw.githubusercontent.com/1lck/Lithe-IDEA/main/scripts/install/linux.sh | sh
  curl -fsSL https://raw.githubusercontent.com/1lck/Lithe-IDEA/main/scripts/install/linux.sh | sh -s -- uninstall
  ```

  `.deb` and `.rpm` packages are no longer published after 0.8.38. If you installed one, run the command above: it tells you how to remove the old package first, and your settings stay. To install by hand, unpack the `.tar.gz` from [GitHub Releases](https://github.com/1lck/Lithe-IDEA/releases) and run `./install.sh`.
- **Build from source / Pre-releases:** Check the [Releases](https://github.com/1lck/Lithe-IDEA/releases) notes, or follow [Develop Lithe](#develop-lithe) below.

<details>
<summary><strong>macOS says it cannot open or verify Lithe?</strong></summary>

Manually downloaded packages or ad-hoc signed AutoBuild builds without Apple notarization may be blocked on first launch. Confirm the download came from official [GitHub Releases](https://github.com/1lck/Lithe-IDEA/releases), then use one of these options:

<p align="center">
  <img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/macos-app-verification-warning.png" width="492" alt="macOS warning that Lithe cannot be opened">
</p>

1. In **Applications**, Control-click `Lithe Desktop.app` (or legacy `Lithe.app`), choose **Open**, and click **Open** again in the confirmation dialog.
2. Open **System Settings > Privacy & Security**, click **Open Anyway** next to the warning, and launch the app again.
3. Remove the quarantine attribute in Terminal (only for trusted downloads; Homebrew installs usually do not need this):

   ```bash
   xattr -dr com.apple.quarantine "/Applications/Lithe Desktop.app"
   ```

</details>

---

## Product Tour

The screenshots below illustrate Lithe's core workflows (some captures are from the earlier macOS client and serve as workflow references; click any image for full resolution):

### Git, Diffs, and Worktrees

Switch projects in one window, review diffs, prepare commits, and inspect and manage Git worktrees.

<p align="center">
  <a href="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/git-diff-worktrees.png"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/git-diff-worktrees.png" width="100%" alt="Git, diffs, and worktrees"></a>
</p>

### Search Everywhere and Markdown Preview

Double-Shift searches files, symbols, and actions. Edit Markdown alongside its preview and navigate with the table of contents.

<p align="center">
  <a href="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/search-everywhere-markdown.png"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/search-everywhere-markdown.png" width="100%" alt="Search Everywhere and Markdown preview"></a>
</p>

<details>
<summary>More workflow screenshots (Git history / Run services / Native debugging / AI chat & MCP)</summary>

### Git History and Branches

Browse Git history with a branch list, commit graph, filters, and changed files.

<p align="center">
  <a href="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/git-history-markdown.png"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/git-history-markdown.png" width="100%" alt="Git history and branches"></a>
</p>

### HTML Preview and Run Services

Edit HTML alongside its preview and browse project entry points and service configurations in the Run panel.

<p align="center">
  <a href="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/html-preview-run-services.png"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/html-preview-run-services.png" width="100%" alt="HTML preview and run services"></a>
</p>

### Plugin Management and Native Debugging

Manage language, build, and debugger plugins. The screenshot also shows LLDB disassembly and registers.

<p align="center">
  <a href="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/plugins-native-debugging.png"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/plugins-native-debugging.png" width="100%" alt="Plugin management and native debugging"></a>
</p>

### AI Chat and Context

Chat with an agent in the editor area, expand command output, and inspect context usage, file changes, and session statistics.

<p align="center">
  <a href="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/agent-chat-context.png"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/agent-chat-context.png" width="100%" alt="AI chat and context"></a>
</p>

### Agent Resources and MCP Configuration

Manage agent instructions, skills, hooks, and MCP configuration, and inspect runtime and token usage in chat.

<p align="center">
  <a href="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/agent-mcp-settings.png"><img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/screenshots/agent-mcp-settings.png" width="100%" alt="Agent resources and MCP configuration"></a>
</p>

</details>

---

<a id="develop-lithe"></a>

## Develop Lithe

<details>
<summary><strong>Architecture overview, build, and validate from source (macOS / Windows / Linux)</strong></summary>

### Architecture Overview

Lithe separates **shared deterministic logic** from **native UI presentation**: **Viva (`desktop/`, Go)** handles cross-platform windows, native editor rendering, and OS I/O; **[Rust Core](https://github.com/Lithe-IDEA/Lithe-core-rust)** owns all shared rules and state machines via a typed JSON C ABI; plugins and their [contracts/SDKs](https://github.com/Lithe-IDEA/Lithe-core-rust/tree/main/shared/plugins) live separately, and installed bundles remain read-only at runtime for safe differential updates.

```mermaid
flowchart TB
    accTitle: Lithe desktop architecture and plugin boundaries
    accDescr: The Viva client calls Rust Core through a Go bridge and uses native adapters to connect independently distributed plugins and upstream tools.

    subgraph desktop_client["Lithe desktop client · desktop/ (Viva / Go)"]
        workbench["Viva workbench and native editor"]
        core_bridge["Typed Go bridge"]
        native_adapters["Platform and plugin I/O adapters<br/>macOS · Windows · Linux"]
        workbench --> core_bridge
        workbench --> native_adapters
        native_adapters --> core_bridge
    end

    rust_core["Rust Core · separate repository<br/>Shared rules, models, state machines & contracts"]
    marketplace["Lithe Store<br/>Marketplace index"]
    plugin_packages["Plugin packages · separate repositories<br/>Declarations, resources & Node / Java / Rust backends"]
    upstream_tools["Upstream tools<br/>Language servers, build tools, debuggers"]

    core_bridge -->|JSON C ABI| rust_core
    marketplace -->|On-demand install| plugin_packages
    native_adapters -->|Declarations and protocols| plugin_packages
    plugin_packages -->|Connect or launch on demand| upstream_tools
```

### Build & Validate

Building requires the Go toolchain pinned in `desktop/go.mod`, Rust/Cargo, and native platform dependencies (Xcode Command Line Tools on macOS; see [Desktop CI](./.github/workflows/desktop-ci.yml) for Windows and Linux). The `replace` directive in `desktop/go.mod` pins the Viva fork and revision.

Run the development build from the repository root (automatically prepares and links the pinned Rust Core):

```bash
./scripts/desktop/desktop-go.sh run ./cmd/lithe
```

Package the native installer (outputs to `dist/desktop/<os>-<arch>/` by default):

```bash
./scripts/desktop/package-desktop.sh
```

Run [focused checks](./docs/development/desktop-getting-started.md#九提交前检查) locally (replace `./internal/i18n` with the affected package). [Desktop CI](./.github/workflows/desktop-ci.yml) runs the full suite.

```bash
./scripts/desktop/desktop-go.sh test ./internal/i18n
./scripts/desktop/verify/verify-runtime-bundle-immutability.sh
node scripts/i18n/verify-app-language-localization.mjs
node scripts/i18n/generate-i18n.mjs --check
./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh
```

- Validate plugin contract and SDK changes in [Lithe-core-rust](https://github.com/Lithe-IDEA/Lithe-core-rust), and plugin tests in their own repositories.
- See [Contributing](./CONTRIBUTING.md) for PR evidence, independent review and merge checks. [AGENTS.md](./AGENTS.md) directs coding agents to the relevant development rules.

</details>

---

## Project Support

### ❤️ Sponsors

<p align="center">
  <a href="https://www.fastaitoken.com/">
    <img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/sponsors/fastai-qrcode.png" width="720" alt="FastAI Token community chat group QR code">
  </a>
</p>
<p align="center">
  <a href="https://www.fastaitoken.com/"><strong>FastAI</strong></a><br>
  FastAI provides convenient relay access to a range of leading large language models, making it easier to connect AI capabilities to everyday development workflows. Its support helps Lithe continue improving its AI-assisted experience. Thank you to FastAI for supporting this project! Scan the QR code above to join the FastAI Token community chat group #2 (group ID: 1073874006).
</p>

<p align="center">
  <a href="https://pateway.ai/?ch=68i69k">
    <img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/sponsors/patewayai-banner-en.png" width="720" alt="PatewayAI">
  </a>
</p>
<p align="center">
  Special thanks to PatewayAI for sponsoring this project!<br>
  PatewayAI focuses on premium official-source API relay, supporting Claude, GPT, and leading Chinese models with transparent billing and enterprise-level services.<br>
  Economy mode rates are as low as 5% of official pricing. <a href="https://pateway.ai/?ch=68i69k">Sign up for trial credits</a>, earn free credits in periodic campaigns, and receive mutual referral bonuses of up to $150 USD.
</p>

<a href="mailto:2188718831@qq.com">Want to be featured below?</a>

<table>
  <tr>
    <td width="112" align="center">
      <a href="https://timicc.com">
        <img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/sponsors/timicc.png" width="64" alt="TIMI CC">
      </a>
    </td>
    <td>
      <a href="https://timicc.com"><strong>TIMI CC</strong></a> is an enterprise AI relay platform focused on stability and service quality, providing fast, reliable model access for leading AI coding tools such as Claude Code and Codex.
    </td>
  </tr>
  <tr>
    <td width="112" align="center">
      <a href="https://zeusnorun.com/register?ref=AZD4UMG9">
        <img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/sponsors/zeus.png" width="64" alt="Zeus">
      </a>
    </td>
    <td>
      <a href="https://zeusnorun.com/register?ref=AZD4UMG9"><strong>Zeus</strong></a> provides GPT, Claude, Grok, and GPT Image relay access at rates as low as 0.08×, with invoicing, corporate payment support, and free Fast mode enabled across all GPT models!
    </td>
  </tr>
  <tr>
    <td width="112" align="center">
      <a href="https://codezsy.com/register?aff=fDyA">
        <img src="https://raw.githubusercontent.com/zwenooo/z/main/logo/codez-logo-bq.png" width="64" alt="CodeZ relay service">
      </a>
    </td>
    <td>
      <a href="https://codezsy.com/register?aff=fDyA"><strong>CodeZ</strong></a> provides stable relay access to GPT-family models for integrating model APIs into tools and projects. Thank you to CodeZ for supporting Lithe!
    </td>
  </tr>
  <tr>
    <td width="112" align="center">
      <a href="https://www.qiniu.com/">
        <picture>
          <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/sponsors/qiniu-dark.png">
          <source media="(prefers-color-scheme: light)" srcset="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/sponsors/qiniu-light.png">
          <img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/sponsors/qiniu-light.png" width="64" alt="Qiniu Cloud">
        </picture>
      </a>
    </td>
    <td>
      <a href="https://www.qiniu.com/"><strong>Qiniu Cloud</strong></a> offers cloud storage, CDN, and LLM inference, supporting Lithe via its <a href="https://www.qiniu.com/ai-open-source-support">AI Open Source Support Program</a>. Thank you to Qiniu Cloud for supporting Lithe!
    </td>
  </tr>
</table>

### ⭐ Special Thanks

<p align="center">
  <a href="https://linux.do/">
    <img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/special-thanks/linux-do.png" width="42%" alt="LINUX DO">
  </a>
</p>

<p align="center">
  <strong>For all things AI, head to <a href="https://linux.do/">LINUX DO</a>. Wishing the community ever greater success.</strong>
</p>

### Contributors

Thank you to everyone who contributes to and improves Lithe.

<a href="https://github.com/1lck/Lithe-IDEA/graphs/contributors">
  <img src="https://raw.githubusercontent.com/1lck/Lithe-IDEA/chart-assets/contributors.svg" alt="Contributors">
</a>

### License

Lithe is licensed under the [Apache License 2.0](./LICENSE).
