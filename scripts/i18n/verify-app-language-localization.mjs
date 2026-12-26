#!/usr/bin/env node
// Desktop interface text must come from shared/i18n, and so must the text of the Agent Manager
// module's windows. Every literal i18n.Shared/SharedFormat lookup across them must name a key declared for desktop with matching parameters,
// i18n catalog files must not contain handwritten text, and UI packages must not render
// unlocalized text literals directly or via indirect variables.
import { existsSync, readdirSync, readFileSync, realpathSync } from "node:fs";
import path, { join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { loadContract } from "./generate-i18n.mjs";
import { analyzeGoLocalization } from "./go-localization-ast.mjs";

const UI_PACKAGES = new Set([
  "workbench",
  "agentchat",
  "settingswindow",
  "logwindow",
  "aiwindow",
  "pluginview",
  "pluginwindow",
  "editorview",
  "termview",
  "treelist",
  "uistyle",
  "windowcontrols",
]);

function collectGoFiles(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const fullPath = join(dir, entry.name);
    if (entry.isDirectory()) return collectGoFiles(fullPath);
    if (
      entry.name.endsWith(".go") &&
      !entry.name.endsWith("_test.go") &&
      !entry.name.endsWith(".generated.go")
    ) {
      return [fullPath];
    }
    return [];
  });
}

function validateKeyUsage(violations, relFile, line, method, key, desktopMessages, paramMap, marketWrapper = false) {
  if (key === null) {
    violations.push(
      marketWrapper
        ? `${relFile}:${line} (desktop marketText lookup requires a literal key)`
        : `${relFile}:${line} (desktop shared lookup requires a literal key)`,
    );
    return;
  }
  const message = desktopMessages.get(key);
  if (!message) {
    violations.push(`${relFile}:${line} (desktop key missing from shared/i18n: ${key})`);
    return;
  }
  const declared = Object.keys(message.parameters ?? {});
  const optional = Object.keys(message.optionalParameters ?? {});
  if (method === "Shared") {
    if (declared.length > 0) {
      violations.push(`${relFile}:${line} (desktop key requires SharedFormat: ${key})`);
    }
    return;
  }
  if (declared.length === 0) {
    violations.push(`${relFile}:${line} (desktop key has no parameters; use Shared instead of SharedFormat: ${key})`);
    return;
  }
  if (!paramMap) {
    violations.push(`${relFile}:${line} (desktop SharedFormat requires a literal parameter map: ${key})`);
    return;
  }
  if (paramMap.nonLiteralKey) {
    violations.push(`${relFile}:${line} (desktop SharedFormat requires literal parameter names: ${key})`);
    return;
  }
  const supplied = paramMap.keys;
  if (
    new Set(supplied).size !== supplied.length ||
    supplied.some((name) => !declared.includes(name)) ||
    declared.some((name) => !optional.includes(name) && !supplied.includes(name))
  ) {
    violations.push(`${relFile}:${line} (desktop SharedFormat parameters differ from shared/i18n: ${key})`);
  }
}

export async function verifyLocalization(root = fileURLToPath(new URL("../..", import.meta.url))) {
  const desktopRoot = join(root, "desktop");
  const violations = [];
  let filesScanned = 0;

  if (!existsSync(desktopRoot)) {
    return { filesScanned, violations };
  }

  const contract = await loadContract(root);
  const desktopMessages = new Map(
    contract.messages
      .filter((message) => message.platforms.includes("desktop"))
      .map((message) => [message.id, message]),
  );

  const internalRoot = join(desktopRoot, "internal");
  const moduleRoot = join(root, "module/agent-manager/internal");
  const i18nDir = join(internalRoot, "i18n");
  const settingsDir = join(internalRoot, "settingswindow");

  const files = [desktopRoot, moduleRoot].flatMap((dir) => (existsSync(dir) ? collectGoFiles(dir) : []));
  for (const file of files) {
    filesScanned++;
    const relFile = relative(root, file).split(sep).join("/");
    const text = readFileSync(file, "utf8");
    const inCatalog = file.startsWith(`${i18nDir}${sep}`);
    const isI18nRuntime = file === join(i18nDir, "i18n.go");
    const inSettingsWindow = file.startsWith(`${settingsDir}${sep}`);

    const packages = [internalRoot, moduleRoot].find((dir) => file.startsWith(`${dir}${sep}`));
    const inUIPackage = packages !== undefined && UI_PACKAGES.has(relative(packages, file).split(sep)[0]);

    const analysis = analyzeGoLocalization(text, {
      inCatalog,
      isI18nRuntime,
      inSettingsWindow,
      inUIPackage,
    });

    for (const exErr of analysis.exemptionErrors) {
      violations.push(`${relFile}:${exErr.line} (${exErr.message})`);
    }
    for (const bare of analysis.bareRefs) {
      violations.push(
        `${relFile}:${bare.line} (desktop shared lookup cannot be aliased or passed as a function value: ${bare.method})`,
      );
    }
    for (const lookup of analysis.lookups) {
      validateKeyUsage(
        violations,
        relFile,
        lookup.line,
        lookup.method,
        lookup.literalKey,
        desktopMessages,
        lookup.paramMap,
      );
    }
    for (const mcall of analysis.marketCalls) {
      validateKeyUsage(
        violations,
        relFile,
        mcall.line,
        "Shared",
        mcall.literalKey,
        desktopMessages,
        null,
        true,
      );
    }
    for (const catErr of analysis.catalogErrors) {
      violations.push(
        `${relFile}:${catErr.line} (desktop catalog contains handwritten interface text: ${catErr.detail})`,
      );
    }
    for (const uiErr of analysis.uiViolations) {
      violations.push(
        `${relFile}:${uiErr.callLine} (desktop interface text must use shared/i18n: ${uiErr.site} ${uiErr.taint.raw})`,
      );
    }
  }

  return { filesScanned, violations };
}

async function main() {
  const { violations } = await verifyLocalization();
  if (violations.length > 0) {
    console.error(
      "Localization violations (use i18n.Shared or i18n.SharedFormat with a key defined in shared/i18n):",
    );
    for (const v of violations) console.error(`  ${v}`);
    process.exit(1);
  }
  console.log("App-language localization check passed.");
}

if (
  process.argv[1] &&
  realpathSync(fileURLToPath(import.meta.url)) === realpathSync(path.resolve(process.argv[1]))
) {
  main().catch((error) => {
    console.error(error.message);
    process.exitCode = 1;
  });
}
