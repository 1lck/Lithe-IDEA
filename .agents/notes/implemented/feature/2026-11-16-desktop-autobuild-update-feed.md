# Agent 笔记：AutoBuild 更新源与预发布版本号

状态：已实现

## 先说结论

AutoBuild 的包带统一的 UTC 时间后缀，客户端能区分同一基础版本的两次构建。滚动预发布版 `desktop-AutoBuild` 保存安装包，`desktop-update-feed` 中的 `autobuild.json`、`autobuild.json.sig` 和 `autobuild.notes.md` 分别提供清单、签名和说明。渠道切换和回到正式版的比较规则见[更新渠道与更新对话框](2026-11-15-desktop-update-channels-and-dialog.md)。

## 问题

沿用 `desktop/viva.toml` 的纯数字版本时，每天打包都可能得到相同版本，客户端无法发现更新。系统版本字段也有不同限制，打包后再改已经签名的内容会破坏签名。滚动发布还可能在新清单生效前删掉旧清单依赖的字节。

## 决策

- 工作流的 `prepare` 从基础版本和本次运行的时间生成 `<基础版本>-autobuild.<YYYYMMDDHHMMSS>`，所有目标复用这个版本和源码提交。相同提交已经完整发布时可以跳过构建。
- 使用 `desktop/go.mod` 固定的 [Viva fork](https://github.com/Lithe-IDEA/Lithe-viva) 打包，在签名前通过 `--app-version` 指定完整版本。macOS 和 Windows 保留数字系统字段，完整版本分别写进 `VivaUpdateVersion` 和 Windows 产品版本字符串。deb 和 rpm 用 `~autobuild.` 表达预发布顺序。
- 先按版本名上传新包，保留当前清单引用的旧包。按同渠道已发布清单逐架构取回旧归档，核验摘要后生成补丁。取不到有效基线的目标使用完整包。
- `publish` 中只有签名步骤接收 `VIVA_UPDATE_KEY`。补丁只生成一次：先用 `viva feed` 写出 GitHub 的清单，再由 `desktop/cmd/mirror-update-feed` 把下载地址换成 CNB 的并重新签名。发布补丁后再更新说明、清单与签名。发布脚本还按内容摘要保存恢复文件，替换中断后可找回配对的清单和签名，仍须验签。

## 考虑过的备选方案

- 第四段数字容易映射到 Windows，但无法表达“同一基础版本的预发布早于正式版”，也不符合三段版本的比较规则。
- 每次把时间写进 PATCH 会占用正式版的版本空间，用户切回正式版时可能一直等不到更高版本。
- 为 CNB 再运行一次 `viva feed` 会把所有补丁重新计算一遍。两个渠道的包和补丁字节相同，只有地址不同。0.9.0 正式版因此在这一步用了 26 分 30 秒，整个作业离 30 分钟上限约 1 分钟。
- 在 Lithe 里重写打包结果会破坏签名。由 [Viva 打包器](https://github.com/Lithe-IDEA/Lithe-viva/pull/94)处理格式差异，应用与 CLI 使用同一固定版本。

## 后果

同一渠道可以连续更新，客户端还能按基础版本等待下一次正式发布。旧的纯数字 AutoBuild 可能需要手动安装一次。发布过程需要保留仍在使用的资产，镜像落后时也要保护镜像清单引用的内容。缺少签名私钥时仅有安装包并不代表客户端已经收到更新。

## 验证

- 运行 `node --test --test-timeout=60000 scripts/ci/desktop-autobuild/{package-autobuild,feed-state}.test.mjs scripts/ci/desktop-release/publish-update-feed.test.mjs`，核对版本、一致性检查、补丁基线及中断恢复。
- 运行 `go -C desktop test ./cmd/mirror-update-feed`，核对镜像清单只有地址不同且签名有效。
- 运行 `scripts/desktop/verify/verify-runtime-bundle-immutability.sh`，确认已安装包的源基线受保护。
- 发行验收另需在真实包上核对系统版本、签名和公证。连续两次构建间检查发现、下载、安装、无补丁时完整包回退，核对说明首行与清单的版本一致，再验证切回正式版的两种选择。脚本测试无法替代这些操作。

## 适用范围

- `.github/workflows/desktop-autobuild.yml`
- `scripts/ci/desktop-autobuild/`
- `scripts/ci/common/publish-desktop-feed.sh`
- `desktop/cmd/mirror-update-feed/`
- `scripts/desktop/package-desktop.sh`
- `desktop/viva.toml`
- `desktop/go.mod`
