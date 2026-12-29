// Small pieces of interface: an element builder, a toast, an action sheet,
// swiping a row. No framework: the whole app is a few lists and a form, and a
// phone parses and runs less script for it.

function append(el, kids) {
  for (const c of kids.flat(Infinity)) {
    if (c === undefined || c === null || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}

// set replaces an element's children, skipping the null/false a condition
// leaves (replaceChildren would print them as "null").
export function set(el, ...kids) {
  el.replaceChildren();
  return append(el, kids);
}

export function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'class') el.className = v;
    else if (k === 'html') el.innerHTML = v;
    else if (k === 'style' && typeof v === 'object') Object.assign(el.style, v);
    else if (v === true) el.setAttribute(k, '');
    else el.setAttribute(k, v);
  }
  return append(el, kids);
}

// Icons as paths on a 24 grid, stroked with the text colour.
const ICONS = {
  today: 'M4 6h16M4 6v13h16V6M8 3v4M16 3v4M8 12h3v3H8z',
  inbox: 'M3 13l3-8h12l3 8v6H3zM3 13h5l1 3h6l1-3h5',
  add: 'M12 5v14M5 12h14',
  search: 'M10.5 17a6.5 6.5 0 1 0 0-13 6.5 6.5 0 0 0 0 13zM15.5 15.5L21 21',
  more: 'M5 12h.01M12 12h.01M19 12h.01',
  mic: 'M12 3a3 3 0 0 0-3 3v6a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3zM5 11a7 7 0 0 0 14 0M12 18v3',
  camera: 'M4 8h3l2-3h6l2 3h3v11H4zM12 17a4 4 0 1 0 0-8 4 4 0 0 0 0 8z',
  back: 'M15 5l-7 7 7 7',
  pin: 'M12 21s-6-6.2-6-11a6 6 0 0 1 12 0c0 4.8-6 11-6 11zM12 12a2 2 0 1 0 0-4 2 2 0 0 0 0 4z',
  clock: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7v5l3 2',
  check: 'M5 12l5 5L20 7',
  bell: 'M6 16V11a6 6 0 0 1 12 0v5l2 2H4zM10 20a2 2 0 0 0 4 0',
  money: 'M12 3v18M16.5 7H10a3 3 0 0 0 0 6h4a3 3 0 0 1 0 6H7',
};

export function icon(name, size = 22) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('width', size);
  svg.setAttribute('height', size);
  svg.setAttribute('aria-hidden', 'true');
  svg.classList.add('icon');
  const p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  p.setAttribute('d', ICONS[name] || '');
  svg.append(p);
  return svg;
}

let toastTimer;

// toast says something for a few seconds; with an action, a button on it
// (Undo) that runs it.
export function toast(msg, action) {
  const t = document.getElementById('toast');
  set(t, h('span', {}, msg));
  if (action) {
    t.append(h('button', { onclick: () => { t.hidden = true; action.run(); } }, action.label));
  }
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, action ? 5000 : 2600);
}

// sheet slides a list of choices up from the bottom and resolves with the
// chosen one's value, or null when dismissed. A choice may be a node (an
// input) instead, which then resolves the sheet itself through done().
let closeOpen = null;

// closeSheet dismisses whatever sheet is up: a route change takes it away.
export function closeSheet() { if (closeOpen) closeOpen(null); }

export function sheet(title, choices, build) {
  closeSheet();
  return new Promise((resolve) => {
    const root = document.getElementById('sheet');
    const close = (v) => {
      if (closeOpen !== close) return;
      closeOpen = null;
      root.hidden = true;
      root.replaceChildren();
      document.removeEventListener('keydown', onKey);
      resolve(v);
    };
    const onKey = (e) => { if (e.key === 'Escape') close(null); };
    const panel = h('div', { class: 'panel', role: 'dialog', 'aria-label': title },
      h('div', { class: 'grip' }),
      title ? h('h2', {}, title) : null,
      build ? build(close) : null,
      (choices || []).map((c) => h('button', {
        class: 'choice' + (c.danger ? ' danger' : ''),
        onclick: () => close(c.value),
      }, c.icon ? icon(c.icon, 20) : null, h('span', {}, c.label), c.hint ? h('small', {}, c.hint) : null)),
    );
    root.replaceChildren(h('div', { class: 'scrim', onclick: () => close(null) }), panel);
    root.hidden = false;
    closeOpen = close;
    document.addEventListener('keydown', onKey);
  });
}

// swipe makes a row slide under a finger: far enough right runs right(),
// far enough left runs left(). Plain pointer events and a CSS transition on
// release - nothing runs while the row is still.
export function swipe(row, { right, left, rightLabel = 'Done', leftLabel = 'Later' }) {
  const inner = row.querySelector('.inner');
  const back = h('div', { class: 'swipe-back' },
    h('span', { class: 'r' }, icon('check', 18), rightLabel),
    h('span', { class: 'l' }, leftLabel, icon('clock', 18)));
  row.prepend(back);
  let x0 = null, y0 = 0, dx = 0, locked = null;
  const FAR = 84;
  row.addEventListener('pointerdown', (e) => {
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    x0 = e.clientX; y0 = e.clientY; dx = 0; locked = null;
    inner.style.transition = 'none';
  });
  row.addEventListener('pointermove', (e) => {
    if (x0 === null) return;
    const mx = e.clientX - x0, my = e.clientY - y0;
    if (locked === null && (Math.abs(mx) > 8 || Math.abs(my) > 8)) {
      locked = Math.abs(mx) > Math.abs(my) ? 'x' : 'y';
      if (locked === 'x') row.setPointerCapture(e.pointerId);
    }
    if (locked !== 'x') return;
    dx = Math.max(left ? -160 : 0, Math.min(right ? 160 : 0, mx));
    inner.style.transform = `translateX(${dx}px)`;
    back.className = 'swipe-back ' + (dx > FAR ? 'go-r' : dx < -FAR ? 'go-l' : '');
  });
  const end = () => {
    if (x0 === null) return;
    x0 = null;
    inner.style.transition = '';
    inner.style.transform = '';
    back.className = 'swipe-back';
    if (locked === 'x') {
      row.dataset.swiped = '1';
      setTimeout(() => { delete row.dataset.swiped; }, 50);
      if (dx > FAR && right) right();
      else if (dx < -FAR && left) left();
    }
  };
  row.addEventListener('pointerup', end);
  row.addEventListener('pointercancel', end);
}

export function empty(msg, sub) {
  return h('div', { class: 'empty' }, h('p', {}, msg), sub ? h('small', {}, sub) : null);
}

export function debounce(fn, ms) {
  let t;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}
