## What it does

- **Chat**: talk to agents in the right tool window or in editor tabs, answer permission requests, and stop or continue at any time.
- **AI management**: see sessions and usage, and manage agents, skills, MCP servers and model providers in one window.
- **Commit messages**: write a commit message from your staged changes.
- **Inline edit**: generate changes for the editor's inline edit. Nothing is written to the file until you accept it.

## Getting started

1. Install the plugin of an agent you use, such as Codex or Claude Code, from Plugin Marketplace, and sign in to its CLI.
2. In the command palette, open **Agents (Lithe Agent Manager)** to chat, or **AI Management (Lithe Agent Manager)** to manage settings.
3. To use inline edit, choose this plugin under **Settings → AI → Generation**.

## Good to know

- This plugin contains no agent and no model. Chat needs an agent plugin. Commit messages and inline edit use a model provider you add, and need no agent plugin.
- When you update from a Lithe with built-in AI, the first start imports your providers, keys and settings. The original files stay as they are.
- An idle chat closes its CLI to free memory and reconnects when you continue.
- Uninstalling removes the providers, keys and settings this plugin saved. The CLIs keep their own records.
