// Stdio protocol probe, independent of editor UI, with an external launch spec per server.
import { spawn, execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { medianComplete, revision, sourceFile, validateLocations } from './ide-compare-java.mjs';
import { writeJson } from './ide-compare.mjs';

const method = 'checkInstanceIsLegal';
const elapsed = start => Number((performance.now() - start).toFixed(3));

export function validate(op, result, root) {
  if (op === 'hover') return JSON.stringify(result?.contents ?? '').includes(method);
  const locations = (Array.isArray(result) ? result : [result]).filter(Boolean);
  const actual = locations.map(item => {
    const uri = item.targetUri ?? item.uri;
    const range = item.targetSelectionRange ?? item.range;
    return uri?.startsWith('file:') && range ? path.relative(root, fileURLToPath(uri)) + ':' + (range.start.line + 1) : '';
  });
  return validateLocations(op, actual);
}

// Process complete Content-Length frames, including split headers and multi-byte JSON.
export function frames(accept) {
  let buffer = Buffer.alloc(0);
  return chunk => {
    buffer = Buffer.concat([buffer, chunk]);
    while (buffer.length) {
      const end = buffer.indexOf('\r\n\r\n');
      if (end < 0 && buffer.length < 8192) return;
      if (end < 0 || end > 8192) throw Error('Invalid LSP header');
      const match = /^Content-Length: *(\d+)\s*$/im.exec(buffer.toString('ascii', 0, end));
      if (!match || Number(match[1]) > 32 * 1024 * 1024) throw Error('Invalid LSP header');
      const next = end + 4 + Number(match[1]);
      if (buffer.length < next) return;
      const message = JSON.parse(buffer.toString('utf8', end + 4, next));
      buffer = buffer.subarray(next);
      accept(message);
    }
  };
}

function client(child, settings) {
  let sequence = 0;
  let pending;
  let failure;
  const send = message => {
    const data = JSON.stringify({ jsonrpc: '2.0', ...message });
    child.stdin.write('Content-Length: ' + Buffer.byteLength(data) + '\r\n\r\n' + data);
  };
  const fail = error => {
    failure = error;
    pending?.reject(error);
  };
  const receive = frames(({ method, params, id, result, error }) => {
    if (id === undefined) return;
    if (method) {
      const answer = method === 'workspace/configuration' ? params.items.map(({ section }) =>
        section?.split('.').reduce((current, key) => current?.[key], settings) ?? null) : null;
      send({ id, result: answer });
    } else if (pending?.id === id) {
      if (error) pending.reject(Error('RPC ' + error.code));
      else pending.resolve(result);
    }
  });
  child.stdout.on('data', chunk => {
    try { receive(chunk); } catch (error) { fail(error); }
  });
  child.stdin.on('error', fail);
  child.on('error', fail);
  child.on('close', code => fail(Error('Language server exited: ' + code)));
  return {
    notify: (method, params) => send({ method, params }),
    async request(method, params, timeout = 30000) {
      if (failure) throw failure;
      const id = ++sequence;
      const timer = setTimeout(() => pending.reject(Error('Timeout: ' + method)), timeout);
      try {
        return await new Promise((resolve, reject) => {
          pending = { id, resolve, reject };
          send({ id, method, params });
        });
      } finally {
        clearTimeout(timer);
        pending = undefined;
      }
    },
  };
}

async function probe(root, spec, out) {
  const rootUri = pathToFileURL(root).href;
  const file = path.join(root, sourceFile);
  const uri = pathToFileURL(file).href;
  const text = fs.readFileSync(file, 'utf8');
  const line = 180;
  const column = text.split('\n')[line].indexOf(method);
  if (column < 0) throw Error('Unexpected Nacos source');
  const point = { textDocument: { uri }, position: { line, character: column + 2 } };
  const readinessMs = spec.readinessMs ?? 120000;
  if (!Number.isInteger(readinessMs) || readinessMs < 1 || readinessMs > 1200000) throw Error('Invalid readiness deadline');
  const report = { label: spec.label, readinessMs, rounds: [] };
  const options = spec.initializationOptions ?? {};
  const start = performance.now();
  const child = spawn(spec.command, spec.args, { cwd: root, env: { ...process.env, ...spec.env }, stdio: ['pipe', 'pipe', 'inherit'] });
  const closed = new Promise(resolve => child.once('close', resolve));
  const rpc = client(child, options.settings);
  try {
    const { capabilities } = await rpc.request('initialize', {
      processId: process.pid, rootUri, workspaceFolders: [{ name: 'nacos', uri: rootUri }],
      capabilities: { workspace: { configuration: true }, textDocument: { hover: { contentFormat: ['markdown', 'plaintext'] } } },
      initializationOptions: options,
    }, 120000);
    report.initializeMs = elapsed(start);
    report.support = { definition: !!capabilities.definitionProvider, references: !!capabilities.referencesProvider, hover: !!capabilities.hoverProvider };
    rpc.notify('initialized', {});
    rpc.notify('textDocument/didOpen', { textDocument: { uri, languageId: 'java', version: 1, text } });
    const invoke = async (op, timeout = 120000) => {
      if (!report.support[op]) return { status: 'unsupported' };
      const params = op === 'references' ? { ...point, context: { includeDeclaration: false } } : point;
      const sent = performance.now();
      const result = await rpc.request('textDocument/' + op, params, timeout);
      const ms = elapsed(sent);
      const status = validate(op, result, root) ? 'ok' : 'mismatch';
      return { status, ms, count: Array.isArray(result) ? result.length : Number(Boolean(result)) };
    };
    report.readiness = [];
    const deadline = performance.now() + readinessMs;
    while (performance.now() < deadline) {
      const sample = await invoke('definition', Math.ceil(deadline - performance.now()));
      report.readiness.push({ ...sample, atMs: elapsed(start) });
      writeJson(out, report);
      if (sample.status === 'ok') break;
      if (sample.status === 'unsupported') throw Error('Missing definition provider');
      await delay(2000);
    }
    if (report.readiness.at(-1)?.status !== 'ok') throw Error('Definition not ready');
    for (let i = 0; i < 5; i++) {
      const round = {};
      for (const op of ['definition', 'references', 'hover']) round[op] = await invoke(op);
      report.rounds.push(round);
      writeJson(out, report);
    }
    await rpc.request('shutdown', null, 10000);
    rpc.notify('exit');
    child.stdin.end();
  } catch (error) {
    report.error = error.message;
    process.exitCode = 1;
  } finally {
    const timer = setTimeout(() => child.kill('SIGKILL'), 5000);
    await closed;
    clearTimeout(timer);
    writeJson(out, report);
  }
}

export function summarizeServer(runs) {
  const successfulMs = sample => sample?.status === 'ok' ? sample.ms : null;
  const query = op => {
    if (runs.every(run => run.support?.[op] === false)) return 'unsupported';
    const samples = runs.flatMap(run => run.rounds.map(round => round[op]));
    return medianComplete(samples.map(successfulMs), 5 * runs.length);
  };
  const first = runs.map(run => run.readiness?.at(-1));
  return {
    sessions: runs.length,
    firstDefinitionMs: medianComplete(first.map(sample => sample?.status === 'ok' ? sample.atMs : null), runs.length),
    firstReferencesMs: medianComplete(runs.map(run => successfulMs(run.rounds[0]?.references)), runs.length),
    definitionMs: query('definition'), referencesMs: query('references'), hoverMs: query('hover'),
  };
}

async function main() {
  const [source, spec, out] = process.argv.slice(2);
  if (source === 'report') {
    const sessions = process.argv.slice(3).flatMap(file => {
      const data = JSON.parse(fs.readFileSync(file));
      return data.sessions ? [...(data.initial120s ?? []), ...data.sessions] : [data];
    });
    if (!sessions.length) throw Error('Expected at least one server result');
    const groups = Object.groupBy(sessions, run => run.label + ' @ ' + run.readinessMs + ' ms');
    for (const [label, runs] of Object.entries(groups)) console.log(label, summarizeServer(runs));
    return;
  }
  if (!out || fs.existsSync(out)) throw Error('Expected: NACOS LAUNCH.json NEW_RESULT.json');
  const root = fs.realpathSync(source);
  const head = execFileSync('git', ['-C', root, 'rev-parse', 'HEAD'], { encoding: 'utf8' }).trim();
  if (head !== revision) throw Error('Expected Nacos 3.3.2');
  await probe(root, JSON.parse(fs.readFileSync(spec, 'utf8')), out);
}

if (process.argv[1] && fs.realpathSync(process.argv[1]) === fileURLToPath(import.meta.url)) await main();
