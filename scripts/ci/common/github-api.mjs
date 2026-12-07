// Minimal bounded GitHub REST API client shared by CI issue automation workflows.
const DEFAULT_TIMEOUT_MS = 30_000;
const MAX_PAGES = 100;

function parseNextLink(linkHeader) {
  if (!linkHeader) return null;
  for (const part of linkHeader.split(",")) {
    const match = part.match(/<([^>]+)>\s*;\s*rel="next"/);
    if (match) return match[1];
  }
  return null;
}

function withPerPage(path) {
  if (/[?&]per_page=/.test(path)) return path;
  return `${path}${path.includes("?") ? "&" : "?"}per_page=100`;
}

export function createGitHubClient({
  token,
  apiUrl = "https://api.github.com",
  fetchImpl = fetch,
  timeoutMs = DEFAULT_TIMEOUT_MS,
}) {
  if (!token) throw new Error("GitHub token is required");
  const baseUrl = apiUrl.replace(/\/+$/, "");

  function resolveUrl(path) {
    if (/^https?:\/\//.test(path)) return path;
    return `${baseUrl}${path.startsWith("/") ? "" : "/"}${path}`;
  }

  async function rawRequest(path, { method = "GET", body } = {}) {
    const headers = {
      accept: "application/vnd.github+json",
      authorization: `Bearer ${token}`,
      "x-github-api-version": "2022-11-28",
      "user-agent": "lithe-issue-automation",
    };
    const init = {
      method,
      headers,
      signal: AbortSignal.timeout(timeoutMs),
    };
    if (body !== undefined) {
      headers["content-type"] = "application/json";
      init.body = JSON.stringify(body);
    }

    const response = await fetchImpl(resolveUrl(path), init);
    const text = await response.text();
    if (!response.ok) {
      let detail = text;
      try {
        const parsed = text ? JSON.parse(text) : null;
        if (parsed?.message) detail = parsed.message;
      } catch {
        // Keep raw text when response body is not JSON.
      }
      const error = new Error(`GitHub API ${method} ${path} -> ${response.status}: ${detail}`);
      error.status = response.status;
      throw error;
    }

    if (response.status === 204 || text === "") {
      return { data: null, link: response.headers?.get?.("link") ?? null };
    }
    return {
      data: JSON.parse(text),
      link: response.headers?.get?.("link") ?? null,
    };
  }

  async function request(path, options) {
    return (await rawRequest(path, options)).data;
  }

  async function paginate(path) {
    const items = [];
    let nextUrl = withPerPage(path);
    for (let page = 0; page < MAX_PAGES && nextUrl; page += 1) {
      const { data, link } = await rawRequest(nextUrl);
      if (Array.isArray(data)) {
        items.push(...data);
      } else if (data !== null) {
        throw new Error(`Expected array page from ${nextUrl}`);
      }
      nextUrl = parseNextLink(link);
    }
    if (nextUrl) {
      throw new Error(`Pagination exceeded ${MAX_PAGES} pages for ${path}`);
    }
    return items;
  }

  return { request, paginate };
}
