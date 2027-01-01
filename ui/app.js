'use strict';
const $ = (s, r = document) => r.querySelector(s);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
// Pictures are kept by the browser for a day. A game whose art was just chosen gets a new
// address, so the old picture is not shown from that store.
const artRev = (() => { try { return JSON.parse(localStorage.getItem('artRev')) || {}; } catch (e) { return {}; } })();
const rv = id => artRev[id] ? '&r=' + artRev[id] : '';
const bumpArt = id => { artRev[id] = Date.now().toString(36); try { localStorage.setItem('artRev', JSON.stringify(artRev)); } catch (e) { } };
const api = (path, params, method = 'GET') => fetch('api/' + path + (params ? '?' + new URLSearchParams(params) : ''), { method }).then(r => r.json());
const post = (path, params) => api(path, params, 'POST');
const nf = new Intl.NumberFormat();
const dtf = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
const clockFmt = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' });

const S = {
  boot: null, sysName: {}, view: 'all', sys: '', q: '', allVersions: false,
  rows: [], sel: 0, cols: 4, kind: 'games', zone: 'grid', sideSel: 0,
  tiles: new Map(), tileW: 0, tileH: 0, rowH: 0, letters: [],
  stack: [], session: null, selMemo: {},
};
const scroller = $('#gridScroll'), grid = $('#grid'), bar = $('#bar'), side = $('.side');
const sideBtns = [...side.querySelectorAll('button')];

/* ---------- toast / status ---------- */
let toastT;
function toast(msg, err) {
  const t = $('#toast'); t.textContent = msg; t.className = 'toast show' + (err ? ' err' : '');
  clearTimeout(toastT); toastT = setTimeout(() => t.className = 'toast', err ? 7000 : 2600);
}
function setStatus() {
  const b = S.boot || {};
  $('#status').textContent = S.coreMsg || b.setupMsg || b.scanMsg || '';
}
setInterval(() => $('#clock').textContent = clockFmt.format(new Date()), 10000);
$('#clock').textContent = clockFmt.format(new Date());

