// Structural Go tokenizer, ASI statement splitter, and scoped localization analyzer
// for scripts/i18n/verify-app-language-localization.mjs.

const NON_ASI_KEYWORDS = new Set([
  "case",
  "chan",
  "const",
  "default",
  "defer",
  "else",
  "for",
  "func",
  "go",
  "goto",
  "if",
  "import",
  "interface",
  "map",
  "package",
  "range",
  "select",
  "struct",
  "switch",
  "type",
  "var",
]);

const EXEMPT_CATEGORIES = new Set(["brand", "example", "identifier", "unit", "format"]);
const EXEMPT_PREFIX = /^i18n-exempt\s*:/i;
const EXEMPT_PATTERN = /^i18n-exempt\s*:\s*([a-zA-Z_][a-zA-Z0-9_-]*)\s*[:：]\s*(.+)$/u;

// Viva package-level UI functions and the 0-based argument positions that carry
// user-visible text (labels, messages, titles, placeholders).
const UI_PACKAGE_FN_TEXT_ARGS = new Map([
  ["Text", [1]],
  ["Textf", [1]],
  ["Wrap", [1]],
  ["Paragraph", [1]],
  ["Badge", [1]],
  ["Button", [1]],
  ["ButtonBase", [1]],
  ["Control", [1]],
  ["Checkbox", [2]],
  ["CheckboxBase", [2]],
  ["Switch", [2]],
  ["SwitchBase", [2]],
  ["Toggle", [2]],
  ["ToggleBase", [2]],
  ["DisclosureBase", [2]],
  ["FormField", [2]],
  ["Drawer", [2]],
  ["Modal", [2]],
  ["TextField", [2, 3]],
  ["TextFieldBase", [2, 3]],
  ["TextArea", [2, 3]],
  ["Radio", [3]],
  ["RadioBase", [3]],
  ["TabBase", [3]],
  ["ColorSwatch", [3]],
  ["ColorPicker", [3]],
  ["Combobox", [4]],
]);

// Receiver method calls (Viva MenuItems, Box, window title, workbench notifications,
// and legacy Frame methods) and the 0-based argument positions carrying visible text.
const METHOD_TEXT_ARGS = new Map([
  ["Item", [0]],
  ["Sub", [0]],
  ["Label", [0]],
  ["Hint", [0]],
  ["Placeholder", [0]],
  ["Tooltip", [0]],
  ["OverflowTooltip", [0]],
  ["Caption", [0]],
  ["Empty", [0]],
  ["MenuLabel", [0]],
  ["MenuHint", [0]],
  ["SwitchText", [0, 1]],
  ["ScrollbarLabels", [0, 1]],
  ["Action", [1]],
  ["Hit", [1]],
  ["HitWith", [1]],
  ["notify", [0]],
  ["notifyInfo", [0]],
  ["notifySuccess", [0]],
  ["notifyWarning", [0]],
  ["notifyError", [0]],
  ["SetTitle", [0]],
]);

// Legacy Viva *ui.Frame receiver methods whose argument layout differs from ui.* package calls.
const FRAME_METHOD_TEXT_ARGS = new Map([
  ["Text", [0]],
  ["Wrap", [0]],
  ["Paragraph", [0]],
  ["Badge", [0]],
  ["Button", [1]],
  ["ButtonBase", [1]],
  ["Toggle", [1]],
  ["ToggleBase", [1]],
  ["TabBase", [1]],
  ["RadioBase", [1]],
  ["OptionBase", [1]],
  ["DisclosureBase", [1]],
  ["Field", [2, 3]],
  ["FieldBase", [2, 3]],
  ["FieldArea", [2, 3]],
]);

const UI_STRUCT_TYPES = new Set([
  "gfx.HitOptions",
  "ui.ModalSpec",
  "ui.DrawerSpec",
  "ui.PopoverSpec",
  "app.OpenFileOptions",
  "app.OpenDirectoryOptions",
  "app.SaveFileOptions",
  "app.WindowOptions",
  "components.ChartSeries",
]);

const STRUCT_TEXT_FIELDS = new Set([
  "Label",
  "Hint",
  "Title",
  "Description",
  "Placeholder",
  "Tooltip",
]);

const TWO_CHAR_OPS = new Set([
  "==",
  "!=",
  "<=",
  ">=",
  ":=",
  "&&",
  "||",
  "<-",
  "++",
  "--",
  "+=",
  "-=",
  "*=",
  "/=",
  "%=",
  "&=",
  "|=",
  "^=",
  "<<",
  ">>",
  "&^",
]);

const THREE_CHAR_OPS = new Set(["...", "<<=", ">>=", "&^="]);

