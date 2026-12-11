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
const EXEMPT_PREFIX = /^i18n-exempt(?:\s*[:：]|$)/i;
const EXEMPT_PATTERN = /^i18n-exempt\s*:\s*([a-zA-Z_][a-zA-Z0-9_-]*)\s*:\s*(.+)$/u;

// Viva package-level UI functions and the 0-based argument positions that carry
// user-visible text (labels, messages, titles, placeholders).
const UI_PACKAGE_FN_TEXT_ARGS = new Map([
  ["Text", [1]],
  ["Label", [1]],
  ["Bubble", [1]],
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
  ["Collapsible", [2]],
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

// Viva package-level UI functions whose format argument uses printf verbs before varargs.
const UI_PRINTF_FN_ARGS = new Map([["Textf", 1]]);

// Viva app package-level UI functions carrying user-visible text.
const APP_PACKAGE_FN_TEXT_ARGS = new Map([["ShowFatalError", [0, 1]]]);

// Receiver method calls (Viva MenuItems, Box, Toaster, window title, workbench notifications,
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
  ["Show", [0, 1]],
  ["ShowAction", [0, 1, 3]],
  ["ShowConfig", [0, 1]],
  ["Done", [1, 2]],
  ["notify", [0]],
  ["notifyInfo", [0]],
  ["notifySuccess", [0]],
  ["notifyWarning", [0]],
  ["notifyError", [0]],
  ["notifyKind", [0]],
  ["notifyAction", [0, 2]],
  ["notifyActions", [0, 1, 3, 5]],
  ["notifyOperationAction", [0, 1, 2]],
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
  "ui.DialogSpec",
  "ui.AlertDialogSpec",
  "ui.SplitButtonSpec",
  "ui.ToastConfig",
  "app.OpenFileOptions",
  "app.OpenDirectoryOptions",
  "app.SaveFileOptions",
  "app.SaveFileCheckbox",
  "app.WindowOptions",
  "components.ChartSeries",
]);

const BARE_UI_STRUCT_RE =
  /^(?:HitOptions|ModalSpec|DrawerSpec|PopoverSpec|DialogSpec|AlertDialogSpec|SplitButtonSpec|ToastConfig|SaveFileCheckbox|OpenFileOptions|OpenDirectoryOptions|SaveFileOptions|WindowOptions|ChartSeries)$/;

