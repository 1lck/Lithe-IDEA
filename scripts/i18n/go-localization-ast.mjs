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
  "ui.AccordionItem",
  "app.OpenFileOptions",
  "app.OpenDirectoryOptions",
  "app.SaveFileOptions",
  "app.SaveFileCheckbox",
  "app.WindowOptions",
  "app.Config",
  "app.Notification",
  "app.Menu",
  "app.MenuBarItem",
  "app.MenuItem",
  "app.StatusItemConfig",
  "components.ChartSeries",
  "components.AreaChart",
  "components.BarChart",
  "components.ChartTooltipOptions",
  "components.AlertData",
  "components.AttachmentAction",
  "components.AttachmentData",
  "components.ButtonAction",
  "components.ButtonContent",
  "components.ButtonGroupOption",
  "components.CalendarDay",
  "components.CalendarOptions",
  "chart.TooltipOptions",
  "textview.Spec",
  "hovercard.Card",
  "editorview.Config",
  "editorview.Messages",
  "termview.Config",
  "termview.Messages",
]);

const BARE_UI_STRUCT_RE =
  /^(?:HitOptions|ModalSpec|DrawerSpec|PopoverSpec|DialogSpec|AlertDialogSpec|SplitButtonSpec|ToastConfig|AccordionItem|SaveFileCheckbox|OpenFileOptions|OpenDirectoryOptions|SaveFileOptions|WindowOptions|ChartSeries|AreaChart|BarChart|ChartTooltipOptions|AlertData|AttachmentAction|AttachmentData|ButtonAction|ButtonContent|ButtonGroupOption|CalendarDay|CalendarOptions)$/;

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
  "ScrollbarLabel",
  "SessionEnded",
  "RestartHint",
  "MonthTitle",
  "PreviousLabel",
  "NextLabel",
  "AccessibilityLabel",
  "Minimap",
  "HideMinimap",
  "ShowMinimap",
  "VerticalScrollbar",
  "HorizontalScrollbar",
  "VimNormal",
  "VimInsert",
  "VimReplace",
  "VimVisual",
  "VimVisualLine",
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
  const codeLines = new Set();
  let i = 0;
  let line = 1;
  let hasCodeOnLine = false;
  const n = source.length;

  function maybeASI(atLine) {
    if (triggersASI(tokens[tokens.length - 1])) {
      tokens.push({ type: "semi", val: ";", line: atLine, synthetic: true });
    }
  }

  function markCodeLine(startLine, endLine = startLine) {
    hasCodeOnLine = true;
    codeLines.add(startLine);
    codeLines.add(endLine);
  }

  while (i < n) {
    const ch = source[i];
    if (ch === "\n") {
      maybeASI(line);
      line++;
      i++;
      hasCodeOnLine = false;
      continue;
    }
    if (ch === " " || ch === "\t" || ch === "\r") {
      i++;
      continue;
    }
    if (ch === "/" && source[i + 1] === "/") {
      const hasCodeBefore = hasCodeOnLine;
      const start = i + 2;
      i += 2;
      while (i < n && source[i] !== "\n") i++;
      comments.push({ line, endLine: line, text: source.slice(start, i), hasCodeBefore });
      continue;
    }
    if (ch === "/" && source[i + 1] === "*") {
      const startLine = line;
      const hasCodeBefore = hasCodeOnLine;
      const start = i + 2;
      let sawNL = false;
      i += 2;
      while (i < n && !(source[i] === "*" && source[i + 1] === "/")) {
        if (source[i] === "\n") {
          line++;
          sawNL = true;
          hasCodeOnLine = false;
        }
        i++;
      }
      comments.push({ line: startLine, endLine: line, text: source.slice(start, i), hasCodeBefore });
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
      markCodeLine(startLine);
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
      markCodeLine(startLine, line);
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
      markCodeLine(startLine);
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
      markCodeLine(line);
      i = j;
      continue;
    }
    if (ch >= "0" && ch <= "9") {
      let j = i + 1;
      while (j < n && /[0-9A-Za-z_.]/.test(source[j])) j++;
      tokens.push({ type: "num", val: source.slice(i, j), line });
      markCodeLine(line);
      i = j;
      continue;
    }
    if (ch === ";") {
      tokens.push({ type: "semi", val: ";", line, synthetic: false });
      markCodeLine(line);
      i++;
      continue;
    }
    const three = source.slice(i, i + 3);
    if (THREE_CHAR_OPS.has(three)) {
      tokens.push({ type: "punct", val: three, line });
      markCodeLine(line);
      i += 3;
      continue;
    }
    const two = source.slice(i, i + 2);
    if (TWO_CHAR_OPS.has(two)) {
      tokens.push({ type: "punct", val: two, line });
      markCodeLine(line);
      i += 2;
      continue;
    }
    tokens.push({ type: "punct", val: ch, line });
    markCodeLine(line);
    i++;
  }
  maybeASI(line);
  for (const comment of comments) {
    comment.standalone = !comment.hasCodeBefore && !codeLines.has(comment.endLine);
  }
  return { tokens, comments };
}

function isPunct(tok, val) {
  return Boolean(tok && tok.type === "punct" && (val === undefined || tok.val === val));
}

function matchBalanced(tokens, openIdx) {
  const tok = tokens[openIdx];
  if (!isPunct(tok)) return -1;
  const open = tok.val;
  if (open !== "(" && open !== "[" && open !== "{") return -1;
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
  return -1;
}

