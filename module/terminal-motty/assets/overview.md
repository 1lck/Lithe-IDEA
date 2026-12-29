## What it does

- **Native drawing**: the terminal is drawn by Lithe's own interface, without a web view, and follows the workbench theme.
- **Local and remote**: the same terminal is used for shells on this computer and for remote projects.
- **Everyday interaction**: selection and copy, mouse reporting, clickable links and input methods.

## Getting started

1. Open the terminal tool window as usual. The plugin supplies the terminal inside it.
2. Set the font, size, weight, line height and ligatures in **Settings → Tools → Terminal**.

## Good to know

- Lithe starts the shell and owns the connection. The plugin only shows the session and sends your input.
- Finding text in the output and inline images are not supported yet.
- The engine is ported from [Motty](https://github.com/t8y2/motty), an open source project under Apache-2.0.
