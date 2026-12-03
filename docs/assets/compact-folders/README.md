# 压缩中间文件夹（#2641）无头测试截图

来自生产 Viva Page 的无头渲染（1000×640，缩放 1）。项目由测试在临时目录中创建：`src/main/java/com/lithe`、`src/test/java/com/lithe` 是只含一个文件夹的文件夹链，项目树截图里 `src/main/java` 被标记为源代码目录（sources）。Core 是 `scripts/desktop/build-desktop-core.sh` 固定的修订，没有安装任何插件。截图覆盖浅色与深色主题、中文与英文界面，用于确认：

- 项目树全部展开后，未标记的 `test/java/com/lithe` 显示为一行，缩进只比上一级多一级，链里的文件再多一级；被标记为源代码目录的 `java` 照 IntelliJ IDEA 的做法自成一行，它里面只继承底色的 `com/lithe` 仍合并成一行；项目工具窗口标题栏的“…”（视图选项）菜单里“压缩中间文件夹”处于勾选状态；
- 取消勾选后每个文件夹各占一行，层级照常缩进；
- Commit 窗口按目录分组时，暂存的 `src` 下的中间文件夹同样合并成 `java/com/lithe`、`test/java/com/lithe` 各一行（`main` 里还有 `resources`，不参与合并；Commit 窗口只按改动路径分组，不读目录标记），视图选项菜单里的同一个开关处于勾选状态。

截图不代表 macOS/Windows 原生窗口验收。

| 场景 | 浅色主题 | 深色主题 |
| --- | --- | --- |
| 项目树，开启（中文） | [浅色中文](compact-folders-tree-on-light-zh-Hans.png) | [深色中文](compact-folders-tree-on-dark-zh-Hans.png) |
| 项目树，开启（英文） | [浅色英文](compact-folders-tree-on-light-en-US.png) | [深色英文](compact-folders-tree-on-dark-en-US.png) |
| 项目树，关闭（中文） | [浅色中文](compact-folders-tree-off-light-zh-Hans.png) | [深色中文](compact-folders-tree-off-dark-zh-Hans.png) |
| 项目树，关闭（英文） | [浅色英文](compact-folders-tree-off-light-en-US.png) | [深色英文](compact-folders-tree-off-dark-en-US.png) |
| Commit 窗口（中文） | [浅色中文](compact-folders-commit-light-zh-Hans.png) | [深色中文](compact-folders-commit-dark-zh-Hans.png) |
| Commit 窗口（英文） | [浅色英文](compact-folders-commit-light-en-US.png) | [深色英文](compact-folders-commit-dark-en-US.png) |

复验：从仓库根目录设置绝对路径 `LITHE_VISUAL_OUTPUT_DIR="$(pwd)/docs/assets/compact-folders"`，通过
`scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual ./internal/workbench -run '^TestVisualCompactFolders$' -count=1 -timeout 180s` 生成。
