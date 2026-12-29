#!/usr/bin/env node
/**
 * Mirrors a release and optional Git refs to CNB (`https://cnb.cool` / `https://api.cnb.cool`).
 *
 * Usage:
 *   node scripts/ci/common/sync-cnb-release.mjs \
 *     --repo lithe-idea/Lithe-IDEA \
 *     --tag desktop-v0.9.0 \
 *     --title "Lithe Desktop 0.9.0" \
 *     --notes-file docs/releases/v0.9.0.md \
 *     --prerelease false \
 *     --make-latest true \
 *     --files dist/*.zip dist/*.dmg ...
 *
 * Environment:
 *   CNB_TOKEN     Required CNB personal access token (`repo-code:rw,repo-release:rw`).
 *   CNB_API_BASE  Optional override for CNB OpenAPI base URL (default: https://api.cnb.cool).
 *   CNB_WEB_BASE  Optional override for CNB web/git base URL (default: https://cnb.cool).
 */
import { execFile } from 'node:child_process';
import { createReadStream } from 'node:fs';
import { mkdtemp, readFile, rm, stat, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';

const execFileAsync = promisify(execFile);

const DEFAULT_API_BASE = 'https://api.cnb.cool';
const DEFAULT_WEB_BASE = 'https://cnb.cool';
const MAX_UPLOAD_ATTEMPTS = 3;
const RETRY_DELAY_MS = 1500;

function usage() {
  return `Usage: sync-cnb-release.mjs --repo <owner/repo> --tag <tag> [options]

Options:
  --repo <owner/repo>              Target CNB repository (required)
  --tag <tag>                      Release tag (optional if only pruning releases)
  --title <title>                  Release title (defaults to tag)
  --notes <text>                   Release description text
  --notes-file <path>              Path to release description Markdown file
  --prerelease <true|false>        Whether release is prerelease (default: false)
  --make-latest <true|false|legacy> Whether release is marked latest (default: false)
  --files <path...>                Files to upload as release assets
  --push-git-ref <src:dst>         Git refspec to push to CNB (repeatable)
  --ensure-mirror-repo             Initialize CNB main branch with a tiny README if empty
  --target-commitish <ref>         Git branch or commit for new releases (default: main)
  --force-tag                      Force-push Git tag refspecs
  --skip-git-push                  Skip Git push steps (for tests)
  --prune-assets                   Delete release assets outside --files and --keep-asset
  --keep-asset NAME                Preserve an asset still referenced by the previous feed (repeatable)
  --prune-releases-prefix <prefix> Prune old releases matching <prefix><semver>
  --keep-releases <n>              Number of newest matching releases to keep
  --protect-tag <tag>              Release tag never deleted by pruning (repeatable)
`;
}

export function parseArgs(argv) {
  const opts = {
    repo: '',
    tag: '',
    title: '',
    notes: '',
    notesFile: '',
    prerelease: false,
    makeLatest: 'false',
    files: [],
    pushGitRefs: [],
    ensureMirrorRepo: false,
    targetCommitish: 'main',
    forceTag: false,
    skipGitPush: false,
    pruneAssets: false,
    keepAssets: [],
    pruneReleasesPrefix: '',
    keepReleases: 0,
    protectTags: [],
  };

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    const next = () => {
      if (i + 1 >= argv.length) {
        throw new Error(`Missing value for ${arg}`);
      }
      return argv[++i];
    };
    switch (arg) {
      case '--help':
      case '-h':
        opts.help = true;
        return opts;
      case '--repo':
        opts.repo = next();
        break;
      case '--tag':
        opts.tag = next();
        break;
      case '--title':
        opts.title = next();
        break;
      case '--notes':
        opts.notes = next();
        break;
      case '--notes-file':
        opts.notesFile = next();
        break;
      case '--prerelease':
        opts.prerelease = parseBool(next(), '--prerelease');
        break;
      case '--make-latest':
        opts.makeLatest = next();
        if (!['true', 'false', 'legacy'].includes(opts.makeLatest)) {
          throw new Error(`Invalid --make-latest value: ${opts.makeLatest}`);
        }
        break;
      case '--files':
        while (i + 1 < argv.length && !argv[i + 1].startsWith('--')) {
          opts.files.push(argv[++i]);
        }
        break;
      case '--push-git-ref':
        opts.pushGitRefs.push(next());
        break;
      case '--ensure-mirror-repo':
        opts.ensureMirrorRepo = true;
        break;
      case '--target-commitish':
        opts.targetCommitish = next();
        break;
      case '--force-tag':
        opts.forceTag = true;
        break;
      case '--skip-git-push':
        opts.skipGitPush = true;
        break;
      case '--keep-asset': opts.keepAssets.push(next()); break;
      case '--prune-assets':
        opts.pruneAssets = true;
        break;
      case '--prune-releases-prefix':
        opts.pruneReleasesPrefix = next();
        break;
      case '--keep-releases':
        opts.keepReleases = Number.parseInt(next(), 10);
        if (!Number.isInteger(opts.keepReleases) || opts.keepReleases < 1) {
          throw new Error('--keep-releases must be a positive integer');
        }
        break;
      case '--protect-tag':
        opts.protectTags.push(next());
        break;
      default:
        throw new Error(`Unknown argument: ${arg}`);
    }
  }
  return opts;
}