/* ---------- data ---------- */
async function loadBoot() {
  S.boot = await api('boot');
  S.sysName = Object.fromEntries(S.boot.systems.map(s => [s.id, s.name]));
  S.allVersions = S.boot.state.allVersions;
  document.body.classList.toggle('trackball', !!S.boot.state.trackball);
  document.body.classList.toggle('fill', !!S.boot.state.tileFill);
  setStatus();
}
const viewKey = () => S.view + '|' + S.sys + '|' + S.q + '|' + (S.col || '') + '|' + matched();
const tileViews = { cols: 'collections', ctl: 'controllers' }; // views that open on tiles, each a list of games
const onTiles = () => S.view in tileViews && !S.col;
// Match My Controller (Settings > Controller): All Games keeps to what the plugged-in controller is for.
const canMatch = () => { const m = S.boot?.match; return !!(m && m.on && m.attached.length && S.view === 'all' && !S.sys && !S.q && !S.col); };
const matched = () => canMatch() && !S.matchOff ? S.boot.match.attached.join(',') : '';
async function loadView(keepSel) {
  S.selMemo[S.lastKey] = S.sel;
  const key = viewKey(); S.lastKey = key;
  $('#settings').hidden = true; scroller.hidden = false; bar.hidden = false;
  clearTimeout(prevT); $('#settings .set-pane')?.replaceChildren(); S.secShown = -1; // stops any preview that is playing
  let title = 'All Games';
  if (S.view === 'systems') {
    S.kind = 'systems'; title = 'Systems';
    const h = await api('health'); S.health = h;
    const bad = Object.fromEntries(h.systems.map(s => [s.id, !s.ok]));
    const copying = Object.fromEntries(h.systems.map(s => [s.id, s.copying]));
    S.rows = S.boot.systems.map(s => ({ id: s.id, name: s.name, games: s.games, files: s.files, warn: bad[s.id], copying: copying[s.id], kind: s.kind, img: s.img }));
    const byName = (a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
    S.rows.sort(S.boot.state.sysSort === 'games' ? (a, b) => b.games - a.games || byName(a, b) : byName);
  } else if (onTiles()) { // drawn with the same tiles as Systems
    const ctl = S.view === 'ctl';
    S.kind = 'systems'; title = ctl ? 'Controllers' : 'Collections';
    const list = (await api(tileViews[S.view])).list;
    S.rows = list.map(c => ({ id: ctl ? 'ctl:' + c.id : c.id, name: c.name, games: c.count, kind: ctl ? 'ctl-' + c.id : 'col-' + c.kind, col: true, attached: c.attached }));
  } else {
    S.kind = 'games';
    const p = { all: S.allVersions ? 1 : 0 };
    if (S.col?.startsWith('ctl:')) p.ctl = S.col.slice(4); else if (S.col) p.col = S.col;
    if (matched()) p.ctl = matched();
    if (S.sys) p.sys = S.sys;
    if (S.view === 'fav' || S.view === 'recent') p.view = S.view;
    if (S.q) p.q = S.q;
    S.rows = (await api('games', p)).rows;
    title = S.view === 'fav' ? 'Favorites' : S.view === 'recent' ? 'Recently Played' : S.q ? `Search: “${S.q}”` : S.col ? S.colName || 'Collection' : S.sys ? S.sysName[S.sys] || S.sys : matched() ? S.boot.match.name + ' Games' : 'All Games';
    if (S.q && S.sys) title += ' in ' + (S.sysName[S.sys] || S.sys);
  }
  if (key !== viewKey()) return; // a newer request won
  $('#viewTitle').textContent = title;
  $('#viewCount').textContent = onTiles() ? '' : S.kind === 'systems' ? `${S.rows.length} systems` : `${nf.format(S.rows.length)} ${S.rows.length === 1 ? 'game' : 'games'}`;
  S.sel = Math.min(keepSel ? S.sel : (S.selMemo[key] || 0), Math.max(0, S.rows.length - 1));
  buildBar(); layout(true); showEmpty();
  sideBtns.forEach(b => b.classList.toggle('current', b.dataset.view === (S.sys && S.view === 'all' ? 'systems' : S.q ? 'search' : S.view)));
  if (!S.rows.length && S.zone === 'grid') S.zone = 'side';
  applyFocus(); hints();
}
function showEmpty() {
  const e = $('#empty'); e.hidden = S.rows.length > 0; scroller.hidden = !e.hidden;
  if (e.hidden) return;
  e.replaceChildren();
  const b = S.boot;
  if (S.q) { e.append(el('strong', '', 'No games match that search'), el('span', '', 'Press B and try fewer letters.')); }
  else if (S.view === 'fav') { e.append(el('strong', '', 'No favorites yet'), el('span', '', 'Press Y on any game to add it here.')); }
  else if (S.view === 'recent') { e.append(el('strong', '', 'Nothing played yet'), el('span', '', 'Games you play show up here.')); }
  else if (b.scanning) { e.append(el('strong', '', 'Building the library…'), el('span', '', b.scanMsg || '')); }
  else { e.append(el('strong', '', 'No games found'), el('span', '', b.romRoots.length ? 'Looked in ' + b.romRoots.join(', ') + '. Pick a different ROM Folder in Settings, or add system folders there and rescan.' : 'Open Settings and choose your ROM Folder.')); }
}

/* ---------- bar: version chip + letters ---------- */
function initialOf(t) { const c = (t || '').trim().charAt(0).toUpperCase(); return c >= 'A' && c <= 'Z' ? c : '#'; }
function buildBar() {
  bar.replaceChildren();
  if (onTiles()) { bar.hidden = true; S.letters = []; return; }
  if (S.kind === 'systems') {
    bar.hidden = false; S.letters = [];
    const cur = S.boot.state.sysSort === 'games' ? 'games' : 'name';
    bar.append(el('span', 'bar-label', 'Sort'));
    for (const [k, label] of [['name', 'A to Z'], ['games', 'Most Games']]) {
      const c = el('button', 'chip', label); c.setAttribute('aria-pressed', k === cur); c.setAttribute('aria-label', 'Sort systems: ' + label); c.dataset.act = 'sysSort'; c.dataset.k = k; bar.append(c);
    }
    return;
  }
  if (S.kind !== 'games') { bar.hidden = true; return; }
  bar.hidden = false;
  if (S.view === 'all') {
    const c = el('button', 'chip', S.allVersions ? 'Showing every version' : 'Best version of each game');
    c.setAttribute('aria-pressed', S.allVersions); c.dataset.act = 'versions'; bar.append(c);
  }
  if (canMatch()) { const c = el('button', 'chip', S.boot.match.name + ' games only'); c.setAttribute('aria-pressed', !!matched()); c.dataset.act = 'match'; bar.append(c); }
  if (S.q) { const c = el('button', 'chip', 'Clear search'); c.dataset.act = 'clear'; bar.append(c); }
  if (S.sys && S.view === 'all') { const c = el('button', 'chip', 'Search this system'); c.dataset.act = 'search'; bar.append(c); }
  S.letters = [];
  if (S.view !== 'recent' && S.rows.length > 40) {
    const first = {};
    S.rows.forEach((r, i) => { const L = initialOf(r[1]); if (!(L in first)) first[L] = i; });
    const wrap = el('div', 'letters');
    for (const L of '#ABCDEFGHIJKLMNOPQRSTUVWXYZ') {
      const b = el('button', 'letter', L); b.dataset.act = 'letter'; b.dataset.i = first[L] ?? -1;
      b.setAttribute('aria-label', 'Jump to ' + (L === '#' ? 'numbers' : L));
      if (!(L in first)) b.disabled = true; else S.letters.push({ L, i: first[L], b });
      wrap.append(b);
    }
    bar.append(wrap);
  }
}
function markLetter() {
  let cur = null;
  for (const l of S.letters) { if (l.i <= S.sel) cur = l; }
  for (const l of S.letters) l.b.classList.toggle('here', l === cur);
}

/* ---------- virtualized grid ---------- */
function layout(reset) {
  const W = scroller.clientWidth - parseFloat(getComputedStyle(scroller).paddingLeft) * 2;
  const gap = W * 0.018;
  S.cols = S.kind === 'systems' ? 5 : 4;
  S.tileW = (W - gap * (S.cols - 1)) / S.cols;
  S.tileH = S.tileW * (S.kind === 'systems' ? 0.68 : S.boot?.state.tileFill ? 0.47 : 0.66); // 0.47: the shape of Polycade and Steam header art (460x215)
  S.gap = gap; S.rowH = S.tileH + gap;
  grid.style.height = Math.ceil(S.rows.length / S.cols) * S.rowH + 'px';
  if (reset) { for (const t of S.tiles.values()) dropTile(t); S.tiles.clear(); }
  ensureVisible(true); renderTiles();
  requestAnimationFrame(() => { ensureVisible(true); renderTiles(); });
}
const tilePx = () => Math.ceil(S.tileW * 1.07 * devicePixelRatio); // the width tile pictures are asked for; 1.07: the tile in focus is drawn larger
// A tile that scrolls away stops waiting for its picture, so the server can stop fetching it.
function dropTile(t) { stopMotion(t); const im = t.querySelector('img'); if (im && !im.complete) { im.onerror = im.onload = null; im.removeAttribute('src'); } t.remove(); }
// nearView runs fn the first time the element comes within a screen of being seen.
const nearIO = 'IntersectionObserver' in window ? new IntersectionObserver(es => { for (const e of es) if (e.isIntersecting) { nearIO.unobserve(e.target); const f = e.target._near; e.target._near = null; if (f) f(); } }, { rootMargin: '100% 0px' }) : null;
function nearView(node, fn) { if (!nearIO) return fn(); node._near = fn; nearIO.observe(node); }
function makeTile(i) {
  const r = S.rows[i]; const b = el('button', 'tile'); b.dataset.i = i; b.tabIndex = -1;
  if (S.kind === 'systems') {
    b.classList.add('sys'); if (r.warn) b.classList.add('warn');
    const art = el('span', 'art'), glyph = () => { art.innerHTML = GLYPH[r.kind] || GLYPH.console; let n = 0; for (const ch of String(r.id)) n = (n * 31 + ch.charCodeAt(0)) % 360; art.classList.add('gen'); art.style.setProperty('--h', n); };
    if (r.img) {
      const img = new Image(); img.alt = ''; img.decoding = 'async'; img.width = 300; img.height = 300; img.src = 'sysimg?id=' + encodeURIComponent(r.id); img.onerror = glyph; art.append(img);
    } else glyph();
    const cap = el('span', 'cap');
    cap.append(el('span', 't', r.name), el('span', 's', r.id === 'random' ? 'any game' : r.attached ? nf.format(r.games) + (r.games === 1 ? ' game' : ' games') + ' · plugged in' : r.copying ? 'Copying emulator…' : r.warn ? 'Needs setup' : nf.format(r.games) + (r.games === 1 ? ' game' : ' games')));
    b.append(art, cap);
  } else {
    if (r[5]) { const done = el('span', 'tbadge', 'Beaten'); b.append(done); }
    const art = el('span', 'art');
    if (r[4]) {
      const img = new Image(); img.alt = ''; img.loading = 'lazy'; img.decoding = 'async'; img.width = 320; img.height = 240;
      img.src = 'img?id=' + r[0] + '&w=' + tilePx() + rv(r[0]);
      img.onerror = () => { b.classList.add('noimg'); art.replaceChildren(el('span', 'noart', r[1])); };
      img.onload = () => b.classList.toggle('tall', img.naturalWidth < img.naturalHeight * 1.2); // upright box art is never trimmed to fill a tile
      art.append(img);
    } else { b.classList.add('noimg'); art.append(el('span', 'noart', r[1])); }
    const cap = el('span', 'cap');
    cap.append(el('span', 't', r[1] + (S.allVersions && r[2] ? ' ' + r[2] : '')));
    if (!S.sys) cap.append(el('span', 's', S.sysName[r[3]] || r[3]));
    b.append(art, cap);
  }
  const col = i % S.cols, row = Math.floor(i / S.cols);
  b.style.cssText = `left:${col * (S.tileW + S.gap)}px;top:${row * S.rowH}px;width:${S.tileW}px;height:${S.tileH}px;transform-origin:${col === 0 ? '15%' : col === S.cols - 1 ? '85%' : '50%'} 50%`;
  return b;
}
function renderTiles() {
  if (!S.rows.length) return;
  const top = scroller.scrollTop, h = scroller.clientHeight;
  const first = Math.max(0, (Math.floor(top / S.rowH) - 2) * S.cols);
  const last = Math.min(S.rows.length - 1, (Math.ceil((top + h) / S.rowH) + 2) * S.cols - 1);
  for (const [i, t] of S.tiles) if (i < first || i > last) { dropTile(t); S.tiles.delete(i); }
  for (let i = first; i <= last; i++) if (!S.tiles.has(i)) { const t = makeTile(i); S.tiles.set(i, t); grid.append(t); }
  for (const [i, t] of S.tiles) t.classList.toggle('sel', i === S.sel && S.zone === 'grid');
  markLetter(); moveTiles();
}
/* Moving tiles (Settings > Games > Moving Tiles). A tile starts once the list has been still for
   a moment, so holding the stick costs nothing, and stops as soon as it should no longer move.
   r[6]: 1 an animated picture, 2 a video made for the tile, 3 the game's preview clip. Preview
   clips are long and large, so only the highlighted tile plays one. */
let motionT = 0;
const calm = matchMedia('(prefers-reduced-motion: reduce)');
function moveTiles() {
  clearTimeout(motionT);
  const mode = S.boot?.state.tileMotion, wanted = new Set();
  if (mode && S.kind === 'games' && !S.stack.length && !S.session && !saver && !document.hidden && !scroller.hidden && !calm.matches) {
    const top = scroller.scrollTop, h = scroller.clientHeight;
    for (const [i, t] of S.tiles) {
      const kind = S.rows[i]?.[6], sel = i === S.sel && S.zone === 'grid', y = Math.floor(i / S.cols) * S.rowH;
      if (kind && (sel || mode === 'all' && kind !== 3 && y + S.tileH > top && y < top + h)) wanted.add(t);
    }
  }
  for (const t of S.tiles.values()) if (t._mv && !wanted.has(t)) stopMotion(t);
  if (wanted.size) motionT = setTimeout(() => { for (const t of wanted) if (!t._mv && t.isConnected) startMotion(t, S.rows[t.dataset.i]); }, 450);
}
function startMotion(t, r) {
  const art = t.querySelector('.art'), clip = r[6] === 3, m = r[6] === 1 ? new Image() : el('video');
  const src = 'img?id=' + r[0] + (clip ? '&k=video' : '&k=tile'), show = () => { m.classList.add('on'); art.classList.toggle('clip', clip); };
  m.className = 'mv'; m.onerror = () => { if (m.isConnected) m.remove(); }; t._mv = m;
  if (r[6] === 1) { m.alt = ''; m.onload = show; m.src = src; }
  else { m.muted = true; m.loop = true; m.autoplay = true; m.playsInline = true; m.setAttribute('aria-hidden', 'true'); m.onplaying = show; }
  if (clip) m.src = src;
  // The page has only a few connections to the server and a playing video can hold on to one, so
  // the short videos, many of which can be on screen, are fetched whole.
  else if (r[6] === 2) fetch(src).then(x => x.ok ? x.blob() : Promise.reject()).then(b => { if (t._mv === m) m.src = m._url = URL.createObjectURL(b); }).catch(() => m.remove());
  art.append(m);
}
function stopMotion(t) {
  const m = t._mv; if (!m) return;
  t._mv = null; m.onerror = m.onload = m.onplaying = null; m.remove(); t.querySelector('.art').classList.remove('clip');
  if (m.pause) { m.pause(); m.removeAttribute('src'); m.load(); } else m.removeAttribute('src'); // lets go of the decoder
  if (m._url) URL.revokeObjectURL(m._url);
}
document.addEventListener('visibilitychange', () => moveTiles());
function ensureVisible(instant) {
  const row = Math.floor(S.sel / S.cols), top = row * S.rowH, h = scroller.clientHeight, pad = S.rowH * 0.25;
  let st = scroller.scrollTop;
  if (top - pad < st) st = top - pad; else if (top + S.rowH + pad > st + h) st = top + S.rowH + pad - h;
  wheelTo = null; // the stick takes over from a wheel glide
  if (instant) st = row === 0 ? 0 : Math.max(0, top - Math.floor((h / S.rowH - 1) / 2) * S.rowH - pad);
  scroller.scrollTop = Math.max(0, st);
}
let scrollRAF = 0;
// The mouse wheel moves the list a whole row for each notch, and the list glides there. It
// used to scroll freely and then settle on the nearest row once the wheel had been still for
// a moment, which pulled the list back whenever a notch was less than half a row.
let wheelTo = null, wheelSum = 0, wheelRAF = 0;
function wheelGlide() {
  wheelRAF = 0; if (wheelTo == null) return;
  const before = scroller.scrollTop, d = wheelTo - before;
  if (Math.abs(d) < 1) { wheelTo = null; return; }
  scroller.scrollTop = before + Math.sign(d) * Math.max(1, Math.round(Math.abs(d) * 0.28)); // eases in to the row, in whole pixels: the browser keeps the list on whole ones, and a part of one left it a pixel or two short
  if (scroller.scrollTop === before) { wheelTo = null; return; } // the end of the list
  wheelRAF = requestAnimationFrame(wheelGlide);
}
scroller.addEventListener('wheel', e => {
  if (!S.rowH || e.ctrlKey) return;
  e.preventDefault();
  if (wheelSum * e.deltaY < 0) wheelSum = 0; // turned round
  wheelSum += e.deltaMode === 1 ? e.deltaY * 33 : e.deltaMode === 2 ? e.deltaY * 100 : e.deltaY; // lines and pages as pixels: a notch is about 100
  const rows = Math.trunc(wheelSum / 50); if (!rows) return; // a touchpad's small steps add up to a row
  wheelSum = 0;
  const max = scroller.scrollHeight - scroller.clientHeight, from = wheelTo != null ? wheelTo : scroller.scrollTop;
  const at = rows > 0 ? Math.floor(from / S.rowH + 0.01) : Math.ceil(from / S.rowH - 0.01); // from between rows, the first notch finishes the row
  wheelTo = Math.round(Math.max(0, Math.min(max, (at + Math.sign(rows) * Math.max(1, Math.round(Math.abs(rows) / 2))) * S.rowH)));
  if (matchMedia('(prefers-reduced-motion: reduce)').matches) { scroller.scrollTop = wheelTo; wheelTo = null; return; }
  if (!wheelRAF) wheelRAF = requestAnimationFrame(wheelGlide);
}, { passive: false });
scroller.addEventListener('scroll', () => { if (!scrollRAF) scrollRAF = requestAnimationFrame(() => { scrollRAF = 0; renderTiles(); }); }, { passive: true });
window.addEventListener('resize', () => layout(true));

/* ---------- focus ---------- */
function applyFocus() {
  if (S.stack.length) return;
  sideBtns.forEach((b, i) => b.classList.toggle('sel', S.zone === 'side' && i === S.sideSel));
  document.querySelectorAll('#bar .sel, #settings .sel').forEach(e => e.classList.remove('sel'));
  const mark = (b, block = 'nearest') => { if (b) { b.classList.add('sel'); b.focus({ preventScroll: true }); b.scrollIntoView({ block }); } };
  if (S.zone === 'side') sideBtns[S.sideSel].focus({ preventScroll: true });
  else if (S.zone === 'grid') { ensureVisible(); renderTiles(); const t = S.tiles.get(S.sel); if (t) t.focus({ preventScroll: true }); }
  else if (S.zone === 'bar') { const items = barItems(); mark(items[S.barSel] || items[0]); }
  else if (S.zone === 'settings') { const items = setItems(), t = S.setCol ? items[S.setSel] || items[0] : items[S.setSec]; mark(t, S.setCol ? 'center' : 'nearest'); if (S.setCol && S.onSetFocus) S.onSetFocus(t); }
  if (S.zone !== 'grid') renderTiles(); // the grid drew its tiles above
}
const barItems = () => [...bar.querySelectorAll('button:not([disabled])')];
const setItems = () => S.setCol ? paneItems() : [...document.querySelectorAll('#settings .set-tab')];

/* ---------- navigation on the browse screen ---------- */
function move(dx, dy) {
  if (S.zone === 'side') {
    if (dy) { S.sideSel = Math.max(0, Math.min(sideBtns.length - 1, S.sideSel + dy)); }
    else if (dx > 0) { S.zone = S.view === 'settings' ? 'settings' : S.rows.length ? 'grid' : barItems().length ? 'bar' : 'side'; }
  } else if (S.zone === 'grid') {
    const n = S.rows.length; if (!n) { S.zone = 'side'; return applyFocus(); }
    if (dx) {
      const col = S.sel % S.cols;
      if (dx < 0 && col === 0) S.zone = 'side';
      else if (dx > 0 && (col === S.cols - 1 || S.sel === n - 1)) { /* edge */ }
      else S.sel += dx;
    } else {
      const next = S.sel + dy * S.cols;
      if (next < 0) { if (barItems().length) { S.zone = 'bar'; S.barSel = Math.min(S.barSel || 0, barItems().length - 1); } }
      else if (next < n) S.sel = next;
      else if (Math.floor(S.sel / S.cols) < Math.floor((n - 1) / S.cols)) S.sel = n - 1;
    }
  } else if (S.zone === 'bar') {
    const items = barItems();
    if (dy > 0) S.zone = S.rows.length ? 'grid' : 'bar';
    else if (dx) { const ni = (S.barSel || 0) + dx; if (ni < 0) S.zone = 'side'; else S.barSel = Math.min(items.length - 1, ni); }
  } else if (S.zone === 'settings') {
    if (!S.setCol) { // the list of sections
      if (dy) { const n = Math.max(0, Math.min(SECTIONS.length - 1, S.setSec + dy)); if (n !== S.setSec) { S.setSec = n; S.setSel = 0; return renderSection(); } }
      else if (dx < 0) S.zone = 'side';
      else if (paneItems().length) { S.setCol = 1; S.setSel = 0; }
    } else {
      const items = paneItems(), cur = items[S.setSel];
      if (document.querySelector('#settings .set-pane').dataset.sec === 'savers') { // a grid: go to the nearest thing in that direction
        const c = x => { const q = x.getBoundingClientRect(); return [q.left + q.width / 2, q.top + q.height / 2]; };
        if (!cur) { S.setSel = 0; return applyFocus(); }
        const [cx, cy] = c(cur); let best = -1, bs = 1e9;
        items.forEach((x, i) => { if (x === cur) return; const [x2, y2] = c(x), a = dx ? (x2 - cx) * dx : (y2 - cy) * dy, o = Math.abs(dx ? y2 - cy : x2 - cx); if (a < 8) return; if (dx && o > cur.getBoundingClientRect().height * .6) return; const sc = a + o * (dx ? 3 : .6); if (sc < bs) { bs = sc; best = i; } });
        if (best >= 0) S.setSel = best; else if (dx < 0) S.setCol = 0;
        return applyFocus();
      }
      if (dy) S.setSel = Math.max(0, Math.min(items.length - 1, (S.setSel || 0) + dy));
      else { // buttons sit in two columns: step across to the nearest one on the other side
        const inRight = cur && cur.closest('.set-col') !== document.querySelector('#settings .set-pane .set-col');
        const other = items.filter(x => (x.closest('.set-col') !== document.querySelector('#settings .set-pane .set-col')) !== inRight);
        if (dx < 0 && !inRight) S.setCol = 0;
        else if (other.length && ((dx > 0 && !inRight) || (dx < 0 && inRight))) { const y = cur.getBoundingClientRect().top; other.sort((p, q) => Math.abs(p.getBoundingClientRect().top - y) - Math.abs(q.getBoundingClientRect().top - y)); S.setSel = items.indexOf(other[0]); }
      }
    }
  }
  applyFocus();
}
function jumpLetter(dir) {
  if (S.zone !== 'grid' || !S.letters.length) return page(dir);
  let k = -1; S.letters.forEach((l, i) => { if (l.i <= S.sel) k = i; });
  const t = S.letters[Math.max(0, Math.min(S.letters.length - 1, k + dir))];
  if (t) { S.sel = t.i; ensureVisible(true); applyFocus(); }
}
function gotoLetter(L) { // Shift and a letter on a keyboard: its first game, or the next letter's when it has none
  if (S.kind !== 'games' || S.view === 'settings') return;
  let to = '', at = -1; // one pass and nothing kept: a list can be 60,000 games. '#' sorts before A
  for (let i = 0; i < S.rows.length; i++) { const c = initialOf(S.rows[i][1]); if (c >= L && (at < 0 || c < to)) { to = c; at = i; if (c === L) break; } }
  if (at >= 0) { S.sel = at; S.zone = 'grid'; ensureVisible(true); applyFocus(); }
}
function page(dir) {
  if (S.zone !== 'grid') return;
  const rows = Math.max(1, Math.floor(scroller.clientHeight / S.rowH));
  S.sel = Math.max(0, Math.min(S.rows.length - 1, S.sel + dir * rows * S.cols)); applyFocus();
}
function goView(v) {
  if (v === 'search') return openSearch();
  if (v === 'settings') return enterSettings();
  S.view = v; S.sys = ''; S.q = ''; S.col = '';
  S.zone = 'grid'; loadView();
}
function activate() {
  if (S.zone === 'side') return goView(sideBtns[S.sideSel].dataset.view);
  if (S.zone === 'bar') return barAct(barItems()[S.barSel || 0]);
  if (S.zone === 'settings') return (S.setCol ? paneItems()[S.setSel || 0] : setItems()[S.setSec])?.click();
  if (S.zone !== 'grid' || !S.rows.length) return;
  const r = S.rows[S.sel];
  if (r.col) {
    if (r.id === 'random') return api('random').then(x => x.ok ? openDetail(x.id) : toast(x.error, true));
    S.col = r.id; S.colName = r.name; S.q = ''; return loadView();
  }
  if (S.kind === 'systems') { S.view = 'all'; S.sys = r.id; S.q = ''; loadView(); }
  else openDetail(r[0]);
}
function barAct(b) {
  if (!b) return;
  const a = b.dataset.act;
  if (a === 'versions') { S.allVersions = !S.allVersions; post('pref', { allVersions: S.allVersions ? 1 : 0 }); loadView(); }
  else if (a === 'sysSort') {
    const k = b.dataset.k, id = S.rows[S.sel] && S.rows[S.sel].id; if (S.boot.state.sysSort === k) return;
    S.boot.state.sysSort = k; post('pref', { sysSort: k });
    loadView().then(() => { S.sel = 0; scroller.scrollTop = 0; S.zone = 'bar'; S.barSel = k === 'games' ? 1 : 0; renderTiles(); applyFocus(); }); // a new order starts from its top
  }
  else if (a === 'match') { S.matchOff = !S.matchOff; loadView().then(() => { S.sel = 0; scroller.scrollTop = 0; S.zone = 'bar'; S.barSel = barItems().findIndex(x => x.dataset.act === 'match'); renderTiles(); applyFocus(); }); }
  else if (a === 'clear') { S.q = ''; S.zone = 'grid'; loadView(); }
  else if (a === 'search') openSearch();
  else if (a === 'letter') { S.sel = +b.dataset.i; S.zone = 'grid'; ensureVisible(true); applyFocus(); }
}
function back() {
  if (S.zone === 'settings' && S.setCol) { S.setCol = 0; return applyFocus(); }
  if (S.zone === 'bar') { S.zone = 'grid'; return applyFocus(); }
  if (S.q) { S.q = ''; return loadView(); }
  if (S.col) { const id = S.col; S.col = ''; return loadView().then(() => { const i = S.rows.findIndex(r => r.id === id); if (i >= 0) { S.sel = i; applyFocus(); } }); }
  if (S.sys) { const id = S.sys; S.sys = ''; S.view = 'systems'; return loadView().then(() => { const i = S.rows.findIndex(r => r.id === id); if (i >= 0) { S.sel = i; applyFocus(); } }); }
  if (S.zone !== 'side') { S.zone = 'side'; S.sideSel = Math.max(0, sideBtns.findIndex(b => b.dataset.view === S.view)); return applyFocus(); }
  if (S.view !== 'all') return goView('all');
}
async function toggleFav() {
  if (S.zone !== 'grid' || S.kind !== 'games' || !S.rows.length) return;
  const r = S.rows[S.sel]; const g = await api('game', { id: r[0] });
  await post('fav', { id: r[0], on: g.fav ? 0 : 1 });
  toast(g.fav ? 'Removed from Favorites' : 'Added to Favorites');
  if (S.view === 'fav') loadView(true);
}

/* ---------- overlays: a stack of focus-trapping screens ---------- */
function pushOverlay(node, opts = {}) {
  const o = { node, cols: opts.cols || 1, onBack: opts.onBack, onKey: opts.onKey, lock: opts.lock, name: opts.name, start: opts.start };
  $('#overlays').append(node); S.stack.push(o);
  document.querySelector('main').inert = true; side.inert = true;
  select(o, opts.focus ? node.querySelector(opts.focus) : ovItems(o)[0]);
  moveTiles(); hints(); return o;
}
function popOverlay(o) {
  const i = o ? S.stack.indexOf(o) : S.stack.length - 1; if (i < 0) return;
  const gone = S.stack.splice(i, 1)[0]; gone.node.remove(); gone.onClose?.(); if (gone.name === 'detail' && !S.session) setMarquee('');
  if (S.stack.length) { const t = S.stack[S.stack.length - 1]; select(t, t.cur && t.cur.isConnected ? t.cur : ovItems(t)[0]); }
  else { document.querySelector('main').inert = false; side.inert = false; applyFocus(); }
  moveTiles(); hints();
}
const ovItems = o => [...o.node.querySelectorAll('button:not([disabled])')];
// Selection is tracked here and drawn with a class: the window can lack keyboard focus when
// only the control panel is in use, and :focus styles do not render then.
function select(o, b) {
  if (!b) return;
  if (o.cur) o.cur.classList.remove('sel');
  o.cur = b; o.last = b; b.classList.add('sel'); b.focus({ preventScroll: true }); b.scrollIntoView({ block: 'nearest' });
}
function ovMove(o, dx, dy) {
  const items = ovItems(o); if (!items.length) return;
  let i = items.indexOf(o.cur); if (i < 0) { select(o, items[0]); return; }
  let n = i;
  if (o.cols > 1) {
    const keys = items.filter(b => b.classList.contains('key') || b.classList.contains('geo'));
    if (keys.includes(items[i])) {
      // keyboard grid: honour wide keys by moving along rows using geometry
      const r = items[i].getBoundingClientRect(); const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
      let best = null, bd = 1e9;
      for (const k of keys) {
        if (k === items[i]) continue; const q = k.getBoundingClientRect(); const x = q.left + q.width / 2, y = q.top + q.height / 2;
        const ddx = x - cx, ddy = y - cy;
        if (dx && (Math.sign(ddx) !== dx || Math.abs(ddy) > r.height / 2)) continue;
        if (dy && (Math.sign(ddy) !== dy || Math.abs(ddy) < r.height / 2)) continue;
        const d = dx ? Math.abs(ddx) : Math.abs(ddy) * 3 + Math.abs(ddx);
        if (d < bd) { bd = d; best = k; }
      }
      if (best) select(o, best); return;
    }
  }
  const step = dy || (o.cols > 1 ? dx : 0); if (!step) return;
  n = Math.max(0, Math.min(items.length - 1, i + step));
  select(o, items[n]);
}

/* ---------- game detail ---------- */
const playersText = p => p ? (p === '1' ? '1 player' : p + ' players') : '';
async function openDetail(id) {
  setMarquee(id);
  const d = await api('game', { id }); const g = d.game;
  const node = el('div', 'ov detail'); node.setAttribute('role', 'dialog'); node.setAttribute('aria-label', g.title);
  if (d.hasImage) { const bg = el('div', 'bgimg'); bg.style.backgroundImage = `url("img?id=${id}&w=${tilePx()}${rv(id)}")`; /* blurred and faint: the small copy the tile already uses, not a 2000 pixel original */ node.append(bg); }
  const left = el('div', 'd-left'), right = el('div', 'd-right');
  const title = el('div', 'd-title');
  if (d.hasMarquee) { const m = new Image(); m.src = `img?id=${id}&k=marquee${rv(id)}`; m.alt = g.title; m.width = 400; m.height = 136; m.onerror = () => title.replaceChildren(el('h2', '', g.title)); title.append(m); }
  else title.append(el('h2', '', g.title));
  left.append(title, el('p', 'd-tags', [d.sysName, g.tags].filter(Boolean).join(' · ')));
  if (d.problem) left.append(el('p', 'problem', d.problem + (d.copying ? '.' : d.needs && d.needs.length ? '. Choose What It Needs.' : '. See Settings for what this system needs.')));
  const btns = el('div', 'btns');
  const add = (label, small, fn, cls) => { const b = el('button', 'btn' + (cls ? ' ' + cls : '')); b.append(el('span', 'lbl', label)); if (small) b.append(el('small', '', small)); b.onclick = fn; btns.append(b); return b; };
  const auto = d.states.find(s => s.slot === 'auto'); const slots = d.states.filter(s => s.slot !== 'auto');
  const play = mode => launch(id, g.title, mode);
  if (auto) { add('Resume', 'left off ' + dtf.format(auto.time * 1000), () => play('resume'), 'primary'); add('Start Over', '', () => play('fresh')); }
  else add('Play', '', () => play('fresh'), 'primary');
  if (slots.length) add('Load a Save State', slots.length + ' saved', () => openSlots(id, g.title, slots, s => play('slot' + s)));
  const favB = add(d.fav ? 'Remove from Favorites' : 'Add to Favorites', '', async () => { d.fav = !d.fav; await post('fav', { id, on: d.fav ? 1 : 0 }); favB.firstChild.textContent = d.fav ? 'Remove from Favorites' : 'Add to Favorites'; });
  if (d.versions && d.versions.length) add('Other Versions', String(d.versions.length), () => openVersions(g.title, d.versions));
  if (d.canArt) add('Choose Art', '', async () => { if (await openArt(id, g.title)) { popOverlay(o); openDetail(id); if (S.kind === 'games') loadView(true); } });
  const guide = async () => { if (await openGuide(id, g.title, d.guideSaved)) { popOverlay(o); openDetail(id); } };
  if (d.manual) add('Read Guidebook', '', () => openManual(id, g.title, d.manual, d.canGuide ? guide : null));
  else if (d.canGuide) add('Guidebook', 'find one online', guide);
  if (d.needs && d.needs.length) add('What It Needs', d.needs[0].file, async () => { if (await showNeeds(d.needsName, d.needsSys, d.needs, async () => (await api('game', { id })).needs || [])) { popOverlay(o); openDetail(id); } });
  add('More', '', () => openMore(id, d, () => { popOverlay(o); openDetail(id); }, () => { popOverlay(o); loadView(true); }));
  add('Go Back', '', () => popOverlay(o));
  if (d.problem) btns.firstChild.disabled = true;
  left.append(btns);
  const media = el('div', 'media');
  const still = () => { if (!d.hasImage) return media.replaceChildren(el('span', 'noart', g.title)); const im = new Image(); im.src = 'img?id=' + id + rv(id); im.alt = ''; im.width = 640; im.height = 480; im.onerror = () => media.replaceChildren(el('span', 'noart', g.title)); media.replaceChildren(im); };
  if (d.hasVideo && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
    const v = el('video'); v.src = `img?id=${id}&k=video`; v.muted = true; v.loop = true; v.autoplay = true; v.playsInline = true; v.setAttribute('aria-hidden', 'true');
    if (d.hasImage) v.poster = 'img?id=' + id; v.onerror = still; media.append(v);
  } else still();
  const facts = el('dl', 'facts');
  const fact = (k, v) => { if (!v) return; const w = el('div'); w.append(el('dt', '', k), el('dd', '', v)); facts.append(w); };
  fact('Year', g.year || ''); fact('Players', playersText(g.players)); fact('Genre', g.genre); fact('Made by', g.dev || g.pub);
  fact(d.controllers.length > 1 ? 'Controllers' : 'Controller', d.controllers.join(', ')); fact('Rating', g.rating ? Math.round(g.rating * 10) + ' / 10' : ''); fact('Played', d.plays && d.plays.n ? d.plays.n + (d.plays.n === 1 ? ' time' : ' times') + (d.plays.secs >= 60 ? ', ' + playedFor(d.plays.secs) : '') : ''); fact('Status', d.beaten ? 'Beaten' : '');
  right.append(media, facts); if (g.desc) right.append(el('p', 'desc', g.desc));
  node.append(left, right);
  const o = pushOverlay(node, { name: 'detail', onBack: () => popOverlay(o) });
  o.gameId = id; o.copying = !!d.copying;
  if (d.problem) select(o, ovItems(o)[0]);
}
const playedFor = secs => { const h = Math.floor(secs / 3600), m = Math.round(secs % 3600 / 60); return h ? `${h} h ${m} min` : `${m} min`; };
/* the less common things to do with a game, kept off the main page */
async function openMore(id, d, redraw, gone) {
  const opts = [[d.beaten ? 'Not Beaten Yet' : 'Mark as Beaten', 'beaten']];
  if (d.controls) opts.push(['Controls', 'controls']);
  opts.push(['Hide This Game', 'hide'], ['Cancel', null]);
  const pick = await ask(d.game.title, '', opts);
  if (pick === 'beaten') { await post('beaten', { id, on: d.beaten ? 0 : 1 }); toast(d.beaten ? 'Marked as not beaten' : 'Marked as beaten'); redraw(); if (S.kind === 'games') loadView(true); }
  else if (pick === 'controls') openControls(id);
  else if (pick === 'hide') {
    if (!(await unlock())) return;
    if (!(await ask('Hide This Game?', `${d.game.title} leaves every list. Settings, Games, Hidden Games brings it back.`, [['Cancel', 0], ['Hide', 1]]))) return;
    const r = await post('hide', { id, on: 1 }); if (!r.ok) return toast(r.error, true);
    toast('Hidden'); await loadBoot(); gone();
  }
}
async function openControls(id) {
  const c = await api('controls', { id });
  const dlg = el('div', 'dialog controls'); dlg.append(el('h2', '', 'Controls'), el('p', 'sub', c.system || ''));
  const list = el('div', 'ctl-list');
  for (const r of c.rows) { const row = el('div', 'ctl-row'); row.append(el('span', 'pkey lit ' + r.color, r.panel), el('span', 'ctl-does', r.does)); list.append(row); }
  dlg.append(list, el('p', 'sub', c.mapped ? 'This includes the controller map in use for this game.' : c.checked ? 'The standard layout. No controller map changes it.' : 'The standard layout. A custom controller map could change it.'));
  const btns = el('div', 'btns'); const b = el('button', 'btn'); b.append(el('span', 'lbl', 'Close')); btns.append(b); dlg.append(btns);
  const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'Controls');
  const o = pushOverlay(wrap, { name: 'controls', onBack: () => popOverlay(o) }); b.onclick = () => popOverlay(o);
}
/* the reader: a guidebook on screen. A PDF is drawn by pdf.js onto the page itself, each view
   made to fit the screen: one page, or two side by side when the pages are upright and both
   fit. The views either side of the one showing are drawn ahead, so turning a page swaps one
   finished picture for another with nothing in between. extra: more buttons, [label, fn(overlay)] */
