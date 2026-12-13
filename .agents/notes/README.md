# Lithe Agent Notes

这里是 Lithe 给 Agent 和开发者共同维护的工程决策库。它替代过去容易过期的
架构说明散文，只记录会影响后续实现判断的内容：为什么这样做、放弃了什么、
怎么证明仍然成立、适用于哪些代码路径。

每篇新 Note 都采用“先讲人话，再讲技术”的写法：先用几句话告诉读者最终
决定和开发影响，再解释边界、例外、代码位置和验证方式。Note 的目标不是
让读者显得专业，而是让不了解全部背景的开发者也能据此做出正确修改。

## 目录

```text
.agents/notes/
├── implemented/    # 已落地，默认读取
├── proposed/       # 提案中，设计新方案时读取
├── rejected/       # 已否决，避免重复踩坑时读取
└── archived/       # 已归档，默认不读取
```

每个生命周期目录下再按类型分组：

```text
architecture/
bug-fix/
feature/
process/
simplification/
testing/
```

## 使用方式

修改代码前，不要全文读取所有 Note。推荐流程：

1. 查看相关代码入口附近是否有 `// Note:` 反向引用。
2. 按任务关键词检索 `.agents/notes/implemented/`。
3. 做新方案时再查看 `.agents/notes/proposed/`。
4. 遇到看似熟悉但可能被否过的方案时查看 `.agents/notes/rejected/`。

笔记记录的是决策依据。重跑验证前，按[当前开发规范](../skills/develop-lithe/SKILL.md)核对命令、构建标签和测试名称。评审与合入按[贡献流程](../../CONTRIBUTING.md)取证，工程看板只用于查找关联记录。

本地校验笔记结构和路径可运行下列命令。

```bash
./scripts/agent-notes/verify-agent-notes.sh
```

仅查看本地资料可运行 `node scripts/agent-notes/build-agent-notes-board.mjs --offline`，没有缓存时 PR 与 Issue 列表可能为空。需要刷新跨仓库数据时启动本地看板，用完关闭服务。

```bash
node scripts/agent-notes/serve-agent-notes-board.mjs --open
```

看板是从 Note 和 GitHub 数据生成的只读视图，不要手写或提交生成的站点。

在线查看（快照：每次桌面端发版后重新生成，每 6 小时检查一次、有变化才重新生成，也可以在页面右上角点“更新快照”手动运行）：

[工程看板](https://1lck.github.io/Lithe-IDEA/)

该链接使用 GitHub Pages 默认地址，不依赖项目自有域名。