function decodeGoString(raw) {
  let out = "";
  for (let i = 1; i < raw.length - 1; i++) {
    const ch = raw[i];
    if (ch !== "\\") {
      out += ch;
      continue;
    }
    i++;
    const esc = raw[i];
    if (esc === "n") out += "\n";
    else if (esc === "r") out += "\r";
    else if (esc === "t") out += "\t";
    else if (esc === "a") out += "\x07";
    else if (esc === "b") out += "\b";
    else if (esc === "f") out += "\f";
    else if (esc === "v") out += "\v";
    else if (esc === "\\") out += "\\";
    else if (esc === '"') out += '"';
    else if (esc === "x" && i + 2 < raw.length - 1) {
      out += String.fromCharCode(parseInt(raw.slice(i + 1, i + 3), 16));
      i += 2;
    } else if (esc === "u" && i + 4 < raw.length - 1) {
      out += String.fromCodePoint(parseInt(raw.slice(i + 1, i + 5), 16));
      i += 4;
    } else if (esc === "U" && i + 8 < raw.length - 1) {
      out += String.fromCodePoint(parseInt(raw.slice(i + 1, i + 9), 16));
      i += 8;
    } else if (esc >= "0" && esc <= "7" && i + 2 < raw.length - 1) {
      out += String.fromCharCode(parseInt(raw.slice(i, i + 3), 8));
      i += 2;
    } else {
      out += esc ?? "";
    }
  }
  return out;
}

function triggersASI(tok) {
  if (!tok) return false;
  if (tok.type === "num" || tok.type === "str" || tok.type === "rawstr" || tok.type === "rune") {
    return true;
  }
  if (tok.type === "ident") {
    return !NON_ASI_KEYWORDS.has(tok.val);
  }
  if (tok.type === "punct") {
    return (
      tok.val === ")" ||
      tok.val === "]" ||
      tok.val === "}" ||
      tok.val === "++" ||
      tok.val === "--"
    );
  }
  return false;
}

export function tokenizeGo(source) {
  const tokens = [];
  const comments = [];
  let i = 0;
  let line = 1;
  const n = source.length;

  function maybeASI(atLine) {
    if (triggersASI(tokens[tokens.length - 1])) {
      tokens.push({ type: "semi", val: ";", line: atLine, synthetic: true });
    }
  }

  while (i < n) {
    const ch = source[i];
    if (ch === "\n") {
      maybeASI(line);
      line++;
      i++;
      continue;
    }
    if (ch === " " || ch === "\t" || ch === "\r") {
      i++;
      continue;
    }
    if (ch === "/" && source[i + 1] === "/") {
      const start = i + 2;
      i += 2;
      while (i < n && source[i] !== "\n") i++;
      comments.push({ line, endLine: line, text: source.slice(start, i) });
      continue;
    }
    if (ch === "/" && source[i + 1] === "*") {
      const startLine = line;
      const start = i + 2;
      let sawNL = false;
      i += 2;
      while (i < n && !(source[i] === "*" && source[i + 1] === "/")) {
        if (source[i] === "\n") {
          line++;
          sawNL = true;
        }
        i++;
      }
      comments.push({ line: startLine, endLine: line, text: source.slice(start, i) });
      i += 2;
      if (sawNL) maybeASI(line);
      continue;
    }
    if (ch === '"') {
      const startLine = line;
      let j = i + 1;
      while (j < n && source[j] !== '"') {
        if (source[j] === "\\") j += 2;
        else j++;
      }
      const raw = source.slice(i, Math.min(j + 1, n));
      tokens.push({ type: "str", raw, val: decodeGoString(raw), line: startLine });
      i = j + 1;
      continue;
    }
    if (ch === "`") {
      const startLine = line;
      let j = i + 1;
      while (j < n && source[j] !== "`") {
        if (source[j] === "\n") line++;
        j++;
      }
      const raw = source.slice(i, Math.min(j + 1, n));
      tokens.push({ type: "rawstr", raw, val: raw.slice(1, -1), line: startLine });
      i = j + 1;
      continue;
    }
    if (ch === "'") {
      const startLine = line;
      let j = i + 1;
      while (j < n && source[j] !== "'") {
        if (source[j] === "\\") j += 2;
        else j++;
      }
      const raw = source.slice(i, Math.min(j + 1, n));
      tokens.push({ type: "rune", raw, val: raw.slice(1, -1), line: startLine });
      i = j + 1;
      continue;
    }
    if (
      (ch >= "A" && ch <= "Z") ||
      (ch >= "a" && ch <= "z") ||
      ch === "_" ||
      ch.charCodeAt(0) > 127
    ) {
      let j = i + 1;
      while (j < n && /[\p{L}\p{N}_]/u.test(source[j])) j++;
      tokens.push({ type: "ident", val: source.slice(i, j), line });
      i = j;
      continue;
    }
    if (ch >= "0" && ch <= "9") {
      let j = i + 1;
      while (j < n && /[0-9A-Za-z_.]/.test(source[j])) j++;
      tokens.push({ type: "num", val: source.slice(i, j), line });
      i = j;
      continue;
    }
    if (ch === ";") {
      tokens.push({ type: "semi", val: ";", line, synthetic: false });
      i++;
      continue;
    }
    const three = source.slice(i, i + 3);
    if (THREE_CHAR_OPS.has(three)) {
      tokens.push({ type: "punct", val: three, line });
      i += 3;
      continue;
    }
    const two = source.slice(i, i + 2);
    if (TWO_CHAR_OPS.has(two)) {
      tokens.push({ type: "punct", val: two, line });
      i += 2;
      continue;
    }
    tokens.push({ type: "punct", val: ch, line });
    i++;
  }
  maybeASI(line);
  return { tokens, comments };
}

