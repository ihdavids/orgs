// What worg costs while nobody touches it: opens each view in headless Chrome
// against the screenshot demo server (the demo notebook plus the dnd one, a
// throwaway on SHOT_PORT, nothing of yours), lets it settle, then measures a
// quiet window: main-thread time (CDP Performance), CPU time of every Chrome
// process and of the server (ps), timers/intervals/frames that fired by where
// they were set, requests, and the top functions of a CPU profile.
//
//   cd tools/screenshots && npm install
//   node idle.mjs                              # every view, 45 s each
//   node idle.mjs -secs 20 gantt dm-screen     # some views
//   node idle.mjs -out after.json -compare before.json
//   node idle.mjs -reduce-motion dm-screen     # as for someone who asks for less motion
//   node idle.mjs -still dm-screen             # CSS animations paused: what they cost
//   node idle.mjs -pause 'dgFlame' dm-screen   # only those animations paused
//   node idle.mjs -settle 200 dm-screen        # left alone past the map's idle stop
//
// Headless Chrome would otherwise report prefers-reduced-motion: reduce and
// switch the map animations off; the default here is a person who has not
// asked for that.
//
// Run with the embed you want to measure built in (tools/buildworg.sh): the
// server is go-built from the working tree. Headless Chrome renders without
// the GPU, so Chrome's process CPU overstates painting; compare runs with
// each other, not with Activity Monitor.
import { spawn, execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import puppeteer from 'puppeteer-core';
import { setupDemo, BASE, PORT, worgPage, openApp } from './capture.mjs';
import { demo } from './stories/dnd.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const REPO = path.resolve(here, '../..');
const CHROME = process.env.CHROME || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';

const argv = process.argv.slice(2);
const opt = (name, dflt) => { const i = argv.indexOf(name); if (i < 0) return dflt; const v = argv[i + 1]; argv.splice(i, 2); return v; };
const WINDOW = Number(opt('-secs', 45)) * 1000;
// Results default to idle-results/<date>.json (ignored by git): keep the ones
// worth comparing against.
const OUTFILE = opt('-out', path.join(here, 'idle-results', `${new Date().toISOString().slice(0, 10)}.json`));
fs.mkdirSync(path.dirname(OUTFILE), { recursive: true });
const COMPARE = opt('-compare', '');
const SHOTDIR = opt('-shots', '');
const PAUSE = opt('-pause', '');
// How long a view is left before measuring: past worg's idle stop (3 min) to
// see the map at rest.
const SETTLE = Number(opt('-settle', 8)) * 1000;
const STILL = argv.includes('-still') && !!argv.splice(argv.indexOf('-still'), 1);
const REDUCE = argv.includes('-reduce-motion') && !!argv.splice(argv.indexOf('-reduce-motion'), 1);
const only = argv;

const sleep = ms => new Promise(r => setTimeout(r, ms));

// ------------------------------------------------------------ server
const { work, config, org } = setupDemo(demo);
const bin = path.join(work, 'bin', 'orgs');
execFileSync('go', ['build', '-o', bin, './cmd/orgs'], { cwd: REPO, stdio: 'inherit' });
const log = fs.openSync(path.join(work, 'server.log'), 'w');
const server = spawn(bin, ['-config', config, 'serve', '-port', String(PORT)], { cwd: REPO, stdio: ['ignore', log, log] });
for (let i = 0; i < 80; i++) { try { if ((await fetch(`${BASE}/`)).status < 500) break; } catch { } await sleep(250); }
const post = (route, body) => fetch(`${BASE}/${route}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }).then(r => r.json());
console.error(`server ${work} pid ${server.pid}`);

// ------------------------------------------------------------ helpers
async function clickText(page, text, { within = 'body', last = false, settle = 900 } = {}) {
  const ok = await page.evaluate((text, within, last) => {
    const els = [...document.querySelectorAll(`${within} *`)].filter(e =>
      e.textContent.trim() === text && ![...e.children].some(c => c.textContent.trim() === text) && e.getClientRects().length);
    const el = last ? els[els.length - 1] : els[0];
    if (!el) return false;
    el.scrollIntoView({ block: 'center' });
    el.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    el.click();
    return true;
  }, text, within, last);
  if (!ok) throw new Error(`nothing reads "${text}"`);
  await sleep(settle);
}
async function choose(page, current, option) {
  await clickText(page, current, { settle: 500 });
  const ok = await page.evaluate(option => {
    const el = [...document.querySelectorAll('[role=listbox] [role=option]')].find(o => o.textContent.trim().startsWith(option));
    el?.click(); return !!el;
  }, option);
  if (!ok) throw new Error(`no option "${option}"`);
  await sleep(900);
}
async function press(page, title) {
  const ok = await page.evaluate(t => {
    const b = [...document.querySelectorAll('button, [title]')].find(b => b.getClientRects().length &&
      (b.title === t || b.getAttribute('aria-label') === t));
    b?.click(); return !!b;
  }, title);
  if (!ok) throw new Error(`no button "${title}"`);
  await sleep(1000);
}

// ------------------------------------------------------------ views
const VIEWS = [
  ['blank', async p => { await p.goto('about:blank'); }],
  ['agenda', async p => { await openApp(p, 'Agenda'); }],
  ['spreadsheet', async p => { await openApp(p, 'Tables'); await clickText(p, 'budget', { settle: 1500 }); }],
  ['char-sheet', async p => { await openApp(p, 'Files'); await clickText(p, 'lyra.org', { settle: 3000 }); }],
  ['char-sheet-html', async p => {
    const r = await fetch(`${BASE}/file/dndsheet?query=lyra.org`).then(r => r.json());
    await p.goto(`${BASE}/web/`, { waitUntil: 'domcontentloaded' }).catch(() => { });
    await p.setContent(r.Msg, { waitUntil: 'load' });
  }],
  ['dm-screen', async p => {
    await post('dnd/party/file', { file: path.join(org, 'party.org') });
    await post('dnd/party', { members: [
      { name: 'Lyra Silverleaf', player: 'Sam', sheet: path.join(org, 'lyra.org') },
      { name: 'Brannoc', player: 'Jo', ac: 18, hp: 44, init: 0, level: 5, class: 'Fighter', passive: 13 }] });
    await openApp(p, 'Files');
    await press(p, 'Hide the application panel');
    await clickText(p, 'dungeons', { settle: 1000 });
    await clickText(p, 'thornas-keep.org', { settle: 3500 });
  }],
  ['gantt', async p => {
    await openApp(p, 'GanttChart');
    await choose(p, 'Query', 'Plan'); await sleep(1500);
    await choose(p, 'Mermaid', 'React');
  }],
  ['search', async p => { await openApp(p, 'Search'); }],
  ['search-results', async p => {
    await openApp(p, 'Search');
    // The first visible text box is the query.
    const ok = await p.evaluate(() => {
      const i = [...document.querySelectorAll('input[type=text], input:not([type]), textarea')].find(e => e.getClientRects().length);
      i?.focus(); return !!i;
    });
    if (!ok) throw new Error('no search box');
    await p.keyboard.type('report'); await p.keyboard.press('Enter'); await sleep(2000);
  }],
  ['files', async p => { await openApp(p, 'Files'); await clickText(p, 'work.org', { settle: 1500 }); }],
  ['files-source', async p => { await openApp(p, 'Files'); await clickText(p, 'work.org', { settle: 1500 }); await clickText(p, 'Org', { settle: 1500 }); }],
];

// Counts every timer, interval and frame that fires, by where it was set.
const INSTRUMENT = () => {
  const sites = new Map();
  const known = new WeakMap();
  const bySrc = new Map();
  const site = () => {
    const s = (new Error().stack || '').split('\n').slice(3, 4).join('').trim();
    return s.replace(/^at /, '');
  };
  const bump = (kind, where) => { const k = kind + ' ' + where; sites.set(k, (sites.get(k) || 0) + 1); };
  const wrap = (name, kind) => {
    const orig = window[name];
    window[name] = function (fn, ...rest) {
      if (typeof fn !== 'function') return orig.call(this, fn, ...rest);
      // A stack per call is dear, and a frame loop asks every frame: once per
      // function is enough.
      // (A fresh closure each time, as a timer chain makes, is the same
      // source text.)
      const src = fn.toString();
      let where = known.get(fn) || bySrc.get(src);
      if (!where) { where = site(); known.set(fn, where); bySrc.set(src, where); }
      return orig.call(this, function (...a) { bump(kind, where); return fn.apply(this, a); }, ...rest);
    };
  };
  wrap('setTimeout', 'timeout'); wrap('setInterval', 'interval'); wrap('requestAnimationFrame', 'raf');
  window.__idle = { reset: () => sites.clear(), read: () => [...sites.entries()].sort((a, b) => b[1] - a[1]) };
};

function procTree(root) {
  const rows = execFileSync('ps', ['-axo', 'pid=,ppid=,time=,comm=']).toString().trim().split('\n')
    .map(l => l.trim().split(/\s+/)).map(([pid, ppid, time, ...c]) => ({ pid: +pid, ppid: +ppid, time, comm: c.join(' ') }));
  const want = new Set([root]); let grew = true;
  while (grew) { grew = false; for (const r of rows) if (want.has(r.ppid) && !want.has(r.pid)) { want.add(r.pid); grew = true; } }
  return rows.filter(r => want.has(r.pid));
}
const secs = t => { const p = t.split(':').map(Number); return p.length === 2 ? p[0] * 60 + p[1] : p[0] * 3600 + p[1] * 60 + p[2]; };
const cpu = root => Object.fromEntries(procTree(root).map(r => [r.pid, { s: secs(r.time), comm: r.comm }]));
const cpuDelta = (a, b) => Object.entries(b).reduce((sum, [pid, v]) => sum + v.s - (a[pid]?.s ?? 0), 0);

// The profile's self time by function, top n.
function topFunctions(profile, n = 10) {
  const byId = new Map(profile.nodes.map(x => [x.id, x]));
  const self = new Map();
  const dt = profile.timeDeltas;
  profile.samples.forEach((id, i) => self.set(id, (self.get(id) || 0) + (dt[i] || 0)));
  const agg = new Map();
  for (const [id, us] of self) {
    const cf = byId.get(id).callFrame;
    if (cf.functionName === '(idle)' || cf.functionName === '(program)') continue;
    const k = `${cf.functionName || '(anon)'} ${cf.url.split('/').pop()}:${cf.lineNumber + 1}:${cf.columnNumber + 1}`;
    agg.set(k, (agg.get(k) || 0) + us);
  }
  const total = [...agg.values()].reduce((a, b) => a + b, 0);
  return { totalMs: total / 1000, top: [...agg.entries()].sort((a, b) => b[1] - a[1]).slice(0, n).map(([k, us]) => [k, +(us / 1000).toFixed(1)]) };
}

// ------------------------------------------------------------ run
const browser = await puppeteer.launch({ executablePath: CHROME, headless: true,
  args: ['--hide-scrollbars', '--disable-background-networking', '--disable-component-update', '--disable-sync', '--no-first-run', '--disable-default-apps'] });
const chromePid = browser.process().pid;
const results = [];
for (const [name, setup] of VIEWS) {
  if (only.length && !only.includes(name)) continue;
  console.error(`-- ${name}`);
  const page = await worgPage(browser);
  await page.emulateMediaFeatures([{ name: 'prefers-reduced-motion', value: REDUCE ? 'reduce' : 'no-preference' }, { name: 'prefers-color-scheme', value: 'light' }]);
  await page.evaluateOnNewDocument(INSTRUMENT);
  try {
    await setup(page);
    await page.bringToFront();
    await sleep(SETTLE);
    // -still: every CSS animation paused, to see what the rest costs.
    if (STILL) await page.evaluate(() => document.getAnimations().forEach(a => a.pause()));
    // -pause <regex>: only the CSS animations whose name matches, to see what one costs.
    if (PAUSE) await page.evaluate(re => document.getAnimations().filter(a => new RegExp(re).test(a.animationName || '')).forEach(a => a.pause()), PAUSE);
    const cdp = await page.createCDPSession();
    await cdp.send('Performance.enable');
    await cdp.send('Profiler.enable');
    await cdp.send('Profiler.setSamplingInterval', { interval: 500 });
    let requests = []; const onReq = r => requests.push(r.url().replace(BASE, ''));
    page.on('request', onReq);
    await page.evaluate(() => window.__idle?.reset());
    const vis = await page.evaluate(() => document.visibilityState);
    const m0 = Object.fromEntries((await cdp.send('Performance.getMetrics')).metrics.map(m => [m.name, m.value]));
    const c0 = cpu(chromePid), s0 = cpu(server.pid);
    await cdp.send('Profiler.start');
    await sleep(WINDOW);
    const { profile } = await cdp.send('Profiler.stop');
    const c1 = cpu(chromePid), s1 = cpu(server.pid);
    const m1 = Object.fromEntries((await cdp.send('Performance.getMetrics')).metrics.map(m => [m.name, m.value]));
    page.off('request', onReq);
    const sites = await page.evaluate(() => window.__idle?.read() || []);
    // What animates without script: CSS animations/transitions still running
    // (by name and the element they run on) and SVG SMIL elements.
    const animations = await page.evaluate(() => {
      const tag = e => e ? `${e.tagName.toLowerCase()}${e.id ? '#' + e.id : ''}${typeof e.className === 'string' && e.className ? '.' + e.className.trim().split(/\s+/).slice(0, 2).join('.') : ''}` : '?';
      const css = new Map();
      for (const a of document.getAnimations()) {
        if (a.playState !== 'running') continue;
        const t = a.effect?.target;
        // Where it is: the nearest labelled thing round it, else the text of
        // the nearest box with some, and whether it is on screen at all.
        let where = '';
        for (let e = t; e && !where; e = e.parentElement) {
          where = e.getAttribute?.('aria-label') || e.getAttribute?.('title') || '';
          if (!where && e.innerText && e.innerText.trim().length > 2) where = '"' + e.innerText.trim().replace(/\s+/g, ' ').slice(0, 40) + '"';
        }
        const r = t?.getBoundingClientRect?.();
        const seen = r && r.width > 0 && r.bottom > 0 && r.right > 0 && r.top < innerHeight && r.left < innerWidth;
        const k = `${a.animationName || a.transitionProperty || a.constructor.name} on ${tag(t)} in ${where || '?'}${seen ? '' : ' (off screen)'}`;
        css.set(k, (css.get(k) || 0) + 1);
      }
      const smil = new Map();
      for (const e of document.querySelectorAll('animate, animateTransform, animateMotion, set')) {
        const k = `${e.tagName}[${e.getAttribute('attributeName') || e.getAttribute('type') || ''}] in ${tag(e.parentElement)}`;
        smil.set(k, (smil.get(k) || 0) + 1);
      }
      const top = m => [...m.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10);
      return { css: top(css), smil: top(smil) };
    });
    const d = k => +(m1[k] - m0[k]).toFixed(3);
    const per = WINDOW / 1000;
    const r = {
      view: name, visibility: vis, seconds: per,
      mainThreadPct: +(100 * d('TaskDuration') / per).toFixed(2),
      scriptMsPerSec: +(1000 * d('ScriptDuration') / per).toFixed(2),
      layouts: d('LayoutCount'), styleRecalcs: d('RecalcStyleCount'),
      chromeCpuPct: +(100 * cpuDelta(c0, c1) / per).toFixed(2),
      serverCpuPct: +(100 * cpuDelta(s0, s1) / per).toFixed(2),
      domNodes: m1.Nodes, jsHeapMB: +(m1.JSHeapUsedSize / 1048576).toFixed(1),
      requests: requests.length, requestPaths: [...new Set(requests)].slice(0, 10),
      firings: sites.slice(0, 12), animations,
      profile: topFunctions(profile),
    };
    results.push(r);
    console.error(JSON.stringify({ view: r.view, main: r.mainThreadPct, chrome: r.chromeCpuPct, server: r.serverCpuPct, layouts: r.layouts, req: r.requests, vis }));
    if (SHOTDIR) { fs.mkdirSync(SHOTDIR, { recursive: true }); await page.screenshot({ path: path.join(SHOTDIR, `${name}.png`) }); }
  } catch (e) {
    console.error(`  ${name} failed: ${e.message}`);
    results.push({ view: name, error: e.message });
  }
  await page.close();
}
fs.writeFileSync(OUTFILE, JSON.stringify({ when: new Date().toISOString(), commit: git('rev-parse', '--short', 'HEAD'), worg: worgStamp(), secs: WINDOW / 1000, results }, null, 2));
await browser.close();
server.kill();
fs.rmSync(work, { recursive: true, force: true });
table(results, COMPARE ? JSON.parse(fs.readFileSync(COMPARE, 'utf8')).results : null);
console.error(`wrote ${OUTFILE}`);

function git(...a) { try { return execFileSync('git', a, { cwd: REPO }).toString().trim(); } catch { return ''; } }
function worgStamp() { try { return JSON.parse(fs.readFileSync(path.join(REPO, 'worg/build.json'), 'utf8')); } catch { return null; } }

// One line per view on stdout; with a baseline, each number followed by its change.
function table(rows, base) {
  const cols = [['mainThreadPct', 'main%'], ['scriptMsPerSec', 'js ms/s'], ['chromeCpuPct', 'chrome%'], ['serverCpuPct', 'server%'],
    ['layouts', 'layouts'], ['styleRecalcs', 'styles'], ['requests', 'reqs'], ['jsHeapMB', 'heapMB']];
  const old = new Map((base || []).map(r => [r.view, r]));
  const cell = (r, k) => {
    if (r.error) return 'error';
    const v = r[k], o = old.get(r.view)?.[k];
    if (o === undefined) return String(v);
    const dv = +(v - o).toFixed(2);
    return `${v} (${dv >= 0 ? '+' : ''}${dv})`;
  };
  const lines = [['view', ...cols.map(c => c[1])], ...rows.map(r => [r.view, ...cols.map(([k]) => cell(r, k))])];
  const w = lines[0].map((_, i) => Math.max(...lines.map(l => l[i].length)));
  for (const l of lines) console.log(l.map((c, i) => c.padEnd(w[i])).join('  '));
}