function parseBool(value, flag) {
  if (value === 'true') return true;
  if (value === 'false') return false;
  throw new Error(`Invalid boolean for ${flag}: ${value}`);
}

export function compareSemverDesc(a, b) {
  for (let i = 0; i < 3; i++) {
    if (a[i] !== b[i]) return b[i] - a[i];
  }
  return 0;
}

export function parsePrefixedSemver(tag, prefix) {
  if (!tag.startsWith(prefix)) return null;
  const rest = tag.slice(prefix.length);
  const match = /^(\d+)\.(\d+)\.(\d+)$/.exec(rest);
  if (!match) return null;
  return [Number(match[1]), Number(match[2]), Number(match[3])];
}

function redactSecret(text, secret) {
  if (!secret || !text) return text;
  const basic = Buffer.from(`cnb:${secret}`, 'utf8').toString('base64');
  return String(text).replaceAll(secret, '[REDACTED]').replaceAll(basic, '[REDACTED]');
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function withRetry(label, fn) {
  let lastErr;
  for (let attempt = 1; attempt <= MAX_UPLOAD_ATTEMPTS; attempt++) {
    try {
      return await fn();
    } catch (err) {
      lastErr = err;
      const retryable = err?.retryable !== false;
      if (!retryable || attempt === MAX_UPLOAD_ATTEMPTS) {
        throw err;
      }
      console.warn(`${label} failed (attempt ${attempt}/${MAX_UPLOAD_ATTEMPTS}): ${err.message}; retrying...`);
      await sleep(RETRY_DELAY_MS * attempt);
    }
  }
  throw lastErr;
}

class CNBClient {
  constructor(token, apiBase) {
    this.token = token;
    this.apiBase = apiBase.replace(/\/+$/, '');
  }

  async request(method, apiPath, body) {
    const url = apiPath.startsWith('http://') || apiPath.startsWith('https://')
      ? apiPath
      : `${this.apiBase}${apiPath}`;
    const headers = {
      Authorization: `Bearer ${this.token}`,
      Accept: 'application/json',
    };
    const init = { method, headers };
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(body);
    }
    const response = await fetch(url, init);
    const text = await response.text();
    if (!response.ok) {
      const err = new Error(`CNB API ${method} ${apiPath} returned HTTP ${response.status}: ${redactSecret(text.slice(0, 400), this.token)}`);
      err.status = response.status;
      err.retryable = response.status >= 500 || response.status === 429;
      throw err;
    }
    if (!text.trim()) return null;
    try {
      return JSON.parse(text);
    } catch {
      return text;
    }
  }

  async getReleaseByTag(repo, tag) {
    try {
      return await this.request('GET', `/${repo}/-/releases/tags/${encodeURIComponent(tag)}`);
    } catch (err) {
      if (err.status === 404) return null;
      throw err;
    }
  }

  async ensureTag(repo, tag, target) {
    try {
      await this.request('POST', `/${repo}/-/git/tags`, { name: tag, target });
    } catch (err) {
      if (err.status !== 409 && err.status !== 422) {
        throw err;
      }
    }
  }

  async ensureRelease(repo, { tag, title, body, prerelease, makeLatest, targetCommitish = 'main' }) {
    const existing = await this.getReleaseByTag(repo, tag);
    if (!existing) {
      const payload = {
        tag_name: tag,
        target_commitish: targetCommitish,
        name: title || tag,
        body,
        draft: false,
        prerelease,
        make_latest: makeLatest,
      };
      try {
        return await this.request('POST', `/${repo}/-/releases`, payload);
      } catch (err) {
        if (err.status === 400 || err.status === 404 || err.status === 422) {
          await this.ensureTag(repo, tag, targetCommitish);
          return await this.request('POST', `/${repo}/-/releases`, payload);
        }
        throw err;
      }
    }
    await this.request('PATCH', `/${repo}/-/releases/${encodeURIComponent(existing.id)}`, {
      name: title || tag,
      body,
      draft: false,
      prerelease,
      make_latest: makeLatest,
    });
    return await this.getReleaseByTag(repo, tag);
  }

  async uploadAsset(repo, releaseId, filePath) {
    const assetName = path.basename(filePath);
    const info = await stat(filePath);
    if (!info.isFile()) {
      throw new Error(`Not a regular file: ${filePath}`);
    }
    await withRetry(`Upload ${assetName}`, async () => {
      const ticket = await this.request(
        'POST',
        `/${repo}/-/releases/${encodeURIComponent(releaseId)}/asset-upload-url`,
        {
          asset_name: assetName,
          size: info.size,
          overwrite: true,
          ttl: 0,
        },
      );
      if (!ticket?.upload_url || !ticket?.verify_url) {
        throw new Error(`Invalid CNB upload ticket for ${assetName}`);
      }
      const uploadResponse = await fetch(ticket.upload_url, {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/octet-stream',
          'Content-Length': String(info.size),
        },
        body: createReadStream(filePath),
        duplex: 'half',
      });
      if (!uploadResponse.ok) {
        const errText = await uploadResponse.text().catch(() => '');
        const err = new Error(`PUT upload for ${assetName} returned HTTP ${uploadResponse.status}: ${errText.slice(0, 300)}`);
        err.retryable = uploadResponse.status >= 500 || uploadResponse.status === 429;
        throw err;
      }
      const verifyUrl = ticket.verify_url.includes('ttl=')
        ? ticket.verify_url
        : `${ticket.verify_url}${ticket.verify_url.includes('?') ? '&' : '?'}ttl=0`;
      await this.request('POST', verifyUrl);
    });
  }

  async listAllReleases(repo) {
    const all = [];
    for (let page = 1; ; page++) {
      const batch = await this.request('GET', `/${repo}/-/releases?page=${page}&page_size=100`);
      if (!Array.isArray(batch) || batch.length === 0) break;
      all.push(...batch);
      if (batch.length < 100) break;
    }
    return all;
  }

  async deleteAsset(repo, releaseId, assetId) {
    await this.request('DELETE', `/${repo}/-/releases/${encodeURIComponent(releaseId)}/assets/${encodeURIComponent(assetId)}`);
  }

  async deleteRelease(repo, releaseId) {
    await this.request('DELETE', `/${repo}/-/releases/${encodeURIComponent(releaseId)}`);
  }
}

