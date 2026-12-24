# Agent 笔记：桌面端只支持四个平台

状态：已实现

## 先说结论

Lithe 桌面端只构建和发布四个平台：macOS arm64、macOS amd64、Windows amd64、Linux amd64。Linux arm64 从下一个版本起停发，最后一个带它的版本是 0.8.39；Windows arm64 从来没有发布过，只在随包插件的 CI 里构建，这部分也停掉。

开发者需要记住两件事：新增平台任务、插件登记或安装包时只加这四个；看到仓库里剩下的 ARM64 代码，先对照下面的保留清单，不要当成遗漏删掉。

## 问题

Linux arm64 每次发版和每天的 AutoBuild 都要多打一个包，`main` 每换一次 Core 固定版本还要在 ARM runner 上多编一份 Core。随包插件的 CI 在六个平台上各打一次包，其中 Windows arm64 的产物没有任何安装包使用。

用的人很少：到 2026-12-24，0.8.39 的 Linux arm64 包下载 19 次，Linux amd64 41 次，Windows 193 次。下载数包含补丁，也可能包含镜像同步，只能看大致比例。

## 决策

1. 四个平台的唯一清单是 `scripts/ci/common/desktop-packages.mjs`。Desktop Release 和 AutoBuild 都从它生成任务，并按它核对 7 个安装包。
2. 随包插件在 `module/official-plugins.json` 里只登记这四个目标，`native-modules.yml` 也只跑这四个。
3. `package-desktop.sh` 在 Windows 和 Linux 上只接受 amd64。`scripts/install/linux.sh` 在其他架构上拒绝安装，但仍能卸载。
4. 以下 ARM64 部分保留，它们服务的不是这两个停掉的平台：
   - **远程工作区服务的 Linux arm64 版本和它的 CI**（`desktop-remote-server.yml`、`build-remote-server.sh`）。它运行在用户连接的服务器或容器里，例如 Apple 芯片 Mac 上的 Linux 容器，与桌面端装在哪里无关。
   - **`conpty/arm64/OpenConsole.exe`**。Windows on ARM 会模拟运行 x64 的 Lithe，控制台宿主必须跟随系统内核。
   - **`desktop-go.sh` 的 `linux:arm64` 映射**。在 arm64 Linux 上仍可从源码编译、测试和运行，但没有随包插件，也不能打包。
   - **随包模块自己的打包脚本和测试夹具**。它们按本机架构工作，macOS 仍需要 arm64 分支。

## 考虑过的备选方案

### 只停 Windows arm64，继续发 Linux arm64

不影响现有用户，但维护者确认只支持四个平台，而且 Linux arm64 占用的发版和缓存任务更多。

### 连远程工作区服务的 arm64 版本一起删

会让连接 ARM 服务器和 ARM 容器的用户无法使用远程开发。这个版本由 amd64 runner 交叉编译，只有冒烟测试用 ARM runner，省下的时间很少。

## 后果

- 收益：每次发版和每天的 AutoBuild 少一个打包任务，换 Core 固定版本时少编一份，随包插件的 CI 从六个任务减到四个。
- 代价：已经安装 Linux arm64 版本的用户收不到新版本。更新清单里不再有他们的平台，自动检查只写日志，手动检查会显示没有适合当前平台的下载。旧版本留在 GitHub Release，可以继续使用。
- `linux.sh` 从 `main` 直接下载执行，所以停止安装在合入时立即生效，不等下一次发版。
- 要恢复某个平台时，先在 `desktop-packages.mjs` 加一行，再补插件登记、`native-modules.yml`、编 Core 的任务和安装脚本，测试会指出漏掉的地方。

## 验证

- `node --test scripts/ci/common/desktop-packages.test.mjs`：四个目标、7 个安装包，拒绝 Windows 和 Linux 的 arm64。
- `node --test scripts/ci/desktop-release/publish-update-feed.test.mjs`：上一版更新清单里还有 Linux arm64 时，新版本照常发布，不为它生成补丁。
- `node --test scripts/install/linux.test.mjs`：aarch64 上拒绝安装，仍能卸载。
- `python3 module/terminal-motty/tests/test_package.py`：终端模块恰好登记四个目标。

## 适用范围

- `scripts/ci/common/desktop-packages.mjs`
- `scripts/ci/desktop-release/official_plugins.py`
- `scripts/desktop/package-desktop.sh`
- `scripts/install/linux.sh`
- `module/official-plugins.json`
- `.github/workflows/native-modules.yml`
- `.github/workflows/desktop-core-cache.yml`
- `desktop/internal/localshell/conpty/`