let pdfLib = null;
function loadPdfLib() {
  return pdfLib || (pdfLib = new Promise((res, rej) => {
    const sc = el('script'); sc.src = 'pdfjs/pdf.min.js';
    sc.onload = () => { window.pdfjsLib.GlobalWorkerOptions.workerSrc = 'pdfjs/pdf.worker.min.js'; res(window.pdfjsLib); };
    sc.onerror = () => { pdfLib = null; rej(new Error('the PDF reader did not load')); };
    document.head.append(sc);
  }));
}
function openReader(src, title, kind, extra = []) {
  let page = 1, pages = 0, two = false, doc = null, task = null, o = null;
  const views = new Map(); // a view's first page -> the promise of it, drawn
  const dlg = el('div', 'dialog manual'); const head = el('div', 'man-head'); const where = el('span', 'man-page', '');
  head.append(el('h2', '', 'Guidebook'), el('span', 'man-title', title), where);
  const stage = el('div', 'man-stage');
  const count = p => two && p > 1 && p < pages ? 2 : 1; // the cover stands alone, then pairs
  const after = p => p + count(p), before = p => two ? (p <= 2 ? 1 : p - 2) : p - 1;
  const label = () => { where.textContent = !pages ? 'Opening…' : count(page) === 2 ? `Pages ${page} and ${page + 1} of ${pages}` : `Page ${page} of ${pages}`; };
  const draw = first => {
    if (!views.has(first)) views.set(first, (async () => {
      const view = el('div', 'man-view'), n = count(first), W = stage.clientWidth, H = stage.clientHeight, dpr = devicePixelRatio || 1;
      for (let i = 0; i < n; i++) {
        const pg = await doc.getPage(first + i), size = pg.getViewport({ scale: 1 });
        const vp = pg.getViewport({ scale: Math.min(W / n / size.width, H / size.height) * dpr });
        const c = el('canvas'); c.width = Math.floor(vp.width); c.height = Math.floor(vp.height);
        c.style.width = Math.floor(vp.width / dpr) + 'px'; c.style.height = Math.floor(vp.height / dpr) + 'px';
        await pg.render({ canvasContext: c.getContext('2d', { alpha: false }), viewport: vp }).promise;
        view.append(c);
      }
      return view;
    })());
    return views.get(first);
  };
  const frame = () => { const f = el('iframe'); f.title = 'Guidebook for ' + title; f.src = src + '#toolbar=0&navpanes=0&view=Fit'; stage.replaceChildren(f); where.textContent = ''; }; // pdf.js could not: the browser's own reader
  const show = async () => {
    label();
    const want = page; let view;
    try { view = await draw(want); } catch (e) { if (wrap.isConnected) frame(); return; }
    if (!wrap.isConnected || want !== page) return; // closed, or turned again while this was drawn
    stage.replaceChildren(view);
    for (const k of [...views.keys()]) if (k < before(before(page)) || k > after(after(page))) views.delete(k);
    if (after(page) <= pages) draw(after(page)).catch(() => { });
    if (page > 1) draw(before(page)).catch(() => { });
  };
  const turn = d => { if (!pages) return; const to = d > 0 ? after(page) : before(page); if (to < 1 || to > pages || to === page) return; page = to; show(); };
  const btns = el('div', 'btns man-btns');
  const mk = (label, fn) => { const b = el('button', 'btn'); b.append(el('span', 'lbl', label)); b.onclick = fn; btns.append(b); return b; };
  if (kind === 'pdf') { // each says which panel button turns that way too
    mk('Previous Page', () => turn(-1)).append(el('span', 'pkey o', 'LB'));
    mk('Next Page', () => turn(1)).append(el('span', 'pkey p', 'RB'));
  }
  for (const [label, fn] of extra) mk(label, () => fn(o));
  mk('Close', () => popOverlay(o));
  dlg.append(head, stage, btns); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'Guidebook');
  o = pushOverlay(wrap, { name: 'manual', cols: btns.children.length, onBack: () => popOverlay(o) });
  if (kind === 'pdf') { o.onPage = turn; hints(); } o.onClose = () => { views.clear(); if (task) task.destroy(); };
  if (kind !== 'pdf') { stage.classList.add('scroll'); const im = new Image(); im.alt = 'Guidebook for ' + title; im.src = src; stage.replaceChildren(im); return o; }
  select(o, ovItems(o)[1]); label();
  (async () => {
    try {
      const lib = await loadPdfLib(); if (!wrap.isConnected) return;
      task = lib.getDocument({ url: src }); doc = await task.promise; if (!wrap.isConnected) return;
      const first = (await doc.getPage(1)).getViewport({ scale: 1 });
      // upright pages, and two of them fit side by side at full height: show them as an open booklet
      two = doc.numPages > 2 && first.height > first.width * 1.1 && 2 * first.width * (stage.clientHeight / first.height) <= stage.clientWidth;
      pages = doc.numPages; show();
    } catch (e) { if (wrap.isConnected) frame(); }
  })();
  return o;
}
/* the game's own guidebook. more: what Find Another does, when the game can have one found */
function openManual(id, title, kind, more) {
  return openReader('manual?id=' + encodeURIComponent(id) + '&t=' + Date.now().toString(36), title, kind, more ? [['Find Another', o => { popOverlay(o); more(); }]] : []);
}

/* ---------- Guidebook ---------- */
// A game's instruction booklet, looked for on the Internet Archive. The list is what was
// found, each under its own name. Choosing one fetches it and opens it to read; Save in
// the reader keeps it as the game's guidebook. Resolves true when the saved one changed.
const fileSize = n => n >= 1048576 ? (n / 1048576).toFixed(n < 10485760 ? 1 : 0) + ' MB' : Math.max(1, Math.round(n / 1024)) + ' KB';
let guideProgress = null; // told how a fetch is going, while a Guidebook page is fetching
function openGuide(id, title, saved) {
  return new Promise(async res => {
    if (!(await unlock())) return res(false);
    let changed = false, fetching = null, list = { cands: [], notes: [] }, looking = true, o = null;
    const dlg = el('div', 'dialog guide');
    const sub = el('p', 'sub', title), body = el('div', 'btns guide-list'), foot = el('p', 'note', '');
    foot.setAttribute('aria-live', 'polite');
    const wrap = el('div', 'ov dim'); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'Find a Guidebook');
    dlg.append(el('h2', '', 'Find a Guidebook'), sub, body, foot); wrap.append(dlg);
    const close = () => { if (fetching) fetching.abort(); guideProgress = null; popOverlay(o); res(changed); };
    const add = (label, small, fn) => { const b = el('button', 'btn'); b.append(el('span', 'lbl', label)); if (small) b.append(el('small', '', small)); b.onclick = fn; body.append(b); return b; };
    const say = msg => { foot.textContent = msg; foot.hidden = !msg; };
    const draw = () => {
      body.replaceChildren();
      for (const c of list.cands) add(c.title, [c.source, c.size ? fileSize(c.size) : ''].filter(Boolean).join(' · '), () => look(c)).dataset.n = c.n;
      add('Search Other Words', list.typed || '', async () => { if (fetching) return; const q = await askText('Search for a Guidebook', 'Type the game\'s name…', list.typed || ''); if (q != null && wrap.isConnected) find(q); });
      if (saved) add('Remove Saved Guidebook', '', async () => {
        if (fetching || !(await ask('Remove the Saved Guidebook?', 'The copy Jollycade saved for this game is deleted. A manual kept with the ROMs is left alone.', [['Cancel', 0], ['Remove', 1]]))) return;
        const r = await post('guide', { id, remove: 1 }); if (!r.ok) return toast(r.error, true);
        changed = true; saved = false; toast('Guidebook removed'); close();
      });
      add('Close', '', close);
      say(looking ? 'Looking on the Internet Archive…' : (list.notes || []).join(' '));
      if (o) { o.cur = null; select(o, ovItems(o)[0]); }
    };
    const find = async q => {
      looking = true; list = { cands: [], notes: [], typed: q }; draw();
      let r; try { r = await post('guide', q ? { id, find: 1, q } : { id, find: 1 }); } catch (e) { r = { ok: false, error: 'Jollycade did not answer.' }; }
      if (!wrap.isConnected) return;
      looking = false;
      if (r.ok) list = r; else list.notes = [r.error];
      draw();
    };
    const look = async c => {
      if (fetching) return;
      fetching = new AbortController();
      const what = 'Fetching ' + c.title;
      say(what + (c.size ? ', ' + fileSize(c.size) : '') + '…');
      guideProgress = p => { if (p.id === id && p.n === c.n) say(`${what}: ${fileSize(p.got)}${p.size ? ' of ' + fileSize(p.size) : ''}…`); };
      let r; try { r = await fetch('api/guide?' + new URLSearchParams({ id, get: c.n }), { method: 'POST', signal: fetching.signal }).then(x => x.json()); } catch (e) { r = { ok: false, error: 'Stopped.' }; }
      fetching = null; guideProgress = null;
      if (!wrap.isConnected) return;
      say((list.notes || []).join(' '));
      if (!r.ok) return toast(r.error, true);
      openReader(`guide?id=${encodeURIComponent(id)}&n=${c.n}`, c.title, 'pdf', [['Save', async ro => {
        const s = await post('guide', { id, save: c.n }); if (!s.ok) return toast(s.error, true);
        changed = true; toast('Guidebook saved'); popOverlay(ro); close();
      }]]);
    };
    draw();
    o = pushOverlay(wrap, { name: 'guide', onBack: close });
    find('');
  });
}
/* a few words typed on the on-screen keys or a real keyboard. Resolves the words, or null */
function askText(title, placeholder, start) {
  return new Promise(res => {
    let q = start || '';
    const dlg = el('div', 'dialog'); dlg.style.width = 'min(52rem,86vw)';
    const box = el('div', 'query'), keys = el('div', 'keys');
    const paint = () => box.replaceChildren(q ? document.createTextNode(q) : el('span', 'ph', placeholder), el('span', 'caret'));
    const type = ch => { if (q.length < 60) { q += ch; paint(); } };
    const close = v => { popOverlay(o); res(v); };
    const done = () => close(q.trim());
    for (const ch of '1234567890QWERTYUIOPASDFGHJKL\'ZXCVBNM&-.') { const b = el('button', 'key', ch); b.onclick = () => type(ch.toLowerCase()); keys.append(b); }
    const mk = (label, fn) => { const b = el('button', 'key wide', label); b.onclick = fn; keys.append(b); return b; };
    mk('Space', () => type(' ')); mk('Delete', () => { q = q.slice(0, -1); paint(); }); mk('Clear', () => { q = ''; paint(); }); mk('Cancel', () => close(null)); const go = mk('Search', done);
    go.style.background = 'var(--panel2)';
    dlg.append(el('h2', '', title), box, keys); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', title);
    const o = pushOverlay(wrap, {
      cols: 10, name: 'asktext', onBack: () => { if (q) { q = q.slice(0, -1); paint(); } else close(null); },
      onKey: e => {
        if (e.key === 'Enter') { done(); return true; }
        if (e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey) { type(e.key.toLowerCase()); select(o, go); return true; }
        if (e.key === 'Backspace') { q = q.slice(0, -1); paint(); return true; }
        return false;
      }, start: done,
    });
    paint();
  });
}

/* the lock: four stick moves keep Settings shut */
const DIRS = { up: ['u', '▲'], down: ['d', '▼'], left: ['l', '◀'], right: ['r', '▶'] };
function codeEntry(title, sub) {
  return new Promise(resolve => {
    let code = '';
    const dlg = el('div', 'dialog lockdlg'); const dots = el('div', 'lock-dots'); const msg = el('p', 'sub', sub); msg.setAttribute('aria-live', 'polite');
    const paint = () => dots.replaceChildren(...[0, 1, 2, 3].map(i => el('span', 'lock-dot' + (i < code.length ? ' on' : ''), i < code.length ? DIRS[Object.keys(DIRS).find(k => DIRS[k][0] === code[i])][1] : '')));
    dlg.append(el('h2', '', title), msg, dots, el('p', 'sub', 'Move the stick four times. B cancels.'));
    const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', title);
    const o = pushOverlay(wrap, { name: 'lock', onBack: () => { popOverlay(o); resolve(null); } });
    o.onMove = dir => { if (code.length >= 4) return; code += DIRS[dir][0]; paint(); if (code.length === 4) setTimeout(() => { popOverlay(o); resolve(code); }, 220); };
    paint();
  });
}
// unlock resolves true when there is no lock, or the right code was just entered
async function unlock() {
  await loadBoot(); if (!S.boot.state.lock || S.boot.state.unlocked) return true;
  for (let tries = 0; tries < 3; tries++) {
    const code = await codeEntry('Locked', tries ? 'That is not the code. Try again.' : 'Enter the code to go on.'); if (code === null) return false;
    if ((await post('unlock', { code })).ok) { await loadBoot(); return true; }
  }
  toast('Still locked', true); return false;
}
async function enterSettings() { if (!(await unlock())) return; S.view = 'settings'; S.sys = ''; S.q = ''; S.col = ''; showSettings(); }
async function setLock(on) {
  if (!on) { if (await ask('Turn the Lock Off?', 'Settings will open for anyone.', [['Cancel', 0], ['Turn Off', 1]])) { await post('lock', { code: '' }); toast('Lock off'); } return; }
  const a1 = await codeEntry('Choose a Code', 'Four stick moves. You will need them to open Settings.'); if (!a1) return;
  const a2 = await codeEntry('Once More', 'Enter the same four moves again.'); if (!a2) return;
  if (a1 !== a2) return toast('Those did not match. The lock is still off.', true);
  const r = await post('lock', { code: a1 }); if (!r.ok) return toast(r.error, true);
  await ask('Lock On', 'Settings, hiding games and anything that closes or changes Jollycade now ask for the code. It stays open for ten minutes after you enter it. If the code is ever lost, delete "lockCode" from data\\state.json in the Jollycade folder.', [['OK', 1]]);
}
async function hiddenList() {
  for (;;) {
    const h = await api('hidden'); if (!h.games.length) { toast('No hidden games'); return; }
    const opts = h.games.slice(0, 40).map(g => [g.title, g.id, g.sys]); opts.push(['Done', null]);
    const id = await ask('Hidden Games', 'Choose a game to bring it back.', opts); if (!id) break;
    const r = await post('hide', { id, on: 0 }); if (!r.ok) { toast(r.error, true); break; } toast('Back in the library');
  }
  await loadBoot();
}
async function hideSystems() {
  for (;;) {
    const h = await api('hidden');
    const opts = h.systems.map(x => [x.name, x.id, x.hidden ? 'hidden' : nf.format(x.games) + (x.games === 1 ? ' game' : ' games')]); opts.push(['Done', null]);
    const id = await ask('Show or Hide Systems', 'Choose a system to switch it. A hidden system and its games leave every list.', opts, { keep: S.hsKeep }); if (!id) break;
    S.hsKeep = id; const cur = h.systems.find(x => x.id === id); const r = await post('hidesys', { id, on: cur.hidden ? 0 : 1 }); if (!r.ok) { toast(r.error, true); break; }
  }
  S.hsKeep = null; await loadBoot();
}

function openSlots(id, title, slots, pick, verb = 'Load') {
  const dlg = el('div', 'dialog'); dlg.append(el('h2', '', verb + ' a Save State'), el('p', 'sub', title));
  const btns = el('div', 'btns');
  for (const s of slots) {
    const b = el('button', 'btn slot');
    if (s.thumb) { const im = new Image(); im.src = `img?id=${id}&k=state&slot=${s.slot}&t=${s.time}`; im.alt = ''; im.width = 102; im.height = 67; b.append(im); } else b.append(el('span', 'ph'));
    b.append(el('span', 'lbl', 'Slot ' + s.slot), el('small', '', s.time ? dtf.format(s.time * 1000) : 'Empty'));
    b.onclick = () => { popOverlay(o); pick(s.slot); }; btns.append(b);
  }
  const c = el('button', 'btn'); c.append(el('span', 'lbl', 'Cancel')); c.onclick = () => popOverlay(o); btns.append(c);
  dlg.append(btns); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog');
  const o = pushOverlay(wrap, { onBack: () => popOverlay(o) });
}
function openVersions(title, versions) {
  const dlg = el('div', 'dialog'); dlg.append(el('h2', '', 'Other Versions'), el('p', 'sub', title));
  const btns = el('div', 'btns');
  for (const v of versions) { const b = el('button', 'btn'); b.append(el('span', 'lbl', v.title + (v.tags ? ' ' + v.tags : '')), el('small', '', v.sys)); b.onclick = () => { popOverlay(o); popOverlay(); openDetail(v.id); }; btns.append(b); }
  const c = el('button', 'btn'); c.append(el('span', 'lbl', 'Cancel')); c.onclick = () => popOverlay(o); btns.append(c);
  dlg.append(btns); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog');
  const o = pushOverlay(wrap, { onBack: () => popOverlay(o) });
}

