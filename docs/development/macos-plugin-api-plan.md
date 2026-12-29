# 桌面插件 API 原计划编号索引

提交宿主方法或通知变更时，用下表填写 PR 的“原计划编号”。此页保留原 macOS 计划的编号和路径，适用于当前 Viva 桌面端。编号划分领域，不表示协议版本、完成度、发布承诺或某个平台已经实现该能力。

- [公共 API 贡献规则](../../.agents/skills/develop-lithe/references/plugin-architecture.md)规定何时扩展、何时升版，以及如何在 Core 同步登记、契约和各 SDK。
- 查方法、能力版本和实施进度，读 [Core API 总表](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/shared/plugins/reference/api-catalog.md)与[协议更新记录](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/shared/plugins/reference/protocol-changelog.md)。审查某个桌面版本时，把链接中的 `main` 换成该版本在 [build-desktop-core.sh](../../scripts/desktop/build-desktop-core.sh) 固定的 `PINNED_CORE_REVISION`，再核对桌面注册和运行时能力。
- 查某平台实际接入和验收，见[宿主功能矩阵](platform-parity.md)。[原计划快照](https://github.com/1lck/Lithe-IDEA/blob/4ede452f4b65d627431cb067b9f91eb6395968cf/docs/development/macos-plugin-api-plan.md)保留当时的候选方案、分期、已知缺口和验收样例，供追溯历史。

## 编号与领域

| 原计划编号 | 领域 |
| --- | --- |
| API-01 | 能力发现、激活与订阅 |
| API-02 | 命令 |
| API-03 | 菜单、快捷键、上下文键、状态栏 |
| API-04 | 工作区与文档事件 |
| API-05 | 工作区上下文 |
| API-06 | 文件读取 |
| API-07 | 文件监听 |
| API-08 | 搜索 |
| API-09 | 文档与选区读取 |
| API-10 | 版本化编辑 |
| API-11 | 保存与文件变更 |
| API-12 | 多文件编辑、虚拟文档、diff |
| API-13 | 原生视图数据源、插件进程自己画的工具窗口和独立窗口 |
| API-14 | 网页消息 |
| API-15 | 打开与定位 |
| API-16 | HTML 预览与外部浏览器 |
| API-17 | 消息、选择、输入 |
| API-18 | 剪贴板、文件管理器 |
| API-19 | 设置 |
| API-20 | 存储 |
| API-21 | 凭据 |
| API-22 | 输出、日志、进度 |
| API-23 | 工具链与受管进程 |
| API-24 | 终端 |
| API-25 | 语言、语法、LSP |
| API-26 | 诊断集合 |
| API-27 | 编辑器动作、主题、装饰 |
| API-28 | 自定义编辑器 |
| API-29 | 构建、任务、测试、运行准备 |
| API-30 | 调试适配器 |
| API-31 | VCS 提供者 |
| API-32 | 服务 |
| API-33 | 项目生成器 |
| API-34 | IDE/AI/MCP |
| API-35 | 插件间调用与依赖 |
| API-36 | WASM |
| API-37 | 环境信息与语言包 |
| API-38 | 受管网络 |
| API-39 | 身份验证 |
| API-40 | 工作区 authority |
| API-41 | 激活事件与启动预算 |
| API-42 | 内置 Git 只读快照、提交信息旁边的按钮 |
| API-43 | 保存前事件 |
| API-44 | Agent 侧贡献 |
| API-45 | Agent |
