## What it does

- **One list for the project**: dependencies grouped by provider, manifest and ecosystem, with search.
- **Version comparison**: the declared, locked and latest versions side by side, and whether an update is a patch, a minor or a major one.
- **Before you update**: release notes, changes and links to official security advisories, when the language plugin supplies them.

## Getting started

1. Open a project, then choose **Lithe Dependencies** on the bottom tool window bar or in the command palette.
2. Select a dependency and choose **Check for updates**. The panel names the plugin that will answer before you confirm.

## Good to know

- The data comes from language plugins. The panel stays empty until an installed language plugin supports it.
- Reading the list stays on this computer. Only a check you confirm may use the network.
- The panel does not edit your manifests or lock files, and it does not scan for vulnerabilities.