/* ---------- playing + pause menu ---------- */
let playingOv = null, menuOv = null, menuTok = 0;
let menuInputReadyAt = 0; // input is ignored until then: the tail of the Exit press that opened the pause menu must not pick an item
async function launch(id, title, mode) {
  showPlaying(title, 'Starting…');
  const r = await post('launch', { id, mode });
  if (!r.ok) { hidePlaying(); toast('Could not start ' + title + '.\n' + r.error, true); }
}
// The screen behind a running game. It is only seen while the game is starting, or if the game ends up
// behind Jollycade: the pause menu is the Exit button's. So it offers just bringing the game forward, or stopping it.
let playingT = 0;
function showPlaying(title, sub, running, starting) {
  hidePlaying();
  const n = el('div', 'ov playing'), msg = el('p', '', sub || '');
  n.append(el('h2', '', title), msg);
  if (running) {
    const spin = el('div', 'spinner');
    if (starting) { n.prepend(spin); msg.textContent = 'Starting…'; }
    else msg.textContent = 'The game is running behind this screen.';
    const btns = el('div', 'btns');
    const mk = (label, cmd, after) => { const x = el('button', 'btn'); x.append(el('span', 'lbl', label)); x.onclick = () => { post('session', { cmd }); if (after) showPlaying(title, after); }; btns.append(x); };
    mk('Show Game', 'resume');
    mk('Close Game', 'exit', S.session && S.session.emu === 'pc' ? 'Closing…' : 'Saving and closing…');
    n.append(btns);
    if (starting) playingT = setTimeout(() => { spin.remove(); msg.textContent = 'Taking a while? Show Game brings it to the front. Close Game stops it.'; }, 12000);
  } else n.prepend(el('div', 'spinner'));
  playingOv = pushOverlay(n, { lock: !running, cols: 2, name: 'playing' });
}
function hidePlaying() { clearTimeout(playingT); if (playingOv) { popOverlay(playingOv); playingOv = null; } }
function closeMenu() { menuTok++; if (menuOv) { popOverlay(menuOv); menuOv = null; } }
async function openMenu(sess, states) {
  menuInputReadyAt = performance.now() + 350;
  closeMenu(); const tok = ++menuTok;
  const extra = await api('game', { id: sess.id }).catch(() => ({})); if (tok !== menuTok) return; // a newer pause or a resume won
  const dlg = el('div', 'dialog'); dlg.append(el('h2', '', 'Paused'), el('p', 'sub', sess.title + ' · ' + sess.sys));
  const btns = el('div', 'btns');
  const add = (label, small, fn) => { const b = el('button', 'btn'); b.append(el('span', 'lbl', label)); if (small) b.append(el('small', '', small)); b.onclick = fn; btns.append(b); };
  const cmd = (c, slot) => post('session', { cmd: c, slot: slot || 0 }).then(r => { if (!r.ok) toast(r.error, true); });
  add('Return to Game', '', () => cmd('resume'));
  if (sess.states) {
    const all = ['1', '2', '3', '4'].map(n => states.find(s => s.slot === n) || { slot: n, time: 0 });
    add('Save State', '', () => openSlots(sess.id, sess.title, all, s => cmd('save', s), 'Save to'));
    const have = all.filter(s => s.time);
    add('Load State', have.length ? have.length + ' saved' : 'nothing saved yet', () => have.length ? openSlots(sess.id, sess.title, have, s => cmd('load', s)) : toast('Nothing saved yet. Use Save State first.'));
    if (sess.emu === 'retroarch') add('Restart Game', '', () => cmd('reset'));
  }
  if (extra.controls) add('Controls', '', () => openControls(sess.id));
  if (extra.manual) add('Guidebook', '', () => openManual(sess.id, sess.title, extra.manual));
  const pc = sess.emu === 'pc';
  add('Exit Game', pc || ['rpcs3', 'eden'].includes(sess.emu) ? 'save in the game first' : sess.emu === 'openbor' ? '' : 'progress is kept for Resume', () => { closeMenu(); showPlaying(sess.title, pc ? 'Closing…' : 'Saving and closing…'); cmd('exit'); });
  dlg.append(btns); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'Paused');
  menuInputReadyAt = performance.now() + 350;
  menuOv = pushOverlay(wrap, { name: 'menu', onBack: () => cmd('resume') });
}

/* ---------- Choose Art ---------- */
// One game's art, every piece Jollycade knows of, by kind. What is on the disk shows at
// once; SteamGridDB, Artcade and box art are asked in the background and their pictures
// join the rows. Choosing one makes it the game's art; choosing the one marked Automatic
// goes back to what Jollycade picks. Resolves true when anything was changed.
function openArt(id, title) {
  return new Promise(async res => {
    if (!(await unlock())) return res(false);
    let changed = false, busy = false, list = await api('artpick', { id });
    if (!list.ok) { toast(list.error, true); return res(false); }
    const dlg = el('div', 'dialog artpick');
    const h = el('h2', '', 'Choose Art'), sub = el('p', 'sub', title), body = el('div', 'artrows'), foot = el('p', 'note', 'Looking online…');
    foot.setAttribute('aria-live', 'polite');
    const done = el('button', 'btn geo', ''); done.append(el('span', 'lbl', 'Done'));
    const wrap = el('div', 'ov dim'); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'Choose Art');
    dlg.append(h, sub, body, foot, done); wrap.append(dlg);
    const close = () => { popOverlay(o); res(changed); };
    done.onclick = close;
    const draw = keep => {
      body.replaceChildren();
      for (const k of list.kinds) {
        body.append(el('h3', '', k.label));
        const row = el('div', 'artrow ' + k.kind);
        if (!k.cands.length) row.append(el('p', 'note', list.online ? 'Nothing found.' : 'None on this cabinet.'));
        for (const c of k.cands) {
          const b = el('button', 'artc geo' + (c.current ? ' now' : ''));
          b.dataset.n = c.n;
          if (c.none) b.append(el('span', 'noart', 'None'));
          else { const im = new Image(); im.alt = ''; im.loading = 'lazy'; im.decoding = 'async'; im.src = `api/artpick?id=${id}&pic=${c.n}&t=${list.stamp}`; im.onerror = () => im.replaceWith(el('span', 'noart', 'No preview')); b.append(im); }
          b.append(el('small', '', [c.source, c.auto ? 'Automatic' : '', c.current ? 'showing now' : ''].filter(Boolean).join(' · ')));
          b.onclick = () => pick(k, c);
          row.append(b);
        }
        body.append(row);
      }
      foot.textContent = list.online ? (list.notes || []).join(' ') : 'Looking online…'; foot.hidden = !foot.textContent;
      const again = keep != null && body.querySelector(`.artc[data-n="${keep}"]`);
      if (o) select(o, again || (o.cur && o.cur.isConnected ? o.cur : ovItems(o)[0]));
    };
    const pick = async (k, c) => {
      if (busy) return; if (c.current) return toast('That is showing now');
      busy = true; foot.hidden = false; foot.textContent = c.online ? 'Fetching it…' : 'Saving…';
      const r = await post('artpick', { id, choose: c.n });
      if (!r.ok) { busy = false; foot.textContent = r.error; return toast(r.error, true); }
      changed = true; bumpArt(id);
      const was = list.online; list = await post('artpick', was ? { id, online: 1 } : { id }); list.stamp = Date.now(); busy = false;
      if (!list.ok) { toast(list.error, true); return close(); }
      toast(c.auto ? `${k.label}: back to automatic` : `${k.label} chosen`); draw();
    };
    list.stamp = Date.now();
    let o = null; draw();
    o = pushOverlay(wrap, { cols: 4, name: 'artpick', onBack: close });
    const more = await post('artpick', { id, online: 1 });
    if (!wrap.isConnected || busy) return;
    if (more.ok) { const cur = o.cur && o.cur.dataset.n; more.stamp = list.stamp; list = more; draw(cur); } else { foot.textContent = more.error || 'The online look did not work.'; }
  });
}

/* ---------- SteamGridDB key ---------- */
// The key is typed on the on-screen keys, typed on a real keyboard, or pasted with Ctrl+V.
// Save sends it in the body of a POST; Jollycade checks it with SteamGridDB and writes the
// key file itself. Resolves true when a key was saved. Nothing of it stays on the page.
function openKey() {
  return new Promise(res => {
    let q = '', busy = false;
    const dlg = el('div', 'dialog'); dlg.style.width = 'min(52rem,86vw)';
    const h = el('h2', '', 'SteamGridDB Key'), box = el('div', 'query'), sub = el('p', 'sub', ' ');
    sub.setAttribute('aria-live', 'polite');
    const keys = el('div', 'keys');
    const hint = 'Copy it from Preferences, API on steamgriddb.com. With a keyboard, Ctrl+V pastes it.';
    const paint = msg => {
      box.replaceChildren(q ? document.createTextNode(q) : el('span', 'ph', 'Type or paste your key…'), el('span', 'caret'));
      sub.textContent = msg || (q ? `${q.length} of 32 characters` : hint);
    };
    const clean = t => t.replace(/[^0-9a-z]/gi, '').slice(0, 64);
    const type = ch => { if (!busy && q.length < 64) { q += ch; paint(); } };
    const onPaste = e => {
      if (!wrap.isConnected) return document.removeEventListener('paste', onPaste);
      if (S.stack[S.stack.length - 1] !== o || busy) return;
      e.preventDefault(); q = clean((e.clipboardData || { getData: () => '' }).getData('text')); paint(); select(o, go);
    };
    const close = ok => { document.removeEventListener('paste', onPaste); popOverlay(o); res(ok); };
    const save = async () => {
      if (busy) return; if (!q) return paint('Nothing entered yet.');
      busy = true; paint('Checking the key with SteamGridDB…');
      let r; try { r = await fetch('api/findartkey', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ key: q }) }).then(x => x.json()); } catch (e) { r = { ok: false, error: 'Jollycade did not answer.' }; }
      busy = false;
      if (r.ok) { q = ''; close(true); toast('Key saved'); } else paint(r.error);
    };
    for (const ch of '1234567890QWERTYUIOPASDFGHJKLZXCVBNM') { const b = el('button', 'key', ch); b.onclick = () => type(ch.toLowerCase()); keys.append(b); }
    const mk = (label, fn) => { const b = el('button', 'key wide', label); b.onclick = fn; keys.append(b); return b; };
    mk('Delete', () => { if (!busy) { q = q.slice(0, -1); paint(); } }); mk('Clear', () => { if (!busy) { q = ''; paint(); } }); mk('Cancel', () => close(false)); const go = mk('Save', save);
    go.style.background = 'var(--panel2)';
    dlg.append(h, box, sub, keys); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'SteamGridDB Key');
    const o = pushOverlay(wrap, {
      cols: 10, name: 'sgdbkey', onBack: () => { if (busy) return; if (q) { q = q.slice(0, -1); paint(); } else close(false); },
      onKey: e => {
        if (e.key === 'Enter') { save(); return true; }
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'v') return false; // let the paste happen
        if (e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey) { if (/[0-9a-z]/i.test(e.key)) { type(e.key); select(o, go); } return true; }
        if (e.key === 'Backspace') { if (!busy) { q = q.slice(0, -1); paint(); } return true; }
        return false;
      }, start: save,
    });
    document.addEventListener('paste', onPaste);
    paint();
  });
}

/* ---------- cabinet and keyboard lights ---------- */
// The cabinet's LED strip is worked over Bluetooth (see lights.go). Everything here is a
// plain list of choices, so the stick and buttons work it like any other menu.
const LIGHT_COLORS = [['Red', 'ff0000'], ['Orange', 'ff5000'], ['Yellow', 'ffc800'], ['Green', '00ff00'], ['Cyan', '00ffff'], ['Blue', '0000ff'], ['Purple', '8000ff'], ['Pink', 'ff0080'], ['White', 'ffffff'], ['Warm White', 'ffa040']];
const LIGHT_STEPS = [['Dim', 10], ['Low', 25], ['Medium', 50], ['High', 75], ['Full', 100]];
const lightsApi = params => (params ? post('lights', params) : api('lights')).catch(() => ({ ok: false, error: 'Jollycade is not answering.' }));
async function findLights() {
  toast('Looking for lights. This takes a few seconds…');
  const r = await lightsApi({ scan: 1 });
  if (!r.ok) { await ask('Cabinet Lights', r.error, [['OK', 1]]); return false; }
  const known = r.devices.filter(d => d.known), list = known.length ? known : r.devices;
  if (!list.length) { await ask('No Lights Found', 'Nothing answered over Bluetooth. Check that the lights have power, and close the Magic Lantern or Lotus Lantern app on your phone: the controller talks to one thing at a time.', [['OK', 1]]); return false; }
  const opts = list.map((d, i) => [d.name, i, d.known ? 'light controller' : 'unknown kind']); opts.push(['Cancel', null]);
  const i = await ask(known.length ? 'Choose Your Lights' : 'No Lights Recognised', known.length ? 'These light controllers are in range, nearest first.' : 'These Bluetooth devices are in range, but none has a name Jollycade knows as a light controller. If one of them is your lights, choose it, then set Controller Type.', opts);
  if (i === null || i === undefined) return false;
  const p = await lightsApi({ pick: list[i].addr, name: list[i].name }); if (!p.ok) { toast(p.error, true); return false; }
  return true;
}
async function cabinetLights() {
  let li = await lightsApi(); if (!li.ok) return toast(li.error, true);
  if (!li.set) {
    if (!li.supported) return ask('Cabinet Lights', 'This build of Jollycade cannot use Bluetooth.', [['OK', 1]]);
    if (!(await ask('Cabinet Lights', 'Jollycade can work the LED lights on the back of the cabinet, the ones the Magic Lantern or Lotus Lantern phone app controls. It finds them over Bluetooth. Close the phone app first: the controller talks to one thing at a time.', [['Cancel', 0], ['Find the Lights', 1]]))) return;
    if (!(await findLights())) return; li = await lightsApi();
  }
  const send = async params => { toast('Sending…'); const r = await lightsApi(params); if (r.ok) { li = r; toast('Done'); } else toast(r.error, true); };
  let keep = 'power';
  for (;;) {
    const fx = li.effects || [], col = LIGHT_COLORS.find(c => c[1] === li.color), step = LIGHT_STEPS.find(x => x[1] === li.bright), spd = LIGHT_STEPS.find(x => x[1] === li.speed);
    const fxNow = fx.find(e => e[0] === li.effect);
    const opts = [[li.on ? 'Turn Off' : 'Turn On', 'power', li.on ? 'on' : 'off']];
    if (li.canColor) opts.push(['Color', 'color', li.effect ? '' : col ? col[0] : '']);
    if (li.canBright) opts.push(['Brightness', 'bright', step ? step[0] : '']);
    if (fx.length) opts.push(['Effect', 'effect', fxNow ? fxNow[1] : 'none']);
    if (fx.length && li.canSpeed) opts.push(['Effect Speed', 'speed', spd ? spd[0] : '']);
    opts.push(['Controller Type', 'model', li.model || 'unknown'], ['Find the Lights Again', 'find'], ['Forget These Lights', 'forget'], ['Done', null]);
    const what = await ask('Cabinet Lights', li.name + (li.model ? '' : '. Jollycade does not know this kind of controller: set Controller Type.'), opts, { keep });
    if (!what) return; keep = what;
    if (what === 'power') await send({ on: li.on ? 0 : 1 });
    else if (what === 'color') { const c = await ask('Color', '', [...LIGHT_COLORS.map(x => [x[0], x[1]]), ['Cancel', null]], { keep: li.color }); if (c) await send({ color: c }); }
    else if (what === 'bright') { const n = await ask('Brightness', '', [...LIGHT_STEPS.map(x => [x[0], x[1]]), ['Cancel', null]], { keep: li.bright }); if (n) await send({ bright: n }); }
    else if (what === 'effect') { const e = await ask('Effect', 'Choosing a color ends the effect.', [...fx.map(x => [x[1], x[0]]), ['Cancel', null]], { keep: li.effect }); if (e) await send({ effect: e }); }
    else if (what === 'speed') { const n = await ask('Effect Speed', '', [['Slow', 10], ['Gentle', 25], ['Medium', 50], ['Quick', 75], ['Fast', 100], ['Cancel', null]], { keep: li.speed }); if (n) await send({ speed: n }); }
    else if (what === 'model') {
      const m = await ask('Controller Type', 'Controllers of this family take slightly different commands. Jollycade goes by the name the controller gives. If the lights do not respond, or do the wrong thing, try another type.', [['Go by Its Name', '', li.name], ...li.models.map(x => [x, x]), ['Cancel', null]], { keep: li.chosen });
      if (m !== null && m !== undefined) { const r = await lightsApi({ model: m }); if (r.ok) li = r; else toast(r.error, true); }
    }
    else if (what === 'find') { if (await findLights()) li = await lightsApi(); }
    else if (what === 'forget') { if (await ask('Forget These Lights?', 'Jollycade stops using ' + li.name + '. The lights stay as they are.', [['Cancel', 0], ['Forget', 1]])) { await lightsApi({ forget: 1 }); return; } }
  }
}
// The keyboard's backlight is worked by the keyboard itself: Fn never reaches Windows, so
// no program can press these for you. This is the label from under the keyboard, on screen.
function keyboardLights() {
  return ask('Keyboard Lights', 'The backlit Polycade keyboard sets its own lights, with the Fn key held down. Windows never sees Fn, so these are pressed on the keyboard itself.', [
    ['Fn + K', 0, 'backlight on or off'], ['Fn + Up or Down', 0, 'brighter or dimmer'], ['Fn + \\', 0, 'next moving pattern'],
    ['Fn + Left or Right', 0, 'pattern slower or faster'], ['Fn + D', 0, 'next still pattern'], ['Done', 0]]);
}

/* ---------- search ---------- */
function openSearch() {
  let q = S.q || ''; let countT;
  const dlg = el('div', 'dialog'); dlg.style.width = 'min(52rem,86vw)';
  const scope = S.sys ? ' in ' + (S.sysName[S.sys] || S.sys) : '';
  const h = el('h2', '', 'Search' + scope), box = el('div', 'query'), sub = el('p', 'sub', ' ');
  sub.setAttribute('aria-live', 'polite');
  const keys = el('div', 'keys');
  const paint = () => {
    box.replaceChildren(q ? document.createTextNode(q) : el('span', 'ph', 'Type a game name…'), el('span', 'caret'));
    clearTimeout(countT);
    countT = setTimeout(async () => { if (!q) return sub.textContent = ' '; const p = { q, all: S.allVersions ? 1 : 0 }; if (S.sys) p.sys = S.sys; p.count = 1; const n = (await api('games', p)).count; sub.textContent = n ? nf.format(n) + (n === 1 ? ' match' : ' matches') : 'No matches'; }, 140);
  };
  const type = ch => { if (q.length < 40) { q += ch; paint(); } };
  const done = () => { popOverlay(o); S.q = q.trim(); S.view = 'all'; S.col = ''; S.zone = 'grid'; loadView(); };
  for (const ch of '1234567890QWERTYUIOPASDFGHJKL\'ZXCVBNM&-.') { const b = el('button', 'key', ch); b.onclick = () => type(ch.toLowerCase()); keys.append(b); }
  const mk = (label, fn) => { const b = el('button', 'key wide', label); b.onclick = fn; keys.append(b); return b; };
  mk('Space', () => type(' ')); mk('Delete', () => { q = q.slice(0, -1); paint(); }); mk('Clear', () => { q = ''; paint(); }); mk('Cancel', () => popOverlay(o)); const go = mk('Search', done);
  go.style.background = 'var(--panel2)';
  dlg.append(h, box, sub, keys); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'Search');
  const o = pushOverlay(wrap, {
    cols: 10, name: 'search', onBack: () => { if (q) { q = q.slice(0, -1); paint(); } else popOverlay(o); },
    onKey: e => {
      if (e.key === 'Enter') { done(); return true; } // a real keyboard: Enter searches for what was typed, whichever on-screen key is lit
      if (e.key.length === 1 && !e.ctrlKey && !e.altKey) { type(e.key.toLowerCase()); select(o, go); return true; }
      if (e.key === 'Backspace') { q = q.slice(0, -1); paint(); return true; }
      return false;
    }, start: done,
  });
  paint();
}