async function pushGitRefs(webBase, repo, token, refspecs, forceTag) {
  if (refspecs.length === 0) return;
  const remote = `${webBase.replace(/\/+$/, '')}/${repo}.git`;
  const basic = Buffer.from(`cnb:${token}`, 'utf8').toString('base64');
  // Pass auth via a transient git config file or askpass? Use GIT_CONFIG_COUNT env so token
  // never appears in process arguments (`ps`) and redact any error output.
  const tmpDir = await mkdtemp(path.join(os.tmpdir(), 'cnb-git-'));
  try {
    for (const spec of refspecs) {
      const args = ['push'];
      if (forceTag && spec.includes(':refs/tags/')) {
        args.push('--force');
      }
      args.push(remote, spec);
      try {
        await execFileAsync('git', args, {
          env: {
            ...process.env,
            GIT_TERMINAL_PROMPT: '0',
            GIT_CONFIG_COUNT: '1',
            GIT_CONFIG_KEY_0: `http.${webBase.replace(/\/+$/, '')}/.extraheader`,
            GIT_CONFIG_VALUE_0: `Authorization: Basic ${basic}`,
          },
          cwd: process.cwd(),
          maxBuffer: 1024 * 1024,
        });
      } catch (err) {
        const msg = redactSecret(err.stderr || err.message, token);
        throw new Error(`git push ${spec} to CNB failed: ${msg}`);
      }
    }
  } finally {
    await rm(tmpDir, { recursive: true, force: true });
  }
}

