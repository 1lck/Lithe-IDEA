# 编辑器可卸载模块

## 使用 GitHub 工具窗口

当前支持 Apple Silicon Mac。安装包含 GitHub 模块的桌面包后，确认 `gh` 已登录 github.com，在右侧工具窗口或命令面板打开 GitHub。输入 `owner/name`，或留空让模块识别当前仓库。可在插件管理页卸载模块。

## 单独构建与验证

先按 [GitHub 模块说明](github/README.md) 准备 Zig 和测试依赖，再从仓库根目录运行：

```sh
make -C module/github package
make -C module/github check
```

`module/github/dist/package` 和同目录下的 ZIP 是未签名开发产物。单独构建不会安装模块，也不能直接用于桌面预装。

## 随桌面打包

普通源码构建无需准备签名产物，也不会把本地开发包带入安装包。指定 `LITHE_OFFICIAL_PLUGIN_ROOT` 或 `LITHE_OFFICIAL_PLUGINS` 启用随包分发后，桌面打包脚本按 [同仓清单](official-plugins.json) 和目标平台选择模块。`localArchive` 默认相对清单目录解析，可用 `LITHE_OFFICIAL_PLUGIN_ROOT` 指定独立的已签名产物目录。例如在该目录下准备 `github/dist/package/`，并在构建环境中设置 `LITHE_PLUGIN_PUBLISHER_KEYS`（密钥 ID 到十六进制 Ed25519 公钥的 JSON 对象），然后执行：

```sh
LITHE_OFFICIAL_PLUGIN_ROOT="$PWD/.artifacts/distribution" \
  ./scripts/desktop/package-desktop.sh --arch arm64 --format app,zip --ad-hoc-sign
```

桌面应用的临时签名不能替代模块发布者签名。匹配目标的模块缺包或签名验证失败时，打包会停止。需要自选清单时，用 `LITHE_OFFICIAL_PLUGINS` 指定 JSON 文件路径。
