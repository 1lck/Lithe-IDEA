# 编辑器可卸载模块

## 使用 GitHub 工具窗口

模块按 macOS、Linux、Windows 的 amd64 和 arm64 分别构建；各平台的运行验证与宿主支持范围见模块说明。安装包含 GitHub 模块的桌面包后，确认 `gh` 已登录 github.com，在右侧工具窗口或命令面板打开 GitHub。输入 `owner/name`，或留空让模块识别当前仓库。可在插件管理页卸载模块。

## 单独构建与验证

先按 [GitHub 模块说明](github/README.md) 准备 Zig 和测试依赖，再从仓库根目录运行：

```sh
make -C module/github package
make -C module/github test-package
# macOS 完整验证（需配套 Core）
make -C module/github check
```

`module/github/dist/package` 和同目录下的 ZIP 是未签名开发产物。单独构建不会安装模块，也不能直接用于桌面预装。

## 本地运行时注入

在 `desktop/` 下执行 `make run`（或 `make dev`），会把 [同仓清单](official-plugins.json) 里匹配本机平台、`defaultBundled` 且带 `Makefile` 或 `scripts/build/plugin.sh` 的模块全部打包，用一次性密钥签名后注入 Dev 客户端并启动。

| 命令 | 作用 |
| --- | --- |
| `make run` | 注入全部已登记模块后启动 |
| `make run plugin=github` | 只注入指定模块，可写模块目录名或插件 ID |
| `make build-plugin` | 只构建带注入模块的客户端，不启动 |
| `NO_PLUGINS=1 make run` | 不注入模块，构建普通 Dev 客户端 |

本地只执行模块的 `package`，某个模块打包失败时给出警告并跳过它。设置了 `CI` 环境变量时改为执行模块的 `check`，任何模块失败都会中止。两种情况都经过 `bundle-plugins` 的签名与清单校验；一次性密钥只用于开发，正式发布签名仍由下面的打包流程负责。

首次启动时，宿主默认安装当前平台随包提供的全部预装模块。可在「设置 → 插件 → 已安装」逐个卸载。开发版重新构建只刷新仍有随包安装凭据的已安装副本，保留已卸载模块的标记，不覆盖手动安装的同 ID 插件。

## 随桌面打包

普通源码构建（`go build` 或 `NO_PLUGINS=1 make run`）无需准备签名产物，也不会把本地开发包带入安装包。指定 `LITHE_OFFICIAL_PLUGIN_ROOT` 或 `LITHE_OFFICIAL_PLUGINS` 启用随包分发后，桌面打包脚本按 [同仓清单](official-plugins.json) 和目标平台选择模块。`localArchive` 默认相对清单目录解析，可用 `LITHE_OFFICIAL_PLUGIN_ROOT` 指定独立的已签名产物目录。例如在该目录下准备 `github/dist/package/`，并在构建环境中设置 `LITHE_PLUGIN_PUBLISHER_KEYS`（密钥 ID 到十六进制 Ed25519 公钥的 JSON 对象），然后执行：

```sh
LITHE_OFFICIAL_PLUGIN_ROOT="$PWD/.artifacts/distribution" \
  ./scripts/desktop/package-desktop.sh --arch arm64 --format app,zip --ad-hoc-sign
```

桌面应用的临时签名不能替代模块发布者签名。匹配目标的模块缺包或签名验证失败时，打包会停止。需要自选清单时，用 `LITHE_OFFICIAL_PLUGINS` 指定 JSON 文件路径。