/* ---------- dialogs, folder browser, first-run setup ---------- */
function ask(title, sub, options, opts = {}) {
  return new Promise(resolve => {
    const dlg = el('div', 'dialog'); dlg.append(el('h2', '', title)); if (sub) dlg.append(el('p', 'sub', sub));
    const btns = el('div', 'btns'); let o;
    for (const [label, value, small] of options) {
      const b = el('button', 'btn'); b.append(el('span', 'lbl', label)); if (small) b.append(el('small', '', small));
      b.onclick = () => { popOverlay(o); resolve(value); }; btns.append(b);
    }
    dlg.append(btns); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', title);
    o = pushOverlay(wrap, { onBack: opts.noBack ? null : () => { popOverlay(o); resolve(null); } });
    if (opts.keep) { const i = options.findIndex(x => x[1] === opts.keep); if (i >= 0) select(o, ovItems(o)[i]); }
  });
}
// choose: a setting with more than two values is picked from a list, each with a line saying what it does.
// options are [label, value, explanation]. Resolves to the value picked, or undefined when backed out of.
async function choose(title, sub, options, current) {
  const v = await ask(title, sub, [...options, ['Cancel', undefined]], { keep: current });
  return v === null ? undefined : v;
}
// What a system still needs from its owner (a BIOS, system software, keys): which file, what it is, where it
// goes, and a button that opens that folder. recheck gives the system's needs afresh, [] once it has them all.
async function showNeeds(name, sysId, needs, recheck) {
  for (let keep = 'open0'; needs.length;) {
    const opts = [];
    needs.forEach((n, i) => opts.push(['Open the Folder' + (needs.length > 1 ? ' for ' + n.file : ''), 'open' + i, n.dir]));
    opts.push(['Check Again', 'check', 'Once the file is in the folder.'], ['Done', null]);
    const text = needs.map(n => n.file + (n.alts ? ' (' + n.alts + ')' : '') + '. ' + n.what + ' Put it in ' + n.dir + '.').join('\n\n');
    const what = await ask(name + ' Needs a File From You', text, opts, { keep });
    if (!what) return;
    keep = what;
    if (what === 'check') {
      needs = await recheck();
      if (!needs.length) { toast(name + ' has what it needs.'); return true; }
      toast('Not there yet: ' + needs[0].file + ' was not found in ' + needs[0].dir + '.', true);
    } else {
      const r = await post('open', { what: 'need', sys: sysId, n: +what.slice(4) });
      if (!r.ok) toast(r.error, true); else toast('The folder is open in Windows. Copy the file in, come back and choose Check Again.');
    }
  }
}
function pickFolder(start, art) { // art: the art folder, else the ROM folder
  return new Promise(resolve => {
    const dlg = el('div', 'dialog'); dlg.style.width = 'min(54rem,88vw)';
    const name = art ? 'Art Folder' : 'ROM Folder', h = el('h2', '', 'Choose Your ' + name), sub = el('p', 'sub', ''), btns = el('div', 'btns');
    sub.setAttribute('aria-live', 'polite');
    dlg.append(h, sub, btns); const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'Choose Your ' + name);
    let o;
    const add = (label, small, fn) => { const b = el('button', 'btn'); b.append(el('span', 'lbl', label)); if (small) b.append(el('small', '', small)); b.onclick = fn; btns.append(b); return b; };
    const show = async path => {
      const d = await api('browse', { path }); if (art) d.systems = 0; btns.replaceChildren();
      sub.textContent = art ? path || 'Pick the folder that holds your own artwork.' : path ? path + (d.systems ? ` · ${d.systems} game ${d.systems === 1 ? 'system' : 'systems'} found here` : ' · no system folders here yet') : 'Pick the folder that holds one subfolder per system (snes, nes, psx…).';
      if (path) add('Use This Folder', d.systems ? d.systems + (d.systems === 1 ? ' system' : ' systems') : '', () => { popOverlay(o); resolve(path); });
      if (path) add('Up One Level', '', () => show(d.parent || ''));
      for (const name of d.dirs) add(name, '', () => show(path ? (path.endsWith('\\') || path.endsWith('/') ? path + name : path + (path.includes('/') ? '/' : '\\') + name) : name));
      add('Cancel', '', () => { popOverlay(o); resolve(null); });
      if (o) { o.cur = null; select(o, ovItems(o)[d.systems || !path ? 0 : Math.min(2, ovItems(o).length - 1)]); }
    };
    o = pushOverlay(wrap, { onBack: () => { popOverlay(o); resolve(null); } });
    show(start || '');
  });
}
async function runSetup() {
  const b = S.boot;
  if (b.canInstall) {
    const where = await ask('Welcome to Jollycade', 'A fast game menu for your cabinet. First, where should it live?', [[`Install to ${b.installDir}`, 'install', 'recommended'], ['Run From This Folder', 'here', b.dir]], { noBack: true });
    if (where === 'install') { const r = await post('install'); if (r.ok) { showPlaying('Installing…', 'Jollycade will restart from ' + b.installDir); return; } toast('Could not install there.\n' + r.error, true); }
  }
  let roots = b.romRoots;
  if (!b.roms) {
    await ask('Where Are Your Games?', 'Jollycade reads ROMs from one folder with a subfolder per system. Nothing in it is ever changed.', [['Choose Folder', 1]], { noBack: true });
    const p = await pickFolder(roots[0] || ''); if (p) { await post('roms', { set: p }); roots = [p]; toast('Scanning ' + p + '…'); }
  }
  const emu = await ask('Download Emulators?', 'Gets current RetroArch, any missing cores, MAME and OpenBOR from their official sites. Your cabinet needs to be online.', [['Download Now', 1, 'a few hundred MB'], ['Later', 0, 'Settings > Update Emulators']], { noBack: true });
  if (emu) post('update');
  const art = await ask('Download Box Art?', 'For games that have no artwork next to them, fetch covers from the libretro thumbnail collection as you browse.', [['Yes', 1], ['No', 0]], { noBack: true });
  await post('pref', { art: art ? 1 : 0 });
  const boot = await ask('Start Jollycade With Windows?', S.boot.polycade ? 'Jollycade opens at boot in place of Polycade. Settings can switch it back at any time.' : 'Jollycade opens when the PC starts. Settings can switch it off at any time.', [['Yes', 1], ['No', 0]], { noBack: true });
  if (boot) await post('autostart', { on: 1 });
  await post('setupdone');
  await ask('All Set', 'Stick to move, A to select, B to go back, Exit to pause a game. Settings shows what each system still needs.', [['Start Playing', 1]], { noBack: true });
  await loadBoot(); loadView();
}
async function assignFolders() {
  const h = S.health; if (!h.unknownFolders.length) return;
  const folder = await ask('Which Folder?', 'These folders were not recognised as a game system.', h.unknownFolders.map(f => [f, f]).concat([['Cancel', null]]));
  if (!folder) return;
  const sys = await ask('Which System Is It?', folder, S.boot.allSystems.map(([id, name]) => [name, id]).concat([['Cancel', null]]));
  if (!sys) return;
  await post('assign', { path: folder, sys }); toast('Scanning ' + folder + '…');
}
async function uninstall() {
  const yes = await ask('Uninstall Jollycade?', 'Removes the Start menu shortcut and the startup entry' + (S.boot.polycade ? ', and puts Polycade back at boot' : '') + '. Your games, saves and the Jollycade folder stay where they are.', [['Cancel', 0], ['Uninstall', 1]]);
  if (yes) { showPlaying('Uninstalling…', 'You can delete the Jollycade folder afterwards.'); post('uninstall'); }
}

/* ---------- settings ---------- */
/* ---------- a newer Jollycade ---------- */
const dayFmt = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' });
// updateNow asks, then has Jollycade download the new version, swap itself and restart
async function updateNow(u) {
  const notes = (u.notes || []).map(n => '• ' + n).join('\n');
  const sub = (notes ? notes + '\n\n' : '') + 'Jollycade downloads it, installs it and restarts by itself. Games, saves and settings stay as they are. The version in use now is kept in the backup folder, in place of the one before it.';
  if (!(await ask('Update to Jollycade ' + u.version + '?', sub, [['Later', 0], ['Update', 1]]))) return false;
  if (!(await unlock())) return false;
  const r = await post('upinstall').catch(() => ({ ok: false, error: 'Jollycade is not answering.' }));
  if (!r.ok) { toast(r.error, true); return false; }
  toast('Downloading Jollycade ' + u.version + '…'); return true;
}
// What's New: this version's notes, read from the README built into the exe. Shown once after an update, and from Settings.
async function showWhatsNew(updated) {
  const w = await (updated ? post('whatsnew', { seen: 1 }) : api('whatsnew')).catch(() => null); if (!w) return;
  if (!w.items.length && !w.intro) { toast((updated ? 'Updated to Jollycade ' : 'Jollycade ') + w.version); return; }
  return new Promise(resolve => {
    const dlg = el('div', 'dialog wn'); dlg.append(el('h2', '', (updated ? 'Updated to Jollycade ' : 'New in Jollycade ') + w.version));
    if (w.intro) dlg.append(el('p', 'sub', w.intro));
    const list = el('dl', 'wn-list'); for (const [k, v] of w.items) list.append(el('dt', '', k), el('dd', '', v)); dlg.append(list);
    const btns = el('div', 'btns'), b = el('button', 'btn'); b.append(el('span', 'lbl', 'OK')); btns.append(b); dlg.append(btns);
    const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'What is new in this version');
    let o; const done = () => { popOverlay(o); resolve(); };
    b.onclick = done; o = pushOverlay(wrap, { onBack: done });
  });
}
// the notice: shown once for each new version, and only while the menu is idle. Settings > General keeps the button.
let updT = 0;
function updateNotice() {
  clearTimeout(updT);
  const u = S.boot && S.boot.update; if (!u || !u.version || !u.can || u.busy || u.told === u.version) return;
  if (S.session || S.tool || saver || S.stack.length || S.boot.state.setup) { updT = setTimeout(async () => { await loadBoot().catch(() => {}); updateNotice(); }, 60000); return; }
  u.told = u.version; post('upcheck', { told: u.version }).catch(() => {});
  updateNow(u);
}