async function ensureMirrorRepoMain(webBase, repo, token) {
  const remote = `${webBase.replace(/\/+$/, '')}/${repo}.git`;
  const basic = Buffer.from(`cnb:${token}`, 'utf8').toString('base64');
  const gitEnv = {
    ...process.env,
    GIT_TERMINAL_PROMPT: '0',
    GIT_CONFIG_COUNT: '1',
    GIT_CONFIG_KEY_0: `http.${webBase.replace(/\/+$/, '')}/.extraheader`,
    GIT_CONFIG_VALUE_0: `Authorization: Basic ${basic}`,
  };
  try {
    const check = await execFileAsync('git', ['ls-remote', remote, 'refs/heads/main'], {
      env: gitEnv,
      cwd: process.cwd(),
      maxBuffer: 1024 * 1024,
    });
    if (check.stdout.trim()) {
      return;
    }
  } catch (err) {
    const msg = redactSecret(err.stderr || err.message, token);
    throw new Error(`git ls-remote ${repo} on CNB failed: ${msg}`);
  }

  // CNB Releases require an existing branch/commit anchor, so seed empty mirrors with a tiny README
  // commit instead of pushing the full 600+ MiB source history.
  const tmpDir = await mkdtemp(path.join(os.tmpdir(), 'cnb-mirror-init-'));
  try {
    await execFileAsync('git', ['init', '-b', 'main'], { cwd: tmpDir, env: gitEnv });
    const readme = `# Lithe Desktop CNB Mirror\n\n`
      + `Official release download mirror for [1lck/Lithe-IDEA](https://github.com/1lck/Lithe-IDEA) on CNB.\n`
      + `See GitHub Releases for full source history, release notes, and issue tracking.\n`;
    await writeFile(path.join(tmpDir, 'README.md'), readme, 'utf8');
    await execFileAsync('git', ['add', 'README.md'], { cwd: tmpDir, env: gitEnv });
    await execFileAsync(
      'git',
      ['-c', 'user.name=Lithe Release Bot', '-c', 'user.email=release-bot@lithe-idea.invalid', 'commit', '-m', 'chore: initialize CNB release download mirror'],
      { cwd: tmpDir, env: gitEnv },
    );
    await execFileAsync('git', ['push', remote, 'HEAD:refs/heads/main'], {
      cwd: tmpDir,
      env: gitEnv,
      maxBuffer: 1024 * 1024,
    });
  } catch (err) {
    const msg = redactSecret(err.stderr || err.message, token);
    throw new Error(`initialize CNB main branch for ${repo} failed: ${msg}`);
  } finally {
    await rm(tmpDir, { recursive: true, force: true });
  }
}

