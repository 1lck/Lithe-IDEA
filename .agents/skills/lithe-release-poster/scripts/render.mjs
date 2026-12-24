import {readFileSync, writeFileSync, mkdirSync, mkdtempSync, rmSync} from 'node:fs';
import {resolve, dirname, join} from 'node:path';
import {pathToFileURL} from 'node:url';
import {execFileSync} from 'node:child_process';

const [input, output] = process.argv.slice(2);
if (!input || !output) throw Error('Usage: node render.mjs input.json output-basename');
const data = JSON.parse(readFileSync(input, 'utf8'));
const esc = text => {
  if (typeof text !== 'string' || !text.trim()) throw Error('Expected non-empty poster text');
  return text.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;');
};
const colors = ['#bb93ff','#78adff','#58dfbb','#ffbb65','#ff829f','#55dce4'];
function cards(items, api = false) {
  if (!items?.length) return '';
  if (items.length > 4) throw Error('Use at most four cards per row');
  return `<div class="grid ${api ? 'api' : 'hero'}">` + items.map((item,i) => {
    const [icon,title,body] = api ? [null,...item] : item;
    return `<article style="--c:${colors[i]}">${api?'':`<div class="icon">${esc(icon)}</div>`}<strong>${esc(title)}</strong><p>${esc(body)}</p></article>`;
  }).join('') + '</div>';
}
function section(title, items, color, wide = false) {
  if (!items?.length) return '';
  const list = group => `<ul>${group.map(item=>`<li>${esc(item)}</li>`).join('')}</ul>`;
  const split = Math.ceil(items.length/2);
  const body = wide && items.length > 1 ? `<div class="grid">${list(items.slice(0,split))}${list(items.slice(split))}</div>` : list(items);
  return `<section style="--c:${colors[color]}"><h2>${esc(title)}<small>${items.length} 项</small></h2>${body}</section>`;
}
const css = readFileSync(new URL('../assets/poster.css',import.meta.url),'utf8');
const html = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>Lithe v${esc(data.version)}</title><style>${css}</style>
<main><header><b>L</b>Lithe Desktop  ·  更新日志</header>
<h1>Lithe <span>v${esc(data.version)}</span></h1>
<div class="meta"><label>📅 ${esc(data.date)} 发布</label><label>macOS · Windows · Linux</label>${data.previous?`<label>desktop-v${esc(data.previous)} → ${esc(data.version)}</label>`:''}</div>
<p class="summary">${esc(data.summary)}</p>${cards(data.highlights)}
${section('新功能',data.features,0,true)}
<div class="grid">${section('体验改进',data.improvements,1)}${section('问题修复',data.fixes,4)}</div>
${section(data.noticeTitle || '升级须知',data.notices,3,true)}
${data.api?.length?`<section style="--c:${colors[5]}"><h2>插件开发者 · API 变化</h2>${cards(data.api,true)}</section>`:''}
<footer>${data.thanks?`<div>✨ ${esc(data.thanks)}</div>`:''}${esc(data.footer)}</footer></main>
<script>document.documentElement.dataset.height = document.querySelector('main').offsetHeight</script></html>`;
const base = resolve(output);
mkdirSync(dirname(base), {recursive:true});
writeFileSync(base+'.html', html);
const chrome = process.env.CHROME_BIN || (process.platform === 'darwin' ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : 'google-chrome');
const profile = mkdtempSync(join(dirname(base),'.poster-chrome-'));
try {
  const run = (...args) => execFileSync(chrome,['--headless','--disable-background-networking','--no-first-run','--hide-scrollbars',`--user-data-dir=${profile}`,...args,pathToFileURL(base+'.html').href],{encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']});
  const height = Number(run('--dump-dom','--window-size=1176,2048').match(/data-height="(\d+)"/)?.[1]);
  if (!(height >= 2048 && height <= 8000)) throw Error(`Invalid poster height: ${height}; check copy length`);
  const png = join(profile,'result.png');
  run(`--window-size=1176,${height}`,'--force-device-scale-factor=2',`--screenshot=${png}`);
  const image = readFileSync(png);
  if (image.readUInt32BE(16)!==2352 || image.readUInt32BE(20)!==height*2) throw Error('Unexpected PNG size');
  writeFileSync(base+'.png',image);
  console.log(`${base}.png 2352 × ${height*2}`);
} finally {
  rmSync(profile,{recursive:true,force:true,maxRetries:3});
}