const SECTIONS = [['general', 'General'], ['savers', 'Screensavers'], ['games', 'Games'], ['emus', 'Emulators'], ['pad', 'Controller']];
let prevT = 0, padT = 0, secTok = 0;
async function showSettings(keep) {
  S.zone = 'settings'; if (!keep) { S.setSec = 0; S.setCol = 0; S.setSel = 0; } S.kind = 'settings'; S.rows = []; S.lastKey = 'settings';
  scroller.hidden = true; bar.hidden = true; $('#empty').hidden = true; moveTiles();
  $('#viewTitle').textContent = 'Settings'; $('#viewCount').textContent = '';
  sideBtns.forEach(b => b.classList.toggle('current', b.dataset.view === 'settings'));
  const box = $('#settings'); box.hidden = false;
  if (!$('.set-nav', box)) {
    const nav = el('nav', 'set-nav'); nav.setAttribute('aria-label', 'Settings sections');
    SECTIONS.forEach(([, name], i) => { const t = el('button', 'set-tab', name); t.onclick = () => { S.zone = 'settings'; S.setCol = 1; S.setSel = 0; if (S.setSec === i && S.secShown === i) applyFocus(); else { S.setSec = i; renderSection(); } }; nav.append(t); });
    const pane = el('div', 'set-pane');
    pane.addEventListener('click', e => { const t = e.target.closest('button'); if (!t) return; const i = paneItems().indexOf(t); if (i >= 0) { S.zone = 'settings'; S.setCol = 1; S.setSel = i; } }, true);
    box.replaceChildren(nav, pane);
  }
  await renderSection();
}
const paneItems = () => [...document.querySelectorAll('#settings .set-pane button:not([disabled])')];
const SAVER_SRC = { folder: 'your own files', polycade: 'what Polycade has now', games: 'game previews', gallery: 'the one you picked', scenes: 'Jollycade\'s own' };
async function renderSection() {
  clearTimeout(prevT); S.onSetFocus = null; const tok = ++secTok;
  const id = SECTIONS[S.setSec][0], pane = $('#settings .set-pane');
  document.querySelectorAll('#settings .set-tab').forEach((t, i) => { t.classList.toggle('current', i === S.setSec); if (i === S.setSec) t.setAttribute('aria-current', 'true'); else t.removeAttribute('aria-current'); });
  await loadBoot(); const b = S.boot;
  const left = el('div', 'set-col'), right = el('div', 'set-col');
  const group = title => { if (title) left.append(el('h2', '', title)); const g = el('div', 'btns'); left.append(g); return g; };
  let btns = group('');
  const add = (label, small, fn) => { const x = el('button', 'btn'); x.append(el('span', 'lbl', label)); if (small) x.append(el('small', '', small)); x.onclick = fn; btns.append(x); return x; };
  const again = () => { if (S.view === 'settings') renderSection(); };
  const open = what => async () => { const r = await post('open', { what }); if (!r.ok) toast(r.error, true); };
  const reset = (what, title, sub) => async () => {
    if (!(await ask(title, sub, [['Cancel', 0], ['Reset', 1]]))) return;
    const r = await post('reset', { what }); if (r.ok) await ask('Done', r.msg, [['OK', 1]]); else toast(r.error, true); again();
  };
  const note = (to, text) => to.append(el('p', 'note', text));

  if (id === 'general') {
    add('Start With Windows', b.autostart ? 'on' : 'off', async () => { await post('autostart', { on: b.autostart ? 0 : 1 }); again(); });
    add('Menu Sounds', b.state.sounds ? 'on' : 'off', async () => { await post('pref', { sounds: b.state.sounds ? 0 : 1 }); again(); });
    add('Lock', b.state.lock ? 'on' : 'off', async () => { await setLock(!b.state.lock); again(); });
    add('Trackball Navigation', b.state.trackball ? 'on' : 'off', async () => {
      if (!b.state.trackball && !(await ask('Use a Trackball or Spinner?', 'Rolling it moves through the menus, the left button selects and the right button goes back. While this is on, the mouse pointer is hidden inside Jollycade.', [['Cancel', 0], ['Turn On', 1]]))) return;
      await post('pref', { trackball: b.state.trackball ? 0 : 1 }); again();
    });
    btns = group('Updates');
    const u = b.update;
    if (u.version) add('Update to ' + u.version, u.busy ? 'working' : 'ready', async () => { if (!u.busy) await updateNow(u); again(); });
    add('Check for Updates', u.checked ? 'checked ' + dayFmt.format(new Date(u.checked * 1000)) : 'not checked yet', async () => {
      toast('Checking…'); const r = await post('upcheck', { check: 1 }).catch(() => ({ ok: false, error: 'Jollycade is not answering.' }));
      if (!r.ok) toast(r.error, true); else toast(r.update.version ? 'Jollycade ' + r.update.version + ' is available' : 'Jollycade ' + b.version + ' is the newest version');
      again();
    });
    add('Weekly Update Check', u.auto ? 'on' : 'off', async () => { await post('upcheck', { auto: u.auto ? 0 : 1 }); again(); });
    btns = group('Lights');
    add('Cabinet Lights', '', async () => { await cabinetLights(); again(); });
    if (b.polycade) add('Keyboard Lights', '', keyboardLights); // the Polycade keyboard's own shortcuts
    btns = group('Windows');
    add('Wi-Fi Settings', '', open('wifi')); add('Sound Settings', '', open('sound')); add('Display Settings', '', open('display')); add('Windows Update', '', open('update'));
    btns = group('Power');
    add('Restart Cabinet', '', async () => { if (await ask('Restart the cabinet?', 'Windows restarts in five seconds.', [['Cancel', 0], ['Restart', 1]])) post('power', { what: 'restart' }); });
    add('Shut Down Cabinet', '', async () => { if (await ask('Shut the cabinet down?', 'Windows shuts down in five seconds.', [['Cancel', 0], ['Shut Down', 1]])) post('power', { what: 'off' }); });
    add('Exit to Windows', '', () => post('quit'));
    right.append(el('h2', '', 'About'));
    note(right, b.polycade ? `Jollycade ${b.version}, set up for a Polycade. It reads Polycade's own screensavers, menu tune and platform logos in place and never changes Polycade's files.` : `Jollycade ${b.version}, set up for a PC cabinet. Its emulators, screensavers and menu sounds are its own.`);
    note(right, 'The Windows pages open on top of Jollycade and need a mouse or keyboard. Close them to come back.');
    note(right, u.auto ? 'Jollycade looks for a newer version about once a week and tells you when there is one. Nothing is installed until you choose Update.' : 'The weekly update check is off. Check for Updates still looks when you ask.');
    const g2 = el('div', 'btns'); right.append(g2); btns = g2;
    add('What\'s New', b.version, () => showWhatsNew(false)); add('Open Jollycade Folder', '', open('arcade')); add('Open Backup Folder', '', open('backup')); add('Uninstall', '', uninstall);
  }

  else if (id === 'savers') {
    const r = await api('savers').catch(() => ({ list: [], error: 'Jollycade is not answering.' })); if (tok !== secTok) return;
    const mq = b.marqueeDisplay ? await api('marquees').catch(() => ({ list: [], error: 'Jollycade is not answering.' })) : null; if (tok !== secTok) return;
    btns.classList.add('set-bar');
    add('Starts After', r.minutes ? r.minutes + ' min' : 'never', async () => {
      const m = await choose('Screensaver Starts After', 'How long the menu sits untouched before the screensaver comes on.',
        [[1, '1 minute'], [3, '3 minutes'], [5, '5 minutes'], [10, '10 minutes'], [15, '15 minutes'], [30, '30 minutes'], [0, 'Never', 'The menu stays on screen.']].map(x => [x[1], x[0], x[2]]), r.minutes);
      if (m === undefined) return;
      await post('pref', { saver: m }); await loadBoot(); armIdle(); again();
    });
    add('Attract Mode', r.attract ? 'on' : 'off', async () => { await post('pref', { attract: r.attract ? 0 : 1 }); armIdle(); again(); });
    if (r.attract) add('Attract Speed', { slow: 'slow', fast: 'fast' }[b.state.attractSpeed] || 'normal', async () => {
      const v = await choose('Attract Speed', 'How long attract mode stays on each game.', [['Slow', 'slow', 'Longer on each game.'], ['Normal', 'normal'], ['Fast', 'fast', 'Moves on sooner.']], b.state.attractSpeed || 'normal');
      if (v === undefined) return;
      await post('pref', { attractSpeed: v }); again();
    });
    add('Preview Now', '', () => startSaver(true));
    if (b.marqueeDisplay) add('Marquee Display', b.marqueeOn ? 'on' : 'off', async () => { await post('pref', { marquee: b.marqueeOn ? 0 : 1 }); again(); });
    if (b.marqueeDisplay) add('Game Marquees', b.state.marqueeFill ? 'fill the screen' : 'with a border', async () => { await post('pref', { marqueeFill: b.state.marqueeFill ? 0 : 1 }); again(); });
    const missing = r.list.filter(x => !x.have).length + (mq ? mq.list.filter(x => !x.have).length : 0);
    if (r.busy || missing) add('Download All', r.busy ? 'working' : missing + ' to go', async () => { if (!r.busy) { await post('prefetch'); toast('Downloading every screensaver…'); } });
    const stat = el('p', 'note', r.busy ? r.busyMsg : ''); stat.id = 'preStat'; stat.hidden = !r.busy; stat.setAttribute('aria-live', 'polite'); left.append(stat);
    if (r.attract) note(left, 'Attract Mode is on, so it plays in place of the screensaver chosen here. Turn it off to use this one.');
    // a grid of tiles, the one in use first
    const grid = (title, tiles) => {
      left.append(el('h2', '', title)); const g = el('div', 'sgrid'); left.append(g);
      tiles.sort((x, y) => (y.on ? 1 : 0) - (x.on ? 1 : 0));
      for (const t of tiles) {
        const x = el('button', 'stile' + (t.on ? ' on' : '')); if (t.on) x.setAttribute('aria-pressed', 'true');
        const th = el('div', 'sthumb');
        if (t.src) {
          const m = el(t.kind === 'image' ? 'img' : 'video'); m.alt = '';
          if (t.kind !== 'image') { m.muted = true; m.loop = true; m.playsInline = true; m.preload = 'metadata'; }
          m.onerror = () => th.replaceChildren(el('span', 'slabel', t.title));
          th.append(m);
          if (t.kind === 'image') m.src = t.src; else nearView(m, () => { m.src = t.src + '#t=1'; }); // a video is only opened once its tile is near the screen
        } else if (t.scene) { const cv = el('canvas'); cv._scene = t.scene; th.append(cv); nearView(cv, () => runScene(cv, t.scene, true)); } // a still of it; the tile in focus moves
        else th.append(el('span', 'slabel', t.label || t.title));
        if (t.on) th.append(el('span', 'sbadge', 'In Use'));
        const cap = el('div', 'scap'); cap.append(el('span', 't', t.title)); if (t.small) cap.append(el('span', 's', t.small));
        x.append(th, cap); x.onclick = t.fn; g.append(x);
      }
    };
    const follow = fn => async () => { S.followPick = true; await fn(); };
    const setMode = mode => follow(async () => { await post('saverpick', { mode }); armIdle(); again(); });
    const tiles = [
      { title: 'Automatic', label: 'Auto', small: r.mode ? '' : SAVER_SRC[r.source] || '', on: !r.mode, fn: setMode('') },
      { title: 'Game Previews', label: 'Your Games', on: r.mode === 'games', fn: setMode('games') },
      { title: 'My Own Files', label: 'Your Files', small: r.own ? r.own + (r.own === 1 ? ' file' : ' files') : 'none yet', on: r.mode === 'folder', fn: async () => {
        if (r.own) return setMode('folder')();
        if (await ask('No Files Yet', `Put videos or pictures in ${r.folder}, then choose this again.`, [['OK', 0], ['Open Folder', 1]])) open('screensaver')();
      } },
    ];
    // Jollycade's own, drawn by the menu: all of them in turn, or one
    const pickScene = id => follow(async () => { await post('saverpick', { mode: 'scene', scene: id }); armIdle(); again(); });
    tiles.push({ title: 'Jollycade Mix', label: 'All Five', small: 'each in turn', scene: 'grid', on: r.mode === 'scene' && !r.scene, fn: pickScene('') });
    for (const sc of r.scenes) tiles.push({ title: sc.title, scene: sc.id, on: r.mode === 'scene' && r.scene === sc.id, fn: pickScene(sc.id) });
    if (r.polycadeNow) tiles.push({ title: 'Polycade\'s Current One', label: 'From Polycade', on: r.mode === 'current', fn: setMode('current') });
    for (const it of r.list) tiles.push({ title: it.title, small: it.have ? (it.count > 1 ? it.count + ' clips' : '') : 'not downloaded', src: it.preview, kind: it.kind, on: r.mode === 'polycade' && r.id === it.id,
      fn: follow(async () => { const res = await post('saverpick', { mode: 'polycade', id: it.id }); if (!res.ok) return toast(res.error, true); if (!it.have) toast('Downloading ' + it.title + '…'); }) });
    grid('Screensavers', tiles);
    if (r.error) note(left, r.error + ' The other choices still work.');
    else if (r.polycade && !r.list.length) note(left, 'Polycade\'s gallery came back empty.');
    if (mq) { // decal sets for the marquee display: only on cabinets that have one
      const mt = [{ title: 'Jollycade Sign', label: 'Jollycade', on: !mq.id, fn: follow(async () => { const res = await post('marqpick', { id: 0 }); if (!res.ok) toast(res.error, true); else again(); }) }];
      for (const it of mq.list) mt.push({ title: it.title, small: it.have ? (it.count > 1 ? it.count + ' pieces' : '') : 'not downloaded', src: it.preview, kind: it.kind, on: mq.id === it.id,
        fn: follow(async () => { const res = await post('marqpick', { id: it.id }); if (!res.ok) return toast(res.error, true); if (!it.have) toast('Downloading ' + it.title + '…'); }) });
      grid('Marquee Artwork', mt);
      if (mq.error) note(left, mq.error);
    }
    // the tile in focus plays; the rest sit on a still frame
    S.onSetFocus = x => {
      for (const v of pane.querySelectorAll('.stile video')) { if (x && x.contains(v)) v.play().catch(() => {}); else if (!v.paused) v.pause(); }
      for (const cv of pane.querySelectorAll('.stile canvas')) { const on = !!(x && x.contains(cv)); if (on === !!cv._stop) continue; if (on) cv._stop = runScene(cv, cv._scene); else { cv._stop(); cv._stop = null; } }
    };
  }

  else if (id === 'games') {
    const h = await api('health'); if (tok !== secTok) return;
    add('ROM Folder', b.romRoots[0] || 'not set', async () => { const p = await pickFolder(b.romRoots[0] || ''); if (p) { await post('roms', { set: p }); toast('Scanning ' + p + '…'); } });
    add('Scan for Games', nf.format(b.total) + ' files', async () => { await post('rescan'); toast('Scanning ' + b.romRoots.join(', ') + '…'); });
    if (h.unknownFolders.length) add('Assign Folders', h.unknownFolders.length + ' not recognised', assignFolders);
    add(S.allVersions ? 'Hide Duplicates' : 'Show All Versions', nf.format(b.unique) + ' unique games', async () => { S.allVersions = !S.allVersions; await post('pref', { allVersions: S.allVersions ? 1 : 0 }); again(); });
    if (b.romRoots.length) add('Open ROM Folder', '', open('roms'));
    btns = group('Artwork');
    add('Art Folder', b.artFolder || 'none', async () => {
      const what = b.artFolder ? await ask('Art Folder', b.artFolder, [['Choose Another Folder', 'pick'], ['Stop Using It', 'none', 'the files stay'], ['Cancel', null]]) : 'pick';
      if (!what) return;
      const p = what === 'none' ? '' : await pickFolder(b.artFolder, true); if (p === null) return;
      const r = await post('artfolder', { set: p }); if (r.ok) { toast(p ? 'Looking for art in ' + p + '…' : 'Art folder no longer used'); again(); }
    });
    add('Download Box Art', b.state.art ? 'on' : 'off', async () => { await post('pref', { art: b.state.art ? 0 : 1 }); again(); });
    const fa = await api('findart'); if (tok !== secTok) return;
    const count = (n, one, many) => n ? nf.format(n) + ' ' + (n === 1 ? one : many) : '';
    const wants = [count(fa.marquees, 'marquee', 'marquees'), count(fa.images, 'picture', 'pictures'), count(fa.bezels, 'bezel', 'bezels')].filter(Boolean).join(', ');
    const where = [fa.artcade ? 'Artcade' : '', fa.key ? 'SteamGridDB' : ''].filter(Boolean).join(', then ');
    add('Find Missing Art', fa.busy ? 'working' : !where ? 'needs a key' : wants ? wants + ' to look up' : 'nothing to look up', async () => {
      if (fa.busy) {
        if (await ask('Find Missing Art', 'Still looking. What has been found so far is kept, and the rest can be looked up another time.', [['Keep Looking', 0], ['Stop', 1]])) { await post('findart', { stop: 1 }); toast('Stopping after this game…'); }
        return;
      }
      if (!where) {
        if (await ask('Find Missing Art', 'This looks up marquees and tile pictures on SteamGridDB, with a free key of your own. Make a free account at steamgriddb.com and copy your API key from Preferences, API. Then choose SteamGridDB Key and type or paste it in. Artcade Art, below, is another source that needs no key.', [['OK', 0], ['Enter the Key', 1]]) && await openKey()) again();
        return;
      }
      if (!wants) return toast(`Nothing to look up. A game ${where.replace(', then ', ' or ')} had nothing for is asked about again after 30 days.`);
      // SteamGridDB takes about three quarters of a second a game (27 games took 20 seconds on a cabinet); Artcade is read once, then fetches only what it has
      const games = fa.key ? Math.max(fa.marquees, fa.images) : 0, mins = games * 0.75 / 60;
      const long = mins >= 90 ? ` That is about ${Math.round(mins / 60)} hours for a library this size. It runs in the background, and choosing Find Missing Art again stops it.` : mins >= 3 ? ` That is about ${Math.round(mins)} minutes. It runs in the background, and choosing Find Missing Art again stops it.` : '';
      if (!(await ask('Find Missing Art?', `Looks up ${wants} on ${where}. What is found only fills gaps: art you already have is never replaced.${long}`, [['Cancel', 0], ['Find Art', 1]]))) return;
      const r = await post('findart', { go: 1 }); toast(r.ok ? 'Looking for art…' : r.error, !r.ok); again();
    });
    add('SteamGridDB Key', fa.key ? 'saved' : 'none', async () => {
      if (fa.busy) return toast('Find Missing Art is using the key. Stop it first.');
      if (fa.key && !(await ask('SteamGridDB Key', 'A key is saved and Find Missing Art is ready. A new one takes its place once SteamGridDB has accepted it.', [['Keep It', 0], ['Enter a New Key', 1]]))) return;
      if (await openKey()) again();
    });
    add('Artcade Art', fa.artcade ? 'on' : 'off', async () => {
      if (!fa.artcade && !(await ask('Use Artcade?', 'Artcade is a collection of arcade marquees, bezels and tile pictures shared by Polycade owners. Other owners run it, not Jollycade or Polycade, and its art is not checked. With it on, Find Missing Art looks there first, by exact MAME set name, then on SteamGridDB.', [['Cancel', 0], ['Turn On', 1]]))) return;
      await post('findart', { artcade: fa.artcade ? 0 : 1 }); again();
    });
    const fst = el('p', 'note', fa.busy ? fa.msg : ''); fst.id = 'findStat'; fst.hidden = !fa.busy; fst.setAttribute('aria-live', 'polite'); left.append(fst);
    add('Tile Pictures', b.state.tileFill ? 'fill the tile' : 'whole picture', async () => { await post('pref', { tileFill: b.state.tileFill ? 0 : 1 }); again(); });
    add('Moving Tiles', { one: 'highlighted game', all: 'every game' }[b.state.tileMotion] || 'off', async () => {
      const v = await choose('Moving Tiles', 'Which tiles play moving art from your Art Folder. A game without any plays its preview clip while it is highlighted.', [
        ['Off', 'off', 'Every tile is still.'],
        ['Highlighted Game', 'one', 'Only the one you stop on.'],
        ['Every Game', 'all', 'All moving art on screen.']], b.state.tileMotion || 'off');
      if (v === undefined) return;
      await post('pref', { tileMotion: v }); await loadBoot(); moveTiles(); again(); // the owner may be back on the list already
    });
    const ex = await api('extras'); if (tok !== secTok) return;
    btns = group('Hidden');
    add('Show or Hide Systems', ex.hiddenSystems ? ex.hiddenSystems + ' hidden' : '', async () => { await hideSystems(); again(); });
    add('Hidden Games', ex.hiddenGames ? String(ex.hiddenGames) : 'none', async () => { await hiddenList(); again(); });
    right.append(el('h2', '', 'How to Add Games'));
    note(right, `Drop the files into the matching system folder under ${b.romRoots.join(', ') || 'your ROM folder'}, then choose Scan for Games. A folder Jollycade does not recognise shows up under Assign Folders.`);
    note(right, 'Nothing is ever deleted. Extra regional copies of a game are hidden, and Show All Versions brings them back.');
    note(right, 'Steam, Xbox and GOG games installed on this PC are listed automatically.');
    note(right, 'To hide one game, open it and choose More, then Hide This Game.');
    if (h.unknownFolders.length) note(right, 'Folders not recognised: ' + h.unknownFolders.join(', ') + '.');
    right.append(el('h2', '', 'Where Art Comes From'));
    note(right, 'Each game shows the first art found: your Art Folder, then artwork next to the ROMs (gamelist.xml)' + (b.polycade ? ', then Polycade\'s own.' : ', then what Find Missing Art has found.'));
    note(right, 'What is still missing can be downloaded. Download Box Art fetches console covers as you browse. Find Missing Art looks up marquees and tile pictures on SteamGridDB, with your own free key. Downloads only fill gaps, and the two never fetch for the same game.');
    note(right, 'Artcade Art, off unless you turn it on, adds a collection of arcade marquees, bezels and tile pictures shared by Polycade owners. Find Missing Art looks there before SteamGridDB.');
    if (b.marqueeDisplay) note(right, 'The marquee display shows the marquee of the game that is up. Between games it shows the set chosen in Screensavers, Marquee Artwork.');
  }

  else if (id === 'emus') {
    const h = await api('health'); if (tok !== secTok) return; S.health = h;
    add('Update Emulators', h.missingCores.length ? h.missingCores.length + ' cores missing' : '', async () => { const r = await post('update'); toast(r.ok ? 'Downloading RetroArch, missing cores and OpenBOR…' : r.error, !r.ok); });
    const ex = await api('extras'); if (tok !== secTok) return;
    btns = group('Picture');
    const haveCrt = ex.crtLight || ex.crtHeavy;
    add('CRT Look', haveCrt ? ex.crt || 'off' : 'needs shaders', async () => {
      if (!haveCrt) return toast('Update Emulators downloads the CRT shaders. Then choose this again.');
      const v = await choose('CRT Look', 'Makes console and arcade games look as they did on a tube TV. From the next game.',
        [['Off', 'off', 'The plain, sharp picture.'], ['Light', 'light', 'Soft scanlines. Easy on a small PC.'], ['Heavy', 'heavy', 'Curved glass, glow and a shadow mask. Asks more of the graphics chip.']], ex.crt || 'off');
      if (v === undefined) return;
      await post('pref', { crt: v }); again();
    });
    // How hard Switch games are run: picked from this PC's processor and graphics, or by the owner.
    add('Switch Game Detail', ex.detail, async () => {
      const hw = ex.hardware, was = ex.detail.split(' ')[0];
      const v = await choose('Switch Game Detail', 'How hard Switch games are run. Lower is smoother, higher is sharper. From the next Switch game.' + (hw.gpu ? ' This PC: ' + hw.gpu + '.' : ''), [
        ['Auto', 'auto', 'Jollycade picks from this PC\'s processor and graphics' + (was === 'auto' ? ': ' + ex.detail.replace(/^auto \((.*)\)$/, '$1') + ' here.' : '.')],
        ['Fastest', 'fastest', 'Half resolution, scaled up. For when Fast still lags.'],
        ['Fast', 'fast', 'Three quarters resolution, scaled up. For graphics built into the processor.'],
        ['Balanced', 'balanced', 'The Switch\'s own resolution. For a PC with a graphics card.'],
        ['Sharp', 'sharp', 'Twice the Switch\'s resolution. For a strong graphics card.'],
      ], was);
      if (v === undefined) return;
      await post('pref', { detail: v }); again();
    });
    btns = group('RetroAchievements');
    add('Achievements', ex.cheevos ? 'on' : 'off', async () => { await post('pref', { cheevos: ex.cheevos ? 0 : 1 }); again(); });
    if (ex.cheevos) {
      add('Hardcore Mode', ex.cheevosHard ? 'on' : 'off', async () => {
        if (!ex.cheevosHard && !(await ask('Turn Hardcore Mode On?', 'RetroAchievements hardcore mode switches off save states, Resume and rewind while a game runs.', [['Cancel', 0], ['Turn On', 1]]))) return;
        await post('pref', { cheevosHard: ex.cheevosHard ? 0 : 1 }); again();
      });
      add('Sign In', ex.cheevosUser || 'not signed in', async () => {
        if (!(await ask('Sign In to RetroAchievements', 'This opens RetroArch. Go to Settings, Achievements, and enter your RetroAchievements user name and password there. RetroArch keeps the sign-in. Press Exit to come back.', [['Cancel', 0], ['Open RetroArch', 1]]))) return;
        const r2 = await post('open', { what: 'retroarch' }); if (!r2.ok) toast(r2.error, true);
      });
    }
    btns = group('Reset');
    const kept = ' Nothing is deleted. The current files move to the backup folder.';
    add('Reset RetroArch', '', reset('retroarch', 'Reset RetroArch?', (b.polycade ? 'Puts RetroArch back to the settings Polycade shipped, including controller maps.' : 'Puts RetroArch back to the settings it came with, including controller maps.') + kept));
    add('Reset MAME', '', reset('mame', 'Reset MAME?', 'Clears MAME\'s button settings, DIP switches and high scores.' + kept));
    add('Reset Controller Maps', '', reset('maps', 'Reset Controller Maps?', (b.polycade ? 'Puts the per-game and per-system button maps back to Polycade\'s.' : 'Clears the per-game and per-system button maps.') + ' Custom maps go with them.' + kept));
    add('Reset Save States', '', reset('states', 'Reset Save States?', 'Clears every save slot for every game.' + kept));
    right.append(el('h2', '', `Systems Ready to Play: ${h.ready} of ${h.total}`));
    const list = el('div', 'health');
    for (const sy of h.systems) {
      const r = el('div', 'h-row ' + (sy.ok ? 'ok' : 'bad'));
      const why = sy.ok ? (sy.core || '') : sy.problem ? sy.problem.replace(/^No emulator core installed for .*\(needs (.*)\)$/, 'needs core: $1') : 'needs BIOS: ' + sy.bios.join(', ');
      r.append(el('span', 'k', sy.ok ? 'Ready' : sy.copying ? 'Copying' : 'Setup'), el('span', 'n', sy.name), el('span', 'w', why)); list.append(r);
    }
    right.append(list);
    const wanting = h.systems.filter(sy => sy.needs && sy.needs.length);
    if (wanting.length) {
      btns = group('Needs a File From You');
      for (const sy of wanting) add(sy.name, sy.needs.map(n => n.file).join(', '), async () => {
        await showNeeds(sy.name, sy.id, sy.needs, async () => ((await api('health')).systems.find(x => x.id === sy.id) || { needs: [] }).needs);
        again();
      });
      note(right, 'Choose a system above for what its file is, where it goes, and a button that opens the folder.');
    }
    if (h.systems.some(sy => !sy.machine && sy.bios.length)) note(right, 'BIOS files go in ' + h.systemDir + '. They are copyrighted system ROMs, so Jollycade does not download them.');
    note(right, 'RetroArch is in ' + h.retroarchDir + '.');
  }

  else if (id === 'pad') {
    const h = await api('health'); if (tok !== secTok) return;
    add('Test the Controls', h.pads ? h.pads + ' connected' : 'none connected', padTest);
    add('Connect a Controller', 'Bluetooth', open('bluetooth'));
    add('Pair a Switch Pro Controller', 'hold its sync button', async () => { await post('padpair'); toast('Looking for it. Hold the small sync button on its top edge until its lights sweep.'); });
    add('Game Controllers', 'Windows', open('controllers'));
    add('Match My Controller', b.match.on ? 'on' : 'off', async () => { S.matchOff = false; await post('pref', { matchController: b.match.on ? 0 : 1 }); again(); });
    btns = group('Layout');
    add('Edit Button Layout', 'RetroArch menu', async () => { const r = await post('open', { what: 'retroarch' }); if (!r.ok) toast(r.error, true); });
    add('Reset Controller Maps', '', reset('maps', 'Reset Controller Maps?', (b.polycade ? 'Puts the per-game and per-system button maps back to Polycade\'s.' : 'Clears the per-game and per-system button maps.') + ' Custom maps go with them. Nothing is deleted. The current files move to the backup folder.'));
    right.append(el('h2', '', 'Connecting'));
    note(right, b.polycade ? 'The control panel plugs in over USB and shows up as an Xbox controller. If Test the Controls shows nothing, check that cable first.' : 'Xbox-style controllers and arcade encoders that show up as one work as they are, and so does a Switch Pro Controller. If Test the Controls shows nothing, check the cable first.');
    note(right, 'For a wireless pad, put it in pairing mode, choose Connect a Controller and add it in the Bluetooth page. Game Controllers is the Windows panel for checking and calibrating one. That page needs a mouse or keyboard.');
    right.append(el('h2', '', 'Match My Controller'));
    note(right, `While this is on, plugging in ${b.polycade ? 'the Yoke, the TeeOff trackball, the SpinFlight' : 'a yoke, trackball or spinner Jollycade knows,'} or a joystick panel leaves only the games that suit it in Games, and with two plugged in, the games that suit either. A button above the list brings the rest back. Joystick panels and Xbox 360 pads all look the same to Windows, so any of them brings the 4-way, 8-way, buttons-only, console and computer games. ` + (b.match.attached.length ? `Plugged in now: ${b.match.name}.` : 'None of them is plugged in now.'));
    right.append(el('h2', '', 'Changing a Layout'));
    note(right, 'Edit Button Layout opens RetroArch on its own menu. Go to Settings, Input, RetroPad Binds, Port 1 Controls. What you change there is saved. Press Exit to come back.');
    note(right, 'To change one game only, start it, open RetroArch\'s Quick Menu, Controls, then Manage Remap Files.');
  }

  if (tok !== secTok) return;
  S.secShown = S.setSec; pane.dataset.sec = id; pane.replaceChildren(...(id === 'savers' ? [left] : [left, right]));
  if (right.isConnected && right.offsetHeight < pane.clientHeight - 30) right.classList.add('pin'); // notes that fit stay put while a long list of choices scrolls
  if (S.followPick) { S.followPick = false; const i = paneItems().findIndex(x => x.classList.contains('on')); if (i >= 0 && S.setCol) S.setSel = i; } // the tile just chosen moved to the front: stay on it
  pane.scrollTop = 0; applyFocus(); hints();
}

