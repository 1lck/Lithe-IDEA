import assert from "node:assert/strict";
import { test } from "node:test";
import { cp, mkdir, mkdtemp, readFile, writeFile, rm, rename } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import {
  ROOT,
  generate,
  loadContract,
  parseJSON,
  planGeneration,
  resolveMessage,
} from "./generate-i18n.mjs";
import { verifyLocalization } from "./verify-app-language-localization.mjs";
import { analyzeGoLocalization } from "./go-localization-ast.mjs";

async function fixture(t) {
  const root = await mkdtemp(path.join(os.tmpdir(), "lithe-i18n-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  await mkdir(path.join(root, "shared"), { recursive: true });
  await cp(path.join(ROOT, "shared/i18n"), path.join(root, "shared/i18n"), { recursive: true });
  await mkdir(path.join(root, "desktop/internal/i18n"), { recursive: true });
  await mkdir(path.join(root, "scripts/i18n"), { recursive: true });
  for (const name of ["generate-i18n.mjs", "go-localization-ast.mjs", "verify-app-language-localization.mjs"])
    await cp(path.join(ROOT, "scripts/i18n", name), path.join(root, "scripts/i18n", name));
  await generate(root);
  return root;
}
async function edit(root, file, change) {
  const target = path.join(root, file);
  const json = JSON.parse(await readFile(target, "utf8"));
  change(json);
  await writeFile(target, `${JSON.stringify(json, null, 2)}\n`);
}
async function addLocale(root) {
  await edit(root, "shared/i18n/manifest.json", (manifest) =>
    manifest.locales.push({
      id: "ja-JP",
      title: "日本語",
      macos: "ja",
      swiftCase: "japanese",
      fallback: "zh-CN",
      coverage: "fallback",
    }),
  );
  await writeFile(
    path.join(root, "shared/i18n/locales/ja-JP.json"),
    JSON.stringify({ messages: { "ui.save": "保存する" } }),
  );
}

async function featureFixture(t) {
  const root = await mkdtemp(path.join(os.tmpdir(), "lithe-i18n-feature-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  await mkdir(path.join(root, "shared/i18n/locales"), { recursive: true });
  await mkdir(path.join(root, "desktop/internal/i18n"), { recursive: true });
  await cp(path.join(ROOT, "shared/i18n/manifest.json"), path.join(root, "shared/i18n/manifest.json"));
  await writeFile(path.join(root, "shared/i18n/messages.json"), JSON.stringify({
    schemaVersion: 1,
    messages: [{ id: "fixture.base", description: "Base catalog fixture.", platforms: ["desktop"] }],
  }));
  const manifest = JSON.parse(await readFile(path.join(root, "shared/i18n/manifest.json"), "utf8"));
  for (const locale of manifest.locales)
    await writeFile(path.join(root, `shared/i18n/locales/${locale.id}.json`), JSON.stringify({
      messages: { "fixture.base": "Base" },
    }));
  return root;
}

function featureCatalog(id = "fixture.feature") {
  return {
    schemaVersion: 1,
    messages: [{ id, description: "Feature catalog fixture.", platforms: ["desktop"], parameters: { dependency: "string" } }],
    locales: {
      "en-US": { [id]: "{dependency} is ready" },
      "zh-CN": { [id]: "{dependency} 已就绪" },
    },
  };
}

async function writeFeature(root, name, feature) {
  await mkdir(path.join(root, "shared/i18n/features"), { recursive: true });
  await writeFile(path.join(root, `shared/i18n/features/${name}.json`), JSON.stringify(feature));
}

test("source trees without a features directory preserve their generated output", { timeout: 15000 }, async (t) => {
  const root = await featureFixture(t);
  const before = await planGeneration(root);
  assert.deepEqual(before.contract.messages.map((message) => message.id), ["fixture.base"]);
  await mkdir(path.join(root, "shared/i18n/features"));
  assert.deepEqual((await planGeneration(root)).outputs, before.outputs);
});

test("feature catalogs generate deterministically without rewriting base sources", { timeout: 15000 }, async (t) => {
  const root = await featureFixture(t);
  const sources = ["messages.json", "locales/en-US.json", "locales/zh-CN.json"];
  const before = await Promise.all(sources.map((file) => readFile(path.join(root, "shared/i18n", file), "utf8")));
  await writeFeature(root, "zeta", featureCatalog("fixture.zeta"));
  await writeFeature(root, "alpha", featureCatalog("fixture.alpha"));
  const first = await planGeneration(root);
  const desktop = first.outputs.get("desktop/internal/i18n/shared.generated.go");
  assert.match(desktop, /fixture\.alpha/);
  assert.match(desktop, /\{dependency\} 已就绪/);
  await rename(path.join(root, "shared/i18n/features/alpha.json"), path.join(root, "shared/i18n/features/zz-alpha.json"));
  assert.deepEqual((await planGeneration(root)).outputs, first.outputs);
  await generate(root);
  await generate(root, true);
  assert.deepEqual(await Promise.all(sources.map((file) => readFile(path.join(root, "shared/i18n", file), "utf8"))), before);
});

test("feature catalogs cannot shadow base or other feature ownership", { timeout: 15000 }, async (t) => {
  const cases = [
    ["duplicate base declaration", async (root) => writeFeature(root, "feature", featureCatalog("fixture.base")), /semantic keys must be unique/],
    ["duplicate feature declaration", async (root) => {
      await writeFeature(root, "one", featureCatalog());
      await writeFeature(root, "two", featureCatalog());
    }, /semantic keys must be unique/],
    ["base translation overwrite", async (root) => {
      await writeFeature(root, "feature", featureCatalog());
      await edit(root, "shared/i18n/locales/en-US.json", (catalog) => {
        catalog.messages["fixture.feature"] = "Existing {dependency}";
      });
    }, /duplicate translation fixture\.feature/],
    ["translation owned by another feature", async (root) => {
      await writeFeature(root, "one", featureCatalog());
      const feature = featureCatalog("fixture.other");
      feature.locales["en-US"]["fixture.feature"] = "Borrowed {dependency}";
      await writeFeature(root, "two", feature);
    }, /unknown field fixture\.feature/],
  ];
  for (const [name, arrange, error] of cases)
    await t.test(name, { timeout: 1000 }, async (t) => {
      const root = await featureFixture(t);
      await arrange(root);
      await assert.rejects(loadContract(root), error);
    });
});

test("feature catalogs retain schema, locale, coverage and parameter validation", { timeout: 15000 }, async (t) => {
  const cases = [
    ["unknown top-level field", (feature) => { feature.override = true; }, /unknown field override/],
    ["unsupported schema", (feature) => { feature.schemaVersion = 2; }, /unsupported feature catalog/],
    ["unknown message field", (feature) => { feature.messages[0].extra = true; }, /unknown field extra/],
    ["unknown locale", (feature) => { feature.locales["xx-XX"] = {}; }, /unknown field xx-XX/],
    ["translation outside the feature", (feature) => { feature.locales["en-US"]["fixture.base"] = "Base"; }, /unknown field fixture\.base/],
    ["missing complete locale", (feature) => { delete feature.locales["zh-CN"]; }, /incomplete translation coverage/],
    ["missing complete translation", (feature) => { feature.locales["zh-CN"] = {}; }, /incomplete translation coverage/],
    ["non-text translation", (feature) => { feature.locales["en-US"]["fixture.feature"] = 42; }, /must be nonempty text/],
    ["missing parameter", (feature) => { feature.locales["en-US"]["fixture.feature"] = "Ready"; }, /placeholder names differ/],
    ["unknown parameter", (feature) => { feature.locales["en-US"]["fixture.feature"] = "{other} is ready"; }, /unknown placeholder/],
    ["alias outside declared platform", (feature) => { feature.messages[0].macos = { key: "%@ is ready", arguments: ["dependency"] }; }, /macOS alias outside scope/],
  ];
  for (const [name, mutate, error] of cases)
    await t.test(name, { timeout: 1000 }, async (t) => {
      const root = await featureFixture(t);
      const feature = featureCatalog();
      mutate(feature);
      await writeFeature(root, "feature", feature);
      await assert.rejects(loadContract(root), error);
    });
});

test("feature JSON rejects duplicate keys including escaped spellings", { timeout: 1000 }, async (t) => {
  const root = await featureFixture(t);
  await mkdir(path.join(root, "shared/i18n/features"));
  await writeFile(path.join(root, "shared/i18n/features/duplicate.json"),
    '{"schemaVersion":1,"messages":[],"locales":{"en-US":{"fixture.value":"First","fixture.\\u0076alue":"Second"}}}');
  await assert.rejects(loadContract(root), /duplicate JSON key fixture\.value/);
});

test("desktop lookups use feature declarations with unchanged parameter checks", { timeout: 15000 }, async (t) => {
  const root = await featureFixture(t);
  await writeFeature(root, "feature", featureCatalog());
  await mkdir(path.join(root, "scripts/i18n"), { recursive: true });
  for (const name of ["generate-i18n.mjs", "go-localization-ast.mjs", "verify-app-language-localization.mjs"])
    await cp(path.join(ROOT, "scripts/i18n", name), path.join(root, "scripts/i18n", name));
  const sample = path.join(root, "desktop/internal/i18n/sample.go");
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });
  await writeFile(sample, 'package i18n\nvar s = SharedFormat(language, "fixture.feature", map[string]string{"dependency": value})\n');
  const valid = verify();
  assert.equal(valid.status, 0, `${valid.error ?? ""}\n${valid.stderr}`);
  await writeFile(sample, 'package i18n\nvar s = Shared(language, "fixture.feature")\n');
  assert.match(verify().stderr, /desktop key requires SharedFormat/);
  await writeFile(sample, 'package i18n\nvar s = SharedFormat(language, "fixture.feature", map[string]string{"wrong": value})\n');
  assert.match(verify().stderr, /desktop SharedFormat parameters differ/);
});

test(
  "checked-in generation is current and checking never changes bytes",
  { timeout: 15000 },
  async () => {
    const { outputs } = await planGeneration();
    await generate(ROOT, true);
    for (const [relative, expected] of outputs)
      assert.equal(await readFile(path.join(ROOT, relative), "utf8"), expected);
  },
);

test(
  "Git Windows checkout preserves generated bytes with autocrlf enabled (integration)",
  { timeout: 15000 },
  async (t) => {
    const root = await fixture(t);
    await cp(path.join(ROOT, ".gitattributes"), path.join(root, ".gitattributes"));
    const { outputs } = await planGeneration(root);
    for (const args of [
      ["init", "--quiet"],
      ["config", "core.autocrlf", "true"],
      ["add", "--", ".gitattributes", ...outputs.keys()],
      ["checkout-index", "--all", "--force"],
    ]) {
      const result = spawnSync("git", args, { cwd: root, encoding: "utf8", timeout: 5000 });
      assert.equal(result.status, 0, `${result.error ?? ""}\n${result.stderr}`);
    }
    await generate(root, true);
    for (const [relative, expected] of outputs)
      assert.equal(await readFile(path.join(root, relative), "utf8"), expected);
  },
);

test(
  "duplicate JSON keys include escaped spellings and nested overrides",
  { timeout: 1000 },
  () => {
    assert.throws(
      () => parseJSON('{"ui.save":1,"ui.\\u0073ave":2}', "fixture"),
      /duplicate JSON key ui.save/,
    );
    assert.throws(
      () => parseJSON('{"overrides":{"macos":{"x":1,"x":2}}}', "fixture"),
      /duplicate JSON key x/,
    );
    assert.deepEqual(parseJSON('{"a":{"x":1},"b":{"x":2},"c":["x",{}]}', "fixture"), {
      a: { x: 1 },
      b: { x: 2 },
      c: ["x", {}],
    });
  },
);

test(
  "check mode reports stale output without writing and generation restores it",
  { timeout: 15000 },
  async (t) => {
    const root = await fixture(t);
    const generated = path.join(root, "desktop/internal/i18n/shared.generated.go");
    await writeFile(generated, "outdated");
    await assert.rejects(generate(root, true), /generated files are stale/);
    assert.equal(await readFile(generated, "utf8"), "outdated");
    await generate(root);
    const { outputs } = await planGeneration(root);
    for (const [relative, expected] of outputs)
      assert.equal(await readFile(path.join(root, relative), "utf8"), expected);
  },
);

test(
  "new locale supplies the desktop catalog and explicit fallback without product edits",
  { timeout: 15000 },
  async (t) => {
    const root = await fixture(t);
    await addLocale(root);
    await generate(root);
    await generate(root, true);
    const contract = await loadContract(root);
    assert.equal(resolveMessage(contract, "ja-JP", "desktop", "ui.save"), "保存する");
    assert.equal(resolveMessage(contract, "ja-JP", "desktop", "ui.cancel"), "取消");
    assert.equal(
      resolveMessage(contract, "ja-JP", "windows", "files.reveal"),
      "在资源管理器中显示",
    );
    const source = await readFile(path.join(root, "desktop/internal/i18n/shared.generated.go"), "utf8");
    const japanese = source.slice(source.indexOf('"ja-JP": {'));
    assert.match(japanese, /"ui\.save":\s+"保存する"/);
    assert.match(japanese, /"ui\.cancel":\s+"取消"/);
  },
);

const invalidCases = [
  ...["inout", "allCases"].map((name) => [
    `Swift case colliding with ${name}`,
    "shared/i18n/manifest.json",
    (data) => (data.locales[0].swiftCase = name),
    /invalid Swift case/,
  ]),
  [
    "out-of-range native argument position",
    "shared/i18n/messages.json",
    (data) => {
      const message = data.messages.find(
        (item) => item.macos?.arguments.length === 1 &&
          Object.values(item.parameters)[0] === "string",
      );
      message.macos.key = "Fixture out of range %2$@";
    },
    /alias format/,
  ],
  [
    "duplicate semantic id",
    "shared/i18n/messages.json",
    (data) => data.messages.push(data.messages[0]),
    /unique|duplicate/,
  ],
  [
    "duplicate native alias",
    "shared/i18n/messages.json",
    (data) =>
      (data.messages.find((m) => m.id === "ui.open").macos = data.messages.find(
        (m) => m.id === "ui.save",
      ).macos),
    /duplicate macOS alias/,
  ],
  [
    "unsafe locale path",
    "shared/i18n/manifest.json",
    (data) => (data.locales[1].macos = "../escape"),
    /invalid macOS locale/,
  ],
  [
    "case insensitive locale collision",
    "shared/i18n/manifest.json",
    (data) => (data.locales[1].macos = "EN"),
    /invalid macOS locale|unique/,
  ],
  [
    "unknown default",
    "shared/i18n/manifest.json",
    (data) => (data.defaultLocale = "xx-XX"),
    /unknown default/,
  ],
  [
    "invalid platform default",
    "shared/i18n/manifest.json",
    (data) => (data.platformDefaults.windows = "xx-XX"),
    /unknown windows default/,
  ],
  [
    "fallback cycle",
    "shared/i18n/manifest.json",
    (data) => (data.locales[1].fallback = "zh-CN"),
    /fallback cycle/,
  ],
  [
    "unknown fallback",
    "shared/i18n/manifest.json",
    (data) => (data.locales[1].fallback = "xx-XX"),
    /fallback must reach/,
  ],
  [
    "unknown platform",
    "shared/i18n/messages.json",
    (data) => (data.messages[0].platforms = ["linux"]),
    /invalid platform/,
  ],
  [
    "missing translation",
    "shared/i18n/locales/zh-CN.json",
    (data) => delete data.messages["ui.cancel"],
    /incomplete translation/,
  ],
  [
    "unknown translation",
    "shared/i18n/locales/en-US.json",
    (data) => (data.messages["ui.typo"] = "Typo"),
    /unknown key/,
  ],
  [
    "wrong placeholder",
    "shared/i18n/locales/zh-CN.json",
    (data) => (data.messages["quickOpen.filesCount"] = "{amount} 文件"),
    /placeholder/,
  ],
  [
    "malformed placeholder",
    "shared/i18n/locales/zh-CN.json",
    (data) => (data.messages["quickOpen.filesCount"] = "{{count}}"),
    /malformed placeholder/,
  ],
  [
    "unsupported native format",
    "shared/i18n/messages.json",
    (data) => (data.messages.find((m) => m.id === "quickOpen.filesCount").macos.key = "%n files"),
    /alias format/,
  ],
  [
    "missing alias argument",
    "shared/i18n/messages.json",
    (data) => (data.messages.find((m) => m.id === "quickOpen.filesCount").macos.arguments = []),
    /alias arguments differ/,
  ],
  [
    "undocumented override",
    "shared/i18n/locales/en-US.json",
    (data) => delete data.overrides.windows["files.reveal"].reason,
    /override reason/,
  ],
  [
    "override outside scope",
    "shared/i18n/messages.json",
    (data) => {
      const m = data.messages.find((m) => m.id === "files.reveal");
      m.platforms = ["macos"];
    },
    /override outside scope/,
  ],
  [
    "invalid override parameter",
    "shared/i18n/locales/en-US.json",
    (data) =>
      (data.overrides.windows["quickOpen.filesCount"] = { value: "{name}", reason: "fixture" }),
    /placeholder/,
  ],
  [
    "typo in registry field",
    "shared/i18n/manifest.json",
    (data) => (data.defaultLocle = "en-US"),
    /unknown field/,
  ],
];
for (const [name, file, mutation, error] of invalidCases)
  test(`rejects ${name} before writing any output`, { timeout: 15000 }, async (t) => {
    const root = await fixture(t);
    const target = path.join(root, "desktop/internal/i18n/shared.generated.go");
    const before = await readFile(target, "utf8");
    await edit(root, file, mutation);
    await assert.rejects(generate(root), error);
    assert.equal(await readFile(target, "utf8"), before);
  });

test(
  "messages outside the desktop scope stay out of the desktop catalog",
  { timeout: 15000 },
  async (t) => {
    const root = await fixture(t);
    await edit(root, "shared/i18n/messages.json", (data) =>
      data.messages.push({
        id: "fixture.windows",
        description: "Windows only fixture.",
        platforms: ["windows"],
      }),
    );
    for (const locale of ["en-US", "zh-CN"])
      await edit(
        root,
        `shared/i18n/locales/${locale}.json`,
        (data) => (data.messages["fixture.windows"] = "Windows only"),
      );
    const { outputs } = await planGeneration(root);
    const desktop = outputs.get("desktop/internal/i18n/shared.generated.go");
    assert.match(desktop, /"ui\.save"/);
    assert.ok(!desktop.includes("fixture.windows"));
  },
);

test(
  "unregistered locale files fail explicitly",
  { timeout: 15000 },
  async (t) => {
    const root = await fixture(t);
    await writeFile(path.join(root, "shared/i18n/locales/fr-FR.json"), "{}");
    await assert.rejects(generate(root), /locale files differ/);
  },
);

test(
  "native aliases require complete positions and reject mixed or repeated slots",
  { timeout: 15000 },
  async (t) => {
    const root = await fixture(t);
    await edit(root, "shared/i18n/messages.json", (data) => data.messages.push({
      id: "fixture.positionedAlias",
      description: "Native argument-position validation fixture.",
      platforms: ["macos"],
      parameters: { name: "string", count: "integer" },
      macos: { key: "%2$lld / %1$@", arguments: ["name", "count"] },
    }));
    for (const locale of ["en-US", "zh-CN"])
      await edit(root, `shared/i18n/locales/${locale}.json`, (data) => {
        data.messages["fixture.positionedAlias"] = "{name} / {count}";
      });
    await generate(root);
    for (const key of ["%1$@ / %lld", "%1$@ / %1$@", "%1$@ / %3$lld"]) {
      await edit(root, "shared/i18n/messages.json", (data) => {
        data.messages.find((message) => message.id === "fixture.positionedAlias").macos.key = key;
      });
      await assert.rejects(generate(root), /alias format/);
    }
  },
);

test("desktop catalogs use declared shared translations and detect stale output", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const file = path.join(root, "desktop/internal/i18n/shared.generated.go");
  const source = await readFile(file, "utf8");
  assert.match(source, /editor\.externalConflict/);
  assert.match(source, /该文件已在 Lithe 外部更改/);
  assert.match(source, /desktop\.settings\.followSystemEffective/);
  assert.match(source, /Follow System \(\{effective\}\)/);
  await writeFile(file, `${source}// stale\n`);
  await assert.rejects(generate(root, true), /generated files are stale/);
});

test("desktop templates validate parameters and require formatted lookup", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const dir = path.join(root, "desktop/internal/sample");
  await mkdir(dir, { recursive: true });
  const sample = path.join(dir, "sample.go");
  await writeFile(sample, 'package sample\nvar s = i18n.Shared(language, "desktop.settings.followSystemEffective")\n');
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });
  assert.match(verify().stderr, /desktop key requires SharedFormat/);
  await writeFile(sample, 'package sample\nvar s = i18n.SharedFormat(language, "desktop.settings.followSystemEffective", map[string]string{"effective": value})\n');
  assert.equal(verify().status, 0);
  const catalogSample = path.join(root, "desktop/internal/i18n/sample.go");
  await writeFile(catalogSample, 'package i18n\nvar s = Shared(language, "desktop.settings.followSystemEffective")\n');
  assert.match(verify().stderr, /desktop key requires SharedFormat/);
  await writeFile(catalogSample, 'package i18n\nvar s = SharedFormat(language, "desktop.settings.followSystemEffective", map[string]string{"effective": value})\n');
  await writeFile(sample, 'package sample\nvar s = unrelated.Shared(language, "not-an-i18n-key")\n');
  assert.equal(verify().status, 0);
  await writeFile(sample, 'package sample\nvar s = i18n.SharedFormat(language, "desktop.settings.followSystemEffective", map[string]string{"wrong": value})\n');
  assert.match(verify().stderr, /desktop SharedFormat parameters differ/);
  await writeFile(sample, 'package sample\nvar s = i18n.SharedFormat(language, "desktop.settings.followSystemEffective", values)\n');
  assert.match(verify().stderr, /desktop SharedFormat requires a literal parameter map/);
  await writeFile(sample, 'package sample\nvar s = i18n.Shared(language, key)\n');
  assert.match(verify().stderr, /desktop shared lookup requires a literal key/);
  await writeFile(sample, 'package sample\nvar s = i18n.Shared(\n language,\n key,\n)\n');
  assert.match(verify().stderr, /desktop shared lookup requires a literal key/);
  await edit(root, "shared/i18n/locales/en-US.json", (locale) => {
    locale.messages["desktop.settings.followSystemEffective"] = "Follow System";
  });
  await assert.rejects(planGeneration(root), /placeholder names differ from effective/);
});

