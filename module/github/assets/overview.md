## What it does

- **Sidebar**: lists pull requests and issues. Search, sort, filter by author, repository, review state and label, or switch to a common view such as the ones that need your review.
- **Reading page**: select an item to read its description, activity, code, checks and artifacts in the central editor. Show code side by side or unified, commit by commit, and mark files as viewed.
- **Act on it**: comment, approve, request changes, convert to draft, close, check out a branch, or merge after a confirmation.
- **AI review**: select several pull requests and let an agent review them with your own instructions and reply format. Read and edit the result first, or have it posted as a comment automatically. You can also ask about a pull request, or have an agent explain or fix it.
- **Create pull requests**: compare remote branches first, publish the current branch, then open a pull request or a draft.

## Getting started

1. Open a project, then choose **GitHub** on the right tool window bar or in the command palette.
2. Open **GitHub account** under **More actions**, choose **Sign in with GitHub** and enter the code shown at `github.com/login/device`.
3. The repository is detected from the project's `origin`. To see another one, add `owner/name` in the source menu.

## Good to know

- Only github.com is supported. The GitHub CLI is not needed.
- The sign-in is kept in secure storage that belongs to this plugin. Signing out here does not affect other GitHub clients.
- AI review needs the Lithe Agent Manager module and an agent plugin. The pull request is sent to the model service that agent uses.
- Publishing a branch never force-pushes.
