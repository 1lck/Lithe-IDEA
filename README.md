# Lithe-IDEA Assets Branch

This orphan branch stores documentation images, README media, and PR visual review screenshots so that `main` stays free of binary image assets.

## Layout

- `docs/assets/` — README media (`contact/`, `screenshots/`, `sponsors/`, `special-thanks/`) and historical PR/feature visual captures
- `docs/visual-qa/` — Historical visual QA captures
- `pr/<pr-or-topic>/` — Recommended location for new PR visual review screenshots

## Referencing Images in PRs or Docs

Use the raw GitHub URL pointing to the `assets` branch:

```markdown
![description](https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/pr/<topic>/<file>.png)
```