test("desktop localization verifier rejects unregistered keys", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const dir = path.join(root, "desktop/internal/sample");
  await mkdir(dir, { recursive: true });
  await writeFile(path.join(dir, "sample.go"), 'package sample\nvar s = i18n.Shared(language, "editor.notRegistered")\n');
  const result = spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /desktop key missing from shared\/i18n/);
});

test("desktop localization verifier rejects handwritten catalog and visible UI text", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const catalog = path.join(root, "desktop/internal/i18n/en.go");
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });
  await writeFile(catalog, 'package i18n\nvar c = Catalog{\n Title: "Settings",\n}\n');
  assert.match(verify().stderr, /desktop catalog contains handwritten interface text/);
  await writeFile(catalog, 'package i18n\nvar c = Catalog{\n Title: Shared(English, "menu.settings"),\n}\n');
  const uiDir = path.join(root, "desktop/internal/workbench");
  await mkdir(uiDir, { recursive: true });
  const ui = path.join(uiDir, "sample.go");
  for (const statement of ['f.Text("Settings")', 'f.Button(buttonID, "Open")', 'f.Paragraph("Warning", 3)', 'row.HitWith(id, "Actions", options)', 'f.FieldBase(input, id, "Search", "")', 'options := HitOptions{Hint: "Help"}']) {
    await writeFile(ui, `package workbench\nfunc draw(f Frame) {\n ${statement}\n}\n`);
    assert.match(verify().stderr, /desktop interface text must use shared\/i18n/, statement);
  }
  await writeFile(ui, 'package workbench\nfunc draw(f Frame) {\n f.Text(i18n.Shared(language, "menu.settings"))\n f.Text(":" + value)\n}\n');
  assert.equal(verify().status, 0);
});

