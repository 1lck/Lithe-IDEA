import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import test from "node:test";
import parser from "../../agent-notes/agent-notes-parser.mjs";

const root = resolve(import.meta.dirname, "../../..");
const markdown = (directory) => readdirSync(resolve(root, directory), { recursive: true })
  .filter((name) => name.endsWith(".md"))
  .map((name) => directory + "/" + name.replaceAll("\\", "/"));
const skills = markdown(".agents/skills");

function targets(file) {
  const contents = readFileSync(resolve(root, file), "utf8");
  const prose = parser.proseLines(contents).join("\n").replace(/<!--[\s\S]*?-->/g, "");
  return parser.markdownLinks(prose).map((href) => ({
    href, path: resolve(root, dirname(file), decodeURI(href.split("?")[0])),
  }));
}

test("AGENTS.md routes every repository Skill", { timeout: 5_000 }, () => {
  const routes = new Set(targets("AGENTS.md").map((link) => link.path));
  for (const skill of skills.filter((file) => file.endsWith("/SKILL.md"))) {
    assert.ok(routes.has(resolve(root, skill)), "missing Skill entry in AGENTS.md: " + skill);
  }
});

test("links from Skills and current contributor guides survive moves and deletions", { timeout: 5_000 }, () => {
  const guides = [
    "AGENTS.md", "CLAUDE.md", "README.md", "README.zh-CN.md", "CONTRIBUTING.md",
    ".github/pull_request_template.md", "shared/i18n/README.md", "docs/ci-builds.md",
    "docs/releases/TEMPLATE.md", ...markdown("docs/development"), ...skills,
  ];
  const missing = guides.flatMap((file) => targets(file)
    .filter(({ path }) => !existsSync(path))
    .map(({ href }) => file + " -> " + href));
  assert.deepEqual(missing, []);
});
