import assert from "node:assert/strict";
import { test } from "node:test";
import { createGitHubClient } from "./github-api.mjs";

function jsonResponse(body, { status = 200, headers = {} } = {}) {
  const text = body === null ? "" : JSON.stringify(body);
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers(headers),
    text: async () => text,
  };
}

test("request sends GitHub headers, JSON body, and handles 204 empty responses", async () => {
  const calls = [];
  const client = createGitHubClient({
    token: "tok-123",
    apiUrl: "https://api.example.test/",
    fetchImpl: async (url, init) => {
      calls.push({ url, init });
      if (calls.length === 1) return jsonResponse({ ok: true });
      if (calls.length === 2) return jsonResponse({ id: 9 }, { status: 201 });
      return jsonResponse(null, { status: 204 });
    },
  });

  assert.deepEqual(await client.request("/repos/o/r/issues/1"), { ok: true });
  assert.equal(calls[0].url, "https://api.example.test/repos/o/r/issues/1");
  assert.equal(calls[0].init.headers.authorization, "Bearer tok-123");
  assert.equal(calls[0].init.headers["x-github-api-version"], "2022-11-28");
  assert.ok(calls[0].init.signal instanceof AbortSignal);

  assert.deepEqual(await client.request("/repos/o/r/issues/1/comments", { method: "POST", body: { body: "hi" } }), { id: 9 });
  assert.equal(calls[1].init.method, "POST");
  assert.equal(calls[1].init.headers["content-type"], "application/json");
  assert.equal(calls[1].init.body, JSON.stringify({ body: "hi" }));

  assert.equal(await client.request("/repos/o/r/collaborators/alice"), null);
});

test("request attaches HTTP status on non-2xx errors", async () => {
  const client = createGitHubClient({
    token: "tok-123",
    fetchImpl: async () => jsonResponse({ message: "Forbidden" }, { status: 403 }),
  });

  await assert.rejects(
    () => client.request("/repos/o/r/collaborators/alice"),
    (error) => error.status === 403 && /-> 403: Forbidden/.test(error.message),
  );
});

test("paginate appends per_page=100 and follows Link rel=next", async () => {
  const urls = [];
  const client = createGitHubClient({
    token: "tok-123",
    apiUrl: "https://api.example.test",
    fetchImpl: async (url) => {
      urls.push(url);
      if (urls.length === 1) {
        return jsonResponse([{ id: 1 }, { id: 2 }], {
          headers: { link: '<https://api.example.test/repos/o/r/issues?state=open&per_page=100&page=2>; rel="next"' },
        });
      }
      return jsonResponse([{ id: 3 }], {
        headers: { link: '<https://api.example.test/repos/o/r/issues?state=open&per_page=100&page=1>; rel="prev"' },
      });
    },
  });

  const items = await client.paginate("/repos/o/r/issues?state=open");
  assert.deepEqual(items, [{ id: 1 }, { id: 2 }, { id: 3 }]);
  assert.deepEqual(urls, [
    "https://api.example.test/repos/o/r/issues?state=open&per_page=100",
    "https://api.example.test/repos/o/r/issues?state=open&per_page=100&page=2",
  ]);
});