test("desktop localization verifier checks marketplace wrapper keys", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const dir = path.join(root, "desktop/internal/settingswindow");
  await mkdir(dir, { recursive: true });
  const sample = path.join(dir, "sample.go");
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });
  await writeFile(sample, 'package settingswindow\nvar s = w.marketText("desktop.notRegistered")\n');
  assert.match(verify().stderr, /desktop key missing from shared\/i18n/);
  await writeFile(sample, 'package settingswindow\nvar s = w.marketText("desktop.settings.followSystemEffective")\n');
  assert.match(verify().stderr, /desktop key requires SharedFormat/);
  await writeFile(sample, 'package settingswindow\nvar s = w.marketText("native.marketplace")\n');
  assert.equal(verify().status, 0);
});

test("desktop localization verifier resolves filesystem roots with spaces and Unicode", { timeout: 15000 }, async (t) => {
  const original = await fixture(t);
  const root = `${original} space 中文`;
  await rename(original, root);
  t.after(() => rm(root, { recursive: true, force: true }));
  const dir = path.join(root, "desktop/internal/sample");
  await mkdir(dir, { recursive: true });
  await writeFile(path.join(dir, "sample.go"), 'package sample\nvar s = i18n.Shared(language, "editor.notRegistered")\n');
  const result = spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /desktop key missing from shared\/i18n/);
});

test("desktop localization verifier rejects modern Viva UI calls and uncovered UI packages", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });

  for (const [pkg, importUI, stmt] of [
    ["workbench", true, 'ui.Text(c, "Settings")'],
    ["workbench", true, 'ui.Wrap(c, "Warning details")'],
    ["workbench", true, 'ui.Paragraph(c, "Description", 3)'],
    ["workbench", true, 'ui.Button(c, "Open")'],
    ["workbench", true, 'ui.ButtonBase(c, "Submit")'],
    ["workbench", true, 'ui.Checkbox(c, &on, "Enable feature")'],
    ["workbench", true, 'ui.Switch(c, &on, "Auto update")'],
    ["workbench", true, 'ui.Radio(c, &mode, modeA, "Option A")'],
    ["workbench", true, 'ui.TextField(c, &val, "Filter", "")'],
    ["workbench", true, 'ui.TextField(c, &val, i18n.Shared(lang, "menu.settings"), "Enter filter")'],
    ["workbench", true, 'ui.TextArea(c, &val, "Notes", "")'],
    ["workbench", true, 'ui.Modal(c, &open, "Confirm Action", spec, nil, nil)'],
    ["workbench", true, 'ui.Drawer(c, &open, "Details", spec, nil, nil)'],
    ["workbench", true, 'ui.Combobox(c, &val, opts, nameOf, "Choose")'],
    ["workbench", true, 'ui.Badge(c, "Beta")'],
    ["workbench", true, 'menu.Item("Copy Path")'],
    ["workbench", true, 'menu.Sub("More Actions", nil)'],
    ["workbench", true, 'menu.Label("Recent")'],
    ["workbench", true, 'box.Tooltip("Save changes")'],
    ["workbench", true, 'box.Action(icons.X, "Clear text")'],
    ["workbench", true, 'box.Caption("Summary")'],
    ["workbench", true, 'box.Empty("No items")'],
    ["workbench", true, 'box.SwitchText("Active", "Inactive")'],
    ["workbench", true, 'win.SetTitle("Preferences")'],
    ["workbench", true, 'a.notifyError("Save failed")'],
    ["aiwindow", true, 'ui.Text(c, "AI Providers")'],
    ["pluginview", true, 'ui.Wrap(c, "Plugin view error")'],
    ["custompanel", true, 'ui.Text(c, "Custom Viva panel")'],
  ]) {
    const dir = path.join(root, "desktop/internal", pkg);
    await mkdir(dir, { recursive: true });
    const file = path.join(dir, "sample.go");
    const uiImport = importUI ? 'import "github.com/vivaui/viva/ui"\n' : "";
    await writeFile(file, `package ${pkg}\n${uiImport}func draw(c ui.C) {\n\t${stmt}\n}\n`);
    const res = verify();
    assert.notEqual(res.status, 0, stmt);
    assert.match(res.stderr, /desktop interface text must use shared\/i18n/, stmt);
    await rm(file);
  }
});

