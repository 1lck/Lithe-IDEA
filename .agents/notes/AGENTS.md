# Agent Notes 目录规则

进入 `.agents/notes/` 前必须先读取 `.agents/skills/agent-notes/SKILL.md`。
本目录只保存 Lithe 的中文 Agent 决策笔记：架构取舍、被否方案、长期约束、
验证依据和适用范围。

## 放置规则

路径表达生命周期：

- `implemented/`：已经落地、默认可信的当前决策。
- `proposed/`：尚未落地或等待确认的方案。
- `rejected/`：明确否决、但以后容易再次提出的方案。
- `archived/`：曾经有效、后来被新决策替代的历史决策。

生命周期下只使用这些分类：

- `architecture`
- `bug-fix`
- `feature`
- `process`
- `simplification`
- `testing`

Note 文件名使用首次提出日期和英文 slug：

```text
yyyy-mm-dd-topic.md
```

## 读取规则

默认只读取 `implemented/` 中与当前任务相关的 Note。只有设计新方案时读取
`proposed/`，只有排查重复方案或选型时读取 `rejected/`，默认不读取
`archived/`。

不要启动任务时全文读取本目录。先看代码入口附近的 Note 反向引用，再按
关键词检索最窄范围。`implemented/` 中 Viva 迁移前的早期笔记若提到已删除旧目录
（如 `macos/Sources/`、`windows/tauri/`），只取架构决策，不把旧路径当作现行代码。

## 写入规则

- 正文必须使用中文。
- 每篇新 Note 在状态行后先写 `## 先说结论`，用 2～4 句话说明最终决定
  和对开发者的直接影响。先让人读懂，再补充实现细节。
- 第一次出现的缩写、框架名或架构术语必须顺手解释；每条重要规则都要说明
  开发者应该怎么做、不要怎么做，以及违反后会有什么影响。
- 避免只写“统一、解耦、收敛、下沉、编排、归属”等抽象词。它们后面必须
  接具体对象、责任人和代码动作。
- 复杂边界至少给一个正确示例和一个错误示例；不要把 Note 写成 API 手册
  或源码复制品。
- 不放 API 参考、字段全集、发布说明、普通教程、CI 日志或一次性执行计划。
- 不创建集中索引；看板由脚本生成，不是第二份文档。
- 写完运行 `./scripts/agent-notes/verify-agent-notes.sh`。
