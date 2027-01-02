// AutoBuild owns its module builds. Never fetch stable archives or use a release key.
import { execFileSync } from 'node:child_process';
import { appendFileSync, readFileSync, mkdirSync, cpSync, writeFileSync, existsSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

function isWslBash(filePath) {
  const normalized = filePath.replaceAll('/', '\\').toLowerCase();
  return (
    normalized.endsWith('\\system32\\bash.exe') ||
    normalized.endsWith('\\syswow64\\bash.exe') ||
    normalized.includes('\\windowsapps\\')
  );
}

export function resolveBash(env = process.env, platform = process.platform, existsSyncFn = existsSync) {
  if (platform !== 'win32') {
    return env.BASH_EXE || 'bash';
  }
  if (env.BASH_EXE && existsSyncFn(env.BASH_EXE) && !isWslBash(env.BASH_EXE)) {
    return env.BASH_EXE;
  }
  for (const candidate of [
    'C:\\Program Files\\Git\\usr\\bin\\bash.exe',
    'C:\\Program Files\\Git\\bin\\bash.exe',
  ]) {
    if (existsSyncFn(candidate) && !isWslBash(candidate)) {
      return candidate;
    }
  }
  throw Error('Git Bash executable not found; refusing to invoke WSL bash');
}

export function select(catalog, target) {
  if (catalog.schemaVersion !== 1) throw Error('Unsupported module catalog');
  const plugins = catalog.plugins.filter(p => (p.defaultBundled || p.optional) && !p.updateOnly && (!p.target || p.target === target));
  if (!plugins.length) throw Error(`Missing bundled modules for ${target}`);
  for (const p of plugins) {
    if (!/^[a-zA-Z0-9][a-zA-Z0-9._-]*\/dist\/package$/.test(p.localArchive)) throw Error('Invalid module directory');
  }
  return { schemaVersion: 1, plugins };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const target = process.argv[2];
  const [os, arch] = execFileSync('go', ['env', 'GOHOSTOS', 'GOHOSTARCH'], { encoding: 'utf8' }).trim().split(/\s+/);
  if (`${os}-${arch}` !== target && (os !== 'linux' || process.env.LITHE_MODULE_TARGET !== target)) {
    throw Error(`Expected a native ${target} runner or an explicit Linux cross-build`);
  }
  const catalog = select(JSON.parse(readFileSync('module/official-plugins.json', 'utf8')), target);
  const root = `.artifacts/preview-modules/${target}`;
  mkdirSync(path.dirname(root), { recursive: true });
  mkdirSync(root);
  const bash = resolveBash();
  const dirs = [];
  for (const p of catalog.plugins) {
    const cwd = `module/${p.localArchive.split('/')[0]}`;
    execFileSync(bash, ['scripts/build/plugin.sh', 'package'], { cwd, stdio: 'inherit', timeout: 1200000,
      env: { ...process.env, PYTHON: os === 'windows' ? 'python' : 'python3' } });
    const dir = `${root}/${p.localArchive}`;
    cpSync(`module/${p.localArchive}`, dir, { recursive: true, force: false, errorOnExist: true });
    const manifest = JSON.parse(readFileSync(`${dir}/plugin.json`, 'utf8'));
    if (manifest.id !== p.id || manifest.version !== p.version) throw Error(`Wrong module identity: ${p.id}`);
    dirs.push(path.resolve(dir));
  }
  const keys = JSON.parse(execFileSync('go', ['run', './cmd/dev-sign-plugin', ...dirs], { cwd: 'desktop', encoding: 'utf8', timeout: 180000 }));
  writeFileSync(`${root}/catalog.json`, JSON.stringify(catalog));
  appendFileSync(process.env.GITHUB_ENV, `LITHE_OFFICIAL_PLUGINS=${root}/catalog.json\nLITHE_OFFICIAL_PLUGIN_ROOT=${root}\nLITHE_PLUGIN_PUBLISHER_KEYS=${JSON.stringify(keys)}\n`);
}