export async function run(argv = process.argv.slice(2)) {
  const opts = parseArgs(argv);
  if (opts.help) {
    process.stdout.write(usage());
    return;
  }
  if (!opts.repo) {
    throw new Error('--repo is required');
  }
  if (!opts.tag && !opts.pruneReleasesPrefix && opts.pushGitRefs.length === 0 && !opts.ensureMirrorRepo) {
    throw new Error('Specify --tag, --push-git-ref, --ensure-mirror-repo, or --prune-releases-prefix');
  }
  const token = process.env.CNB_TOKEN || '';
  if (!token) {
    throw new Error('CNB_TOKEN is not set');
  }

  const apiBase = process.env.CNB_API_BASE || DEFAULT_API_BASE;
  const webBase = process.env.CNB_WEB_BASE || DEFAULT_WEB_BASE;
  const client = new CNBClient(token, apiBase);

  if (!opts.skipGitPush && opts.ensureMirrorRepo) {
    await ensureMirrorRepoMain(webBase, opts.repo, token);
  }
  if (!opts.skipGitPush && opts.pushGitRefs.length > 0) {
    await pushGitRefs(webBase, opts.repo, token, opts.pushGitRefs, opts.forceTag);
  }

  if (opts.tag) {
    let body = opts.notes;
    if (opts.notesFile) {
      body = await readFile(opts.notesFile, 'utf8');
    }
    const release = await client.ensureRelease(opts.repo, {
      tag: opts.tag,
      title: opts.title || opts.tag,
      body,
      prerelease: opts.prerelease,
      makeLatest: opts.makeLatest,
      targetCommitish: opts.targetCommitish,
    });
    const uploadedNames = new Set(opts.keepAssets);
    for (const file of opts.files) {
      await client.uploadAsset(opts.repo, release.id, file);
      uploadedNames.add(path.basename(file));
    }
    if (opts.pruneAssets) {
      const refreshed = await client.getReleaseByTag(opts.repo, opts.tag);
      for (const asset of refreshed?.assets || []) {
        if (!uploadedNames.has(asset.name)) {
          console.log(`Pruning stale CNB asset ${asset.name} from ${opts.tag}`);
          await client.deleteAsset(opts.repo, release.id, asset.id);
        }
      }
    }
    console.log(`Synced CNB release ${opts.repo}@${opts.tag} (${opts.files.length} files).`);
  }

  if (opts.pruneReleasesPrefix) {
    if (!opts.keepReleases) {
      throw new Error('--keep-releases is required with --prune-releases-prefix');
    }
    const releases = await client.listAllReleases(opts.repo);
    const matched = releases
      .map((rel) => ({ rel, ver: parsePrefixedSemver(rel.tag_name || '', opts.pruneReleasesPrefix) }))
      .filter((entry) => entry.ver !== null)
      .sort((a, b) => compareSemverDesc(a.ver, b.ver));
    const protect = new Set(opts.protectTags);
    const keepSet = new Set(matched.slice(0, opts.keepReleases).map((entry) => entry.rel.tag_name));
    for (const entry of matched) {
      const tag = entry.rel.tag_name;
      if (keepSet.has(tag) || protect.has(tag)) continue;
      console.log(`Pruning old CNB release ${tag}`);
      await client.deleteRelease(opts.repo, entry.rel.id);
    }
  }
}

if (import.meta.url === `file://${process.argv[1]}`) {
  run().catch((err) => {
    const token = process.env.CNB_TOKEN || '';
    console.error(redactSecret(err?.stack || String(err), token));
    process.exit(1);
  });
}
