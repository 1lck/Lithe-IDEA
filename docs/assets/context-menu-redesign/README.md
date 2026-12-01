# 右键菜单按 IntelliJ IDEA 重新分组测试截图

来自生产 Viva Page 的无头渲染，菜单场景窗口 1200×760、运行窗口场景 1100×720，使用隔离的临时 Git 仓库和配置。
深色使用中文、浅色使用英文。只有 `after/`，由本分支生成；改动前的菜单见设计原型和 Issue 里的截图。截图不代表
macOS/Windows 原生窗口验收。

| 场景 | 深色中文 | 浅色英文 |
| --- | --- | --- |
| 编辑器右键，展开“转到”：定义、实现、父声明一组，行、最近编辑一组，后退、前进一组；主菜单带图标和快捷键，同类项收进“复制/粘贴特殊”“选择”“查找”“折叠”“代码”“更多运行/调试”“打开于”“Git” | [截图](after/editor-goto-dark.png) | [截图](after/editor-goto-light.png) |
| 行号栏右键：切换行断点（带图标）、Git 注解与行历史、Git 更改标记开关 | [截图](after/gutter-dark.png) | [截图](after/gutter-light.png) |
| 项目树单选文件右键，展开“复制路径 / 引用”：复制路径、复制相对路径、新增的复制文件名 | [截图](after/tree-copy-path-dark.png) | [截图](after/tree-copy-path-light.png) |
| 项目树多选两个文件右键，展开“复制路径 / 引用”：复制路径（2）、复制相对路径（2），每行一个路径 | [截图](after/tree-batch-copy-path-dark.png) | [截图](after/tree-batch-copy-path-light.png) |
| 编辑器标签右键，展开“拆分”：拆分并向右移动、拆分并向下移动；其余关闭方式收进“更多关闭方式” | [截图](after/tab-split-dark.png) | [截图](after/tab-split-light.png) |
| Git 日志提交行右键，展开“复制”：新增复制提交说明；主菜单新增检出修订、新建分支… | [截图](after/log-commit-copy-dark.png) | [截图](after/log-commit-copy-light.png) |
| 插件工作流输出改为运行窗口里的“输出”标签：右侧工具窗口条上不再有“输出”“引用”“安全” | [截图](after/run-output-tab-dark.png) | [截图](after/run-output-tab-light.png) |

复验：设置 `LITHE_VISUAL_OUTPUT_DIR`，在 `desktop/` 下通过 `../scripts/desktop/desktop-go.sh test
-tags vivahead,lithevisual ./internal/workbench -run '^TestVisualContextMenus$'
-count=1 -timeout 300s` 生成前六行截图。最后一行来自同一命令改跑 `'^TestVisualPluginWorkflow$'`
生成的 `workflow-output-preview-dark-zh-Hans.png` 和 `workflow-output-preview-light-en-US.png`，复制时改名为
`run-output-tab-dark.png` 和 `run-output-tab-light.png`。
