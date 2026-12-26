## What it does

- **Chat and terminal in one**: the chat reads the session files your CLIs write, and the Terminal view is the CLI itself. Approvals show up as cards you can answer in the chat.
- **All conversations in one list**: what waits for you, what is at work, and the rest by day, for every folder on this computer. Older conversations can be continued.
- **Usage limits**: the list shows what is left of each account's quota. A conversation that a limit stopped goes on by itself once the limit is lifted, unless you turn that off.
- **Pictures, commands and diffs** show in the conversation, and you can paste files and screenshots.

## Getting started

1. Install at least one of the CLIs and sign in to it.
2. Open a project you trust and choose **Alma** on the left tool window bar.
3. Pick a conversation, or start one with **New chat**. It opens in an editor tab; the button in its header moves it beside the editor.

## Good to know

- Models, sign-in, MCP servers and hooks are those of your own CLIs. The plugin calls no model API and does not read, store or refresh sign-in tokens.
- With herdr-core installed, a CLI keeps running after you close Lithe. Without it, closing the project ends the CLI.
- On Windows you can read conversations, but not talk to a CLI yet.
- Based on Herdr of [Alma](https://github.com/yetone/alma) (MIT License).