function matchBalanced(tokens, openIdx) {
  const open = tokens[openIdx].val;
  const close = open === "(" ? ")" : open === "[" ? "]" : "}";
  let depth = 0;
  for (let i = openIdx; i < tokens.length; i++) {
    if (tokens[i].type === "punct") {
      if (tokens[i].val === open) depth++;
      else if (tokens[i].val === close) {
        depth--;
        if (depth === 0) return i;
      }
    }
  }
  return tokens.length - 1;
}

function trimSemis(slice) {
  let start = 0;
  let end = slice.length;
  while (start < end && slice[start].type === "semi") start++;
  while (end > start && slice[end - 1].type === "semi") end--;
  return slice.slice(start, end);
}

function splitTopLevel(tokens, start, end, sep = ",") {
  const parts = [];
  let curStart = start;
  let depth = 0;
  for (let i = start; i < end; i++) {
    const tok = tokens[i];
    if (tok.type === "punct") {
      if (tok.val === "(" || tok.val === "[" || tok.val === "{") depth++;
      else if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth--;
      else if (tok.val === sep && depth === 0) {
        parts.push(trimSemis(tokens.slice(curStart, i)));
        curStart = i + 1;
      }
    }
  }
  const tail = trimSemis(tokens.slice(curStart, end));
  if (tail.length > 0) parts.push(tail);
  return parts;
}

function findTopLevel(tokens, start, end, pred) {
  let depth = 0;
  for (let i = start; i < end; i++) {
    const tok = tokens[i];
    if (depth === 0 && pred(tok, i)) return i;
    if (tok.type === "punct") {
      if (tok.val === "(" || tok.val === "[" || tok.val === "{") depth++;
      else if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth--;
    }
  }
  return -1;
}

function splitStatements(tokens, start, end) {
  const stmts = [];
  let curStart = start;
  let depth = 0;
  for (let i = start; i < end; i++) {
    const tok = tokens[i];
    if (tok.type === "punct") {
      if (tok.val === "(" || tok.val === "[" || tok.val === "{") depth++;
      else if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth--;
    } else if (tok.type === "semi" && depth === 0) {
      if (i > curStart) stmts.push([curStart, i]);
      curStart = i + 1;
    }
  }
  if (curStart < end) stmts.push([curStart, end]);
  return stmts;
}

function isStringToken(tok) {
  return tok && (tok.type === "str" || tok.type === "rawstr");
}

