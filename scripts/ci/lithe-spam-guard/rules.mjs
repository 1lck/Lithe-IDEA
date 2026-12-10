// Pure classification, normalization, and actor exemption rules for lithe-spam-guard.

export const TRUSTED_ASSOCIATIONS = new Set(["OWNER", "MEMBER", "COLLABORATOR"]);

const GITHUB_HOST_PREFIX = /^(?:https?:)?\/\/(?:github\.com|[^/]+\.githubusercontent\.com)(?:[/:?#]|$)/iu;
const MARKDOWN_ARCHIVE_LINK =
  /\[[^\]]*\.(?:zip|7z|rar|exe|scr|msi|hta|vbs|bat|ps1)\]\(((?:https?:)?\/\/[^)\s]+)\)/giu;
const BARE_HIGH_RISK_URL =
  /https?:\/\/(?!(?:github\.com|[^/]+\.githubusercontent\.com)(?:[/:?#]|$))[^\s<>"')]+?\.(?:scr|hta|vbs|ps1)(?:[?#][^\s<>"')]*)?(?=$|[\s<>"'),;!?])/iu;
const BARE_ARCHIVE_OR_INSTALLER_URL =
  /https?:\/\/(?!(?:github\.com|[^/]+\.githubusercontent\.com)(?:[/:?#]|$))[^\s<>"')]+?\.(?:zip|7z|rar|exe|msi)(?:[?#][^\s<>"')]*)?(?=$|[\s<>"'),;!?])/iu;
const ARCHIVE_LURE_CUE = /(?:pass(?:word)?\s*[:=]|密码\s*[:：]|(?:unzip|extract)\s+and\s+run)/iu;

// PowerShell dynamic execution in call/pipe position (avoids matching prose mentions of `iex`).
const POWERSHELL_EXEC =
  /(?:\|\s*(?:iex|invoke-expression)\b|(?<![\w-])(?:iex|invoke-expression)\b\s*(?:[($"']|[\w.-]+\s*\())/iu;
const POWERSHELL_DOWNLOAD =
  /(?<![\w-])(?:irm|iwr|invoke-restmethod|invoke-webrequest)\b|\bdownload(?:string|file|data)\b|net\.webclient/iu;
const POWERSHELL_OBFUSCATION =
  /\s-f\s*["'(]|\[char\]\s*\d|frombase64string|\s-join\s*["'(]/iu;
const POWERSHELL_ENCODED =
  /\b(?:powershell|pwsh)(?:\.exe)?\b[^\n]*\s-(?:e|ec|enc|encodedcommand)\s+["']?[a-z0-9+/=]{20,}/iu;

const WINDOWS_LOLBIN = [
  /\bmshta(?:\.exe)?\s+["']?https?:\/\//iu,
  /\bcertutil(?:\.exe)?\b[^\n]*[-/]urlcache\b/iu,
  /\bbitsadmin(?:\.exe)?\b[^\n]*\/transfer\b/iu,
  /\bregsvr32(?:\.exe)?\b[^\n]*\/i:https?:\/\//iu,
];

const SHELL_BASE64_EXEC =
  /\bbase64\s+(?:-[a-zA-Z]*[dD][a-zA-Z]*|--decode)\b[^\n|]*\|\s*(?:sudo\s+(?:-\S+\s+)*)?(?:(?:ba|z|da|k)?sh|python3?|perl|osascript)\b/iu;

const PIPE_CURL_WGET_TO_SHELL =
  /\b(?:curl|wget)\b[^\n|]*\|\s*(?:sudo\s+(?:-\S+\s+)*)?(?:ba|z|da|k)?sh\b/iu;
const LINE_URLS = /https?:\/\/[^\s"'`)<>]+/giu;

const TRUSTED_INSTALLER_PREFIXES = [
  "https://sh.rustup.rs",
  "https://brew.sh",
  "https://get.docker.com",
  "https://bun.sh/",
  "https://astral.sh/",
  "https://mise.run",
  "https://raw.githubusercontent.com/Homebrew/",
  "https://raw.githubusercontent.com/1lck/Lithe-IDEA/",
  "https://raw.githubusercontent.com/Lithe-IDEA/",
  "https://raw.githubusercontent.com/nvm-sh/nvm/",
];

function isTrustedInstallerUrl(url) {
  return TRUSTED_INSTALLER_PREFIXES.some((prefix) => {
    if (prefix.endsWith("/")) return url.startsWith(prefix);
    return url === prefix || url.startsWith(`${prefix}/`) || url.startsWith(`${prefix}?`);
  });
}

function hasMaliciousAttachmentLink(text) {
  MARKDOWN_ARCHIVE_LINK.lastIndex = 0;
  let match;
  while ((match = MARKDOWN_ARCHIVE_LINK.exec(text)) !== null) {
    const targetUrl = match[1];
    if (!GITHUB_HOST_PREFIX.test(targetUrl)) return true;
  }
  if (BARE_HIGH_RISK_URL.test(text)) return true;
  if (BARE_ARCHIVE_OR_INSTALLER_URL.test(text) && ARCHIVE_LURE_CUE.test(text)) return true;
  return false;
}

function hasUntrustedPipeToShell(text) {
  for (const line of text.split(/\r?\n/u)) {
    if (!PIPE_CURL_WGET_TO_SHELL.test(line)) continue;
    const urls = line.match(LINE_URLS) ?? [];
    if (urls.length === 0 || !urls.every(isTrustedInstallerUrl)) {
      return true;
    }
  }
  return false;
}

const TIER_1_RULES = [
  {
    reason: "powershell-download-and-execute",
    test: (text) =>
      POWERSHELL_EXEC.test(text) && (POWERSHELL_DOWNLOAD.test(text) || POWERSHELL_OBFUSCATION.test(text)),
  },
  {
    reason: "powershell-encoded-command",
    test: (text) => POWERSHELL_ENCODED.test(text),
  },
  {
    reason: "windows-lolbin-download",
    test: (text) => WINDOWS_LOLBIN.some((pattern) => pattern.test(text)),
  },
  {
    reason: "shell-base64-execute",
    test: (text) => SHELL_BASE64_EXEC.test(text),
  },
  {
    reason: "malicious-attachment-link",
    test: (text) => hasMaliciousAttachmentLink(text),
  },
];

const TIER_2_RULES = [
  {
    reason: "pipe-remote-script-to-shell",
    test: (text) => hasUntrustedPipeToShell(text),
  },
];

// Normalize full-width forms and strip invisible chars, PowerShell backticks, and CMD carets.
export function normalizeForScan(body) {
  return String(body ?? "")
    .normalize("NFKC")
    .replace(/[\u200B-\u200F\u202A-\u202E\u2060-\u2064\u2066-\u206F\uFEFF\u00AD]/gu, "")
    .replace(/`(?=[a-z0-9./:-])/giu, "")
    .replace(/\^(?=[a-z])/giu, "");
}

export function isTrustedActor({ login, type, association } = {}, repositoryOwner = "") {
  if (type === "Bot") return true;
  if (repositoryOwner && login === repositoryOwner) return true;
  return TRUSTED_ASSOCIATIONS.has(association);
}

export function classifyText(body) {
  const text = normalizeForScan(body);
  const high = TIER_1_RULES.find((rule) => rule.test(text));
  if (high) {
    return { malicious: true, tier: "high", action: "delete", reason: high.reason };
  }
  const medium = TIER_2_RULES.find((rule) => rule.test(text));
  if (medium) {
    return { malicious: true, tier: "medium", action: "minimize", reason: medium.reason };
  }
  return { malicious: false, tier: null, action: null, reason: null };
}

export function defangExcerpt(body, maxLength = 200) {
  const collapsed = String(body ?? "").replace(/\s+/gu, " ").trim();
  const truncated = collapsed.length > maxLength ? `${collapsed.slice(0, maxLength)}...` : collapsed;
  return truncated
    .replace(/https:\/\//giu, "hxxps://")
    .replace(/http:\/\//giu, "hxxp://")
    .replace(/[`|]/gu, "\\$&");
}
