# Markdown Studio

Native Viva-rendered Markdown preview and editing module incubated under `module/markdown/` to evolve independently of the Lithe host and eventually replace the WebView-based preview.

## Capabilities

- Native code block header with declared language label, collapse/expand, complete code copy, block-local line numbers, soft-wrap toggle with horizontal scrolling, and a read-only full-screen code reader (`#3331`).
- Runs in its own `processView` process so rendering and crash isolation stay decoupled from the main workbench.