test("desktop localization verifier tracks indirect variables, concat, and fmt.Sprintf without false positives", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const dir = path.join(root, "desktop/internal/workbench");
  await mkdir(dir, { recursive: true });
  const file = path.join(dir, "indirect.go");
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });

  for (const [name, src] of [
    ["package const", 'package workbench\nimport "github.com/vivaui/viva/ui"\nconst hardTitle = "Hardcoded Title"\nfunc draw(c ui.C) {\n\tui.Text(c, hardTitle)\n}\n'],
    ["package var", 'package workbench\nimport "github.com/vivaui/viva/ui"\nvar hardLabel = "Hardcoded Label"\nfunc draw(c ui.C) {\n\tui.Button(c, hardLabel)\n}\n'],
    ["local short decl", 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\ttitle := "Local Title"\n\tui.Text(c, title)\n}\n'],
    ["conditional branch", 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool, lang i18n.Language) {\n\tlabel := i18n.Shared(lang, "menu.settings")\n\tif !ok {\n\t\tlabel = "Fallback"\n\t}\n\tui.Text(c, label)\n}\n'],
    ["string concatenation", 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tui.Text(c, "Open " + name)\n}\n'],
    ["fmt.Sprintf text", 'package workbench\nimport (\n\t"fmt"\n\t"github.com/vivaui/viva/ui"\n)\nfunc draw(c ui.C, reason string) {\n\tui.Wrap(c, fmt.Sprintf("Failed: %s", reason))\n}\n'],
  ]) {
    await writeFile(file, src);
    const res = verify();
    assert.notEqual(res.status, 0, name);
    assert.match(res.stderr, /desktop interface text must use shared\/i18n/, name);
  }

  // Positive cases: clean reassignment, param shadowing, format-only Sprintf, punctuation concat.
  await writeFile(file, `package workbench
import (
	"fmt"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)
var title = "Should be shadowed"
func draw(c ui.C, lang i18n.Language, title string, index int, name string, value string) {
	label := "Old"
	label = i18n.Shared(lang, "menu.settings")
	ui.Text(c, title)
	ui.Text(c, label)
	ui.Text(c, fmt.Sprintf("%d. %s", index+1, name))
	ui.Text(c, ":" + value)
}
`);
  const clean = verify();
  assert.equal(clean.status, 0, `${clean.stdout}\n${clean.stderr}`);
});

test("desktop localization verifier parses shared lookup edge cases and rejects smuggling", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });

  const sampleDir = path.join(root, "desktop/internal/sample");
  await mkdir(sampleDir, { recursive: true });
  const sample = path.join(sampleDir, "edge.go");

  // 1. Aliased import with bad key must still be caught.
  await writeFile(sample, 'package sample\nimport tr "github.com/1lck/Lithe-IDEA/desktop/internal/i18n"\nvar s = tr.Shared(lang, "editor.notRegistered")\n');
  assert.match(verify().stderr, /desktop key missing from shared\/i18n/);

  // 2. Dot import with bad key.
  await writeFile(sample, 'package sample\nimport . "github.com/1lck/Lithe-IDEA/desktop/internal/i18n"\nvar s = Shared(lang, "editor.notRegistered")\n');
  assert.match(verify().stderr, /desktop key missing from shared\/i18n/);

  // 3. Passing i18n.Shared as a bare function value.
  await writeFile(sample, 'package sample\nimport "github.com/1lck/Lithe-IDEA/desktop/internal/i18n"\nvar fn = i18n.Shared\n');
  assert.match(verify().stderr, /desktop shared lookup cannot be aliased or passed as a function value/);

  // 4. SharedFormat on parameterless key.
  await writeFile(sample, 'package sample\nvar s = i18n.SharedFormat(lang, "menu.settings", map[string]string{"x": y})\n');
  assert.match(verify().stderr, /desktop key has no parameters/);

  // 5. Dynamic map key in SharedFormat.
  await writeFile(sample, 'package sample\nvar s = i18n.SharedFormat(lang, "desktop.settings.followSystemEffective", map[string]string{k: value})\n');
  assert.match(verify().stderr, /desktop SharedFormat requires literal parameter names/);

  // 6. Nested braces inside SharedFormat map value + complex 1st-arg expression + raw string key must pass!
  await writeFile(sample, 'package sample\nvar s = i18n.SharedFormat(i18n.Detect([]string{lang, "en"}), `desktop.settings.followSystemEffective`, map[string]string{"effective": func() string { return "x" }(),})\n');
  assert.equal(verify().status, 0);

  // 7. Comments containing Shared(lang, key) must be ignored.
  await writeFile(sample, 'package sample\n// i18n.Shared(lang, dynamicKey)\n/* i18n.Shared(lang, "missing.key") */\nvar x = 1\n');
  assert.equal(verify().status, 0);
  await rm(sample);

  // 8. desktop/cmd/ must also be verified.
  const cmdDir = path.join(root, "desktop/cmd/samplecmd");
  await mkdir(cmdDir, { recursive: true });
  const cmdFile = path.join(cmdDir, "main.go");
  await writeFile(cmdFile, 'package main\nvar s = i18n.Shared(lang, "editor.notRegistered")\n');
  assert.match(verify().stderr, /desktop key missing from shared\/i18n/);
  await rm(cmdFile);

  // 9. Dynamic marketText(key) in settingswindow must be rejected.
  const settingsDir = path.join(root, "desktop/internal/settingswindow");
  await mkdir(settingsDir, { recursive: true });
  const swFile = path.join(settingsDir, "dyn.go");
  await writeFile(swFile, 'package settingswindow\nvar s = w.marketText(key)\n');
  assert.match(verify().stderr, /desktop marketText lookup requires a literal key/);
  await rm(swFile);
});

test("desktop localization verifier checks all catalog files in desktop/internal/i18n", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const msgFile = path.join(root, "desktop/internal/i18n/ai_messages.go");
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });

  await writeFile(msgFile, 'package i18n\nvar bad = AIMessages{Title: "Hardcoded AI"}\n');
  assert.match(verify().stderr, /desktop catalog contains handwritten interface text/);

  await writeFile(msgFile, 'package i18n\nfunc msg() string { return "Hardcoded return" }\n');
  assert.match(verify().stderr, /desktop catalog contains handwritten interface text/);

  await writeFile(msgFile, 'package i18n\nimport "fmt"\nfunc msg(n int) string { return fmt.Sprintf("%d items", n) }\n');
  assert.match(verify().stderr, /desktop catalog contains handwritten interface text/);
});