const STRUCT_TEXT_FIELDS = new Set([
  "Label",
  "Hint",
  "Title",
  "Description",
  "Placeholder",
  "Tooltip",
  "ActionLabel",
  "CancelLabel",
  "MenuLabel",
  "MenuHint",
  "Action",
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

function isCompositeInitLiteralBefore(tokens, braceIdx) {
  if (tokens[braceIdx - 1]?.val === "}" || isMapCompositeOpen(tokens, braceIdx)) return true;
  if (tokens[braceIdx - 1]?.type !== "ident") return false;
  let typeStart = braceIdx - 1;
  if (tokens[braceIdx - 2]?.val === "." && tokens[braceIdx - 3]?.type === "ident") {
    typeStart = braceIdx - 3;
  }
  const prev = tokens[typeStart - 1]?.val;
  return prev === "]" || prev === ":=" || prev === "=" || prev === "&" || prev === ",";
}

function findControlStmtEnd(tokens, kwIdx, maxEnd) {
  const kw = tokens[kwIdx].val;
  let depth = 0;
  let seenHeaderSemis = 0;
  const maxHeaderSemis = kw === "for" ? 2 : kw === "select" ? 0 : 1;

  for (let i = kwIdx + 1; i < maxEnd; i++) {
    const tok = tokens[i];
    if (tok.type === "punct") {
      if (tok.val === "(" || tok.val === "[") {
        depth++;
        continue;
      }
      if (tok.val === ")" || tok.val === "]") {
        depth--;
        continue;
      }
      if (tok.val === "{") {
        if (depth > 0) {
          depth++;
          continue;
        }
        const close = matchBalanced(tokens, i);
        const prev = tokens[i - 1]?.val;
        const next = tokens[close + 1];
        if (prev === "struct" || prev === "interface") {
          i = close;
          continue;
        }
        if (
          next &&
          (next.val === "{" ||
            next.val === "(" ||
            next.val === "." ||
            next.val === "[" ||
            next.val === ",")
        ) {
          i = close;
          continue;
        }
        if (
          next &&
          next.type === "semi" &&
          next.synthetic === false &&
          seenHeaderSemis < maxHeaderSemis &&
          isCompositeInitLiteralBefore(tokens, i)
        ) {
          seenHeaderSemis++;
          i = close + 1;
          continue;
        }
        if (next && next.type !== "semi" && next.val !== "}" && next.val !== "else") {
          i = close;
          continue;
        }
        if (kw === "if" && next?.val === "else") {
          if (tokens[close + 2]?.val === "{") {
            return matchBalanced(tokens, close + 2) + 1;
          }
          if (tokens[close + 2]?.val === "if") {
            return findControlStmtEnd(tokens, close + 2, maxEnd);
          }
        }
        return close + 1;
      }
      if (tok.val === "}") {
        depth--;
        continue;
      }
    } else if (tok.type === "semi" && depth === 0) {
      if (tok.synthetic === false && seenHeaderSemis < maxHeaderSemis) {
        seenHeaderSemis++;
        continue;
      }
      return i;
    }
  }
  return maxEnd;
}

function splitStatements(tokens, start, end) {
  const stmts = [];
  let curStart = start;
  let depth = 0;
  for (let i = start; i < end; i++) {
    const tok = tokens[i];
    if (depth === 0 && i === curStart) {
      if (tok.type === "semi") {
        curStart = i + 1;
        continue;
      }
      let head = curStart;
      if (tokens[head]?.type === "ident" && tokens[head + 1]?.val === ":") {
        head += 2;
      }
      const kw = tokens[head]?.val;
      if (kw === "if" || kw === "for" || kw === "switch" || kw === "select") {
        const stmtEnd = findControlStmtEnd(tokens, head, end);
        if (stmtEnd > curStart) stmts.push([curStart, stmtEnd]);
        curStart = stmtEnd;
        i = stmtEnd - 1;
        continue;
      }
    }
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
  let uiDot = false;
  const appAliases = new Set();
  let appDot = false;
  const componentsAliases = new Set();
  let componentsDot = false;
  const gfxAliases = new Set();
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
      if (alias === ".") uiDot = true;
      else uiAliases.add(alias || "ui");
    } else if (
      pkgPath === "github.com/vivaui/viva/base" ||
      pkgPath === "github.com/Lithe-IDEA/viva/base"
    ) {
      importsVivaUI = true;
    } else if (
      pkgPath === "github.com/vivaui/viva/app" ||
      pkgPath === "github.com/Lithe-IDEA/viva/app"
    ) {
      importsVivaUI = true;
      if (alias === ".") appDot = true;
      else appAliases.add(alias || "app");
    } else if (
      pkgPath === "github.com/vivaui/viva/components" ||
      pkgPath === "github.com/Lithe-IDEA/viva/components"
    ) {
      importsVivaUI = true;
      if (alias === ".") componentsDot = true;
      else componentsAliases.add(alias || "components");
    } else if (
      pkgPath === "github.com/vivaui/viva/gfx" ||
      pkgPath === "github.com/Lithe-IDEA/viva/gfx"
    ) {
      if (alias !== ".") gfxAliases.add(alias || "gfx");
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

  // Test fixtures and snippets occasionally reference i18n./ui./app./fmt. without imports.
  if (!i18nImported) i18nAliases.add("i18n");
  if (uiAliases.size === 0 && !uiDot) uiAliases.add("ui");
  if (appAliases.size === 0 && !appDot) appAliases.add("app");
  if (componentsAliases.size === 0 && !componentsDot) componentsAliases.add("components");
  if (gfxAliases.size === 0) gfxAliases.add("gfx");
  if (!fmtImported) fmtAliases.add("fmt");

  return {
    i18nAliases,
    i18nDot,
    uiAliases,
    uiDot,
    appAliases,
    appDot,
    componentsAliases,
    componentsDot,
    gfxAliases,
    importsVivaUI,
    fmtAliases,
  };
}

function parseExemptions(comments) {
  const validLines = new Map();
  const usedLines = new Set();
  const errors = [];

  for (const comment of comments) {
    const trimmed = comment.text.trim();
    if (!EXEMPT_PREFIX.test(trimmed)) continue;
    const match = trimmed.match(EXEMPT_PATTERN);
    if (!match) {
      errors.push({
        line: comment.line,
        message:
          "invalid i18n-exempt annotation (expected // i18n-exempt: <brand|example|identifier|unit|format>: <reason>)",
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
    validLines.set(comment.endLine, { line: comment.line, category, reason });
  }

  return {
    isExempt(line) {
      if (validLines.has(line)) {
        usedLines.add(line);
        return true;
      }
      if (validLines.has(line - 1)) {
        usedLines.add(line - 1);
        return true;
      }
      return false;
    },
    getUnusedErrors() {
      const unused = [];
      for (const [endLine, meta] of validLines.entries()) {
        if (!usedLines.has(endLine)) {
          unused.push({
            line: meta.line,
            message: "invalid i18n-exempt annotation (unattached or unused exemption comment)",
          });
        }
      }
      return unused;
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

const NO_EXEMPTIONS = {
  isExempt() {
    return false;
  },
};

function stripParens(expr) {
  let current = trimSemis(expr);
  while (
    current.length >= 2 &&
    current[0].val === "(" &&
    matchBalanced(current, 0) === current.length - 1
  ) {
    current = trimSemis(current.slice(1, -1));
  }
  return current;
}

function findMatchingOpenBackward(tokens, closeIdx) {
  const close = tokens[closeIdx]?.val;
  const open = close === ")" ? "(" : close === "]" ? "[" : "{";
  let depth = 0;
  for (let i = closeIdx; i >= 0; i--) {
    if (tokens[i].type === "punct") {
      if (tokens[i].val === close) depth++;
      else if (tokens[i].val === open) {
        depth--;
        if (depth === 0) return i;
      }
    }
  }
  return -1;
}

function findCompositeBodyBrace(expr, typeStart) {
  let depth = 0;
  for (let i = typeStart; i < expr.length; i++) {
    const tok = expr[i];
    if (depth === 0 && tok.val === "{") {
      // Skip `struct { ... }` type block before trailing `{ values }` if present.
      if (expr[i - 1]?.val === "struct") {
        i = matchBalanced(expr, i);
        continue;
      }
      return i;
    }
    if (tok.type === "punct") {
      if (tok.val === "(" || tok.val === "[" || tok.val === "{") depth++;
      else if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth--;
    }
  }
  return -1;
}

function isCatalogSharedCallExpr(expr, imports, treatCatalogSharedClean) {
  if (!treatCatalogSharedClean || expr.length < 4) return false;
  if (expr[expr.length - 1]?.val !== ")") return false;
  if (
    expr[0].type === "ident" &&
    (expr[0].val === "Shared" || expr[0].val === "SharedFormat") &&
    expr[1]?.val === "(" &&
    matchBalanced(expr, 1) === expr.length - 1
  ) {
    return true;
  }
  if (
    expr[0].type === "ident" &&
    imports.i18nAliases.has(expr[0].val) &&
    expr[1]?.val === "." &&
    (expr[2]?.val === "Shared" || expr[2]?.val === "SharedFormat") &&
    expr[3]?.val === "(" &&
    matchBalanced(expr, 3) === expr.length - 1
  ) {
    return true;
  }
  return false;
}

function evalCollectionTaint(expr, scopes, imports, exemptions, opts) {
  expr = stripParens(expr);
  if (expr.length === 0) return null;

  // Map literal: map[K]V{ k: v, ... } -> only check value side (never map keys).
  if (expr[0]?.val === "map" && expr[1]?.val === "[") {
    const keyClose = matchBalanced(expr, 1);
    const braceIdx = findCompositeBodyBrace(expr, keyClose + 1);
    if (braceIdx !== -1 && matchBalanced(expr, braceIdx) === expr.length - 1) {
      const entries = splitTopLevel(expr, braceIdx + 1, expr.length - 1, ",");
      for (const entry of entries) {
        const colon = findTopLevel(entry, 0, entry.length, (tok) => tok.val === ":");
        if (colon === -1) continue;
        const valHit = evalTextTaint(entry.slice(colon + 1), scopes, imports, exemptions, {
          ...opts,
          allowCollection: true,
        });
        if (valHit) return valHit;
      }
    }
    return null;
  }

  // Slice / array literal: []string{...}, [...]string{...}, [N]string{...}
  if (expr[0]?.val === "[") {
    const bracketClose = matchBalanced(expr, 0);
    const braceIdx = findCompositeBodyBrace(expr, bracketClose + 1);
    if (
      braceIdx !== -1 &&
      matchBalanced(expr, braceIdx) === expr.length - 1 &&
      braceIdx > bracketClose + 1 &&
      expr[braceIdx - 1]?.val === "string"
    ) {
      const entries = splitTopLevel(expr, braceIdx + 1, expr.length - 1, ",");
      for (const entry of entries) {
        const colon = findTopLevel(entry, 0, entry.length, (tok) => tok.val === ":");
        const elemExpr = colon !== -1 ? entry.slice(colon + 1) : entry;
        const elemHit = evalTextTaint(elemExpr, scopes, imports, exemptions, {
          ...opts,
          allowCollection: true,
        });
        if (elemHit) return elemHit;
      }
    }
    return null;
  }

  return null;
}

function evalTextTaint(expr, scopes, imports, exemptions, opts = {}) {
  const {
    stripPrintf = false,
    treatCatalogSharedClean = false,
    allowCollection = false,
  } = opts;
  expr = stripParens(expr);
  if (expr.length === 0) return null;

  if (isCatalogSharedCallExpr(expr, imports, treatCatalogSharedClean)) {
    return null;
  }

  // Indexing / slice access: target[idx]
  if (expr[expr.length - 1]?.val === "]") {
    const openIdx = findMatchingOpenBackward(expr, expr.length - 1);
    if (openIdx > 0) {
      const target = expr.slice(0, openIdx);
      const hit = evalTextTaint(target, scopes, imports, exemptions, {
        stripPrintf,
        treatCatalogSharedClean,
        allowCollection: true,
      });
      if (hit) return hit;
    }
  }

  const parts = splitTopLevel(expr, 0, expr.length, "+");
  if (parts.length > 1) {
    for (const part of parts) {
      const hit = evalTextTaint(part, scopes, imports, exemptions, {
        stripPrintf,
        treatCatalogSharedClean,
        allowCollection: false,
      });
      if (hit) return hit;
    }
    return null;
  }

  if (expr.length === 1 && isStringToken(expr[0])) {
    if (exemptions.isExempt(expr[0].line)) return null;
    const text = stripPrintf ? stripPrintfVerbs(expr[0].val) : expr[0].val;
    if (hasVisibleLetters(text)) {
      return { kind: "literal", raw: expr[0].raw, val: expr[0].val, line: expr[0].line };
    }
    return null;
  }

  if (expr.length === 1 && expr[0].type === "ident") {
    const name = expr[0].val;
    for (let s = scopes.length - 1; s >= 0; s--) {
      if (scopes[s].has(name)) {
        const binding = scopes[s].get(name);
        if (binding) {
          if (stripPrintf && binding.val !== undefined && !hasVisibleLetters(stripPrintfVerbs(binding.val))) {
            return null;
          }
          return {
            kind: "indirect",
            ident: name,
            raw: binding.raw,
            val: binding.val,
            defLine: binding.line,
            line: expr[0].line,
          };
        }
        return null;
      }
    }
    return null;
  }

  if (allowCollection) {
    if (
      expr.length >= 4 &&
      expr[0].type === "ident" &&
      expr[0].val === "append" &&
      expr[1]?.val === "(" &&
      matchBalanced(expr, 1) === expr.length - 1
    ) {
      const args = splitTopLevel(expr, 2, expr.length - 1, ",");
      for (const arg of args) {
        const hit = evalTextTaint(arg, scopes, imports, exemptions, opts);
        if (hit) return hit;
      }
    }
    const colHit = evalCollectionTaint(expr, scopes, imports, exemptions, opts);
    if (colHit) return colHit;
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
    if (args.length > 0) {
      const fmtHit = evalTextTaint(args[0], scopes, imports, exemptions, {
        stripPrintf: true,
        treatCatalogSharedClean,
        allowCollection: false,
      });
      if (fmtHit) return { kind: "sprintf", raw: fmtHit.raw, line: fmtHit.defLine ?? fmtHit.line };
    }
    for (let a = 1; a < args.length; a++) {
      const hit = evalTextTaint(args[a], scopes, imports, exemptions, {
        stripPrintf: false,
        treatCatalogSharedClean,
        allowCollection: false,
      });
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
        scopes[s].set(name, taint);
      } else if (taint) {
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
        if (part.length >= 1 && part[0].type === "ident") {
          scope.set(part[0].val, null);
        }
      }
      i = close;
    }
  }
}

function findFuncBodyBrace(tokens, funcKwIdx, end, isDecl) {
  let p = funcKwIdx + 1;
  if (isDecl) {
    if (tokens[p]?.val === "(") {
      p = matchBalanced(tokens, p) + 1;
    }
    if (tokens[p]?.type === "ident") p++;
    if (tokens[p]?.val === "[") {
      p = matchBalanced(tokens, p) + 1;
    }
  }
  if (tokens[p]?.val !== "(") return null;
  const paramsClose = matchBalanced(tokens, p);

  let depth = 0;
  for (let i = paramsClose + 1; i < end; i++) {
    const tok = tokens[i];
    if (depth === 0 && tok.val === "{") {
      const prev = tokens[i - 1]?.val;
      if (prev === "interface" || prev === "struct") {
        i = matchBalanced(tokens, i);
        continue;
      }
      return { paramsClose, braceIdx: i };
    }
    if (tok.type === "punct") {
      if (tok.val === "(" || tok.val === "[" || tok.val === "{") depth++;
      else if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth--;
    }
  }
  return null;
}

function findControlBodyBrace(tokens, start, end, isIf) {
  let effectiveEnd = end;
  while (effectiveEnd > start && tokens[effectiveEnd - 1].type === "semi") effectiveEnd--;
  let depth = 0;
  for (let i = start + 1; i < effectiveEnd; i++) {
    const tok = tokens[i];
    if (depth === 0 && tok.val === "{") {
      const close = matchBalanced(tokens, i);
      if (
        close === effectiveEnd - 1 ||
        (isIf && close + 1 < effectiveEnd && tokens[close + 1].val === "else")
      ) {
        return i;
      }
      i = close;
      continue;
    }
    if (tok.type === "punct") {
      if (tok.val === "(" || tok.val === "[" || tok.val === "{") depth++;
      else if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth--;
    }
  }
  return -1;
}

function canonicalUIStructName(tokens, braceIdx, imports) {
  if (
    braceIdx >= 3 &&
    tokens[braceIdx - 1]?.type === "ident" &&
    tokens[braceIdx - 2]?.val === "." &&
    tokens[braceIdx - 3]?.type === "ident"
  ) {
    const pkgAlias = tokens[braceIdx - 3].val;
    const typeName = tokens[braceIdx - 1].val;
    if (imports.uiAliases.has(pkgAlias)) return `ui.${typeName}`;
    if (imports.appAliases.has(pkgAlias)) return `app.${typeName}`;
    if (imports.componentsAliases.has(pkgAlias)) return `components.${typeName}`;
    if (imports.gfxAliases.has(pkgAlias)) return `gfx.${typeName}`;
    return `${pkgAlias}.${typeName}`;
  }
  if (braceIdx >= 1 && tokens[braceIdx - 1]?.type === "ident") {
    return tokens[braceIdx - 1].val;
  }
  return null;
}

function isUIStructName(typeName) {
  if (!typeName) return false;
  if (typeName.includes(".")) return UI_STRUCT_TYPES.has(typeName);
  return BARE_UI_STRUCT_RE.test(typeName);
}

function isMapCompositeOpen(tokens, braceIdx) {
  let j = braceIdx - 1;
  while (j >= 0 && tokens[j].type === "semi") j--;
  // Walk backwards over map value type to check whether `]` pairs with `map[`
  let depth = 0;
  for (let k = j; k >= 0; k--) {
    const tok = tokens[k];
    if (tok.type === "punct") {
      if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth++;
      else if (tok.val === "(" || tok.val === "[" || tok.val === "{") {
        if (depth === 0) return false;
        depth--;
        if (depth === 0 && tok.val === "[" && tokens[k - 1]?.val === "map") return true;
      }
    } else if (depth === 0 && (tok.type === "semi" || tok.val === "=" || tok.val === ":=" || tok.val === "return" || tok.val === ",")) {
      return false;
    }
  }
  return false;
}

function walkScopedCode(tokens, imports, exemptions, handlers) {
  const {
    treatCatalogSharedClean = false,
    onUICall = null,
    onUITextfCall = null,
    onStructEntries = null,
    onReturn = null,
    onSprintfCall = null,
  } = handlers;

  function toBinding(taint) {
    if (!taint) return null;
    return {
      raw: taint.raw,
      val: taint.val,
      line: taint.defLine ?? taint.line,
    };
  }

  function processAssignOrDecl(start, end, scopes, isDecl, opts = {}) {
    const { skipScanExpr = false } = opts;
    let s = start;
    if (tokens[s]?.val === "const" || tokens[s]?.val === "var") {
      isDecl = true;
      s++;
    }
    const eqIdx = findTopLevel(
      tokens,
      s,
      end,
      (tok) => tok.type === "punct" && (tok.val === ":=" || tok.val === "=" || tok.val === "+="),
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
    const op = tokens[eqIdx].val;
    const isShort = op === ":=";
    const isPlusEq = op === "+=";
    const lhsParts = splitTopLevel(tokens, s, eqIdx, ",");
    const rhsParts = splitTopLevel(tokens, eqIdx + 1, end, ",");
    if (!skipScanExpr) scanExpr(eqIdx + 1, end, scopes);

    if (isPlusEq) {
      const lhs = lhsParts[0];
      const rhs = rhsParts[0];
      if (lhs?.length === 1 && lhs[0].type === "ident" && rhs) {
        const taint = evalTextTaint(rhs, scopes, imports, exemptions, {
          treatCatalogSharedClean,
          allowCollection: false,
        });
        if (taint) bindVar(scopes, lhs[0].val, toBinding(taint), false);
      }
      return true;
    }

    if (rhsParts.length === 1 && rhsParts[0]?.[0]?.val === "range") {
      const colExpr = rhsParts[0].slice(1);
      const colTaint = evalCollectionTaint(colExpr, scopes, imports, exemptions, {
        treatCatalogSharedClean,
        allowCollection: true,
      }) ?? evalTextTaint(colExpr, scopes, imports, exemptions, {
        treatCatalogSharedClean,
        allowCollection: true,
      });
      if (lhsParts.length >= 2 && lhsParts[1]?.length >= 1 && lhsParts[1][0].type === "ident") {
        bindVar(scopes, lhsParts[1][0].val, toBinding(colTaint), isDecl || isShort);
      }
      if (lhsParts.length >= 1 && lhsParts[0]?.length >= 1 && lhsParts[0][0].type === "ident") {
        bindVar(scopes, lhsParts[0][0].val, null, isDecl || isShort);
      }
      return true;
    }

    for (let idx = 0; idx < lhsParts.length; idx++) {
      const lhs = lhsParts[idx];
      if (lhs.length >= 1 && lhs[0].type === "ident" && (lhs.length === 1 || isDecl)) {
        const rhs = rhsParts[idx];
        const taint = rhs
          ? evalTextTaint(rhs, scopes, imports, exemptions, {
              treatCatalogSharedClean,
              allowCollection: true,
            })
          : null;
        bindVar(scopes, lhs[0].val, toBinding(taint), isDecl || isShort);
      }
    }
    return true;
  }

  function inspectStructFields(openBrace, closeBrace, structLabel, scopes) {
    if (!onStructEntries) return;
    const entries = splitTopLevel(tokens, openBrace + 1, closeBrace, ",");
    onStructEntries(entries, structLabel, scopes);
  }

  function scanExpr(start, end, scopes) {
    for (let i = start; i < end; i++) {
      const tok = tokens[i];

      // Function literal: func(...) ... { ... }
      if (tok.val === "func" && tokens[i + 1]?.val === "(") {
        const fnInfo = findFuncBodyBrace(tokens, i, end, false);
        if (fnInfo) {
          const close = matchBalanced(tokens, fnInfo.braceIdx);
          const fnScope = new Map();
          extractFuncParams(tokens, i + 1, fnInfo.braceIdx, fnScope);
          scopes.push(fnScope);
          scanBlock(fnInfo.braceIdx + 1, close, scopes);
          scopes.pop();
          i = close;
          continue;
        }
      }

      // True anonymous struct literal: struct { ... }{ Field: expr, ... }
      if (tok.val === "struct" && tokens[i + 1]?.val === "{") {
        const typeClose = matchBalanced(tokens, i + 1);
        if (tokens[typeClose + 1]?.val === "{") {
          const litOpen = typeClose + 1;
          const litClose = matchBalanced(tokens, litOpen);
          if (tokens[i - 1]?.val === "]" || (tokens[i - 1]?.val === "*" && tokens[i - 2]?.val === "]")) {
            const elems = splitTopLevel(tokens, litOpen + 1, litClose, ",");
            for (const elem of elems) {
              if (elem[0]?.val === "{" && elem[elem.length - 1]?.val === "}") {
                const entries = splitTopLevel(elem, 1, elem.length - 1, ",");
                if (onStructEntries) onStructEntries(entries, "anonymous struct", scopes);
              }
            }
          } else {
            inspectStructFields(litOpen, litClose, "anonymous struct", scopes);
          }
          scanExpr(litOpen + 1, litClose, scopes);
          i = litClose;
          continue;
        }
      }

      // Named / slice-of-named composite struct literal: Type{ Field: ... }, []Type{{...}}, []*Type{{...}}
      if (tokens[i - 1]?.type === "ident" && tok.val === "{") {
        const typeName = canonicalUIStructName(tokens, i, imports);
        const typeStart =
          tokens[i - 2]?.val === "." && tokens[i - 3]?.type === "ident" ? i - 3 : i - 1;
        const isSliceOfStruct =
          tokens[typeStart - 1]?.val === "]" ||
          (tokens[typeStart - 1]?.val === "*" && tokens[typeStart - 2]?.val === "]");
        const closeBrace = matchBalanced(tokens, i);
        if (onStructEntries && !isMapCompositeOpen(tokens, i)) {
          if (isSliceOfStruct && (treatCatalogSharedClean || isUIStructName(typeName))) {
            const elems = splitTopLevel(tokens, i + 1, closeBrace, ",");
            for (const elem of elems) {
              if (elem[0]?.val === "{" && elem[elem.length - 1]?.val === "}") {
                const entries = splitTopLevel(elem, 1, elem.length - 1, ",");
                onStructEntries(entries, typeName, scopes);
              }
            }
          } else if (treatCatalogSharedClean || isUIStructName(typeName)) {
            inspectStructFields(i, closeBrace, typeName, scopes);
          }
        }
      }

      // Package call: ui.*, app.*, fmt.Sprintf
      if (
        tok.type === "ident" &&
        (imports.uiAliases.has(tok.val) ||
          imports.appAliases.has(tok.val) ||
          (onSprintfCall && imports.fmtAliases.has(tok.val))) &&
        tokens[i + 1]?.val === "." &&
        tokens[i + 2]?.type === "ident" &&
        tokens[i + 3]?.val === "(" &&
        tokens[i - 1]?.val !== "."
      ) {
        const pkgAlias = tok.val;
        const fnName = tokens[i + 2].val;
        const close = matchBalanced(tokens, i + 3);
        const args = splitTopLevel(tokens, i + 4, close, ",");

        if (onSprintfCall && imports.fmtAliases.has(pkgAlias) && fnName === "Sprintf") {
          onSprintfCall(args, tok.line, scopes);
        }
        if (onUITextfCall && imports.uiAliases.has(pkgAlias) && UI_PRINTF_FN_ARGS.has(fnName)) {
          onUITextfCall(`${pkgAlias}.${fnName}`, UI_PRINTF_FN_ARGS.get(fnName), args, tok.line, scopes);
        } else if (onUICall && imports.uiAliases.has(pkgAlias) && UI_PACKAGE_FN_TEXT_ARGS.has(fnName)) {
          onUICall(`${pkgAlias}.${fnName}`, UI_PACKAGE_FN_TEXT_ARGS.get(fnName), args, tok.line, scopes);
        } else if (onUICall && imports.appAliases.has(pkgAlias) && APP_PACKAGE_FN_TEXT_ARGS.has(fnName)) {
          onUICall(`${pkgAlias}.${fnName}`, APP_PACKAGE_FN_TEXT_ARGS.get(fnName), args, tok.line, scopes);
        }
        scanExpr(i + 4, close, scopes);
        i = close;
        continue;
      }

      // Dot-imported Viva UI package call: Text(c, ...)
      if (
        (imports.uiDot || imports.appDot) &&
        tok.type === "ident" &&
        tokens[i + 1]?.val === "(" &&
        tokens[i - 1]?.val !== "." &&
        tokens[i - 1]?.val !== "func"
      ) {
        const fnName = tok.val;
        if (imports.uiDot && UI_PRINTF_FN_ARGS.has(fnName) && onUITextfCall) {
          const close = matchBalanced(tokens, i + 1);
          const args = splitTopLevel(tokens, i + 2, close, ",");
          onUITextfCall(fnName, UI_PRINTF_FN_ARGS.get(fnName), args, tok.line, scopes);
          scanExpr(i + 2, close, scopes);
          i = close;
          continue;
        }
        if (
          onUICall &&
          ((imports.uiDot && UI_PACKAGE_FN_TEXT_ARGS.has(fnName)) ||
            (imports.appDot && APP_PACKAGE_FN_TEXT_ARGS.has(fnName)))
        ) {
          const spec = UI_PACKAGE_FN_TEXT_ARGS.get(fnName) ?? APP_PACKAGE_FN_TEXT_ARGS.get(fnName);
          const close = matchBalanced(tokens, i + 1);
          const args = splitTopLevel(tokens, i + 2, close, ",");
          onUICall(fnName, spec, args, tok.line, scopes);
          scanExpr(i + 2, close, scopes);
          i = close;
          continue;
        }
      }

      // Receiver method call: box.Tooltip(...), menu.Item(...), m.toaster.Show(...), f.Text(...)
      if (
        tok.val === "." &&
        tokens[i + 1]?.type === "ident" &&
        tokens[i + 2]?.val === "("
      ) {
        const prev = tokens[i - 1];
        if (
          prev?.type === "ident" &&
          (imports.uiAliases.has(prev.val) ||
            imports.appAliases.has(prev.val) ||
            imports.fmtAliases.has(prev.val)) &&
          tokens[i - 2]?.val !== "."
        ) {
          continue;
        }
        const mname = tokens[i + 1].val;
        const spec = METHOD_TEXT_ARGS.get(mname) ?? FRAME_METHOD_TEXT_ARGS.get(mname);
        const close = matchBalanced(tokens, i + 2);
        if (spec && onUICall) {
          const args = splitTopLevel(tokens, i + 3, close, ",");
          onUICall(`.${mname}`, spec, args, tokens[i + 1].line, scopes);
        }
        scanExpr(i + 3, close, scopes);
        i = close;
        continue;
      }
    }
  }

  function processStatement(start, end, scopes) {
    while (start + 1 < end && tokens[start]?.type === "ident" && tokens[start + 1]?.val === ":") {
      start += 2;
    }
    if (start >= end) return;
    const first = tokens[start];
    if (first.val === "package" || first.val === "import" || first.val === "type") return;

    if (first.val === "{") {
      const close = matchBalanced(tokens, start);
      scopes.push(new Map());
      scanBlock(start + 1, close, scopes);
      scopes.pop();
      return;
    }

    if ((first.val === "const" || first.val === "var") && tokens[start + 1]?.val === "(") {
      const close = matchBalanced(tokens, start + 1);
      for (const [ds, de] of splitStatements(tokens, start + 2, close)) {
        processAssignOrDecl(ds, de, scopes, true);
      }
      return;
    }

    if (first.val === "func") {
      const fnInfo = findFuncBodyBrace(tokens, start, end, true);
      if (fnInfo) {
        const close = matchBalanced(tokens, fnInfo.braceIdx);
        const fnScope = new Map();
        extractFuncParams(tokens, start + 1, fnInfo.braceIdx, fnScope);
        scopes.push(fnScope);
        scanBlock(fnInfo.braceIdx + 1, close, scopes);
        scopes.pop();
      }
      return;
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
      const isIf = first.val === "if";
      const braceIdx = findControlBodyBrace(tokens, start, end, isIf);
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
        if (isIf && close + 1 < end && tokens[close + 1].val === "else") {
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

    if (first.val === "return") {
      if (onReturn) {
        const retParts = splitTopLevel(tokens, start + 1, end, ",");
        onReturn(retParts, first.line, scopes);
      }
      scanExpr(start + 1, end, scopes);
      return;
    }

    if (first.val !== "defer" && first.val !== "go") {
      if (processAssignOrDecl(start, end, scopes, false)) return;
    }

    scanExpr(start, end, scopes);
  }

  function scanBlock(start, end, scopes) {
    for (const [s, e] of splitStatements(tokens, start, end)) {
      processStatement(s, e, scopes);
    }
  }

  // Pre-pass: collect package-level const/var string bindings without re-running scanExpr.
  const pkgScope = new Map();
  for (const [s, e] of splitStatements(tokens, 0, tokens.length)) {
    const first = tokens[s];
    if ((first?.val === "const" || first?.val === "var") && tokens[s + 1]?.val === "(") {
      const close = matchBalanced(tokens, s + 1);
      for (const [ds, de] of splitStatements(tokens, s + 2, close)) {
        processAssignOrDecl(ds, de, [pkgScope], true, { skipScanExpr: true });
      }
    } else if (first?.val === "const" || first?.val === "var") {
      processAssignOrDecl(s, e, [pkgScope], true, { skipScanExpr: true });
    }
  }

  scanBlock(0, tokens.length, [pkgScope]);
}

function collectCatalogHandwrittenErrors(tokens, imports) {
  const errors = [];

  walkScopedCode(tokens, imports, NO_EXEMPTIONS, {
    treatCatalogSharedClean: true,
    onStructEntries(entries, _structLabel, scopes) {
      for (const entry of entries) {
        if (entry.length >= 3 && entry[0].type === "ident" && entry[1].val === ":") {
          const fieldExpr = trimSemis(entry.slice(2));
          const taint = evalTextTaint(fieldExpr, scopes, imports, NO_EXEMPTIONS, {
            treatCatalogSharedClean: true,
            allowCollection: false,
          });
          if (taint) {
            errors.push({
              line: taint.defLine ?? taint.line,
              detail: `struct field ${entry[0].val}`,
            });
          }
        }
      }
    },
    onReturn(retParts, _line, scopes) {
      for (const part of retParts) {
        const taint = evalTextTaint(part, scopes, imports, NO_EXEMPTIONS, {
          treatCatalogSharedClean: true,
          allowCollection: false,
        });
        if (taint) {
          errors.push({
            line: taint.line,
            detail: taint.kind === "indirect" ? `indirect return (${taint.ident})` : "return literal",
          });
        }
      }
    },
    onSprintfCall(args, _line, scopes) {
      if (args.length > 0) {
        const fmtHit = evalTextTaint(args[0], scopes, imports, NO_EXEMPTIONS, {
          stripPrintf: true,
          treatCatalogSharedClean: true,
        });
        if (fmtHit) errors.push({ line: fmtHit.defLine ?? fmtHit.line, detail: "fmt.Sprintf literal" });
      }
      for (let a = 1; a < args.length; a++) {
        const argHit = evalTextTaint(args[a], scopes, imports, NO_EXEMPTIONS, {
          treatCatalogSharedClean: true,
        });
        if (argHit) errors.push({ line: argHit.defLine ?? argHit.line, detail: "fmt.Sprintf argument" });
      }
    },
  });

  return errors;
}

function scanUICode(tokens, imports, exemptions) {
  const uiViolations = [];

  function report(site, callLine, taint) {
    if (exemptions.isExempt(taint.line)) return;
    if (taint.defLine !== undefined && exemptions.isExempt(taint.defLine)) return;
    uiViolations.push({ site, callLine, taint });
  }

  walkScopedCode(tokens, imports, exemptions, {
    treatCatalogSharedClean: false,
    onUICall(site, spec, args, callLine, scopes) {
      for (const idx of spec) {
        if (idx < args.length) {
          const taint = evalTextTaint(args[idx], scopes, imports, exemptions);
          if (taint) report(site, callLine, taint);
        }
      }
    },
    onUITextfCall(site, fmtIdx, args, callLine, scopes) {
      if (fmtIdx < args.length) {
        const fmtHit = evalTextTaint(args[fmtIdx], scopes, imports, exemptions, { stripPrintf: true });
        if (fmtHit) report(site, callLine, fmtHit);
      }
      for (let idx = fmtIdx + 1; idx < args.length; idx++) {
        const argHit = evalTextTaint(args[idx], scopes, imports, exemptions);
        if (argHit) report(site, callLine, argHit);
      }
    },
    onStructEntries(entries, structLabel, scopes) {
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
    },
  });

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
  const unusedExemptErrors = exemptions.getUnusedErrors();

  return {
    lookups,
    marketCalls,
    bareRefs,
    catalogErrors,
    uiViolations,
    exemptionErrors: [...exemptions.errors, ...unusedExemptErrors],
  };
}