/* the control panel, lit up as it is pressed */
const PAD_BTNS = [['A', 0x1000, 'g'], ['B', 0x2000, 'r'], ['X', 0x4000, 'b'], ['Y', 0x8000, 'y'], ['LB', 0x0100, 'o'], ['RB', 0x0200, 'p'], ['LT', 'lt', 'w'], ['RT', 'rt', 'w'], ['Select', 0x0020, ''], ['Start', 0x0010, ''], ['Exit', 0x0400, '']];
function padTest() {
  const dlg = el('div', 'dialog padtest'); dlg.append(el('h2', '', 'Test the Controls'), el('p', 'sub', 'Press anything. It lights up here when Windows sees it.'));
  const rows = el('div', 'pads'); dlg.append(rows, el('p', 'sub', 'Press Exit, or hold Select and Start, to finish.'));
  const wrap = el('div', 'ov dim'); wrap.append(dlg); wrap.setAttribute('role', 'dialog'); wrap.setAttribute('aria-label', 'Test the Controls');
  const views = [];
  for (let i = 0; i < 4; i++) {
    const row = el('div', 'pad'); row.hidden = true; row.append(el('strong', '', 'Player ' + (i + 1)));
    const stick = el('div', 'stick'); const dirs = {}; for (const d of ['up', 'left', 'right', 'down']) { dirs[d] = el('span', 'd ' + d, { up: '▲', left: '◀', right: '▶', down: '▼' }[d]); stick.append(dirs[d]); }
    const keys = el('div', 'pkeys'); const chips = PAD_BTNS.map(([name, , c]) => { const k = el('span', 'pkey ' + c, name); keys.append(k); return k; });
    row.append(stick, keys); rows.append(row); views.push({ row, dirs, chips });
  }
  const none = el('p', 'pad-none', 'No controller found. Check the control panel\'s USB cable.'); rows.append(none);
  let o; const close = () => { clearInterval(padT); padT = 0; popOverlay(o); };
  o = pushOverlay(wrap, { name: 'padtest', onKey: e => { if (e.key === 'Escape') { close(); return true; } return false; } }); o.onExit = close;
  const tick = async () => {
    const r = await api('pads').catch(() => null); if (!r || !o.node.isConnected) return;
    let any = false;
    r.pads.forEach((p, i) => {
      const v = views[i]; v.row.hidden = !p.on; if (!p.on) return; any = true;
      const d = { up: p.buttons & 1 || p.ly > 18000, down: p.buttons & 2 || p.ly < -18000, left: p.buttons & 4 || p.lx < -18000, right: p.buttons & 8 || p.lx > 18000 };
      for (const k in d) v.dirs[k].classList.toggle('lit', !!d[k]);
      PAD_BTNS.forEach(([, bit], j) => v.chips[j].classList.toggle('lit', typeof bit === 'string' ? p[bit] > 80 : !!(p.buttons & bit)));
    });
    none.hidden = any;
  };
  tick(); padT = setInterval(tick, 80);
}

/* ---------- stand-in drawings for systems that have no picture ---------- */
const svg = body => `<svg viewBox="0 0 64 48" aria-hidden="true">${body}</svg>`;
const GLYPH = {
  'col-random': svg('<rect x="12" y="6" width="40" height="36" rx="7"/><circle cx="23" cy="16" r="2.6"/><circle cx="41" cy="16" r="2.6"/><circle cx="32" cy="24" r="2.6"/><circle cx="23" cy="32" r="2.6"/><circle cx="41" cy="32" r="2.6"/>'),
  'col-players': svg('<circle cx="22" cy="14" r="7"/><path d="M8 42v-4a14 14 0 0 1 28 0v4"/><circle cx="45" cy="17" r="5.5"/><path d="M41 28.5a11.5 11.5 0 0 1 15 11V42"/>'),
  'col-beaten': svg('<path d="M20 6h24v12a12 12 0 0 1-24 0z"/><path d="M20 10h-8a8 8 0 0 0 9 9M44 10h8a8 8 0 0 1-9 9M32 30v7M22 42h20M26 37h12"/>'),
  'col-genre': svg('<path d="M8 12a4 4 0 0 1 4-4h16l6 6h18a4 4 0 0 1 4 4v20a4 4 0 0 1-4 4H12a4 4 0 0 1-4-4z"/><path d="M8 20h48"/>'),
  'ctl-4way': svg('<circle cx="32" cy="24" r="6.5"/><path d="M27 11l5-6 5 6M27 37l5 6 5-6M19 19l-6 5 6 5M45 19l6 5-6 5"/>'),
  'ctl-8way': svg('<circle cx="32" cy="24" r="6.5"/><path d="M28.5 9.5L32 5l3.5 4.5M28.5 38.5L32 43l3.5-4.5M17.5 20.5L13 24l4.5 3.5M46.5 20.5L51 24l-4.5 3.5M18.5 15.5v-5h5M40.5 10.5h5v5M18.5 32.5v5h5M40.5 37.5h5v-5"/>'),
  'ctl-buttons': svg('<circle cx="18" cy="17" r="6"/><circle cx="32" cy="13" r="6"/><circle cx="46" cy="13" r="6"/><circle cx="18" cy="34" r="6"/><circle cx="32" cy="30" r="6"/><circle cx="46" cy="30" r="6"/>'),
  'ctl-dual': svg('<rect x="7" y="32" width="50" height="10" rx="4"/><path d="M20 32V18M44 32V18"/><circle cx="20" cy="12" r="5.5"/><circle cx="44" cy="12" r="5.5"/>'),
  'ctl-flight8': svg('<path d="M28 34l-3-19a6 6 0 0 1 6-8h4a5 5 0 0 1 5 5l-2 22z"/><path d="M39 17h5l-1 6h-4.5M29 11.5h5"/><rect x="18" y="34" width="28" height="8" rx="3"/>'),
  'ctl-flight': svg('<path d="M28 31l-3-16a6 6 0 0 1 6-8h4a5 5 0 0 1 5 5l-2 19z"/><path d="M39 16h5l-1 5.5h-4.5M29 11.5h5"/><path d="M14 31a18 6.5 0 1 0 36 0"/><path d="M11 35l3-5 4.5 3.5M53 35l-3-5-4.5 3.5"/>'),
  'ctl-spinner': svg('<circle cx="32" cy="25" r="11"/><path d="M32 14v6"/><path d="M13.5 30a19 19 0 0 1 5-19M50.5 30a19 19 0 0 0-5-19"/><path d="M12.5 11.5l6-.5.5 6M51.5 11.5l-6-.5-.5 6"/>'),
  'ctl-trackball': svg('<circle cx="32" cy="22" r="14"/><path d="M8 34h9M47 34h9M8 34v8h48v-8M23 15c5 4 13 4 18 0M23 29c5-4 13-4 18 0"/>'),
  'ctl-yoke': svg('<path d="M14 8c-5 2-6 8-5 14l1 7c.5 3 5.5 3 6 0l1-5h30l1 5c.5 3 5.5 3 6 0l1-7c1-6 0-12-5-14-3-1-5 1-5 4v4H19v-4c0-3-2-5-5-4z"/><path d="M32 24v18M24 42h16"/><circle cx="32" cy="20" r="1.5"/>'),
  arcade: svg('<rect x="9" y="31" width="46" height="11" rx="4"/><path d="M23 31V17"/><circle cx="23" cy="11.5" r="5.5"/><path d="M35 31v-1.5a3.2 3.2 0 0 1 6.4 0V31M44.6 31v-1.5a3.2 3.2 0 0 1 6.4 0V31"/>'),
  console: svg('<path d="M18 13h28a12 12 0 0 1 11.6 15l-1.9 7.4a5.6 5.6 0 0 1-9.8 2.2L42 33H22l-3.9 4.6a5.6 5.6 0 0 1-9.8-2.2L6.4 28A12 12 0 0 1 18 13z"/><path d="M20 19.5v8M16 23.5h8"/><circle cx="42" cy="21" r="1.9"/><circle cx="47.5" cy="25.5" r="1.9"/>'),
  handheld: svg('<rect x="19" y="3" width="26" height="42" rx="4.5"/><rect x="23.5" y="8" width="17" height="13" rx="1.5"/><path d="M28 28v7M24.5 31.5h7"/><circle cx="39" cy="29" r="1.7"/><circle cx="36.5" cy="34.5" r="1.7"/>'),
  computer: svg('<rect x="12" y="5" width="40" height="26" rx="3"/><path d="M19 13l5 4-5 4M28 21h8"/><path d="M27 31v6M37 31v6M18 41.5h28"/>'),
  pc: svg('<rect x="9" y="7" width="46" height="34" rx="4"/><path d="M9 15.5h46"/><path d="M27.5 22.5v11l9.5-5.5z"/>'),
};