function matchBalancedOrEnd(tokens, openIdx) {
  const close = matchBalanced(tokens, openIdx);
  return close === -1 ? tokens.length - 1 : close;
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
        const close = matchBalancedOrEnd(tokens, i);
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
          if (isPunct(tokens[close + 2], "{")) {
            return matchBalancedOrEnd(tokens, close + 2) + 1;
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
      while (head + 1 < end && tokens[head]?.type === "ident" && isPunct(tokens[head + 1], ":")) {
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

const IMPORT_SPECS = [
  {
    key: "i18n",
    paths: ["github.com/1lck/Lithe-IDEA/desktop/internal/i18n"],
    defaultAlias: "i18n",
    requireImportedForDefault: true,
    ui: false,
  },
  {
    key: "ui",
    paths: ["github.com/vivaui/viva/ui", "github.com/Lithe-IDEA/viva/ui"],
    defaultAlias: "ui",
    ui: true,
  },
  {
    key: "base",
    paths: ["github.com/vivaui/viva/base", "github.com/Lithe-IDEA/viva/base"],
    defaultAlias: null,
    ui: true,
  },
  {
    key: "app",
    paths: ["github.com/vivaui/viva/app", "github.com/Lithe-IDEA/viva/app"],
    defaultAlias: "app",
    ui: true,
  },
  {
    key: "components",
    paths: ["github.com/vivaui/viva/components", "github.com/Lithe-IDEA/viva/components"],
    defaultAlias: "components",
    ui: true,
  },
  {
    key: "gfx",
    paths: ["github.com/vivaui/viva/gfx", "github.com/Lithe-IDEA/viva/gfx"],
    defaultAlias: "gfx",
    ui: false,
  },
  {
    key: "textview",
    paths: ["github.com/vivaui/viva/ui/textview", "github.com/Lithe-IDEA/viva/ui/textview"],
    defaultAlias: "textview",
    ui: true,
  },
  {
    key: "hovercard",
    paths: ["github.com/vivaui/viva/ui/hovercard", "github.com/Lithe-IDEA/viva/ui/hovercard"],
    defaultAlias: "hovercard",
    ui: true,
  },
  {
    key: "chart",
    paths: ["github.com/vivaui/viva/ui/chart", "github.com/Lithe-IDEA/viva/ui/chart"],
    defaultAlias: "chart",
    ui: true,
  },
  {
    key: "editorview",
    paths: ["github.com/1lck/Lithe-IDEA/desktop/internal/editorview"],
    defaultAlias: "editorview",
    ui: true,
  },
  {
    key: "termview",
    paths: ["github.com/1lck/Lithe-IDEA/desktop/internal/termview"],
    defaultAlias: "termview",
    ui: true,
  },
  {
    key: "fmt",
    paths: ["fmt"],
    defaultAlias: "fmt",
    requireImportedForDefault: true,
    ui: false,
  },
];

const IMPORT_SPEC_BY_PATH = new Map();
for (const spec of IMPORT_SPECS) {
  for (const p of spec.paths) IMPORT_SPEC_BY_PATH.set(p, spec);
}

const STRUCT_PKG_KEYS = ["ui", "app", "components", "gfx", "textview", "hovercard", "chart", "editorview", "termview"];

function parseImports(tokens) {
  let i = 0;
  let packageName = null;
  if (tokens[i]?.val === "package") {
    if (tokens[i + 1]?.type === "ident") packageName = tokens[i + 1].val;
    i += 2;
    while (i < tokens.length && tokens[i].type === "semi") i++;
  }

  const pkgStates = new Map(
    IMPORT_SPECS.map((spec) => [spec.key, { aliases: new Set(), dot: false, imported: false }]),
  );
  let importsVivaUI = false;

  function recordImport(alias, pkgPath) {
    if (alias === "_") return;
    const spec = IMPORT_SPEC_BY_PATH.get(pkgPath);
    if (!spec) return;
    const state = pkgStates.get(spec.key);
    state.imported = true;
    if (spec.ui) importsVivaUI = true;
    if (alias === ".") {
      state.dot = true;
    } else if (spec.defaultAlias) {
      state.aliases.add(alias || spec.defaultAlias);
    }
  }

  while (i < tokens.length && tokens[i].val === "import") {
    i++;
    if (isPunct(tokens[i], "(")) {
      const close = matchBalancedOrEnd(tokens, i);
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
  for (const spec of IMPORT_SPECS) {
    if (!spec.defaultAlias) continue;
    const state = pkgStates.get(spec.key);
    if (spec.requireImportedForDefault) {
      if (!state.imported) state.aliases.add(spec.defaultAlias);
    } else if (state.aliases.size === 0 && !state.dot) {
      state.aliases.add(spec.defaultAlias);
    }
  }

  return {
    packageName,
    pkgStates,
    i18nAliases: pkgStates.get("i18n").aliases,
    i18nDot: pkgStates.get("i18n").dot,
    uiAliases: pkgStates.get("ui").aliases,
    uiDot: pkgStates.get("ui").dot,
    appAliases: pkgStates.get("app").aliases,
    appDot: pkgStates.get("app").dot,
    componentsAliases: pkgStates.get("components").aliases,
    componentsDot: pkgStates.get("components").dot,
    gfxAliases: pkgStates.get("gfx").aliases,
    importsVivaUI,
    fmtAliases: pkgStates.get("fmt").aliases,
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
    validLines.set(comment.endLine, {
      line: comment.line,
      category,
      reason,
      standalone: comment.standalone !== false,
    });
  }

  return {
    isExempt(line) {
      if (validLines.has(line)) {
        usedLines.add(line);
        return true;
      }
      const prev = validLines.get(line - 1);
      if (prev?.standalone) {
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
    const colonIdx = findTopLevel(entry, 0, entry.length, (tok) => isPunct(tok, ":"));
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
      const closeIdx = matchBalancedOrEnd(tokens, callOpenIdx);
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
      isPunct(tokens[i + 1], "(")
    ) {
      const closeIdx = matchBalancedOrEnd(tokens, i + 1);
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
    isPunct(current[0], "(") &&
    matchBalanced(current, 0) === current.length - 1
  ) {
    current = trimSemis(current.slice(1, -1));
  }
  return current;
}

function findMatchingOpenBackward(tokens, closeIdx) {
  const tok = tokens[closeIdx];
  if (!isPunct(tok)) return -1;
  const close = tok.val;
  if (close !== ")" && close !== "]" && close !== "}") return -1;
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
    if (depth === 0 && isPunct(tok, "{")) {
      // Skip `struct { ... }` type block before trailing `{ values }` if present.
      if (expr[i - 1]?.val === "struct") {
        i = matchBalancedOrEnd(expr, i);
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
  if (!isPunct(expr[expr.length - 1], ")")) return false;
  if (
    expr[0].type === "ident" &&
    (expr[0].val === "Shared" || expr[0].val === "SharedFormat") &&
    isPunct(expr[1], "(") &&
    matchBalanced(expr, 1) === expr.length - 1
  ) {
    return true;
  }
  if (
    expr[0].type === "ident" &&
    imports.i18nAliases.has(expr[0].val) &&
    isPunct(expr[1], ".") &&
    (expr[2]?.val === "Shared" || expr[2]?.val === "SharedFormat") &&
    isPunct(expr[3], "(") &&
    matchBalanced(expr, 3) === expr.length - 1
  ) {
    return true;
  }
  return false;
}

function parseConstIndexOrKey(idxTokens) {
  const trimmed = stripParens(idxTokens);
  if (trimmed.length !== 1) return null;
  const tok = trimmed[0];
  if (tok.type === "num" && /^\d+$/.test(tok.val)) {
    const idx = Number.parseInt(tok.val, 10);
    if (Number.isSafeInteger(idx)) return { kind: "index", key: idx };
  }
  if (isStringToken(tok)) {
    return { kind: "mapKey", key: tok.val };
  }
  return null;
}

function isCompositeLiteralExpr(expr) {
  return (expr[0]?.val === "map" && isPunct(expr[1], "[")) || isPunct(expr[0], "[");
}

function lookupBinding(scopes, name) {
  for (let s = scopes.length - 1; s >= 0; s--) {
    if (scopes[s].has(name)) return scopes[s].get(name) ?? null;
  }
  return null;
}

function candidatesToHits(candidates, { stripPrintf, ident, line }) {
  if (!candidates || candidates.length === 0) return [];
  const hits = [];
  for (const binding of candidates) {
    if (stripPrintf && binding.val !== undefined && !hasVisibleLetters(stripPrintfVerbs(binding.val))) {
      continue;
    }
    hits.push({
      kind: ident ? "indirect" : "literal",
      ...(ident ? { ident } : {}),
      raw: binding.raw,
      val: binding.val,
      ...(ident ? { defLine: binding.line } : {}),
      line: line ?? binding.line,
    });
  }
  return hits;
}

function evalCollectionBinding(expr, scopes, imports, exemptions, opts) {
  expr = stripParens(expr);
  if (expr.length === 0) return null;

  // Map literal: map[K]V{ k: v, ... } -> only check value side (never map keys).
  if (expr[0]?.val === "map" && isPunct(expr[1], "[")) {
    const keyClose = matchBalanced(expr, 1);
    if (keyClose === -1) return null;
    const braceIdx = findCompositeBodyBrace(expr, keyClose + 1);
    if (braceIdx !== -1 && matchBalanced(expr, braceIdx) === expr.length - 1) {
      const entries = splitTopLevel(expr, braceIdx + 1, expr.length - 1, ",");
      const elements = new Map();
      const allHits = [];
      let exact = true;
      for (const entry of entries) {
        const colon = findTopLevel(entry, 0, entry.length, (tok) => isPunct(tok, ":"));
        if (colon === -1) continue;
        const keyToks = stripParens(trimSemis(entry.slice(0, colon)));
        const elemTaints = evalTextTaints(entry.slice(colon + 1), scopes, imports, exemptions, {
          ...opts,
          allowCollection: true,
        });
        allHits.push(...elemTaints);
        if (keyToks.length === 1 && isStringToken(keyToks[0])) {
          elements.set(keyToks[0].val, toCandidateList(elemTaints));
        } else {
          exact = false;
        }
      }
      const candidates = toCandidateList(allHits) ?? [];
      if (candidates.length === 0 && !exact) return null;
      return { candidates, elements: exact ? elements : null };
    }
    return null;
  }

  // Slice / array literal: []string{...}, [...]string{...}, [N]string{...}
  if (isPunct(expr[0], "[")) {
    const bracketClose = matchBalanced(expr, 0);
    if (bracketClose === -1) return null;
    const braceIdx = findCompositeBodyBrace(expr, bracketClose + 1);
    if (
      braceIdx !== -1 &&
      matchBalanced(expr, braceIdx) === expr.length - 1 &&
      braceIdx > bracketClose + 1 &&
      expr[braceIdx - 1]?.val === "string"
    ) {
      const entries = splitTopLevel(expr, braceIdx + 1, expr.length - 1, ",");
      const elements = new Map();
      const allHits = [];
      let exact = true;
      let nextIdx = 0;
      for (const entry of entries) {
        const colon = findTopLevel(entry, 0, entry.length, (tok) => isPunct(tok, ":"));
        let elemExpr = entry;
        if (colon !== -1) {
          const keyToks = stripParens(trimSemis(entry.slice(0, colon)));
          if (keyToks.length === 1 && keyToks[0].type === "num" && /^\d+$/.test(keyToks[0].val)) {
            nextIdx = Number.parseInt(keyToks[0].val, 10);
          } else {
            exact = false;
          }
          elemExpr = entry.slice(colon + 1);
        }
        const elemTaints = evalTextTaints(elemExpr, scopes, imports, exemptions, {
          ...opts,
          allowCollection: true,
        });
        allHits.push(...elemTaints);
        if (exact) {
          elements.set(nextIdx, toCandidateList(elemTaints));
          nextIdx++;
        }
      }
      const candidates = toCandidateList(allHits) ?? [];
      if (candidates.length === 0 && !exact) return null;
      return { candidates, elements: exact ? elements : null };
    }
    return null;
  }

  return null;
}

function evalCollectionTaints(expr, scopes, imports, exemptions, opts) {
  const col = evalCollectionBinding(expr, scopes, imports, exemptions, opts);
  return col ? candidatesToHits(col.candidates, { stripPrintf: false }) : [];
}

function evalTextTaints(expr, scopes, imports, exemptions, opts = {}) {
  const {
    stripPrintf = false,
    treatCatalogSharedClean = false,
    allowCollection = false,
  } = opts;
  expr = stripParens(expr);
  if (expr.length === 0) return [];

  if (isCatalogSharedCallExpr(expr, imports, treatCatalogSharedClean)) {
    return [];
  }

  // Indexing / slice access: target[idx]
  if (isPunct(expr[expr.length - 1], "]")) {
    const openIdx = findMatchingOpenBackward(expr, expr.length - 1);
    if (openIdx > 0) {
      const target = stripParens(expr.slice(0, openIdx));
      const constSel = parseConstIndexOrKey(expr.slice(openIdx + 1, expr.length - 1));
      if (constSel !== null) {
        let targetBinding = null;
        if (target.length === 1 && target[0].type === "ident") {
          targetBinding = lookupBinding(scopes, target[0].val);
        } else if (isCompositeLiteralExpr(target)) {
          targetBinding = evalCollectionBinding(target, scopes, imports, exemptions, {
            stripPrintf: false,
            treatCatalogSharedClean,
            allowCollection: true,
          });
        }
        if (targetBinding?.elements) {
          const elemCandidates = targetBinding.elements.get(constSel.key) ?? null;
          const isIdentTarget = target.length === 1 && target[0].type === "ident";
          return candidatesToHits(elemCandidates, {
            stripPrintf,
            ident: isIdentTarget ? target[0].val : null,
            line: isIdentTarget ? expr[0].line : null,
          });
        }
      }
      const hits = evalTextTaints(target, scopes, imports, exemptions, {
        stripPrintf,
        treatCatalogSharedClean,
        allowCollection: true,
      });
      if (hits.length > 0) return hits;
    }
  }

  const parts = splitTopLevel(expr, 0, expr.length, "+");
  if (parts.length > 1) {
    const hits = [];
    for (const part of parts) {
      hits.push(
        ...evalTextTaints(part, scopes, imports, exemptions, {
          stripPrintf,
          treatCatalogSharedClean,
          allowCollection: false,
        }),
      );
    }
    return hits;
  }

  if (expr.length === 1 && isStringToken(expr[0])) {
    if (exemptions.isExempt(expr[0].line)) return [];
    const text = stripPrintf ? stripPrintfVerbs(expr[0].val) : expr[0].val;
    if (hasVisibleLetters(text)) {
      return [{ kind: "literal", raw: expr[0].raw, val: expr[0].val, line: expr[0].line }];
    }
    return [];
  }

  if (expr.length === 1 && expr[0].type === "ident") {
    const name = expr[0].val;
    const binding = lookupBinding(scopes, name);
    if (!binding) return [];
    return candidatesToHits(binding.candidates, {
      stripPrintf,
      ident: name,
      line: expr[0].line,
    });
  }

  if (allowCollection) {
    if (
      expr.length >= 4 &&
      expr[0].type === "ident" &&
      expr[0].val === "append" &&
      isPunct(expr[1], "(") &&
      matchBalanced(expr, 1) === expr.length - 1
    ) {
      const args = splitTopLevel(expr, 2, expr.length - 1, ",");
      const hits = [];
      for (const arg of args) {
        hits.push(...evalTextTaints(arg, scopes, imports, exemptions, opts));
      }
      if (hits.length > 0) return hits;
    }
    const colHits = evalCollectionTaints(expr, scopes, imports, exemptions, opts);
    if (colHits.length > 0) return colHits;
  }

  if (
    expr.length >= 4 &&
    expr[0].type === "ident" &&
    imports.fmtAliases.has(expr[0].val) &&
    isPunct(expr[1], ".") &&
    expr[2]?.val === "Sprintf" &&
    isPunct(expr[3], "(") &&
    matchBalanced(expr, 3) === expr.length - 1
  ) {
    if (exemptions.isExempt(expr[0].line)) return [];
    const args = splitTopLevel(expr, 4, expr.length - 1, ",");
    const hits = [];
    if (args.length > 0) {
      for (const fmtHit of evalTextTaints(args[0], scopes, imports, exemptions, {
        stripPrintf: true,
        treatCatalogSharedClean,
        allowCollection: false,
      })) {
        hits.push({ kind: "sprintf", raw: fmtHit.raw, line: fmtHit.defLine ?? fmtHit.line });
      }
    }
    for (let a = 1; a < args.length; a++) {
      hits.push(
        ...evalTextTaints(args[a], scopes, imports, exemptions, {
          stripPrintf: false,
          treatCatalogSharedClean,
          allowCollection: false,
        }),
      );
    }
    return hits;
  }

  return [];
}

function evalTextTaint(expr, scopes, imports, exemptions, opts = {}) {
  return evalTextTaints(expr, scopes, imports, exemptions, opts)[0] ?? null;
}

function bindVar(scopes, name, taint, isDecl) {
  if (name === "_") return;
  if (isDecl) {
    scopes[scopes.length - 1].set(name, taint);
    return;
  }
  for (let s = scopes.length - 1; s >= 0; s--) {
    if (scopes[s].has(name)) {
      scopes[s].set(name, taint);
      return;
    }
  }
}

function snapshotScopes(scopes) {
  return scopes.map((scope) => new Map(scope));
}

function restoreScopes(scopes, snapshot) {
  for (let s = 0; s < snapshot.length; s++) {
    scopes[s].clear();
    for (const [key, val] of snapshot[s]) {
      scopes[s].set(key, val);
    }
  }
}

function mergeCandidateLists(lists) {
  const seen = new Set();
  const merged = [];
  for (const list of lists) {
    if (!list) continue;
    for (const item of list) {
      const key = `${item.raw ?? ""}\0${item.val ?? ""}\0${item.line ?? ""}`;
      if (!seen.has(key)) {
        seen.add(key);
        merged.push(item);
        if (merged.length >= 32) return merged;
      }
    }
  }
  return merged.length > 0 ? merged : null;
}

function toCandidateList(taints) {
  if (!taints || taints.length === 0) return null;
  return mergeCandidateLists([
    taints.map((taint) => ({
      raw: taint.raw,
      val: taint.val,
      line: taint.defLine ?? taint.line,
    })),
  ]);
}

function mergeBindings(bindings) {
  const candidates = mergeCandidateLists(bindings.map((b) => b?.candidates)) ?? [];
  const nonNull = bindings.filter(Boolean);
  let sharedElements = null;
  if (nonNull.length > 0 && nonNull[0].elements) {
    const firstElements = nonNull[0].elements;
    if (nonNull.every((b) => b.elements === firstElements)) {
      sharedElements = firstElements;
    }
  }
  if (candidates.length === 0 && !sharedElements) return null;
  return { candidates, elements: sharedElements };
}

function mergeScopes(scopes, snapshots) {
  for (let s = 0; s < scopes.length; s++) {
    for (const key of scopes[s].keys()) {
      scopes[s].set(
        key,
        mergeBindings(snapshots.map((snap) => snap[s]?.get(key) ?? null)),
      );
    }
  }
}

function extractFuncParams(tokens, start, end, scope) {
  for (let i = start; i < end; i++) {
    if (isPunct(tokens[i], "(")) {
      const close = matchBalancedOrEnd(tokens, i);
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
    if (isPunct(tokens[p], "(")) {
      p = matchBalancedOrEnd(tokens, p) + 1;
    }
    if (tokens[p]?.type === "ident") p++;
    if (isPunct(tokens[p], "[")) {
      p = matchBalancedOrEnd(tokens, p) + 1;
    }
  }
  if (!isPunct(tokens[p], "(")) return null;
  const paramsClose = matchBalancedOrEnd(tokens, p);

  let depth = 0;
  for (let i = paramsClose + 1; i < end; i++) {
    const tok = tokens[i];
    if (depth === 0 && isPunct(tok, "{")) {
      const prev = tokens[i - 1]?.val;
      if (prev === "interface" || prev === "struct") {
        i = matchBalancedOrEnd(tokens, i);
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
    if (depth === 0 && isPunct(tok, "{")) {
      const close = matchBalancedOrEnd(tokens, i);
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
    isPunct(tokens[braceIdx - 2], ".") &&
    tokens[braceIdx - 3]?.type === "ident"
  ) {
    const pkgAlias = tokens[braceIdx - 3].val;
    const typeName = tokens[braceIdx - 1].val;
    for (const key of STRUCT_PKG_KEYS) {
      if (imports.pkgStates.get(key).aliases.has(pkgAlias)) {
        return `${key}.${typeName}`;
      }
    }
    return `${pkgAlias}.${typeName}`;
  }
  if (braceIdx >= 1 && tokens[braceIdx - 1]?.type === "ident") {
    const typeName = tokens[braceIdx - 1].val;
    if (BARE_UI_STRUCT_RE.test(typeName)) return typeName;
    for (const key of STRUCT_PKG_KEYS) {
      const state = imports.pkgStates.get(key);
      if ((state.dot || imports.packageName === key) && UI_STRUCT_TYPES.has(`${key}.${typeName}`)) {
        return `${key}.${typeName}`;
      }
    }
    return typeName;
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

  function toBinding(taints) {
    const candidates = toCandidateList(taints);
    return candidates ? { candidates, elements: null } : null;
  }

  function evalExprBinding(expr, scopes) {
    const trimmed = stripParens(expr);
    if (trimmed.length === 0) return null;
    if (trimmed.length === 1 && trimmed[0].type === "ident") {
      return lookupBinding(scopes, trimmed[0].val);
    }
    if (isCompositeLiteralExpr(trimmed)) {
      const colBinding = evalCollectionBinding(trimmed, scopes, imports, exemptions, {
        treatCatalogSharedClean,
        allowCollection: true,
      });
      if (colBinding) return colBinding;
    }
    const taints = evalTextTaints(trimmed, scopes, imports, exemptions, {
      treatCatalogSharedClean,
      allowCollection: true,
    });
    return toBinding(taints);
  }

  function parseIndexedLhs(lhs, scopes) {
    if (!lhs || lhs.length < 4 || !isPunct(lhs[lhs.length - 1], "]")) return null;
    const openIdx = findMatchingOpenBackward(lhs, lhs.length - 1);
    if (openIdx !== 1 || lhs[0].type !== "ident") return null;
    const name = lhs[0].val;
    if (name === "_" || !lookupBindingExists(scopes, name)) return null;
    return {
      name,
      constSel: parseConstIndexOrKey(lhs.slice(openIdx + 1, lhs.length - 1)),
    };
  }

  function lookupBindingExists(scopes, name) {
    for (let s = scopes.length - 1; s >= 0; s--) {
      if (scopes[s].has(name)) return true;
    }
    return false;
  }

  function isTrackedLhs(lhs, scopes, isDeclOrShort, isExplicitDecl) {
    if (!lhs || lhs.length === 0 || lhs[0].type !== "ident") return false;
    if (lhs.length > 1 && !isExplicitDecl) return false;
    const name = lhs[0].val;
    if (name === "_") return false;
    if (isDeclOrShort) return true;
    return lookupBindingExists(scopes, name);
  }

  function evalRangeValueBinding(colExpr, scopes) {
    const colTaints = evalCollectionTaints(colExpr, scopes, imports, exemptions, {
      treatCatalogSharedClean,
      allowCollection: true,
    });
    const taints =
      colTaints.length > 0
        ? colTaints
        : evalTextTaints(colExpr, scopes, imports, exemptions, {
            treatCatalogSharedClean,
            allowCollection: true,
          });
    return toBinding(taints);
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
          if (n[0]?.type === "ident" && n[0].val !== "_") {
            scopes[scopes.length - 1].set(n[0].val, null);
          }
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
      if (rhs && isTrackedLhs(lhs, scopes, false, false)) {
        const taints = evalTextTaints(rhs, scopes, imports, exemptions, {
          treatCatalogSharedClean,
          allowCollection: false,
        });
        if (taints.length > 0) {
          const existing = lookupBinding(scopes, lhs[0].val);
          bindVar(scopes, lhs[0].val, mergeBindings([existing, toBinding(taints)]), false);
        }
      }
      return true;
    }

    if (rhsParts.length === 1 && rhsParts[0]?.[0]?.val === "range") {
      const valTracked = lhsParts.length >= 2 && isTrackedLhs(lhsParts[1], scopes, isDecl || isShort, isDecl);
      const rangeBinding = valTracked ? evalRangeValueBinding(rhsParts[0].slice(1), scopes) : null;
      if (valTracked) {
        bindVar(scopes, lhsParts[1][0].val, rangeBinding, isDecl || isShort);
      }
      if (lhsParts.length >= 1 && isTrackedLhs(lhsParts[0], scopes, isDecl || isShort, isDecl)) {
        bindVar(scopes, lhsParts[0][0].val, null, isDecl || isShort);
      }
      return true;
    }

    const lhsTargets = lhsParts.map((lhs) => {
      if (isTrackedLhs(lhs, scopes, isDecl || isShort, isDecl)) {
        return { kind: "var", name: lhs[0].val };
      }
      if (!isDecl && !isShort) {
        const indexed = parseIndexedLhs(lhs, scopes);
        if (indexed) return { kind: "index", ...indexed };
      }
      return null;
    });
    const rhsBindings = rhsParts.map((rhs, idx) =>
      lhsTargets[idx] ? evalExprBinding(rhs, scopes) : null,
    );
    for (let idx = 0; idx < lhsParts.length; idx++) {
      const target = lhsTargets[idx];
      if (!target) continue;
      const rhsBinding = idx < rhsBindings.length ? rhsBindings[idx] : null;
      if (target.kind === "var") {
        bindVar(scopes, target.name, rhsBinding, isDecl || isShort);
      } else {
        const existing = lookupBinding(scopes, target.name);
        if (target.constSel !== null && existing?.elements) {
          const nextElements = new Map(existing.elements);
          nextElements.set(target.constSel.key, rhsBinding?.candidates ?? null);
          const allCandidates = mergeCandidateLists([...nextElements.values()]) ?? [];
          bindVar(
            scopes,
            target.name,
            { candidates: allCandidates, elements: nextElements },
            false,
          );
        } else {
          const merged = mergeBindings([
            existing ? { candidates: existing.candidates, elements: null } : null,
            rhsBinding ? { candidates: rhsBinding.candidates, elements: null } : null,
          ]);
          bindVar(scopes, target.name, merged, false);
        }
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
      if (tok.val === "func" && isPunct(tokens[i + 1], "(")) {
        const fnInfo = findFuncBodyBrace(tokens, i, end, false);
        if (fnInfo) {
          const close = matchBalancedOrEnd(tokens, fnInfo.braceIdx);
          const preSnap = snapshotScopes(scopes);
          const fnScope = new Map();
          extractFuncParams(tokens, i + 1, fnInfo.braceIdx, fnScope);
          scopes.push(fnScope);
          returnStack.push({ scopeDepth: scopes.length, returns: null });
          try {
            scanBlock(fnInfo.braceIdx + 1, close, scopes);
          } finally {
            returnStack.pop();
          }
          scopes.pop();
          const fnSnap = snapshotScopes(scopes);
          mergeScopes(scopes, [fnSnap, preSnap]);
          i = close;
          continue;
        }
      }

      // True anonymous struct literal: struct { ... }{ Field: expr, ... }
      if (tok.val === "struct" && isPunct(tokens[i + 1], "{")) {
        const typeClose = matchBalancedOrEnd(tokens, i + 1);
        if (isPunct(tokens[typeClose + 1], "{")) {
          const litOpen = typeClose + 1;
          const litClose = matchBalancedOrEnd(tokens, litOpen);
          if (tokens[i - 1]?.val === "]" || (tokens[i - 1]?.val === "*" && tokens[i - 2]?.val === "]")) {
            const elems = splitTopLevel(tokens, litOpen + 1, litClose, ",");
            for (const elem of elems) {
              if (isPunct(elem[0], "{") && isPunct(elem[elem.length - 1], "}")) {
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
      if (tokens[i - 1]?.type === "ident" && isPunct(tok, "{")) {
        const typeName = canonicalUIStructName(tokens, i, imports);
        const typeStart =
          isPunct(tokens[i - 2], ".") && tokens[i - 3]?.type === "ident" ? i - 3 : i - 1;
        const isSliceOfStruct =
          tokens[typeStart - 1]?.val === "]" ||
          (tokens[typeStart - 1]?.val === "*" && tokens[typeStart - 2]?.val === "]");
        const closeBrace = matchBalancedOrEnd(tokens, i);
        if (onStructEntries && !isMapCompositeOpen(tokens, i)) {
          if (isSliceOfStruct && (treatCatalogSharedClean || isUIStructName(typeName))) {
            const elems = splitTopLevel(tokens, i + 1, closeBrace, ",");
            for (const elem of elems) {
              if (isPunct(elem[0], "{") && isPunct(elem[elem.length - 1], "}")) {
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
        isPunct(tokens[i + 1], ".") &&
        tokens[i + 2]?.type === "ident" &&
        isPunct(tokens[i + 3], "(") &&
        !isPunct(tokens[i - 1], ".")
      ) {
        const pkgAlias = tok.val;
        const fnName = tokens[i + 2].val;
        const close = matchBalancedOrEnd(tokens, i + 3);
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
        isPunct(tokens[i + 1], "(") &&
        !isPunct(tokens[i - 1], ".") &&
        tokens[i - 1]?.val !== "func"
      ) {
        const fnName = tok.val;
        if (imports.uiDot && UI_PRINTF_FN_ARGS.has(fnName) && onUITextfCall) {
          const close = matchBalancedOrEnd(tokens, i + 1);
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
          const close = matchBalancedOrEnd(tokens, i + 1);
          const args = splitTopLevel(tokens, i + 2, close, ",");
          onUICall(fnName, spec, args, tok.line, scopes);
          scanExpr(i + 2, close, scopes);
          i = close;
          continue;
        }
      }

      // Receiver method call: box.Tooltip(...), menu.Item(...), m.toaster.Show(...), f.Text(...)
      if (
        isPunct(tok, ".") &&
        tokens[i + 1]?.type === "ident" &&
        isPunct(tokens[i + 2], "(")
      ) {
        const prev = tokens[i - 1];
        if (
          prev?.type === "ident" &&
          (imports.uiAliases.has(prev.val) ||
            imports.appAliases.has(prev.val) ||
            imports.fmtAliases.has(prev.val)) &&
          !isPunct(tokens[i - 2], ".")
        ) {
          continue;
        }
        const mname = tokens[i + 1].val;
        const spec = METHOD_TEXT_ARGS.get(mname) ?? FRAME_METHOD_TEXT_ARGS.get(mname);
        const close = matchBalancedOrEnd(tokens, i + 2);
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

  function splitSwitchClauses(bodyStart, bodyEnd) {
    const starts = [];
    let depth = 0;
    for (let i = bodyStart; i < bodyEnd; i++) {
      const tok = tokens[i];
      if (depth === 0 && tok.type === "ident" && (tok.val === "case" || tok.val === "default")) {
        starts.push(i);
      } else if (tok.type === "punct") {
        if (tok.val === "(" || tok.val === "[" || tok.val === "{") depth++;
        else if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth--;
      }
    }
    return starts.map((s, idx) => [s, idx + 1 < starts.length ? starts[idx + 1] : bodyEnd]);
  }

  function clauseEndsWithFallthrough(bodyStart, bodyEnd) {
    const stmts = splitStatements(tokens, bodyStart, bodyEnd);
    if (stmts.length === 0) return false;
    const [ls, le] = stmts[stmts.length - 1];
    const trimmed = trimSemis(tokens.slice(ls, le));
    return trimmed.length === 1 && trimmed[0].type === "ident" && trimmed[0].val === "fallthrough";
  }

  const breakStack = [];
  const returnStack = [];

  function splitForHeaderClauses(headerStart, headerEnd) {
    const clauses = [];
    let curStart = headerStart;
    let depth = 0;
    for (let i = headerStart; i < headerEnd; i++) {
      const tok = tokens[i];
      if (tok.type === "punct") {
        if (tok.val === "(" || tok.val === "[" || tok.val === "{") depth++;
        else if (tok.val === ")" || tok.val === "]" || tok.val === "}") depth--;
      } else if (tok.type === "semi" && tok.synthetic === false && depth === 0) {
        clauses.push([curStart, i]);
        curStart = i + 1;
      }
    }
    clauses.push([curStart, headerEnd]);
    return clauses;
  }

  function trimTokenRange(start, end) {
    let s = start;
    let e = end;
    while (s < e && tokens[s].type === "semi") s++;
    while (e > s && tokens[e - 1].type === "semi") e--;
    return [s, e];
  }

  function scanSwitchOrSelectBody(bodyStart, bodyEnd, scopes, labels) {
    const clauses = splitSwitchClauses(bodyStart, bodyEnd);
    if (clauses.length === 0) return;

    const preSnap = snapshotScopes(scopes);
    const exitSnaps = [];
    let hasDefault = false;
    let fallthroughSnap = null;
    const switchTarget = { kind: "switch", labels, scopeDepth: scopes.length, breaks: [] };
    breakStack.push(switchTarget);

    try {
      for (const [cStart, cEnd] of clauses) {
        if (tokens[cStart].val === "default") hasDefault = true;
        restoreScopes(scopes, preSnap);
        if (fallthroughSnap) {
          mergeScopes(scopes, [preSnap, fallthroughSnap]);
        }

        const colon = findTopLevel(tokens, cStart, cEnd, (tok) => isPunct(tok, ":"));
        scopes.push(new Map());
        if (colon !== -1) {
          if (tokens[cStart].val === "case" && cStart + 1 < colon) {
            if (!processAssignOrDecl(cStart + 1, colon, scopes, false)) {
              scanExpr(cStart + 1, colon, scopes);
            }
          }
          if (colon + 1 < cEnd) {
            scanBlock(colon + 1, cEnd, scopes);
          }
        }
        scopes.pop();

        const clauseSnap = snapshotScopes(scopes);
        if (colon !== -1 && clauseEndsWithFallthrough(colon + 1, cEnd)) {
          fallthroughSnap = clauseSnap;
        } else {
          fallthroughSnap = null;
          exitSnaps.push(clauseSnap);
        }
      }
    } finally {
      breakStack.pop();
    }

    if (fallthroughSnap) exitSnaps.push(fallthroughSnap);
    if (!hasDefault) exitSnaps.push(preSnap);
    if (switchTarget.breaks.length > 0) exitSnaps.push(...switchTarget.breaks);
    mergeScopes(scopes, exitSnaps);
  }

  function scanForLoop(headerStart, headerEnd, bodyStart, bodyEnd, scopes, labels) {
    scopes.push(new Map());
    const clauses = splitForHeaderClauses(headerStart, headerEnd);
    const loopTarget = { kind: "for", labels, scopeDepth: scopes.length, breaks: [] };
    let preLoopSnap = null;
    let postRange = null;

    if (clauses.length === 3) {
      const [initS, initE] = trimTokenRange(clauses[0][0], clauses[0][1]);
      const [condS, condE] = trimTokenRange(clauses[1][0], clauses[1][1]);
      const [postS, postE] = trimTokenRange(clauses[2][0], clauses[2][1]);
      if (initS < initE && !processAssignOrDecl(initS, initE, scopes, false)) {
        scanExpr(initS, initE, scopes);
      }
      if (condS < condE) {
        scanExpr(condS, condE, scopes);
      }
      preLoopSnap = snapshotScopes(scopes);
      if (postS < postE) postRange = [postS, postE];
    } else {
      const [hs, he] = trimTokenRange(headerStart, headerEnd);
      const eqIdx =
        hs < he
          ? findTopLevel(tokens, hs, he, (tok) => isPunct(tok, ":=") || isPunct(tok, "="))
          : -1;
      const isRangeAssign =
        eqIdx !== -1 && tokens[eqIdx + 1]?.type === "ident" && tokens[eqIdx + 1]?.val === "range";

      if (isRangeAssign) {
        const isShort = tokens[eqIdx].val === ":=";
        const lhsParts = splitTopLevel(tokens, hs, eqIdx, ",");
        const colStart = eqIdx + 2;
        scanExpr(colStart, he, scopes);
        const valTracked = lhsParts.length >= 2 && isTrackedLhs(lhsParts[1], scopes, isShort, false);
        const colExpr = trimSemis(tokens.slice(colStart, he));
        const rangeBinding = valTracked ? evalRangeValueBinding(colExpr, scopes) : null;
        preLoopSnap = snapshotScopes(scopes);
        if (valTracked) {
          bindVar(scopes, lhsParts[1][0].val, rangeBinding, isShort);
        }
        if (lhsParts.length >= 1 && isTrackedLhs(lhsParts[0], scopes, isShort, false)) {
          bindVar(scopes, lhsParts[0][0].val, null, isShort);
        }
      } else {
        if (hs < he) scanExpr(hs, he, scopes);
        preLoopSnap = snapshotScopes(scopes);
      }
    }

    breakStack.push(loopTarget);
    try {
      scopes.push(new Map());
      scanBlock(bodyStart, bodyEnd, scopes);
      scopes.pop();
      if (postRange) {
        const [postS, postE] = postRange;
        if (!processAssignOrDecl(postS, postE, scopes, false)) {
          scanExpr(postS, postE, scopes);
        }
      }
    } finally {
      breakStack.pop();
    }

    const bodyExitSnap = snapshotScopes(scopes);
    mergeScopes(scopes, [preLoopSnap, bodyExitSnap, ...loopTarget.breaks]);
    scopes.pop();
  }

  function processStatement(start, end, scopes) {
    const labels = [];
    while (start + 1 < end && tokens[start]?.type === "ident" && isPunct(tokens[start + 1], ":")) {
      labels.push(tokens[start].val);
      start += 2;
    }
    if (start >= end) return;
    const first = tokens[start];
    if (first.val === "package" || first.val === "import" || first.val === "type") return;

    if (isPunct(first, "{")) {
      const close = matchBalancedOrEnd(tokens, start);
      scopes.push(new Map());
      scanBlock(start + 1, close, scopes);
      scopes.pop();
      return;
    }

    if ((first.val === "const" || first.val === "var") && isPunct(tokens[start + 1], "(")) {
      const close = matchBalancedOrEnd(tokens, start + 1);
      for (const [ds, de] of splitStatements(tokens, start + 2, close)) {
        processAssignOrDecl(ds, de, scopes, true);
      }
      return;
    }

    if (first.val === "func") {
      scanTopLevelFunc(start, end, scopes, false);
      return;
    }

    if (first.val === "const" || first.val === "var") {
      processAssignOrDecl(start, end, scopes, true);
      return;
    }

    if (first.val === "break") {
      const label = start + 1 < end && tokens[start + 1]?.type === "ident" ? tokens[start + 1].val : null;
      let target = null;
      for (let b = breakStack.length - 1; b >= 0; b--) {
        if (!label || breakStack[b].labels.includes(label)) {
          target = breakStack[b];
          break;
        }
      }
      if (target) {
        target.breaks.push(snapshotScopes(scopes.slice(0, target.scopeDepth)));
      }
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
        const close = matchBalancedOrEnd(tokens, braceIdx);
        if (first.val === "for") {
          scanForLoop(start + 1, braceIdx, braceIdx + 1, close, scopes, labels);
          return;
        }
        scopes.push(new Map());
        for (const [hs, he] of splitStatements(tokens, start + 1, braceIdx)) {
          if (!processAssignOrDecl(hs, he, scopes, false)) {
            scanExpr(hs, he, scopes);
          }
        }
        if (first.val === "switch" || first.val === "select") {
          scanSwitchOrSelectBody(braceIdx + 1, close, scopes, labels);
        } else {
          const preSnap = snapshotScopes(scopes);
          scopes.push(new Map());
          scanBlock(braceIdx + 1, close, scopes);
          scopes.pop();
          const thenSnap = snapshotScopes(scopes);
          let elseSnap = preSnap;
          if (close + 1 < end && tokens[close + 1].val === "else") {
            restoreScopes(scopes, preSnap);
            if (isPunct(tokens[close + 2], "{")) {
              const elseClose = matchBalancedOrEnd(tokens, close + 2);
              scopes.push(new Map());
              scanBlock(close + 3, elseClose, scopes);
              scopes.pop();
            } else {
              processStatement(close + 2, end, scopes);
            }
            elseSnap = snapshotScopes(scopes);
          }
          mergeScopes(scopes, [thenSnap, elseSnap]);
        }
        scopes.pop();
        return;
      }
    }

    if (first.val === "case" || first.val === "default") {
      const colon = findTopLevel(tokens, start, end, (tok) => isPunct(tok, ":"));
      if (colon !== -1 && colon + 1 < end) {
        scopes.push(new Map());
        scanBlock(colon + 1, end, scopes);
        scopes.pop();
      }
      return;
    }

    if (first.val === "return") {
      if (onReturn) {
        const retParts = splitTopLevel(tokens, start + 1, end, ",");
        onReturn(retParts, first.line, scopes);
      }
      scanExpr(start + 1, end, scopes);
      const retTarget = returnStack[returnStack.length - 1];
      if (retTarget?.returns) {
        retTarget.returns.push(snapshotScopes(scopes.slice(0, retTarget.scopeDepth)));
      }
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

  function isInitFuncStmt(start) {
    return (
      tokens[start]?.val === "func" &&
      tokens[start + 1]?.type === "ident" &&
      tokens[start + 1]?.val === "init"
    );
  }

  function scanTopLevelFunc(start, end, scopes, mutateOuter) {
    const fnInfo = findFuncBodyBrace(tokens, start, end, true);
    if (!fnInfo) return;
    const close = matchBalancedOrEnd(tokens, fnInfo.braceIdx);
    const fnScope = new Map();
    extractFuncParams(tokens, start + 1, fnInfo.braceIdx, fnScope);
    const fnScopes = mutateOuter
      ? [...scopes, fnScope]
      : [...scopes.map((scope) => new Map(scope)), fnScope];
    const retTarget = mutateOuter ? { scopeDepth: scopes.length, returns: [] } : { scopeDepth: fnScopes.length, returns: null };
    returnStack.push(retTarget);
    try {
      scanBlock(fnInfo.braceIdx + 1, close, fnScopes);
    } finally {
      returnStack.pop();
    }
    if (mutateOuter && retTarget.returns.length > 0) {
      const fallthroughSnap = snapshotScopes(scopes);
      mergeScopes(scopes, [fallthroughSnap, ...retTarget.returns]);
    }
  }

  // Phase 1a: collect package-level const/var bindings without re-running scanExpr.
  const pkgScope = new Map();
  const topLevelStmts = splitStatements(tokens, 0, tokens.length);
  for (const [s, e] of topLevelStmts) {
    const first = tokens[s];
    if ((first?.val === "const" || first?.val === "var") && isPunct(tokens[s + 1], "(")) {
      const close = matchBalancedOrEnd(tokens, s + 1);
      for (const [ds, de] of splitStatements(tokens, s + 2, close)) {
        processAssignOrDecl(ds, de, [pkgScope], true, { skipScanExpr: true });
      }
    } else if (first?.val === "const" || first?.val === "var") {
      processAssignOrDecl(s, e, [pkgScope], true, { skipScanExpr: true });
    }
  }

  // Phase 1b: scan non-func top-level statements (const/var initializers) before init().
  for (const [s, e] of topLevelStmts) {
    if (tokens[s]?.val !== "func") {
      processStatement(s, e, [pkgScope]);
    }
  }

  // Phase 2: execute top-level func init() bodies against pkgScope before ordinary functions.
  for (const [s, e] of topLevelStmts) {
    if (isInitFuncStmt(s)) {
      scanTopLevelFunc(s, e, [pkgScope], true);
    }
  }

  // Phase 3: scan all other top-level functions from fresh snapshots of pkgScope.
  for (const [s, e] of topLevelStmts) {
    if (tokens[s]?.val === "func" && !isInitFuncStmt(s)) {
      scanTopLevelFunc(s, e, [pkgScope], false);
    }
  }
}

function collectCatalogHandwrittenErrors(tokens, imports) {
  const errors = [];

  walkScopedCode(tokens, imports, NO_EXEMPTIONS, {
    treatCatalogSharedClean: true,
    onStructEntries(entries, _structLabel, scopes) {
      for (const entry of entries) {
        if (entry.length >= 3 && entry[0].type === "ident" && isPunct(entry[1], ":")) {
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
          entry[1] && isPunct(entry[1], ":")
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