test("desktop localization verifier enforces strict closed i18n-exempt policy", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const dir = path.join(root, "desktop/internal/workbench");
  await mkdir(dir, { recursive: true });
  const ui = path.join(dir, "exempt.go");
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });

  // Valid exemptions (same line, immediately preceding line, const declaration).
  await writeFile(ui, `package workbench
import "github.com/vivaui/viva/ui"
// i18n-exempt: format: timestamp mask
const hint = "YYYY-MM-DD"
func draw(c ui.C) {
	ui.Text(c, "MB") // i18n-exempt: unit: storage unit
	// i18n-exempt: example: sample hostname
	ui.TextField(c, &v, i18n.Shared(lang, "menu.settings"), "proxy.example.com")
	ui.TextField(c, &v, i18n.Shared(lang, "menu.settings"), hint)
	ui.Text(c, "M") // i18n-exempt: brand: product initial
	ui.Text(c, "x") // i18n-exempt: identifier: code variable
}
`);
  assert.equal(verify().status, 0);

  // Unknown category rejected.
  await writeFile(ui, 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Text(c, "Save") // i18n-exempt: todo: fix later\n}\n');
  assert.match(verify().stderr, /invalid i18n-exempt annotation/);

  // Missing reason rejected.
  await writeFile(ui, 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Text(c, "MB") // i18n-exempt: unit:\n}\n');
  assert.match(verify().stderr, /invalid i18n-exempt annotation/);

  // Misplaced comment (2+ lines before) does not exempt the UI call.
  await writeFile(ui, 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\t// i18n-exempt: example: too far\n\tx := 1\n\t_ = x\n\tui.Text(c, "Save")\n}\n');
  assert.match(verify().stderr, /desktop interface text must use shared\/i18n/);

  // Exemption never silences Shared/SharedFormat errors.
  await writeFile(ui, 'package workbench\nfunc draw() {\n\t_ = i18n.Shared(lang, "editor.notRegistered") // i18n-exempt: example: bypass\n}\n');
  assert.match(verify().stderr, /desktop key missing from shared\/i18n/);

  // Full-width colon prefix and dangling/unused exemption annotations rejected.
  await writeFile(ui, 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Text(c, "MB") // i18n-exempt：unit：megabyte\n}\n');
  assert.match(verify().stderr, /invalid i18n-exempt annotation/);

  await writeFile(ui, 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\t// i18n-exempt: example: dangling\n\tui.Text(c, i18n.Shared(lang, "menu.settings"))\n}\n');
  assert.match(verify().stderr, /unattached or unused exemption comment/);

  // Call-line exemption above a multiline call must not leak onto non-exempt inner args.
  await writeFile(ui, `package workbench
import "github.com/vivaui/viva/ui"
func draw(c ui.C) {
	// i18n-exempt: example: placeholder
	ui.TextField(c, &v,
		"Hardcoded Label",
		i18n.Shared(lang, "menu.settings"),
	)
}
`);
  assert.match(verify().stderr, /desktop interface text must use shared\/i18n/);
});

test("desktop localization verifier handles control-flow composite headers, collections, Toast/Dialog APIs, and catalog indirection", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const wbDir = path.join(root, "desktop/internal/workbench");
  const appOnlyDir = path.join(root, "desktop/internal/customui");
  await mkdir(wbDir, { recursive: true });
  await mkdir(appOnlyDir, { recursive: true });
  const wbFile = path.join(wbDir, "edge_cases.go");
  const appFile = path.join(appOnlyDir, "picker.go");
  const catFile = path.join(root, "desktop/internal/i18n/edge_messages.go");
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });

  // Positive control: valid map keys, anonymous non-text helper structs, Textf("%d"), and empty controls pass.
  await writeFile(wbFile, `package workbench
import "github.com/vivaui/viva/ui"
func draw(c ui.C, n int) {
	labels := map[string]string{"EnglishKey": i18n.Shared(lang, "menu.settings")}
	for _, entry := range []struct{ key string; id string }{{key: "menu.settings", id: "open"}} {
		ui.Text(c, labels[entry.key])
	}
	if items := []string{"menu.settings"}; len(items) > 0 {
		ui.Textf(c, "%d", n)
	}
}
`);
  assert.equal(verify().status, 0);

  // Control flow bodies after composite headers must not be skipped.
  const controlCases = [
    ['for range []string', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tfor _, label := range []string{"Hardcoded"} {\n\t\tui.Text(c, label)\n\t}\n}\n'],
    ['for range []string direct', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tfor range []string{"a"} {\n\t\tui.Text(c, "Direct")\n\t}\n}\n'],
    ['for range []ui.ModalSpec', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw() {\n\tfor _, m := range []ui.ModalSpec{{Description: "Hardcoded"}} {\n\t\t_ = m\n\t}\n}\n'],
    ['if composite header + else', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tif items := []string{"a"}; len(items) > 0 {\n\t\t_ = items\n\t} else {\n\t\tui.Text(c, "Else Hardcoded")\n\t}\n}\n'],
    ['bare block + += concat', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\t{\n\t\tmsg := i18n.Shared(lang, "menu.settings")\n\t\tmsg += " Hardcoded"\n\t\tui.Text(c, msg)\n\t}\n}\n'],
    ['slice/map indexing', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tm := map[string]string{"k": "Hardcoded"}\n\tui.Text(c, m["k"])\n}\n'],
    ['inline slice index', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Text(c, []string{"Hardcoded"}[0])\n}\n'],
    ['ui.Label / Bubble / Collapsible', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Label(c, "Field")\n}\n'],
    ['Toaster ShowAction', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(m *model) {\n\tm.toaster.ShowAction(i18n.Shared(lang, "menu.settings"), "", ui.ToastInfo, "Retry")\n}\n'],
    ['Toaster Done', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(m *model, id ui.ToastID) {\n\tm.toaster.Done(id, "Finished", "", ui.ToastSuccess)\n}\n'],
    ['notifyAction', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(a *App) {\n\ta.notifyAction(i18n.Shared(lang, "menu.settings"), ui.ToastInfo, "Open", nil)\n}\n'],
    ['AlertDialogSpec', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.AlertDialog(c, &open, ui.AlertDialogSpec{Title: i18n.Shared(lang, "menu.settings"), ActionLabel: "Delete"})\n}\n'],
    ['SplitButtonSpec', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.SplitButton(c, ui.SplitButtonSpec{Label: i18n.Shared(lang, "menu.settings"), MenuHint: "More"})\n}\n'],
    ['ToastConfig', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(m *model) {\n\tm.toaster.ShowConfig(i18n.Shared(lang, "menu.settings"), "", ui.ToastInfo, ui.ToastConfig{Action: "Retry"})\n}\n'],
    ['ui alias ModalSpec', 'package workbench\nimport vui "github.com/vivaui/viva/ui"\nfunc draw() {\n\t_ = vui.ModalSpec{Description: "Hardcoded"}\n}\n'],
    ['true anonymous struct', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw() {\n\t_ = struct{ Title string }{Title: "Hardcoded"}\n}\n'],
    ['ui.Textf format + arg', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Textf(c, "%s", "Hardcoded")\n}\n'],
  ];
  for (const [label, src] of controlCases) {
    await writeFile(wbFile, src);
    const res = verify();
    assert.notEqual(res.status, 0, label);
    assert.match(res.stderr, /desktop interface text must use shared\/i18n/, label);
  }
  await rm(wbFile, { force: true });

  // Packages importing only viva/app are covered (SaveFileCheckbox + ShowFatalError).
  await writeFile(appFile, 'package customui\nimport "github.com/vivaui/viva/app"\nfunc prompt() {\n\t_ = app.SaveFileCheckbox{Label: "Include logs"}\n}\n');
  assert.match(verify().stderr, /desktop interface text must use shared\/i18n/);
  await writeFile(appFile, 'package customui\nimport "github.com/vivaui/viva/app"\nfunc prompt() {\n\tapp.ShowFatalError("Fatal", "Crash")\n}\n');
  assert.match(verify().stderr, /desktop interface text must use shared\/i18n/);
  await rm(appFile, { force: true });

  // Catalog files catch indirect vars, parens, concat, and fmt.Sprintf arguments.
  const catalogBadCases = [
    ['indirect struct field', 'package i18n\nconst s = "Hardcoded"\nfunc m() FooMessages { return FooMessages{Title: s} }\n'],
    ['indirect return', 'package i18n\nfunc m() string { s := "Hardcoded"; return s }\n'],
    ['concat return', 'package i18n\nfunc m(p string) string { return p + " Hardcoded" }\n'],
    ['paren field', 'package i18n\nfunc m() FooMessages { return FooMessages{Title: ("Hardcoded")} }\n'],
    ['fmt.Sprintf arg', 'package i18n\nimport "fmt"\nfunc m() string { return fmt.Sprintf("%s", "Hardcoded") }\n'],
  ];
  for (const [label, src] of catalogBadCases) {
    await writeFile(catFile, src);
    assert.match(verify().stderr, /desktop catalog contains handwritten interface text/, label);
  }
  await rm(catFile, { force: true });

  // Package-level var UI call is reported only once (no duplicate pre-pass reporting).
  const pkgVarRes = analyzeGoLocalization(
    'package workbench\nimport "github.com/vivaui/viva/ui"\nvar _ = ui.Text(c, "Hardcoded")\n',
    { inUIPackage: true },
  );
  assert.equal(pkgVarRes.uiViolations.length, 1);
});

test("desktop localization verifier handles control header semicolons, func interface{}/struct{} return types, pointer slices, append, labels, and catalog unused exemptions", { timeout: 15000 }, async (t) => {
  const root = await fixture(t);
  const wbDir = path.join(root, "desktop/internal/workbench");
  await mkdir(wbDir, { recursive: true });
  const wbFile = path.join(wbDir, "syntax_cases.go");
  const catFile = path.join(root, "desktop/internal/i18n/syntax_messages.go");
  const verify = () => spawnSync(process.execPath, [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")], { encoding: "utf8", timeout: 5000 });

  // Positive control: control headers with ;, func returning interface{}/[]struct{}, forward decl, labels pass when localized.
  await writeFile(wbFile, `package workbench
import "github.com/vivaui/viva/ui"
func forward() interface{}
func items() []struct{ id string } {
	outer:
	for i := 0; i < 1; i++ {
		if err := check(); err != nil {
			ui.Text(c, i18n.Shared(lang, "menu.settings"))
		} else {
			switch tag := get(); tag {
			case 1:
				ui.Button(c, i18n.Shared(lang, "menu.settings"))
			}
		}
	}
	_ = func() interface{} {
		ui.Text(c, i18n.Shared(lang, "menu.settings"))
		return nil
	}
	return nil
}
`);
  assert.equal(verify().status, 0);

  const syntaxUIBadCases = [
    ['for init; cond; post', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, n int) {\n\tfor i := 0; i < n; i++ {\n\t\tmsg := "Hardcoded"\n\t\tui.Text(c, msg)\n\t}\n}\n'],
    ['if init; cond body var', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tif err := check(); err != nil {\n\t\tmsg := "Hardcoded"\n\t\tui.Text(c, msg)\n\t}\n}\n'],
    ['if init binds literal; cond', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tif s := "Hardcoded"; s != "" {\n\t\tui.Text(c, s)\n\t}\n}\n'],
    ['single-line if body before next stmt', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool) {\n\tif ok { ui.Text(c, i18n.Shared(lang, "menu.settings")) }; next := "Hardcoded"; ui.Text(c, next)\n}\n'],
    ['switch init; tag', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tswitch x := get(); x {\n\tcase 1:\n\t\tmsg := "Hardcoded"\n\t\tui.Text(c, msg)\n\t}\n}\n'],
    ['labelled for loop', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\touter:\n\tfor i := 0; i < 1; i++ {\n\t\tmsg := "Hardcoded"\n\t\tui.Text(c, msg)\n\t}\n}\n'],
    ['func returning interface{}', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc f(c ui.C) interface{} {\n\tui.Text(c, "Hardcoded")\n\treturn nil\n}\n'],
    ['func returning []struct{}', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc f(c ui.C) []struct{ a string } {\n\tmsg := "Hardcoded"\n\tui.Text(c, msg)\n\treturn nil\n}\n'],
    ['func literal returning interface{}', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc f(c ui.C) {\n\tg := func() interface{} {\n\t\tmsg := "Hardcoded"\n\t\tui.Text(c, msg)\n\t\treturn nil\n\t}\n\t_ = g\n}\n'],
    ['forward decl does not swallow next func', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc fwd() interface{}\nfunc real(c ui.C) {\n\tui.Text(c, "Hardcoded")\n}\n'],
    ['pointer slice UI struct', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw() {\n\t_ = []*ui.ModalSpec{{Description: "Hardcoded"}}\n}\n'],
    ['append slice taint', 'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\txs := []string{i18n.Shared(lang, "menu.settings")}\n\txs = append(xs, "Hardcoded")\n\tui.Text(c, xs[1])\n}\n'],
  ];
  for (const [label, src] of syntaxUIBadCases) {
    await writeFile(wbFile, src);
    const res = verify();
    assert.notEqual(res.status, 0, label);
    assert.match(res.stderr, /desktop interface text must use shared\/i18n/, label);
  }
  await rm(wbFile, { force: true });

  // Catalog files with if/for header semicolons, interface{}/[]struct{} returns, and dangling exemptions.
  const catalogSyntaxBadCases = [
    ['catalog if init; cond', 'package i18n\nfunc m() string {\n\tif err := check(); err != nil {\n\t\treturn "Hardcoded"\n\t}\n\treturn Shared(English, "menu.settings")\n}\n'],
    ['catalog for init; cond; post', 'package i18n\nfunc m() string {\n\tfor i := 0; i < 1; i++ {\n\t\tmsg := "Hardcoded"\n\t\treturn msg\n\t}\n\treturn Shared(English, "menu.settings")\n}\n'],
    ['catalog func returning interface{}', 'package i18n\nfunc m() interface{} {\n\treturn "Hardcoded"\n}\n'],
  ];
  for (const [label, src] of catalogSyntaxBadCases) {
    await writeFile(catFile, src);
    assert.match(verify().stderr, /desktop catalog contains handwritten interface text/, label);
  }

  await writeFile(catFile, 'package i18n\n// i18n-exempt: example: not allowed in catalog\nfunc m(l Language) string { return Shared(l, "menu.settings") }\n');
  assert.match(verify().stderr, /unattached or unused exemption comment/);
  await rm(catFile, { force: true });
});

test("desktop localization verifier covers expanded UI structs, exemption scoping, control-flow merging, switch/select isolation, parens, and multi-assign", { timeout: 15000 }, async (t) => {
  // 1. UI struct literals outside legacy UI_STRUCT_TYPES (including non-UI packages importing textview/editorview/termview).
  for (const [label, src, opts] of [
    ["textview.Spec", 'package custom\nimport "github.com/vivaui/viva/ui/textview"\nfunc f() {\n\t_ = textview.Spec{Label: "Console"}\n}\n', {}],
    ["aliased textview.Spec", 'package custom\nimport tv "github.com/vivaui/viva/ui/textview"\nfunc f() {\n\t_ = tv.Spec{Label: "Console"}\n}\n', {}],
    ["dot-imported textview.Spec", 'package custom\nimport . "github.com/vivaui/viva/ui/textview"\nfunc f() {\n\t_ = Spec{Label: "Console"}\n}\n', {}],
    ["app.Config", 'package custom\nimport "github.com/vivaui/viva/app"\nfunc f() {\n\t_ = app.Config{Title: "Settings"}\n}\n', {}],
    ["editorview.Config", 'package custom\nimport "github.com/1lck/Lithe-IDEA/desktop/internal/editorview"\nfunc f() {\n\t_ = editorview.Config{Label: "Untitled"}\n}\n', {}],
    ["editorview.Messages", 'package custom\nimport "github.com/1lck/Lithe-IDEA/desktop/internal/editorview"\nfunc f() {\n\t_ = editorview.Messages{HideMinimap: "Hide Minimap"}\n}\n', {}],
    ["components.AreaChart", 'package custom\nimport "github.com/vivaui/viva/components"\nfunc f() {\n\t_ = components.AreaChart{Label: "Usage"}\n}\n', {}],
    ["components.BarChart", 'package custom\nimport "github.com/vivaui/viva/components"\nfunc f() {\n\t_ = components.BarChart{Label: "Requests"}\n}\n', {}],
    ["termview.Messages Label", 'package custom\nimport "github.com/1lck/Lithe-IDEA/desktop/internal/termview"\nfunc f() {\n\t_ = termview.Messages{Label: "Terminal"}\n}\n', {}],
    ["termview.Messages ScrollbarLabel", 'package custom\nimport "github.com/1lck/Lithe-IDEA/desktop/internal/termview"\nfunc f() {\n\t_ = termview.Messages{ScrollbarLabel: "Scroll"}\n}\n', {}],
    ["hovercard.Card", 'package custom\nimport "github.com/vivaui/viva/ui/hovercard"\nfunc f() {\n\t_ = hovercard.Card{Title: "Details", Description: "More info"}\n}\n', {}],
  ]) {
    const res = analyzeGoLocalization(src, opts);
    assert.ok(res.uiViolations.length > 0, `expected UI violation for ${label}`);
  }

  // Non-UI structs named Config/Spec in a UI package must not trigger false positives.
  {
    const res = analyzeGoLocalization(
      'package workbench\nimport "github.com/vivaui/viva/ui"\ntype Config struct { Title string }\ntype Spec struct { Label string }\nfunc f() {\n\t_ = Config{Title: "internal-id"}\n\t_ = Spec{Label: "internal-id"}\n}\n',
      { inUIPackage: true },
    );
    assert.deepEqual(res.uiViolations, []);
  }

  // 2. Trailing end-of-line i18n-exempt must not leak to the next line.
  {
    const res = analyzeGoLocalization(
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Text(c, "MB") // i18n-exempt: unit: megabyte\n\tui.Text(c, "Save")\n}\n',
      { inUIPackage: true },
    );
    assert.equal(res.exemptionErrors.length, 0);
    assert.equal(res.uiViolations.length, 1);
    assert.equal(res.uiViolations[0].callLine, 5);
  }
  {
    const res = analyzeGoLocalization(
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tx := 1 // i18n-exempt: example: wrong line\n\t_ = x\n\tui.Text(c, "Save")\n}\n',
      { inUIPackage: true },
    );
    assert.equal(res.exemptionErrors.length, 1);
    assert.equal(res.uiViolations.length, 1);
  }
  {
    const res = analyzeGoLocalization(
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\t/* i18n-exempt: unit: megabyte */ ui.Text(c, "MB")\n\tui.Text(c, "Save")\n}\n',
      { inUIPackage: true },
    );
    assert.equal(res.exemptionErrors.length, 0);
    assert.equal(res.uiViolations.length, 1);
    assert.equal(res.uiViolations[0].callLine, 5);
  }
  {
    const res = analyzeGoLocalization(
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\t/*\n\t   i18n-exempt: unit: megabyte\n\t*/\n\tui.Text(c, "MB")\n}\n',
      { inUIPackage: true },
    );
    assert.equal(res.exemptionErrors.length, 0);
    assert.equal(res.uiViolations.length, 0);
  }

  // 3. Reassigning outer var to i18n.Shared inside nested blocks and conditional branches.
  for (const [label, src, expectViolation] of [
    [
      "unconditional nested block clears outer taint",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\t{\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      false,
    ],
    [
      "if/else both translate outer var",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tif ok {\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t} else {\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      false,
    ],
    [
      "use inside if branch after translating outer var",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tif ok {\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t\tui.Text(c, msg)\n\t}\n}\n',
      false,
    ],
    [
      "single-branch if translates outer var preserves taint after if",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tif ok {\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "if translates outer var while else leaves it tainted",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tif ok {\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t} else {\n\t\t_ = msg\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "closure translating outer var preserves outer taint",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tfn := func() {\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\t_ = fn\n\tui.Text(c, msg)\n}\n',
      true,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }

  // 4. switch / select case clause scope isolation and conservative outer mutation handling.
  for (const [label, src, expectViolation] of [
    [
      "switch case shadow does not leak to sibling case",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, lang i18n.Language) {\n\tmsg := i18n.Shared(lang, "menu.settings")\n\tswitch tag {\n\tcase 1:\n\t\tmsg := "Hardcoded"\n\t\t_ = msg\n\tcase 2:\n\t\tui.Text(c, msg)\n\t}\n}\n',
      false,
    ],
    [
      "switch case taint caught on subsequent line inside clause",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int) {\n\tswitch tag {\n\tcase 1:\n\t\ta := 1\n\t\tmsg := "Hardcoded"\n\t\t_ = a\n\t\tui.Text(c, msg)\n\t}\n}\n',
      true,
    ],
    [
      "switch all cases including default translate outer var",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tswitch tag {\n\tcase 1:\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\tdefault:\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      false,
    ],
    [
      "switch without default preserves outer taint",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tswitch tag {\n\tcase 1:\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "switch case 1 mutates outer var; case 2 stays clean while post-switch is tainted",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, lang i18n.Language) {\n\tmsg := i18n.Shared(lang, "menu.settings")\n\tswitch tag {\n\tcase 1:\n\t\tmsg = "Hardcoded"\n\tcase 2:\n\t\tui.Text(c, msg)\n\t}\n}\n',
      false,
    ],
    [
      "switch case 1 mutates outer var; post-switch is tainted",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, lang i18n.Language) {\n\tmsg := i18n.Shared(lang, "menu.settings")\n\tswitch tag {\n\tcase 1:\n\t\tmsg = "Hardcoded"\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "select isolates case clauses",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ch chan string, lang i18n.Language) {\n\tmsg := i18n.Shared(lang, "menu.settings")\n\tselect {\n\tcase msg := <-ch:\n\t\t_ = msg\n\tcase <-ch:\n\t\tui.Text(c, msg)\n\t}\n}\n',
      false,
    ],
    [
      "select catches hardcoded text in second clause",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ch chan string) {\n\tselect {\n\tcase v := <-ch:\n\t\t_ = v\n\tdefault:\n\t\tmsg := "Hardcoded"\n\t\tui.Text(c, msg)\n\t}\n}\n',
      true,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }

  // 5. stripParens & matchBalanced must not confuse string literals like "(" or ":" with punct tokens.
  for (const [label, src, expectViolation] of [
    [
      "leading string '(' concat with hardcoded text",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Text(c, "(" + "Hardcoded")\n}\n',
      true,
    ],
    [
      "leading string '(' and trailing ')' around hardcoded text",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Text(c, "(" + "Hardcoded" + ")")\n}\n',
      true,
    ],
    [
      "leading string '(' concat with clean var",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tui.Text(c, "(" + name)\n}\n',
      false,
    ],
    [
      "trailing string ']' concat with hardcoded text",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tui.Text(c, "Hardcoded" + "]")\n}\n',
      true,
    ],
    [
      "map literal with ':' string key",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tm := map[string]string{":": "Hardcoded"}\n\tui.Text(c, m[":"])\n}\n',
      true,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }

  // 6. Multi-assignment evaluates all RHS expressions against pre-assignment scopes.
  for (const [label, src, expectViolation] of [
    [
      "swap moves taint to second LHS",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\ta := "Hardcoded"\n\tb := i18n.Shared(lang, "menu.settings")\n\ta, b = b, a\n\tui.Text(c, b)\n}\n',
      true,
    ],
    [
      "swap clears first LHS",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\ta := "Hardcoded"\n\tb := i18n.Shared(lang, "menu.settings")\n\ta, b = b, a\n\tui.Text(c, a)\n}\n',
      false,
    ],
    [
      "swap clears second LHS when first was clean",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\ta := i18n.Shared(lang, "menu.settings")\n\tb := "Hardcoded"\n\ta, b = b, a\n\tui.Text(c, b)\n}\n',
      false,
    ],
    [
      "multi short-decl reads pre-assignment first LHS",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\ta := "Hardcoded"\n\ta, d := i18n.Shared(lang, "menu.settings"), a\n\tui.Text(c, d)\n}\n',
      true,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }

  // End-to-end verifier check for textview.Spec in a package outside UI_PACKAGES.
  const root = await fixture(t);
  const customDir = path.join(root, "desktop/internal/customtext");
  await mkdir(customDir, { recursive: true });
  await writeFile(
    path.join(customDir, "spec.go"),
    'package customtext\nimport "github.com/vivaui/viva/ui/textview"\nfunc makeSpec() textview.Spec { return textview.Spec{Label: "Console"} }\n',
  );
  const res = spawnSync(
    process.execPath,
    [path.join(root, "scripts/i18n/verify-app-language-localization.mjs")],
    { encoding: "utf8", timeout: 5000 },
  );
  assert.notEqual(res.status, 0);
  assert.match(res.stderr, /desktop interface text must use shared\/i18n/);
});

test("desktop localization verifier isolates functions, models loop post/range, keeps printf candidates, tracks switch breaks, and avoids untracked exemptions", { timeout: 15000 }, () => {
  // 1. Uncalled function resetting package-level binding must not clear taint for sibling functions.
  {
    const res = analyzeGoLocalization(
      `package workbench
import "github.com/vivaui/viva/ui"
var title = "Settings"
func refresh(lang i18n.Language) {
	title = i18n.Shared(lang, "menu.settings")
	ui.Text(nil, title)
}
func draw(c ui.C) {
	ui.Text(c, title)
}
`,
      { inUIPackage: true },
    );
    assert.equal(res.uiViolations.length, 1);
    assert.equal(res.uiViolations[0].callLine, 9);
  }

  // 2. Loop post-statement and for-range assignment evaluation timing.
  for (const [label, src, expectViolation] of [
    [
      "for post translates after iter 1; body still sees initial taint",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, n int, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tfor i := 0; i < n; msg = i18n.Shared(lang, "menu.settings") {\n\t\tui.Text(c, msg)\n\t}\n}\n',
      true,
    ],
    [
      "for post translates; post-loop still sees initial taint on 0 iterations",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, n int, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tfor i := 0; i < n; msg = i18n.Shared(lang, "menu.settings") {\n\t\t_ = i\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "for post taints clean outer var",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, n int, lang i18n.Language) {\n\tmsg := i18n.Shared(lang, "menu.settings")\n\tfor i := 0; i < n; msg = "Hardcoded" {\n\t\t_ = i\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "for empty init with post tainting outer var",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool, lang i18n.Language) {\n\tmsg := i18n.Shared(lang, "menu.settings")\n\tfor ; ok; msg = "Hardcoded" {\n\t\tbreak\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "for init translates unconditionally before entry",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tfor msg = i18n.Shared(lang, "menu.settings"); ok; {\n\t\tui.Text(c, msg)\n\t}\n\tui.Text(c, msg)\n}\n',
      false,
    ],
    [
      "for-range clean slice clears msg inside body",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tfor _, msg = range []string{i18n.Shared(lang, "menu.settings")} {\n\t\tui.Text(c, msg)\n\t}\n}\n',
      false,
    ],
    [
      "for-range clean slice preserves pre-loop taint after loop (0 iterations)",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tfor _, msg = range []string{i18n.Shared(lang, "menu.settings")} {\n\t\t_ = msg\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "for-range tainted slice taints clean outer var after loop",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, lang i18n.Language) {\n\tmsg := i18n.Shared(lang, "menu.settings")\n\tfor _, msg = range []string{"Hardcoded"} {\n\t\t_ = msg\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }

  // 3. Branch merge preserves all format-string candidates for printf / Sprintf checks.
  for (const [label, src, expectViolation] of [
    [
      "if branch sets %s and else/pre sets Name: %s",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, showName bool, name string) {\n\tformat := "%s"\n\tif showName {\n\t\tformat = "Name: %s"\n\t}\n\tui.Textf(c, format, name)\n}\n',
      true,
    ],
    [
      "if sets %s and else sets Name: %s",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, showName bool, name string) {\n\tvar format string\n\tif showName {\n\t\tformat = "%s"\n\t} else {\n\t\tformat = "Name: %s"\n\t}\n\tui.Textf(c, format, name)\n}\n',
      true,
    ],
    [
      "copying merged format variable preserves all candidates",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, showName bool, name string) {\n\tformat := "%s"\n\tif showName {\n\t\tformat = "Name: %s"\n\t}\n\tcopied := format\n\tui.Textf(c, copied, name)\n}\n',
      true,
    ],
    [
      "fmt.Sprintf sees merged non-verb candidate",
      'package workbench\nimport (\n\t"fmt"\n\t"github.com/vivaui/viva/ui"\n)\nfunc draw(c ui.C, showName bool, name string) {\n\tformat := "%s"\n\tif showName {\n\t\tformat = "Name: %s"\n\t}\n\tui.Text(c, fmt.Sprintf(format, name))\n}\n',
      true,
    ],
    [
      "branches with only printf verbs remain clean under Textf",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, asInt bool, v any) {\n\tformat := "%s"\n\tif asInt {\n\t\tformat = "%d"\n\t}\n\tui.Textf(c, format, v)\n}\n',
      false,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }

  // 4. switch / select break exits are merged into post-switch state.
  for (const [label, src, expectViolation] of [
    [
      "switch case conditional break before translation preserves taint",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, skip bool, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tswitch tag {\n\tcase 1:\n\t\tif skip {\n\t\t\tbreak\n\t\t}\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\tdefault:\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "select case conditional break before translation preserves taint",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ch chan int, skip bool, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tselect {\n\tcase <-ch:\n\t\tif skip {\n\t\t\tbreak\n\t\t}\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\tdefault:\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "switch case break after tainting outer var preserves taint",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, skip bool, lang i18n.Language) {\n\tmsg := i18n.Shared(lang, "menu.settings")\n\tswitch tag {\n\tcase 1:\n\t\tmsg = "Hardcoded"\n\t\tif skip {\n\t\t\tbreak\n\t\t}\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\tdefault:\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
    [
      "inner for unlabeled break does not break outer switch",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, lang i18n.Language) {\n\tmsg := "Hardcoded"\n\tswitch tag {\n\tcase 1:\n\t\tfor i := 0; i < 1; i++ {\n\t\t\tbreak\n\t\t}\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\tdefault:\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      false,
    ],
    [
      "labeled break from inner loop breaks outer switch before translation",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, tag int, skip bool, lang i18n.Language) {\n\tmsg := "Hardcoded"\nouter:\n\tswitch tag {\n\tcase 1:\n\t\tfor i := 0; i < 1; i++ {\n\t\t\tif skip {\n\t\t\t\tbreak outer\n\t\t\t}\n\t\t}\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\tdefault:\n\t\tmsg = i18n.Shared(lang, "menu.settings")\n\t}\n\tui.Text(c, msg)\n}\n',
      true,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }

  // 5. Untracked LHS does not consume right-hand i18n-exempt annotations.
  for (const [label, src] of [
    [
      "struct field assignment",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc f(cfg *struct{ CacheKey string }) {\n\tcfg.CacheKey = "preview" // i18n-exempt: identifier: cache key\n}\n',
    ],
    [
      "blank identifier assignment",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc f() {\n\t_ = "preview" // i18n-exempt: identifier: discarded\n}\n',
    ],
    [
      "multi-assignment with untracked field on exempt line",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc f(c ui.C, cfg *struct{ CacheKey string }) {\n\ta := ""\n\ta, cfg.CacheKey = "",\n\t\t"preview" // i18n-exempt: identifier: unused on field\n\tui.Text(c, a)\n}\n',
    ],
    [
      "for-range without value binding",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc f() {\n\tfor range []string{"preview"} { // i18n-exempt: example: unused\n\t}\n}\n',
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.exemptionErrors.length, 1, label);
    assert.match(res.exemptionErrors[0].message, /unattached or unused exemption comment/, label);
  }
});

test("desktop localization verifier models func init() baseline and constant collection indexing", { timeout: 15000 }, () => {
  // 1. Package-level func init() updates baseline for functions declared before and after init().
  for (const [label, src, expectedCallLines] of [
    [
      "draw declared after init() sees init translation",
      `package workbench
import "github.com/vivaui/viva/ui"
var title = "Settings"
func init() {
	title = i18n.Shared(English, "menu.settings")
}
func draw(c ui.C) {
	ui.Text(c, title)
}
`,
      [],
    ],
    [
      "draw declared before init() sees init translation",
      `package workbench
import "github.com/vivaui/viva/ui"
var title = "Settings"
func draw(c ui.C) {
	ui.Text(c, title)
}
func init() {
	title = i18n.Shared(English, "menu.settings")
}
`,
      [],
    ],
    [
      "init() taint affects draw declared both before and after init()",
      `package workbench
import "github.com/vivaui/viva/ui"
var title = i18n.Shared(English, "menu.settings")
func drawBefore(c ui.C) {
	ui.Text(c, title)
}
func init() {
	title = "Hardcoded in init"
}
func drawAfter(c ui.C) {
	ui.Text(c, title)
}
`,
      [5, 11],
    ],
    [
      "ordinary sibling function remains isolated even when init() is present",
      `package workbench
import "github.com/vivaui/viva/ui"
var title = "Settings"
func init() {
	title = i18n.Shared(English, "menu.settings")
}
func refresh() {
	title = "Stale"
}
func draw(c ui.C) {
	ui.Text(c, title)
}
`,
      [],
    ],
    [
      "method named init() does not mutate package-level baseline",
      `package workbench
import "github.com/vivaui/viva/ui"
type model struct{}
var title = "Settings"
func (m *model) init() {
	title = i18n.Shared(English, "menu.settings")
}
func draw(c ui.C) {
	ui.Text(c, title)
}
`,
      [9],
    ],
    [
      "UI violation inside init() is reported exactly once",
      `package workbench
import "github.com/vivaui/viva/ui"
func init() {
	ui.Text(nil, "Hardcoded in init")
}
`,
      [4],
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.deepEqual(
      res.uiViolations.map((v) => v.callLine),
      expectedCallLines,
      label,
    );
  }

  // 2. Fixed index / constant key lookup on collection literals, plus dynamic fallback.
  for (const [label, src, expectViolation] of [
    [
      "slice constant index 0 (%s) is clean under Textf",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tformats := []string{"%s", "Name: %s"}\n\tui.Textf(c, formats[0], name)\n}\n',
      false,
    ],
    [
      "slice constant index 1 (Name: %s) is caught under Textf",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tformats := []string{"%s", "Name: %s"}\n\tui.Textf(c, formats[1], name)\n}\n',
      true,
    ],
    [
      "slice dynamic index falls back to union under Textf",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, i int, name string) {\n\tformats := []string{"%s", "Name: %s"}\n\tui.Textf(c, formats[i], name)\n}\n',
      true,
    ],
    [
      "map constant key clean (%s) vs tainted (Name: %s) vs dynamic key",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tm := map[string]string{"fmt": "%s", "msg": "Name: %s"}\n\tui.Textf(c, m["fmt"], name)\n}\n',
      false,
    ],
    [
      "map constant key tainted (Name: %s)",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tm := map[string]string{"fmt": "%s", "msg": "Name: %s"}\n\tui.Textf(c, m["msg"], name)\n}\n',
      true,
    ],
    [
      "map dynamic key falls back to union",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, k string, name string) {\n\tm := map[string]string{"fmt": "%s", "msg": "Name: %s"}\n\tui.Textf(c, m[k], name)\n}\n',
      true,
    ],
    [
      "inline slice literal constant index 0 (%s) is clean under Textf",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tui.Textf(c, []string{"%s", "Name: %s"}[0], name)\n}\n',
      false,
    ],
    [
      "inline slice literal constant index 1 (Name: %s) is caught under Textf",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tui.Textf(c, []string{"%s", "Name: %s"}[1], name)\n}\n',
      true,
    ],
    [
      "branch merge of collections falls back to union for constant index",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, ok bool, name string) {\n\tformats := []string{"%s", "Name: %s"}\n\tif ok {\n\t\tformats = []string{"%d", "%v"}\n\t}\n\tui.Textf(c, formats[0], name)\n}\n',
      true,
    ],
    [
      "dynamic index mutation invalidates exact elements and falls back to union",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, i int, name string) {\n\tformats := []string{"%s", "%d"}\n\tformats[i] = "Name: %s"\n\tui.Textf(c, formats[0], name)\n}\n',
      true,
    ],
    [
      "constant index mutation updates exact element cleanly",
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C, name string) {\n\tformats := []string{"%s", "Name: %s"}\n\tformats[1] = "%d"\n\tui.Textf(c, formats[1], name)\n}\n',
      false,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }

  // 3. Indexed composite literal assignment, inline element line preservation, init() early returns, and initially clean collections.
  {
    const res = analyzeGoLocalization(
      'package workbench\nimport "github.com/vivaui/viva/ui"\nfunc draw(c ui.C) {\n\tmsg := []string{"Save"}[0]\n\tui.Text(c, msg)\n}\n',
      { inUIPackage: true },
    );
    assert.equal(res.uiViolations.length, 1);
  }
  {
    const res = analyzeGoLocalization(
      `package workbench
import "github.com/vivaui/viva/ui"
func draw(c ui.C) {
	ui.Text(c, []string{
		"Settings",
	}[0])
}
`,
      { inUIPackage: true },
    );
    assert.equal(res.uiViolations.length, 1);
    assert.equal(res.uiViolations[0].taint.line, 5);
  }
  {
    const res = analyzeGoLocalization(
      `package workbench
import "github.com/vivaui/viva/ui"
func draw(c ui.C) {
	ui.Text(c, []string{
		// i18n-exempt: unit: megabyte
		"MB",
	}[0])
}
`,
      { inUIPackage: true },
    );
    assert.deepEqual(res.uiViolations, []);
    assert.deepEqual(res.exemptionErrors, []);
  }
  for (const [label, src, expectViolation] of [
    [
      "early return inside init() preserves pre-return taint",
      `package workbench
import "github.com/vivaui/viva/ui"
var title = "Settings"
func init() {
	if skip {
		return
	}
	title = i18n.Shared(English, "menu.settings")
}
func draw(c ui.C) {
	ui.Text(c, title)
}
`,
      true,
    ],
    [
      "early return inside init() after translating on all paths is clean",
      `package workbench
import "github.com/vivaui/viva/ui"
var title = "Settings"
func init() {
	if ready {
		title = i18n.Shared(English, "menu.settings")
		return
	}
	title = i18n.Shared(English, "menu.open")
}
func draw(c ui.C) {
	ui.Text(c, title)
}
`,
      false,
    ],
    [
      "return inside nested func literal in init() does not count as early init() return",
      `package workbench
import "github.com/vivaui/viva/ui"
var title = "Settings"
func init() {
	fn := func() {
		return
	}
	_ = fn
	title = i18n.Shared(English, "menu.settings")
}
func draw(c ui.C) {
	ui.Text(c, title)
}
`,
      false,
    ],
    [
      "initially clean map preserves exact keys after adding tainted entry",
      `package workbench
import "github.com/vivaui/viva/ui"
func draw(c ui.C) {
	labels := map[string]string{"main": ""}
	labels["debug"] = "Debug"
	ui.Text(c, labels["main"])
}
`,
      false,
    ],
    [
      "initially clean map catches read of newly added tainted key",
      `package workbench
import "github.com/vivaui/viva/ui"
func draw(c ui.C) {
	labels := map[string]string{"main": ""}
	labels["debug"] = "Debug"
	ui.Text(c, labels["debug"])
}
`,
      true,
    ],
    [
      "initially clean map keeps exact keys across unrelated branch merge",
      `package workbench
import "github.com/vivaui/viva/ui"
func draw(c ui.C, ok bool) {
	labels := map[string]string{"main": ""}
	if ok {
		_ = 1
	}
	labels["debug"] = "Debug"
	ui.Text(c, labels["main"])
}
`,
      false,
    ],
    [
      "initially clean slice preserves clean index 0 after mutating index 1",
      `package workbench
import "github.com/vivaui/viva/ui"
func draw(c ui.C, lang i18n.Language) {
	formats := []string{i18n.Shared(lang, "menu.settings"), ""}
	formats[1] = "Hardcoded"
	ui.Text(c, formats[0])
}
`,
      false,
    ],
  ]) {
    const res = analyzeGoLocalization(src, { inUIPackage: true });
    assert.equal(res.uiViolations.length > 0, expectViolation, label);
  }
});

test("repository localization check scans full desktop tree with zero violations", { timeout: 15000 }, async () => {
  const { filesScanned, violations } = await verifyLocalization(ROOT);
  assert.ok(filesScanned > 1000, `expected > 1000 scanned Go files, got ${filesScanned}`);
  assert.deepEqual(violations, []);
});