/* ---------- menu tones: one note of a tune per move, the way Polycade does it ---------- */
const BUILTIN_TUNE = 'C4 E4 G4 A4 G4 E4 D4 G4 A4 C5 A4 G4 E4 D4 C4 G3 A3 C4 D4 E4 G4 E4 D4 C4 A3 G3 A3 C4 E4 D4 C4 G3'.split(' ').map(note => ({ note, dur: 200 }));
const SEMI = { c: 0, d: 2, e: 4, f: 5, g: 7, a: 9, b: 11 };
let AC = null, tune = [], tuneI = -1, lastTone = 0;
function noteHz(n) {
  const m = /^([a-g])([#b]?)(-?\d)$/i.exec(n || ''); if (!m) return 0;
  const midi = SEMI[m[1].toLowerCase()] + (m[2] === '#' ? 1 : m[2] === 'b' ? -1 : 0) + 12 * (+m[3] + 1);
  return 440 * 2 ** ((midi - 69) / 12);
}
function tone() {
  if (!S.boot || !S.boot.state.sounds) return;
  const now = performance.now(); if (now - lastTone < 70) return; lastTone = now;
  try { AC = AC || new (window.AudioContext || window.webkitAudioContext)(); if (AC.state === 'suspended') AC.resume(); } catch { return; }
  const list = tune.length ? tune : BUILTIN_TUNE; tuneI = (tuneI + 1) % list.length;
  const n = list[tuneI], hz = noteHz(n.note); if (!hz) return;
  const t = AC.currentTime + 0.005, hold = Math.max(0.11, (n.dur || 200) / 1000), peak = 0.2;
  const o = AC.createOscillator(), g = AC.createGain();
  o.type = 'triangle'; o.frequency.value = hz;
  g.gain.setValueAtTime(0.0001, t); g.gain.exponentialRampToValueAtTime(peak, t + 0.005); g.gain.exponentialRampToValueAtTime(peak * 0.3, t + 0.105);
  g.gain.setValueAtTime(peak * 0.3, t + hold); g.gain.exponentialRampToValueAtTime(0.0001, t + hold + 0.5);
  o.connect(g).connect(AC.destination); o.start(t); o.stop(t + hold + 0.55);
}

/* ---------- screensaver ---------- */
let idleT = 0, saver = null;
function armIdle() { clearTimeout(idleT); const m = S.boot ? S.boot.state.saver : 0; if (m) idleT = setTimeout(startSaver, m * 60000); }
function poke(why) { if (saver) { stopSaver(why); return true; } armIdle(); return false; }
async function startSaver() {
  if (saver || S.session || S.tool || S.stack.some(o => o.lock)) { armIdle(); return; }
  const r = await api('saver').catch(() => null);
  if (!r || !r.items.length || saver || S.session) { armIdle(); return; }
  const node = el('div', 'saver'); node.setAttribute('aria-hidden', 'true'); document.body.append(node);
  saver = { node, items: r.items, i: -1, t: 0, own: r.source !== 'games', attract: r.source === 'attract', at: Date.now() };
  moveTiles();
  if (saver.attract) buildAttract(saver);
  post('log', { m: `screensaver started (${r.source}, ${r.items.length} ${r.items.length === 1 ? 'item' : 'items'})` }).catch(() => {});
  nextSaver();
}
function nextSaver() {
  const s = saver; if (!s) return; clearTimeout(s.t);
  if (s.attract) return stepAttract(s);
  s.i = (s.i + 1) % s.items.length; const it = s.items[s.i], one = s.items.length === 1;
  const frame = el('div', 'saver-frame' + (s.own ? '' : ' game'));
  s.stopScene?.(); s.stopScene = null;
  if (it.kind === 'scene') { // one of Jollycade's own: drawn here, a minute and a half each when there are several
    const cv = el('canvas', 'scene'); frame.append(cv); s.node.replaceChildren(frame);
    s.stopScene = runScene(cv, it.scene); if (!one) s.t = setTimeout(nextSaver, 90000);
    return;
  }
  let m;
  if (it.kind === 'video') {
    m = el('video'); m.muted = true; m.autoplay = true; m.playsInline = true; m.loop = one; m.src = it.src;
    m.onended = () => { if (saver === s) nextSaver(); };
    if (!one) s.t = setTimeout(nextSaver, s.own ? 600000 : 45000);
  } else { m = new Image(); m.alt = ''; m.src = it.src; if (!one) s.t = setTimeout(nextSaver, 12000); }
  m.onerror = () => { if (saver === s && !one) nextSaver(); };
  frame.append(m);
  if (it.title) { const cap = el('div', 'saver-cap'); cap.append(el('strong', '', it.title), el('span', '', it.sys)); frame.append(cap); }
  s.node.replaceChildren(frame);
}
/* ---------- Jollycade's own screensavers ----------
   Drawn here, on a canvas, so they ship inside the program and cost no download and no disk. Each
   scene is given a 2D context and returns a function that draws one frame: t is seconds since it
   started, w and h the canvas size in pixels. Nothing in them is copied from anywhere. */
const SCENES = {
  // stars streaming past, faster toward the edges
  warp(c) {
    const N = 700, star = () => ({ x: Math.random() * 2 - 1, y: Math.random() * 2 - 1, z: 0.15 + Math.random() * 0.85, hue: 190 + Math.random() * 90 });
    const s = Array.from({ length: N }, star);
    let last = 0;
    return (t, w, h) => {
      const dt = Math.min(0.05, t - last); last = t;
      c.fillStyle = 'rgba(2,3,14,.3)'; c.fillRect(0, 0, w, h);
      const cx = w / 2, cy = h / 2, f = Math.max(w, h) * 0.5, speed = 0.3 + 0.12 * Math.sin(t * 0.2);
      c.lineCap = 'round';
      for (let i = 0; i < N; i++) {
        const p = s[i], z0 = p.z; p.z -= dt * speed * (0.4 + p.z);
        const x1 = cx + p.x / p.z * f, y1 = cy + p.y / p.z * f;
        if (p.z <= 0.03 || x1 < -50 || x1 > w + 50 || y1 < -50 || y1 > h + 50) { s[i] = star(); s[i].z = 1; continue; }
        const x0 = cx + p.x / z0 * f, y0 = cy + p.y / z0 * f, a = 1 - p.z, lw = (0.9 + a * 2.6) * (h / 720);
        c.strokeStyle = `hsla(${p.hue},95%,${72 + a * 24}%,${0.45 + a * 0.55})`; c.lineWidth = lw;
        c.beginPath(); c.moveTo(x0, y0); c.lineTo(x1 + 0.01, y1); c.stroke();
      }
    };
  },
  // a striped sun going down behind hills, over a grid that rolls toward you
  grid(c) {
    const ridge = Array.from({ length: 49 }, (_, i) => 0.25 + 0.75 * Math.abs(Math.sin(i * 1.7) * Math.cos(i * 0.61)));
    return (t, w, h) => {
      const hz = h * 0.56, sky = c.createLinearGradient(0, 0, 0, hz);
      sky.addColorStop(0, '#07021f'); sky.addColorStop(0.6, '#2a0845'); sky.addColorStop(1, '#ff3d81');
      c.fillStyle = sky; c.fillRect(0, 0, w, hz);
      const r = h * 0.24, sx = w / 2, sy = hz - r * 0.35, sun = c.createLinearGradient(0, sy - r, 0, sy + r);
      sun.addColorStop(0, '#ffe66d'); sun.addColorStop(0.55, '#ff8a3d'); sun.addColorStop(1, '#ff2d95');
      c.save(); c.beginPath(); c.rect(0, 0, w, hz); c.clip();
      c.fillStyle = sun; c.beginPath(); c.arc(sx, sy, r, 0, 6.2832); c.fill();
      c.fillStyle = '#2a0845'; // the stripes slide down the sun and thicken
      for (let i = 0; i < 7; i++) { const k = ((i + t * 0.12) % 7) / 7, y = sy - r * 0.15 + k * r * 1.2; c.fillRect(sx - r, y, r * 2, 1 + k * r * 0.085); }
      c.fillStyle = '#120327'; c.beginPath(); c.moveTo(0, hz);
      for (let i = 0; i < ridge.length; i++) { const x = i / (ridge.length - 1) * w, edge = Math.min(1, Math.abs(x - sx) / (w * 0.42)); c.lineTo(x, hz - ridge[i] * h * 0.11 * (0.2 + edge)); }
      c.lineTo(w, hz); c.fill(); c.restore();
      const gr = c.createLinearGradient(0, hz, 0, h); gr.addColorStop(0, '#1b0638'); gr.addColorStop(1, '#05010f');
      c.fillStyle = gr; c.fillRect(0, hz, w, h - hz);
      c.strokeStyle = 'rgba(64,224,255,.85)'; c.lineWidth = Math.max(1, h / 540); c.beginPath();
      for (let i = -14; i <= 14; i++) { c.moveTo(sx + i * w * 0.012, hz); c.lineTo(sx + i * w * 0.2, h); }
      for (let i = 0; i < 16; i++) { const k = ((i + t * 0.8) % 16) / 16, y = hz + (h - hz) * k * k; c.moveTo(0, y); c.lineTo(w, y); }
      c.stroke();
      const glow = c.createLinearGradient(0, hz - h * 0.02, 0, hz + h * 0.06); glow.addColorStop(0, 'rgba(255,61,129,0)'); glow.addColorStop(0.3, 'rgba(255,61,129,.55)'); glow.addColorStop(1, 'rgba(255,61,129,0)');
      c.fillStyle = glow; c.fillRect(0, hz - h * 0.02, w, h * 0.08);
    };
  },
  // slow rolling color, worked out small and stretched over the screen
  plasma(c) {
    const W = 128, H = 72, off = document.createElement('canvas'); off.width = W; off.height = H;
    const oc = off.getContext('2d'), img = oc.createImageData(W, H), d = img.data;
    return (t, w, h) => {
      const a = t * 0.35;
      for (let y = 0, o = 0; y < H; y++) for (let x = 0; x < W; x++, o += 4) {
        const u = x / W, v = y / H;
        const p = Math.sin(u * 7 + a) + Math.sin((v * 6 - a * 0.8)) + Math.sin((u + v) * 5 + a * 0.6) + Math.sin(Math.hypot(u - 0.5 + 0.3 * Math.sin(a * 0.5), v - 0.5 + 0.3 * Math.cos(a * 0.4)) * 11);
        const k = p * 1.3 + a; d[o] = 105 + 105 * Math.sin(k); d[o + 1] = 40 + 40 * Math.sin(k + 2.4); d[o + 2] = 140 + 100 * Math.sin(k + 4.4); d[o + 3] = 255;
      }
      oc.putImageData(img, 0, 0); c.imageSmoothingEnabled = true; c.imageSmoothingQuality = 'high'; c.drawImage(off, 0, 0, w, h);
    };
  },
  // wireframe shapes turning in the dark, the way a vector screen draws them
  vectors(c) {
    const g = (1 + Math.sqrt(5)) / 2, solids = [
      { v: [[-1, -1, -1], [1, -1, -1], [1, 1, -1], [-1, 1, -1], [-1, -1, 1], [1, -1, 1], [1, 1, 1], [-1, 1, 1]], hue: 185 },
      { v: [[1, 0, 0], [-1, 0, 0], [0, 1, 0], [0, -1, 0], [0, 0, 1], [0, 0, -1]].map(p => p.map(x => x * 1.5)), hue: 320 },
      { v: [[0, 1, g], [0, -1, g], [0, 1, -g], [0, -1, -g], [1, g, 0], [-1, g, 0], [1, -g, 0], [-1, -g, 0], [g, 0, 1], [-g, 0, 1], [g, 0, -1], [-g, 0, -1]].map(p => p.map(x => x * 0.85)), hue: 55 },
    ];
    for (const s of solids) { // an edge joins each pair of corners that are nearest neighbours
      let m = Infinity; const D = (a, b) => Math.hypot(a[0] - b[0], a[1] - b[1], a[2] - b[2]);
      for (let i = 0; i < s.v.length; i++) for (let j = i + 1; j < s.v.length; j++) m = Math.min(m, D(s.v[i], s.v[j]));
      s.e = []; for (let i = 0; i < s.v.length; i++) for (let j = i + 1; j < s.v.length; j++) if (D(s.v[i], s.v[j]) < m * 1.01) s.e.push([i, j]);
    }
    return (t, w, h) => {
      c.fillStyle = 'rgba(0,0,6,.3)'; c.fillRect(0, 0, w, h);
      c.lineCap = 'round'; c.globalCompositeOperation = 'lighter';
      solids.forEach((s, n) => {
        const a = t * (0.5 + n * 0.13), b = t * (0.37 - n * 0.05) + n * 2, ca = Math.cos(a), sa = Math.sin(a), cb = Math.cos(b), sb = Math.sin(b);
        const ox = w * (0.5 + 0.3 * Math.sin(t * 0.21 + n * 2.1)), oy = h * (0.5 + 0.24 * Math.cos(t * 0.17 + n * 2.1)), sc = h * 0.16;
        const P = s.v.map(([x, y, z]) => { const x1 = x * ca - z * sa, z1 = x * sa + z * ca, y1 = y * cb - z1 * sb, z2 = y * sb + z1 * cb, k = 4 / (4 + z2); return [ox + x1 * k * sc, oy + y1 * k * sc]; });
        for (const [lw, al] of [[h / 110, 0.14], [h / 300, 0.9]]) {
          c.strokeStyle = `hsla(${s.hue},100%,62%,${al})`; c.lineWidth = lw; c.beginPath();
          for (const [i, j] of s.e) { c.moveTo(P[i][0], P[i][1]); c.lineTo(P[j][0], P[j][1]); }
          c.stroke();
        }
      });
      c.globalCompositeOperation = 'source-over';
    };
  },
  // the sign drifts from wall to wall and changes color at each one
  bounce(c) {
    let x = 0.3, y = 0.4, vx = 0.085, vy = 0.062, hue = 190, last = 0;
    return (t, w, h) => {
      const dt = Math.min(0.05, t - last); last = t;
      c.fillStyle = 'rgba(3,2,16,.2)'; c.fillRect(0, 0, w, h);
      const size = h * 0.11; c.font = `800 ${size}px Quicksand, system-ui, sans-serif`; c.textBaseline = 'middle';
      const tw = c.measureText('JOLLYCADE').width / w, th = size / h;
      x += vx * dt; y += vy * dt;
      if (x < 0 || x + tw > 1) { vx = -vx; x = Math.max(0, Math.min(1 - tw, x)); hue = (hue + 67) % 360; }
      if (y < 0 || y + th > 1) { vy = -vy; y = Math.max(0, Math.min(1 - th, y)); hue = (hue + 67) % 360; }
      c.shadowColor = `hsl(${hue},100%,60%)`; c.shadowBlur = size * 0.45; c.fillStyle = `hsl(${hue},100%,72%)`;
      c.fillText('JOLLYCADE', x * w, (y + th / 2) * h); c.shadowBlur = 0;
    };
  },
};
// runScene draws a scene on a canvas until the function it returns is called. still: one frame, as a picture.
function runScene(canvas, id, still) {
  const make = SCENES[id] || SCENES.warp, c = canvas.getContext('2d');
  const fit = () => { const r = Math.min(1, 1600 / Math.max(1, canvas.clientWidth * devicePixelRatio)), w = Math.round(canvas.clientWidth * devicePixelRatio * r) || 320, h = Math.round(canvas.clientHeight * devicePixelRatio * r) || 180; if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; c.fillStyle = '#000'; c.fillRect(0, 0, w, h); } };
  fit(); const draw = make(c);
  if (still) { for (let t = 0; t <= 3; t += 1 / 20) draw(t, canvas.width, canvas.height); return () => {}; } // a few seconds in, so trails have filled
  let raf = 0, t0 = performance.now();
  const loop = now => { if (!canvas.isConnected) return; raf = requestAnimationFrame(loop); if (document.hidden) return; fit(); try { draw((now - t0) / 1000, canvas.width, canvas.height); } catch (e) { cancelAnimationFrame(raf); } };
  raf = requestAnimationFrame(loop);
  return () => cancelAnimationFrame(raf);
}

/* attract mode: a wheel of random games that scrolls by itself. On a cabinet with a marquee display, that display follows it. */
function setMarquee(id) { if (S.boot && S.boot.marqueeDisplay) post('marquee', { id: id || '' }).catch(() => {}); }
const WHEEL_SIDE = 3; // names shown above and below the one in the middle
function buildAttract(s) {
  s.node.classList.add('attract');
  s.stage = el('div', 'at-stage'); s.info = el('div', 'at-info');
  s.wheelBox = el('div', 'at-wheel'); s.wheel = el('div', 'at-track'); s.wheelBox.append(s.wheel);
  const hint = el('div', 'at-hint'); hint.append(el('b', 'pkey g', 'A'), el('span', '', 'Open This Game'), el('span', 'at-any', 'Any other button returns to the menu'));
  s.node.append(s.stage, s.info, s.wheelBox, hint);
}
function stepAttract(s) {
  const n = s.items.length; s.i = (s.i + 1) % n; const it = s.items[s.i];
  // the wheel: a window of names around the current game, slid up one place each step
  const rows = [];
  for (let d = -WHEEL_SIDE - 1; d <= WHEEL_SIDE + 1; d++) { const g = s.items[((s.i + d) % n + n) % n]; const r = el('div', 'at-row' + (d === 0 ? ' cur' : ''), g.title); r.style.setProperty('--d', Math.abs(d)); rows.push(r); }
  const track = el('div', 'at-track' + (s.at2 ? ' roll' : '')); track.append(...rows); s.wheel.replaceWith(track); s.wheel = track; s.at2 = true;
  setMarquee(it.id); // the separate marquee display, on cabinets that have one
  // the stage: video first, then the picture, then a plain card
  const pace = { slow: 2, fast: .5 }[S.boot.state.attractSpeed] || 1;
  const frame = el('div', 'at-frame'); let wait = 9000 * pace;
  const card = () => { frame.replaceChildren(el('div', 'at-card', it.sys)); };
  const picture = () => { if (!it.image) return card(); const m = new Image(); m.alt = ''; m.onerror = card; m.src = 'img?id=' + encodeURIComponent(it.id); frame.replaceChildren(m); };
  if (it.video) {
    const v = el('video'); v.muted = true; v.autoplay = true; v.playsInline = true; v.src = 'img?id=' + encodeURIComponent(it.id) + '&k=video';
    v.onended = () => { if (saver === s) nextSaver(); }; v.onerror = picture; frame.append(v); wait = 25000 * pace;
  } else picture();
  s.stage.replaceChildren(frame);
  const bits = [it.sys, it.year || '', it.genre || '', it.players ? it.players + (it.players === '1' ? ' player' : ' players') : ''].filter(Boolean);
  s.info.replaceChildren(el('strong', '', it.title), el('span', '', bits.join('  ·  ')));
  if (n > 1) s.t = setTimeout(nextSaver, wait);
}
function stopSaver(why) {
  if (!saver) return;
  post('log', { m: `screensaver ended after ${Math.round((Date.now() - saver.at) / 1000)}s by ${why || 'a game starting'}` }).catch(() => {});
  if (saver.attract && why !== 'opening a game') setMarquee('');
  clearTimeout(saver.t); saver.stopScene?.(); saver.node.remove(); saver = null; armIdle(); moveTiles();
}

/* ---------- hints ---------- */
function hints() {
  const top = S.stack[S.stack.length - 1]; let h = [];
  if (top && top.lock) h = [];
  else if (top && top.name === 'search') h = [['A', 'Type'], ['B', 'Delete'], ['Start', 'Search']];
  else if (top && top.onPage) h = [['A', 'Select'], ['B', 'Back'], ['LB RB', 'Turn page'], ['LT RT', 'Turn page']];
  else if (top) h = [['A', 'Select'], ['B', 'Back']];
  else if (S.view === 'settings') h = [['A', 'Select'], ['B', 'Back']];
  else if (S.kind === 'systems') h = [['A', 'Open'], ['B', 'Back'], ['X', 'Search']];
  else h = [['A', 'Select'], ['B', 'Back'], ['Y', 'Favorite'], ['X', 'Search'], ['LB RB', 'Jump letter'], ['LT RT', 'Page'], ['Exit', 'Pause a running game']];
  $('#hints').replaceChildren(...h.map(([k, t]) => { const s = el('span'); s.append(el('b', '', k), document.createTextNode(t)); return s; }));
}

/* ---------- input: one dispatcher for keyboard and gamepad ---------- */
const MOVES = { up: 1, down: 1, left: 1, right: 1 };
function act(a) {
  if (performance.now() < menuInputReadyAt) return;
  if (saver && saver.attract && a === 'ok') { const it = saver.items[saver.i]; stopSaver('opening a game'); if (it) openDetail(it.id); return; }
  if (poke('the controls')) return; // the first press only wakes the screensaver
  const top = S.stack[S.stack.length - 1];
  if (top) {
    if (top.lock) return;
    if (MOVES[a]) tone();
    if (top.onMove && MOVES[a]) return top.onMove(a);
    if (a === 'up') ovMove(top, 0, -1); else if (a === 'down') ovMove(top, 0, 1);
    else if (a === 'left') ovMove(top, -1, 0); else if (a === 'right') ovMove(top, 1, 0);
    else if (a === 'ok') (top.cur && top.cur.isConnected ? top.cur : document.activeElement)?.click?.();
    else if (a === 'back') top.onBack?.();
    else if (a === 'exit') top.onExit?.();
    else if (a === 'start') top.start?.();
    else if (a === 'pgup' || a === 'prev') top.onPage?.(-1); else if (a === 'pgdn' || a === 'next') top.onPage?.(1); // the bumpers and shoulder buttons turn a guidebook's pages
    return;
  }
  if (MOVES[a]) tone();
  switch (a) {
    case 'up': move(0, -1); break; case 'down': move(0, 1); break;
    case 'left': move(-1, 0); break; case 'right': move(1, 0); break;
    case 'ok': activate(); break; case 'back': back(); break;
    case 'fav': toggleFav(); break; case 'search': openSearch(); break;
    case 'prev': jumpLetter(-1); break; case 'next': jumpLetter(1); break;
    case 'pgup': page(-1); break; case 'pgdn': page(1); break;
    case 'start': goView('settings'); break;
    case 'exit': break;
  }
}
const KEYS = { ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right', Enter: 'ok', Escape: 'back', PageUp: 'pgup', PageDown: 'pgdn', '[': 'prev', ']': 'next', F1: 'start' };
window.addEventListener('keydown', e => {
  if (performance.now() < menuInputReadyAt) { e.preventDefault(); return; }
  // The cabinet's Exit button can send Escape as well as the Guide button, which opens and closes the pause menu.
  // During a game that Escape, or a held key repeating it, must not act as Back on the pause menu or the playing
  // screen: it would resume the game the moment the menu opened. Return to Game, or Exit again, resumes.
  if (e.key === 'Escape' && S.session && (e.repeat || !S.stack.length || ['menu', 'playing'].includes(S.stack[S.stack.length - 1].name))) { e.preventDefault(); return; }
  if (saver) { stopSaver('the keyboard'); e.preventDefault(); return; }
  armIdle();
  const top = S.stack[S.stack.length - 1];
  if (top && top.onKey && top.onKey(e)) { e.preventDefault(); return; }
  if (!top && e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey && /^[a-z]$/i.test(e.key)) { e.preventDefault(); document.body.classList.remove('mouse'); return gotoLetter(e.key.toUpperCase()); }
  let a = KEYS[e.key];
  if (!a && !top) { if (e.key === 'f') a = 'fav'; else if (e.key === '/') a = 'search'; else if (e.key === 'Backspace') a = 'back'; }
  if (!a) return;
  e.preventDefault(); document.body.classList.remove('mouse'); act(a);
});
// The browser engine sends a made-up mousemove whenever what is under a still cursor changes (a new overlay,
// a redrawn grid). Only a cursor that really travelled counts as the mouse being used.
let mouseX = null, mouseY = null;
window.addEventListener('mousemove', e => {
  if (mouseX === null) { mouseX = e.screenX; mouseY = e.screenY; return; }
  if (Math.abs(e.screenX - mouseX) + Math.abs(e.screenY - mouseY) < 4) return;
  mouseX = e.screenX; mouseY = e.screenY;
  document.body.classList.add('mouse'); poke('the mouse moving');
}, { passive: true });
const trackball = () => !!(S.boot && S.boot.state.trackball);
for (const t of ['mousedown', 'click', 'contextmenu', 'auxclick'])
  window.addEventListener(t, e => {
    if (!trackball() || !e.isTrusted) return; // act() clicks elements itself: those are not trusted events and pass through
    e.preventDefault(); e.stopPropagation();
    if (t === 'mousedown') act(e.button === 2 ? 'back' : e.button === 0 ? 'ok' : '');
  }, true);
window.addEventListener('mousedown', e => { if (saver) { stopSaver('a mouse click'); e.preventDefault(); e.stopPropagation(); } }, true);
document.addEventListener('click', e => {
  if (S.stack.length) return; // overlay buttons carry their own handlers
  const t = e.target.closest('button'); if (!t) return;
  if (t.classList.contains('tile')) { S.zone = 'grid'; S.sel = +t.dataset.i; applyFocus(); activate(); }
  else if (t.parentElement === side) { S.zone = 'side'; S.sideSel = sideBtns.indexOf(t); goView(t.dataset.view); }
  else if (bar.contains(t)) { S.zone = 'bar'; S.barSel = barItems().indexOf(t); barAct(t); }
});

/* ---------- server events ---------- */
function listen() {
  const es = new EventSource('api/events');
  // After a reconnect, events may have been missed (the server drops a stream
  // that falls behind): reload what is on screen. At most once every 5s, so a
  // stream that keeps dropping can't keep the screen reloading.
  let opened = false, lastSync = 0, syncT = 0;
  const resync = async () => {
    syncT = 0; lastSync = Date.now();
    try { await loadBoot(); } catch { return; }
    if (S.session && !S.boot.session) { S.session = null; closeMenu(); hidePlaying(); armIdle(); } // the game ended while we weren't listening
    else if (!S.session && S.boot.session) { S.session = S.boot.session; stopSaver(); clearTimeout(idleT); showPlaying(S.session.title, '', true); }
    if (S.view === 'settings') renderSection(); else loadView(true);
  };
  es.onopen = () => {
    if (!opened) { opened = true; return; }
    if (!syncT) syncT = setTimeout(resync, Math.max(0, lastSync + 5000 - Date.now()));
  };
  es.onmessage = async m => {
    const { type, data } = JSON.parse(m.data);
    if (type === 'scan') { S.boot.scanning = true; S.boot.scanMsg = data.msg; setStatus(); if (!S.rows.length && S.kind === 'games') showEmpty(); }
    else if (type === 'controller') { // one was plugged in or taken out
      const before = matched(); await loadBoot(); S.matchOff = false;
      if (S.view === 'settings') { if (!S.stack.length && SECTIONS[S.setSec][0] === 'pad') renderSection(); } else if (S.view === 'ctl' && !S.col || matched() !== before) loadView(true);
    }
    else if (type === 'setup') { S.boot.setupMsg = data.msg; setStatus(); }
    else if (type === 'library') {
      await loadBoot(); if (S.view === 'settings') renderSection(); else loadView(true);
      const dc = S.stack.find(o => o.name === 'detail' && o.copying); if (dc && S.stack[S.stack.length - 1] === dc) { popOverlay(dc); openDetail(dc.gameId); } // its emulator may have arrived: show Play
    }
    else if (type === 'cores') { S.coreMsg = data.msg; setStatus(); if (data.done) { const pr = data.problems || []; toast(pr.length ? 'Finished with problems:\n' + pr.join('\n') : `Emulators are up to date (${data.installed} of ${data.wanted} cores installed)`, pr.length > 0 || data.installed < data.wanted); if (S.view === 'settings') showSettings(true); } }
    else if (type === 'session') {
      if (data.state === 'running') { S.session = data.session; stopSaver(); clearTimeout(idleT); setTimeout(() => { if (S.session && !menuOv) showPlaying(data.session.title, '', true, true); }, 2500); }
      else { S.session = null; armIdle(); closeMenu(); hidePlaying(); if (!S.stack.some(o => o.name === 'detail')) setMarquee(''); if (data.failed) toast((data.msg || 'The game closed right away.') + '\n' + lastLine(data.log), true); if (S.view === 'recent') loadView(true); const d = S.stack.find(o => o.name === 'detail'); if (d) { const id = data.id; popOverlay(d); openDetail(id); } }
    }
    else if (type === 'guide') { if (guideProgress) guideProgress(data); }
    else if (type === 'pad') { document.body.classList.remove('mouse'); act(data.a); }
    else if (type === 'state') toast(data.msg, !data.ok);
    else if (type === 'update') { await loadBoot(); updateNotice(); if (S.view === 'settings' && SECTIONS[S.setSec][0] === 'general') renderSection(); }
    else if (type === 'saverpick') { if (data.error) toast(data.error, true); else if (data.msg) toast(data.msg); if (data.done) { armIdle(); if (S.view === 'settings' && SECTIONS[S.setSec][0] === 'savers') renderSection(); } }
    else if (type === 'prefetch') {
      const st = document.getElementById('preStat'); if (st && data.msg) { st.hidden = false; st.textContent = data.msg; }
      if (data.done) { if (data.got || data.failed) toast(data.failed ? `${data.got} screensavers downloaded, ${data.failed} failed. Download All tries again.` : `${data.got} screensavers and marquees downloaded`, !!data.failed); if (S.view === 'settings' && SECTIONS[S.setSec][0] === 'savers') renderSection(); }
    }
    else if (type === 'findart') {
      const st = document.getElementById('findStat'); if (st && data.msg) { st.hidden = false; st.textContent = data.msg; }
      if (data.resumed) toast('Carrying on with Find Missing Art');
      if (data.done) {
        const pl = (n, one, many) => `${n} ${n === 1 ? one : many}`, found = [pl(data.marquees, 'marquee', 'marquees'), pl(data.images, 'picture', 'pictures')].concat(data.bezels ? [pl(data.bezels, 'bezel', 'bezels')] : []);
        if (data.error) toast(data.error, true); else toast((data.stopped ? 'Stopped. ' : '') + (data.marquees || data.images || data.bezels ? 'Found ' + found.slice(0, -1).join(', ') + ' and ' + found.at(-1) : data.stopped ? 'Nothing found so far.' : 'Nothing new was found for these games'));
        if (S.view === 'settings' && SECTIONS[S.setSec][0] === 'games') renderSection();
      }
    }
    else if (type === 'tool') { S.tool = data.on; if (data.on) { stopSaver(); clearTimeout(idleT); } else { armIdle(); toast('Back from RetroArch'); } }
    else if (type === 'menu') { if (data.open) { hidePlaying(); openMenu(data.session, data.states || []); } else { closeMenu(); if (S.session) showPlaying(S.session.title, '', true); } }
  };
}
function lastLine(log) { const l = (log || '').trim().split(/\r?\n/).filter(Boolean); return (l[l.length - 1] || 'See data\\last-run.log for details.').slice(0, 160); }

(async function start() {
  await loadBoot(); listen(); armIdle();
  api('tune').then(r => { tune = r.sounds || []; S.tuneSource = r.source; }).catch(() => {});
  if (S.boot.session) { S.session = S.boot.session; showPlaying(S.boot.session.title, '', true); }
  await loadView();
  if (S.boot.state.setup) runSetup();
  if (S.boot.updatedFrom) await showWhatsNew(true);
  updateNotice();
})();