function stripPrintfVerbs(text) {
  return text.replace(
    /%%|%[-+# 0]*(?:\*|\d+)?(?:\.(?:\*|\d+))?(?:\[\d+\])?[vTtbcdoOqxXUeEfFgGsp]/g,
    "",
  );
}

function hasVisibleLetters(text) {
  return /\p{L}/u.test(text);
}

function parseImports(tokens) {
  let i = 0;
  if (tokens[i]?.val === "package") {
    i += 2;
    while (i < tokens.length && tokens[i].type === "semi") i++;
  }

  const i18nAliases = new Set();
  let i18nDot = false;
  let i18nImported = false;
  const uiAliases = new Set();
  let importsVivaUI = false;
  const fmtAliases = new Set();
  let fmtImported = false;

  function recordImport(alias, pkgPath) {
    if (alias === "_") return;
    if (pkgPath === "github.com/1lck/Lithe-IDEA/desktop/internal/i18n") {
      i18nImported = true;
      if (alias === ".") i18nDot = true;
      else i18nAliases.add(alias || "i18n");
    } else if (
      pkgPath === "github.com/vivaui/viva/ui" ||
      pkgPath === "github.com/Lithe-IDEA/viva/ui"
    ) {
      importsVivaUI = true;
      if (alias !== ".") uiAliases.add(alias || "ui");
    } else if (
      pkgPath === "github.com/vivaui/viva/base" ||
      pkgPath === "github.com/Lithe-IDEA/viva/base"
    ) {
      importsVivaUI = true;
    } else if (pkgPath === "fmt") {
      fmtImported = true;
      if (alias !== ".") fmtAliases.add(alias || "fmt");
    }
  }

  while (i < tokens.length && tokens[i].val === "import") {
    i++;
    if (tokens[i]?.val === "(") {
      const close = matchBalanced(tokens, i);
      for (const [s, e] of splitStatements(tokens, i + 1, close)) {
        if (s < e && isStringToken(tokens[s])) recordImport(null, tokens[s].val);
        else if (
          s + 1 < e &&
          (tokens[s].type === "ident" || tokens[s].val === ".") &&
          isStringToken(tokens[s + 1])
        ) {
          recordImport(tokens[s].val, tokens[s + 1].val);
        }
      }
      i = close + 1;
    } else {
      const end = findTopLevel(tokens, i, tokens.length, (tok) => tok.type === "semi");
      const stmtEnd = end === -1 ? tokens.length : end;
      if (i < stmtEnd && isStringToken(tokens[i])) recordImport(null, tokens[i].val);
      else if (
        i + 1 < stmtEnd &&
        (tokens[i].type === "ident" || tokens[i].val === ".") &&
        isStringToken(tokens[i + 1])
      ) {
        recordImport(tokens[i].val, tokens[i + 1].val);
      }
      i = stmtEnd;
    }
    while (i < tokens.length && tokens[i].type === "semi") i++;
  }

  // Test fixtures and snippets occasionally reference i18n./ui./fmt. without imports.
  if (!i18nImported) i18nAliases.add("i18n");
  if (uiAliases.size === 0) uiAliases.add("ui");
  if (!fmtImported) fmtAliases.add("fmt");

  return { i18nAliases, i18nDot, uiAliases, importsVivaUI, fmtAliases };
}

function parseExemptions(comments) {
  const validLines = new Map();
  const errors = [];

  for (const comment of comments) {
    const trimmed = comment.text.trim();
    if (!EXEMPT_PREFIX.test(trimmed)) continue;
    const match = trimmed.match(EXEMPT_PATTERN);
    if (!match) {
      errors.push({
        line: comment.line,
        message: "invalid i18n-exempt annotation (expected // i18n-exempt: <brand|example|identifier|unit|format>: <reason>)",
      });
      continue;
    }
    const category = match[1].toLowerCase();
    const reason = match[2].trim();
    if (!EXEMPT_CATEGORIES.has(category)) {
      errors.push({
        line: comment.line,
        message: `invalid i18n-exempt annotation (unsupported category ${match[1]})`,
      });
      continue;
    }
    if (reason.replace(/\s+/g, "").length < 2) {
      errors.push({
        line: comment.line,
        message: "invalid i18n-exempt annotation (missing reason)",
      });
      continue;
    }
    validLines.set(comment.endLine, { category, reason });
  }

  return {
    isExempt(line) {
      return validLines.has(line) || validLines.has(line - 1);
    },
    errors,
  };
}

function parseParameterMapLiteral(expr) {
  if (expr.length < 7) return null;
  if (
    expr[0].val !== "map" ||
    expr[1].val !== "[" ||
    expr[2].val !== "string" ||
    expr[3].val !== "]" ||
    expr[4].val !== "string" ||
    expr[5].val !== "{" ||
    expr[expr.length - 1].val !== "}"
  ) {
    return null;
  }
  const entries = splitTopLevel(expr, 6, expr.length - 1, ",");
  const keys = [];
  for (const entry of entries) {
    if (entry.length === 0) continue;
    const colonIdx = findTopLevel(entry, 0, entry.length, (tok) => tok.val === ":");
    if (colonIdx !== 1 || !isStringToken(entry[0])) {
      return { nonLiteralKey: true, keys: [] };
    }
    keys.push(entry[0].val);
  }
  return { nonLiteralKey: false, keys };
}

function collectSharedLookups(tokens, imports, { inCatalog, isI18nRuntime, inSettingsWindow }) {
  const lookups = [];
  const marketCalls = [];
  const bareRefs = [];

  for (let i = 0; i < tokens.length; i++) {
    const tok = tokens[i];
    if (isI18nRuntime) {
      // Allow the definitions of Shared and SharedFormat inside i18n.go itself.
      if (tok.val === "func" && (tokens[i + 1]?.val === "Shared" || tokens[i + 1]?.val === "SharedFormat")) {
        continue;
      }
    }

    let method = null;
    let callOpenIdx = -1;
    let isBare = false;

    if (
      tok.type === "ident" &&
      imports.i18nAliases.has(tok.val) &&
      tokens[i + 1]?.val === "." &&
      (tokens[i + 2]?.val === "Shared" || tokens[i + 2]?.val === "SharedFormat")
    ) {
      if (tokens[i - 1]?.val === ".") continue;
      method = tokens[i + 2].val;
      if (tokens[i + 3]?.val === "(") callOpenIdx = i + 3;
      else isBare = true;
    } else if (
      (inCatalog || imports.i18nDot) &&
      tok.type === "ident" &&
      (tok.val === "Shared" || tok.val === "SharedFormat")
    ) {
      if (tokens[i - 1]?.val === "." || tokens[i - 1]?.val === "func") continue;
      method = tok.val;
      if (tokens[i + 1]?.val === "(") callOpenIdx = i + 1;
      else isBare = true;
    }

    if (method) {
      if (isBare) {
        bareRefs.push({ line: tok.line, method });
        continue;
      }
      const closeIdx = matchBalanced(tokens, callOpenIdx);
      const args = splitTopLevel(tokens, callOpenIdx + 1, closeIdx, ",");
      const keyArg = args[1] ?? [];
      const literalKey = keyArg.length === 1 && isStringToken(keyArg[0]) ? keyArg[0].val : null;
      const mapArg = method === "SharedFormat" ? (args[2] ?? []) : null;
      const paramMap = mapArg ? parseParameterMapLiteral(mapArg) : null;
      lookups.push({
        line: tok.line,
        method,
        literalKey,
        paramMap,
      });
      continue;
    }

    if (
      inSettingsWindow &&
      tok.type === "ident" &&
      tok.val === "marketText" &&
      tokens[i + 1]?.val === "("
    ) {
      const closeIdx = matchBalanced(tokens, i + 1);
      const args = splitTopLevel(tokens, i + 2, closeIdx, ",");
      const keyArg = args[0] ?? [];
      const literalKey = keyArg.length === 1 && isStringToken(keyArg[0]) ? keyArg[0].val : null;
      marketCalls.push({ line: tok.line, literalKey });
    }
  }

  return { lookups, marketCalls, bareRefs };
}

function collectCatalogHandwrittenErrors(tokens, imports) {
  const errors = [];

  for (let i = 0; i < tokens.length; i++) {
    const tok = tokens[i];

    // 1. Struct field literal value: FieldName: "Settings"
    if (
      (tokens[i - 1]?.val === "{" || tokens[i - 1]?.val === "," || tokens[i - 1]?.type === "semi") &&
      tok.type === "ident" &&
      tokens[i + 1]?.val === ":" &&
      isStringToken(tokens[i + 2])
    ) {
      if (hasVisibleLetters(tokens[i + 2].val)) {
        errors.push({ line: tokens[i + 2].line, detail: `struct field ${tok.val}` });
      }
    }

    // 2. return "..."
    if (tok.val === "return" && isStringToken(tokens[i + 1])) {
      if (hasVisibleLetters(tokens[i + 1].val)) {
        errors.push({ line: tokens[i + 1].line, detail: "return literal" });
      }
    }

    // 3. fmt.Sprintf("...", ...)
    if (
      tok.type === "ident" &&
      imports.fmtAliases.has(tok.val) &&
      tokens[i + 1]?.val === "." &&
      tokens[i + 2]?.val === "Sprintf" &&
      tokens[i + 3]?.val === "("
    ) {
      const closeIdx = matchBalanced(tokens, i + 3);
      const args = splitTopLevel(tokens, i + 4, closeIdx, ",");
      if (args.length > 0 && args[0].length === 1 && isStringToken(args[0][0])) {
        if (hasVisibleLetters(stripPrintfVerbs(args[0][0].val))) {
          errors.push({ line: args[0][0].line, detail: "fmt.Sprintf literal" });
        }
      }
    }
  }

  return errors;
}

function evalTextTaint(expr, scopes, imports, exemptions) {
  expr = trimSemis(expr);
  while (
    expr.length >= 2 &&
    expr[0].val === "(" &&
    matchBalanced(expr, 0) === expr.length - 1
  ) {
    expr = trimSemis(expr.slice(1, -1));
  }
  if (expr.length === 0) return null;

  const parts = splitTopLevel(expr, 0, expr.length, "+");
  if (parts.length > 1) {
    for (const part of parts) {
      const hit = evalTextTaint(part, scopes, imports, exemptions);
      if (hit) return hit;
    }
    return null;
  }

  if (expr.length === 1 && isStringToken(expr[0])) {
    if (exemptions.isExempt(expr[0].line)) return null;
    if (hasVisibleLetters(expr[0].val)) {
      return { kind: "literal", raw: expr[0].raw, line: expr[0].line };
    }
    return null;
  }

  if (expr.length === 1 && expr[0].type === "ident") {
    const name = expr[0].val;
    for (let s = scopes.length - 1; s >= 0; s--) {
      if (scopes[s].has(name)) {
        const binding = scopes[s].get(name);
        if (binding) {
          return {
            kind: "indirect",
            ident: name,
            raw: binding.raw,
            defLine: binding.line,
            line: expr[0].line,
          };
        }
        return null;
      }
    }
    return null;
  }

  if (
    expr.length >= 4 &&
    expr[0].type === "ident" &&
    imports.fmtAliases.has(expr[0].val) &&
    expr[1].val === "." &&
    expr[2].val === "Sprintf" &&
    expr[3].val === "(" &&
    matchBalanced(expr, 3) === expr.length - 1
  ) {
    if (exemptions.isExempt(expr[0].line)) return null;
    const args = splitTopLevel(expr, 4, expr.length - 1, ",");
    if (args.length > 0 && args[0].length === 1 && isStringToken(args[0][0])) {
      if (!exemptions.isExempt(args[0][0].line) && hasVisibleLetters(stripPrintfVerbs(args[0][0].val))) {
        return { kind: "sprintf", raw: args[0][0].raw, line: args[0][0].line };
      }
    }
    for (let a = 1; a < args.length; a++) {
      const hit = evalTextTaint(args[a], scopes, imports, exemptions);
      if (hit) return hit;
    }
  }

  return null;
}

function bindVar(scopes, name, taint, isDecl) {
  if (name === "_") return;
  if (isDecl) {
    scopes[scopes.length - 1].set(name, taint);
    return;
  }
  for (let s = scopes.length - 1; s >= 0; s--) {
    if (scopes[s].has(name)) {
      if (s === scopes.length - 1) {
        // Unconditional reassignment in the declaring scope replaces previous state.
        scopes[s].set(name, taint);
      } else if (taint) {
        // Conditional/inner-block reassignment with a literal taints the outer variable.
        scopes[s].set(name, taint);
      }
      return;
    }
  }
}

function extractFuncParams(tokens, start, end, scope) {
  for (let i = start; i < end; i++) {
    if (tokens[i].val === "(") {
      const close = matchBalanced(tokens, i);
      const parts = splitTopLevel(tokens, i + 1, close, ",");
      for (const part of parts) {
        // Handle multi-name parameters like `a, b string` as well as single `a string`.
        if (part.length >= 1 && part[0].type === "ident") {
          scope.set(part[0].val, null);
        }
      }
      i = close;
    }
  }
}

function scanUICode(tokens, imports, exemptions) {
  const uiViolations = [];

  function report(site, callLine, taint) {
    if (exemptions.isExempt(callLine) || exemptions.isExempt(taint.line)) return;
    if (taint.defLine !== undefined && exemptions.isExempt(taint.defLine)) return;
    uiViolations.push({ site, callLine, taint });
  }

  function processAssignOrDecl(start, end, scopes, isDecl) {
    let s = start;
    if (tokens[s]?.val === "const" || tokens[s]?.val === "var") {
      isDecl = true;
      s++;
    }
    const eqIdx = findTopLevel(
      tokens,
      s,
      end,
      (tok) => tok.type === "punct" && (tok.val === ":=" || tok.val === "="),
    );
    if (eqIdx === -1) {
      if (isDecl && tokens[s]?.type === "ident") {
        const names = splitTopLevel(tokens, s, end, ",");
        for (const n of names) {
          if (n[0]?.type === "ident") scopes[scopes.length - 1].set(n[0].val, null);
        }
      }
      return false;
    }
    const isShort = tokens[eqIdx].val === ":=";
    const lhsParts = splitTopLevel(tokens, s, eqIdx, ",");
    const rhsParts = splitTopLevel(tokens, eqIdx + 1, end, ",");
    scanExpr(eqIdx + 1, end, scopes);
    for (let idx = 0; idx < lhsParts.length; idx++) {
      const lhs = lhsParts[idx];
      if (lhs.length >= 1 && lhs[0].type === "ident" && (lhs.length === 1 || isDecl)) {
        const rhs = rhsParts[idx];
        const taint = rhs ? evalTextTaint(rhs, scopes, imports, exemptions) : null;
        bindVar(
          scopes,
          lhs[0].val,
          taint ? { raw: taint.raw, line: taint.defLine ?? taint.line } : null,
          isDecl || isShort,
        );
      }
    }
    return true;
  }

  function scanExpr(start, end, scopes) {
    for (let i = start; i < end; i++) {
      const tok = tokens[i];

      // Function literal: func(...) ... { ... }
      if (tok.val === "func" && tokens[i + 1]?.val === "(") {
        const paramsClose = matchBalanced(tokens, i + 1);
        const braceIdx = findTopLevel(tokens, paramsClose + 1, end, (tk) => tk.val === "{");
        if (braceIdx !== -1) {
          const close = matchBalanced(tokens, braceIdx);
          const fnScope = new Map();
          extractFuncParams(tokens, i + 1, braceIdx, fnScope);
          scopes.push(fnScope);
          scanBlock(braceIdx + 1, close, scopes);
          scopes.pop();
          i = close;
          continue;
        }
      }

      // Struct composite literal field: Type{ Label: expr, ... } (only for known UI struct types,
      // or bare anonymous structs like HitOptions{Hint: "Help"} when type name ends with Options/Spec).
      if (
        tokens[i - 1]?.type === "ident" &&
        tok.val === "{" &&
        !(tokens[i - 2]?.val === "." && !UI_STRUCT_TYPES.has(`${tokens[i - 3]?.val}.${tokens[i - 1].val}`))
      ) {
        const typeName =
          tokens[i - 2]?.val === "." && tokens[i - 3]?.type === "ident"
            ? `${tokens[i - 3].val}.${tokens[i - 1].val}`
            : tokens[i - 1].val;
        const isUIStruct =
          UI_STRUCT_TYPES.has(typeName) ||
          /(?:HitOptions|ModalSpec|DrawerSpec|PopoverSpec|ChartSeries)$/.test(typeName);
        if (isUIStruct) {
          const closeBrace = matchBalanced(tokens, i);
          const entries = splitTopLevel(tokens, i + 1, closeBrace, ",");
          for (const entry of entries) {
            if (
              entry.length >= 3 &&
              entry[0].type === "ident" &&
              STRUCT_TEXT_FIELDS.has(entry[0].val) &&
              entry[1].val === ":"
            ) {
              const fieldExpr = trimSemis(entry.slice(2));
              const taint = evalTextTaint(fieldExpr, scopes, imports, exemptions);
              if (taint) report(`${entry[0].val}:`, entry[0].line, taint);
            }
          }
        }
      }

      // Package UI call: ui.Text(c, ...)
      if (
        tok.type === "ident" &&
        imports.uiAliases.has(tok.val) &&
        tokens[i + 1]?.val === "." &&
        tokens[i + 2]?.type === "ident" &&
        tokens[i + 3]?.val === "(" &&
        tokens[i - 1]?.val !== "."
      ) {
        const fnName = tokens[i + 2].val;
        const spec = UI_PACKAGE_FN_TEXT_ARGS.get(fnName);
        const close = matchBalanced(tokens, i + 3);
        if (spec) {
          const args = splitTopLevel(tokens, i + 4, close, ",");
          for (const idx of spec) {
            if (idx < args.length) {
              const taint = evalTextTaint(args[idx], scopes, imports, exemptions);
              if (taint) report(`${tok.val}.${fnName}`, tok.line, taint);
            }
          }
        }
        scanExpr(i + 4, close, scopes);
        i = close;
        continue;
      }

      // Receiver method call: box.Tooltip(...), menu.Item(...), a.notifyError(...), f.Text(...)
      if (
        tok.val === "." &&
        tokens[i + 1]?.type === "ident" &&
        tokens[i + 2]?.val === "("
      ) {
        const prev = tokens[i - 1];
        if (prev?.type === "ident" && imports.uiAliases.has(prev.val) && tokens[i - 2]?.val !== ".") {
          continue;
        }
        const mname = tokens[i + 1].val;
        const spec = METHOD_TEXT_ARGS.get(mname) ?? FRAME_METHOD_TEXT_ARGS.get(mname);
        const close = matchBalanced(tokens, i + 2);
        if (spec) {
          const args = splitTopLevel(tokens, i + 3, close, ",");
          for (const idx of spec) {
            if (idx < args.length) {
              const taint = evalTextTaint(args[idx], scopes, imports, exemptions);
              if (taint) report(`.${mname}`, tokens[i + 1].line, taint);
            }
          }
        }
        scanExpr(i + 3, close, scopes);
        i = close;
        continue;
      }
    }
  }

  function processStatement(start, end, scopes) {
    if (start >= end) return;
    const first = tokens[start];
    if (first.val === "package" || first.val === "import" || first.val === "type") return;

    if ((first.val === "const" || first.val === "var") && tokens[start + 1]?.val === "(") {
      const close = matchBalanced(tokens, start + 1);
      for (const [ds, de] of splitStatements(tokens, start + 2, close)) {
        processAssignOrDecl(ds, de, scopes, true);
      }
      return;
    }

    if (first.val === "func") {
      const braceIdx = findTopLevel(tokens, start, end, (tok) => tok.val === "{");
      if (braceIdx !== -1) {
        const close = matchBalanced(tokens, braceIdx);
        const fnScope = new Map();
        extractFuncParams(tokens, start + 1, braceIdx, fnScope);
        scopes.push(fnScope);
        scanBlock(braceIdx + 1, close, scopes);
        scopes.pop();
        return;
      }
    }

    if (first.val === "const" || first.val === "var") {
      processAssignOrDecl(start, end, scopes, true);
      return;
    }

    if (
      first.val === "if" ||
      first.val === "for" ||
      first.val === "switch" ||
      first.val === "select"
    ) {
      const braceIdx = findTopLevel(tokens, start, end, (tok) => tok.val === "{");
      if (braceIdx !== -1) {
        scopes.push(new Map());
        for (const [hs, he] of splitStatements(tokens, start + 1, braceIdx)) {
          if (!processAssignOrDecl(hs, he, scopes, false)) {
            scanExpr(hs, he, scopes);
          }
        }
        const close = matchBalanced(tokens, braceIdx);
        scopes.push(new Map());
        scanBlock(braceIdx + 1, close, scopes);
        scopes.pop();
        if (close + 1 < end && tokens[close + 1].val === "else") {
          if (tokens[close + 2]?.val === "{") {
            const elseClose = matchBalanced(tokens, close + 2);
            scopes.push(new Map());
            scanBlock(close + 3, elseClose, scopes);
            scopes.pop();
          } else {
            processStatement(close + 2, end, scopes);
          }
        }
        scopes.pop();
        return;
      }
    }

    if (first.val === "case" || first.val === "default") {
      const colon = findTopLevel(tokens, start, end, (tok) => tok.val === ":");
      if (colon !== -1 && colon + 1 < end) {
        scanBlock(colon + 1, end, scopes);
      }
      return;
    }

    if (first.val !== "return" && first.val !== "defer" && first.val !== "go") {
      if (processAssignOrDecl(start, end, scopes, false)) return;
    }

    scanExpr(start, end, scopes);
  }

  function scanBlock(start, end, scopes) {
    for (const [s, e] of splitStatements(tokens, start, end)) {
      processStatement(s, e, scopes);
    }
  }

  // Pre-pass: collect package-level const/var string bindings so forward references work.
  const pkgScope = new Map();
  for (const [s, e] of splitStatements(tokens, 0, tokens.length)) {
    const first = tokens[s];
    if ((first?.val === "const" || first?.val === "var") && tokens[s + 1]?.val === "(") {
      const close = matchBalanced(tokens, s + 1);
      for (const [ds, de] of splitStatements(tokens, s + 2, close)) {
        processAssignOrDecl(ds, de, [pkgScope], true);
      }
    } else if (first?.val === "const" || first?.val === "var") {
      processAssignOrDecl(s, e, [pkgScope], true);
    }
  }

  scanBlock(0, tokens.length, [pkgScope]);
  return uiViolations;
}

export function analyzeGoLocalization(source, options = {}) {
  const {
    inCatalog = false,
    isI18nRuntime = false,
    inSettingsWindow = false,
    inUIPackage = false,
  } = options;

  const { tokens, comments } = tokenizeGo(source);
  const imports = parseImports(tokens);
  const exemptions = parseExemptions(comments);

  const { lookups, marketCalls, bareRefs } = collectSharedLookups(tokens, imports, {
    inCatalog,
    isI18nRuntime,
    inSettingsWindow,
  });

  const catalogErrors =
    inCatalog && !isI18nRuntime ? collectCatalogHandwrittenErrors(tokens, imports) : [];

  const shouldCheckUI = !inCatalog && (inUIPackage || imports.importsVivaUI);
  const uiViolations = shouldCheckUI ? scanUICode(tokens, imports, exemptions) : [];

  return {
    lookups,
    marketCalls,
    bareRefs,
    catalogErrors,
    uiViolations,
    exemptionErrors: exemptions.errors,
  };
}
