// Money: a purchase or a payment entered in a few seconds, with one thumb.
//
// The amount is typed on the page's own keypad (40+4.10 adds up), the payee
// is picked from the journal's (GET /ledger/index, kept for offline), which
// fills in where it usually goes and offers what it last came to; the
// account it was paid from is the last one used. What will be written is
// shown under the form (POST /ledger/add with DryRun) while online.
//
// Saving puts the entry in the outbox (Kind 'ledger') and sends it at once;
// offline, or with the server failing on the way, it waits there and goes
// later, in order (ledgerq.js). A refusal stays, marked, until edited.
//
// When features.ledger is off (the endpoints answer Off) the app shows
// nothing about money but one line in More.

import { h, set, icon, toast, sheet, empty, debounce } from './ui.js';
import { getJSON, postJSON, today, OfflineError } from './api.js';
import { enqueue, ops, drop, amend, flush, recordMoney, onChange } from './outbox.js';
import { get, put } from './db.js';
import {
  press, total, showAmount, numberOf, decimalComma, categories, moneyAccounts, shortNames,
  payeeMatches, findPayee, fuzzy, isIncome, isMoney, txnOf, missing,
} from './money.js';

const INDEX = '/ledger/index';

const dayName = (iso) => {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(y, m - 1, d).toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' });
};
const shortDay = (iso) => {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(y, m - 1, d).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
};
const addDays = (iso, n) => {
  const [y, m, d] = iso.split('-').map(Number);
  return today(new Date(y, m - 1, d + n));
};

// ledgerState says whether money entry is on: 'on', 'off' (with the server's
// words) or 'unknown' (never asked, and offline). An "off" answer is asked
// again each time, since turning the feature on changes no file; fresh asks
// whether an "on" still holds.
export async function ledgerState(ctx, { fresh = false } = {}) {
  const c = await get('cache', INDEX);
  let data = c && c.data;
  if (!data || data.Off) {
    try {
      data = await getJSON(INDEX);
      await put('cache', { data, index: ctx.index, at: Date.now() }, INDEX);
    } catch { /* keep what there was */ }
  } else {
    data = (await ctx.peek(INDEX)) || data;
    // Turning the feature off changes no file, so the kept index would say
    // "on" for ever: a small question (a template for no payee) asks again.
    if (fresh) {
      const probe = await getJSON('/ledger/template?payee=').catch(() => null);
      if (probe && probe.Off) {
        data = probe;
        await put('cache', { data, index: ctx.index, at: Date.now() }, INDEX);
      }
    }
  }
  if (!data) return { state: 'unknown' };
  if (data.Off) return { state: 'off', msg: data.Msg || '' };
  return { state: data.Ok === false ? 'unknown' : 'on', index: data };
}

const STATUSES = [
  { s: '*', label: 'Cleared', mark: '✓' },
  { s: '!', label: 'Pending', mark: '!' },
  { s: '', label: 'Uncleared', mark: '○' },
];

// A drawn amount with its commodity, signed for people.
function money(e, commodity) {
  const t = total(e.expr);
  return showAmount(t.value || '0', commodity, { negative: false });
}

// typedAmount is the amount as typed, grouped: "1,234.5" while typing 1234.5.
function typedAmount(expr, commodity) {
  const s = showAmount(expr.replace(/\.$/, ''), commodity, { places: 0 });
  if (!expr.endsWith('.')) return s;
  const c = commodity || '';
  return c && !(c.length === 1 && !/[A-Za-z]/.test(c)) ? s.replace(' ' + c, '. ' + c) : s + '.';
}

// fitted shows a transaction's lines as written, the type made small enough
// that the amount column fits the phone's width rather than scrolling away.
function fitted(lines) {
  const pre = h('pre', { class: 'm-pre' }, lines.join('\n'));
  const longest = Math.max(...lines.map((l) => l.replace(/\t/g, '    ').length), 1);
  const width = Math.min(window.innerWidth, 720) - 32 - 22;
  pre.style.fontSize = Math.max(9, Math.min(12.5, width / (longest * 0.602))).toFixed(1) + 'px';
  return pre;
}

let keysBound = false;

export async function moneyView(ctx, params) {
  ctx.title('Money');
  const cached = await get('cache', INDEX);
  let idx = cached && cached.data && cached.data.Ok !== false ? cached.data : null;
  if (cached && cached.data && cached.data.Off) {
    const st = await ledgerState(ctx);
    if (st.state === 'off') { ctx.show(empty('Money entry is off on this server.', st.msg)); return; }
    idx = st.index || null;
  }
  const editId = params.get('edit') || '';
  let editing = null;
  if (editId) {
    const op = await get('outbox', editId);
    if (op && op.Kind === 'ledger') editing = op;
    else toast('That entry has already been sent.');
  }
  const remembered = {
    from: (await get('kv', 'ledgerFrom')) || '',
    into: (await get('kv', 'ledgerInto')) || '',
    status: (await get('kv', 'ledgerStatus')) ?? '*',
    source: (await get('kv', 'ledgerSource')) || '',
  };
  const fresh = () => ({ expr: '', income: false, payee: '', account: '', from: remembered.from,
    date: today(), status: remembered.status, note: '', source: remembered.source });
  let e = editing ? { ...fresh(), ...editing.entry } : fresh();
  let touchedAccount = !!editing;
  let touchedFrom = !!editing;
  // setSign turns the entry into an expense or income; the account money came
  // from (or went into) is the last one used that way, unless picked here.
  const setSign = (income) => {
    e.income = income;
    if (touchedFrom) return;
    const bank = moneyAccounts(idx).find((x) => /^assets/i.test(x));
    e.from = (income ? remembered.into || bank || remembered.from : remembered.from) || e.from;
  };
  const comma = () => decimalComma(idx);
  const commodity = () => (idx && idx.Commodity) || '';

  // ----- the pieces -----
  const amountBox = h('div', { class: 'm-amount', role: 'status', 'aria-live': 'polite' });
  // The keypad is the way in; the amount is also a real box (decimal keyboard)
  // for a screen reader, a hardware keyboard, or whoever taps the number.
  const amountInput = h('input', { class: 'm-amount-input', type: 'text', inputmode: 'decimal', enterkeyhint: 'next',
    autocomplete: 'off', 'aria-label': 'Amount (add amounts up with +)', spellcheck: 'false',
    oninput: (ev) => {
      let x = '';
      for (const ch of ev.target.value) x = press(x, ch === ',' ? '.' : ch);
      e.expr = x;
      if (ev.target.value !== x) ev.target.value = x;
      draw();
    },
    onkeydown: (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); payee.focus(); } } });
  const amountWrap = h('div', { class: 'm-amountwrap' }, amountBox, amountInput);
  const signBtn = h('button', { class: 'm-sign', type: 'button', onclick: () => { setSign(!e.income); touchedAccount = false; autoAccount(); draw(); } });
  const lastChip = h('button', { class: 'chip m-chip m-last', type: 'button' });
  const lastRow = h('div', { class: 'm-chips' }, lastChip);
  const payee = h('input', { class: 'field m-payee', type: 'text', placeholder: 'Payee', autocomplete: 'off',
    autocapitalize: 'words', enterkeyhint: 'next', 'aria-label': 'Payee', value: e.payee });
  const payeeChips = h('div', { class: 'm-chips', role: 'group', 'aria-label': 'Payee suggestions' });
  const acctChips = h('div', { class: 'm-chips', role: 'group', 'aria-label': 'Category' });
  const acctLabel = h('div', { class: 'm-label' });
  const fromBtn = h('button', { class: 'm-from', type: 'button', onclick: () => pickFrom() });
  const sourceBtn = h('button', { class: 'chip m-chip m-pick', type: 'button', onclick: () => pickSource() });
  const dates = h('div', { class: 'm-chips m-dates', role: 'group', 'aria-label': 'Date' });
  const dateInput = h('input', { type: 'date', class: 'm-date-input', tabindex: '-1', 'aria-hidden': 'true',
    onchange: (ev) => { if (ev.target.value) { e.date = ev.target.value; draw(); } } });
  const statusBtn = h('button', { class: 'chip m-status', type: 'button', onclick: () => {
    const i = STATUSES.findIndex((x) => x.s === e.status);
    e.status = STATUSES[(i + 1) % STATUSES.length].s;
    draw();
  } });
  const noteBtn = h('button', { class: 'round m-notebtn', type: 'button', 'aria-label': 'Add a note',
    onclick: () => { note.hidden = !note.hidden; noteBtn.classList.toggle('on', !note.hidden); if (!note.hidden) note.focus(); } }, '✎');
  const note = h('input', { class: 'field m-note', type: 'text', placeholder: 'Note (optional)', 'aria-label': 'Note',
    value: e.note, hidden: !e.note, enterkeyhint: 'done',
    oninput: (ev) => { e.note = ev.target.value; preview(); },
    onkeydown: (ev) => { if (ev.key === 'Enter') ev.target.blur(); } });
  noteBtn.classList.toggle('on', !!e.note);
  const lines = h('div', { class: 'm-lines', 'aria-live': 'polite' });
  const list = h('div', { class: 'm-history' });

  const key = (k, label, cls, aria) => h('button', { class: 'key ' + (cls || ''), type: 'button', 'data-key': k,
    'aria-label': aria || label, onclick: () => typed(k) }, label);
  const keypad = h('div', { class: 'keypad', role: 'group', 'aria-label': 'Amount keypad' },
    key('1', '1'), key('2', '2'), key('3', '3'), key('back', '⌫', 'op', 'Delete a digit'),
    key('4', '4'), key('5', '5'), key('6', '6'), key('+', '+', 'op', 'Plus: add another amount'),
    key('7', '7'), key('8', '8'), key('9', '9'), key('clear', 'C', 'op', 'Clear the amount'),
    key('.', '.', '', 'Decimal point'), key('0', '0'), key('00', '00', '', 'Two zeros'), key('=', '=', 'op', 'Add it up'));
  const saveAnother = h('button', { class: 'm-another', type: 'button', onclick: () => save(true) }, 'Save & another');
  const saveBtn = h('button', { class: 'primary m-save', type: 'button', onclick: () => save(false) }, editing ? 'Save changes' : 'Save');
  const delBtn = editing ? h('button', { class: 'm-another danger', type: 'button', onclick: async () => {
    await drop(editing.Id);
    await recordMoney(editing, 'gone');
    toast('Entry deleted');
    ctx.go('money');
  } }, 'Delete') : null;

  function typed(k) {
    if (k === '=') { const t = total(e.expr); if (t.ok) e.expr = t.zero ? '' : t.value; }
    else if (k === '00') e.expr = press(press(e.expr, '0'), '0');
    else e.expr = press(e.expr, k);
    draw();
  }

  // ----- choosing -----
  const payees = () => (idx && idx.Payees) || [];

  function choosePayee(p) {
    e.payee = p.Name;
    payee.value = p.Name;
    if (p.Account) {
      e.account = p.Account;
      setSign(isIncome(p.Account));
      touchedAccount = true;
    }
    payee.blur();
    draw();
    template(p.Name);
  }

  // A payee's last transaction (GET /ledger/template) fills what the index
  // does not know: its account when the index has none, and its status.
  async function template(name) {
    const t = await ctx.peek('/ledger/template?payee=' + encodeURIComponent(name)).catch(() => null);
    if (!t || !t.Found || !t.Txn || e.payee !== name) return;
    const ps = t.Txn.Postings || [];
    const cat = ps.find((x) => !isMoney(x.Account) && x.Account) || null;
    if (cat && !e.account) { e.account = cat.Account; setSign(isIncome(cat.Account)); touchedAccount = true; }
    draw();
  }

  function autoAccount() {
    if (touchedAccount) return;
    const p = findPayee(payees(), e.payee);
    if (p && p.Account && isIncome(p.Account) === e.income) e.account = p.Account;
    else if (e.account && isIncome(e.account) !== e.income) e.account = '';
  }

  async function pickAccount() {
    const cats = categories(idx, e.income);
    const others = ((idx && idx.Accounts) || []).map((a) => a.Name).filter((n) => !cats.includes(n) && !isMoney(n));
    const v = await chooseAccount(e.income ? 'Income account' : 'Category', [...cats, ...others], e.income ? 'Income:' : 'Expenses:');
    if (v) { e.account = v; touchedAccount = true; draw(); }
  }

  async function pickFrom() {
    const v = await chooseAccount(e.income ? 'Went into' : 'Paid from', moneyAccounts(idx), 'Assets:');
    if (v) { e.from = v; touchedFrom = true; draw(); }
  }

  async function pickSource() {
    const targets = (idx && idx.Targets) || [];
    const v = await sheet('Write to', [{ label: 'The main journal', value: '', hint: 'most transactions' },
      ...targets.map((t) => ({ label: t.Name, value: t.Name, hint: t.Dialect }))]);
    if (v !== null) { e.source = v; draw(); }
  }

  const chooseAccount = (title, names, prefix) => sheet(title, null, (done) => {
    const short = shortNames(names);
    const ul = h('ul', { class: 'list targets' });
    const row = (name, label, hint) => h('li', { class: 'row' }, h('button', { class: 'choice', type: 'button', onclick: () => done(name) },
      h('span', {}, label), hint ? h('small', {}, hint) : null));
    const fill = (q) => {
      const ql = q.trim().toLowerCase();
      let hits = names;
      if (ql) {
        hits = names.map((n) => [fuzzy(ql, n.toLowerCase()), n]).filter((x) => x[0] > 0).sort((a, b) => b[0] - a[0]).map((x) => x[1]);
      }
      const items = hits.slice(0, 60).map((n) => row(n, short.get(n) || n, n));
      const typedName = q.trim().replace(/\s{2,}/g, ' ').replace(/\s*:\s*/g, ':');
      if (typedName && !names.some((n) => n.toLowerCase() === typedName.toLowerCase())) {
        const full = typedName.includes(':') ? typedName : prefix + typedName;
        items.push(row(full, `Use “${full}”`, 'a new account'));
      }
      set(ul, items.length ? items : h('li', { class: 'hint' }, 'Type an account name.'));
    };
    const input = h('input', { type: 'search', class: 'field', placeholder: 'Search or type a new account', 'aria-label': 'Search accounts',
      autocapitalize: 'words', oninput: (ev) => fill(ev.target.value),
      onkeydown: (ev) => { if (ev.key === 'Enter') { const b = ul.querySelector('button'); if (b) b.click(); } } });
    fill('');
    setTimeout(() => input.focus(), 50);
    return h('div', { class: 'ask' }, input, ul);
  });

  // ----- drawing -----
  function drawAmount() {
    const t = total(e.expr);
    const sign = e.income ? '+' : '−';
    const showExpr = t.terms > 1 || /\+$/.test(e.expr);
    set(amountBox,
      h('div', { class: 'm-expr' }, document.activeElement === amountInput ? (t.terms > 1 ? '= ' + money(e, commodity()) : ' ')
        : showExpr ? e.expr.replace(/\+/g, ' + ') : ' '),
      h('div', { class: 'm-total' + (e.expr ? '' : ' m-zero') + (e.income ? ' m-in' : '') },
        h('span', { class: 'm-signch', 'aria-hidden': 'true' }, sign),
        showExpr || !e.expr ? money(e, commodity()) : typedAmount(e.expr, commodity())));
    if (document.activeElement !== amountInput) amountInput.value = e.expr;
    amountBox.setAttribute('aria-label', `${e.income ? 'Income' : 'Expense'} ${money(e, commodity())}`);
    set(signBtn, e.income ? 'Income' : 'Expense');
    signBtn.className = 'm-sign' + (e.income ? ' m-in' : '');
    signBtn.setAttribute('aria-label', `${e.income ? 'Income' : 'Expense'}: tap for ${e.income ? 'expense' : 'income'}`);
    const p = findPayee(payees(), e.payee);
    const last = p && p.Amount ? numberOf(p.Amount, comma()) : null;
    if (last && last.value && last.value !== t.value) {
      lastRow.hidden = false;
      set(lastChip, 'Last time ', h('b', {}, showAmount(last.value, commodity())));
      lastChip.onclick = () => { e.expr = last.value; draw(); };
      lastChip.setAttribute('aria-label', `Use the last amount, ${showAmount(last.value, commodity())}`);
    } else lastRow.hidden = true;
  }

  function drawPayees() {
    const q = payee.value;
    const hits = payeeMatches(payees(), q, 10).filter((p) => p.Name !== e.payee || q !== e.payee);
    const chosen = findPayee(payees(), e.payee);
    const showHits = !(chosen && q === chosen.Name);
    set(payeeChips, showHits ? hits.map((p) => h('button', { class: 'chip m-chip', type: 'button', onclick: () => choosePayee(p) },
      p.Name)) : null);
    payeeChips.hidden = !showHits || !hits.length;
  }

  function drawAccounts() {
    const cats = categories(idx, e.income);
    const top = cats.slice(0, 8);
    if (e.account && !top.includes(e.account)) top.unshift(e.account);
    const short = shortNames([...new Set([...cats, ...top])]);
    set(acctLabel, e.income ? 'Income from' : 'Category');
    set(acctChips,
      h('button', { class: 'chip m-chip m-more', type: 'button', 'aria-label': 'Search all accounts', title: 'All accounts', onclick: pickAccount }, icon('search', 18)),
      top.map((n) => h('button', { class: 'chip m-chip' + (n === e.account ? ' on' : ''), type: 'button', title: n,
        'aria-pressed': n === e.account ? 'true' : 'false', onclick: () => { e.account = n; touchedAccount = true; draw(); } },
      short.get(n) || n)),
      top.length ? null : h('span', { class: 'hint m-none' }, 'Search, or type a new one.'));
  }

  function drawDetails() {
    const fromShort = e.from ? shortNames(moneyAccounts(idx).includes(e.from) ? moneyAccounts(idx) : [e.from]).get(e.from) || e.from : '';
    set(fromBtn, h('small', {}, e.income ? 'into' : 'from'), ' ', e.from ? h('b', {}, fromShort) : h('b', { class: 'bad' }, 'choose…'), ' ▾');
    fromBtn.title = e.from;
    fromBtn.setAttribute('aria-label', `${e.income ? 'Went into' : 'Paid from'}: ${e.from || 'not chosen'}`);
    const targets = (idx && idx.Targets) || [];
    sourceBtn.hidden = targets.length < 2;
    set(sourceBtn, h('small', {}, 'to'), ' ', h('b', {}, e.source || 'main journal'));
    const t0 = today(), y = addDays(t0, -1);
    const other = e.date !== t0 && e.date !== y;
    dateInput.value = e.date;
    dateInput.max = addDays(t0, 366);
    set(dates,
      h('button', { class: 'chip m-chip' + (e.date === t0 ? ' on' : ''), type: 'button', 'aria-pressed': String(e.date === t0), onclick: () => { e.date = t0; draw(); } }, 'Today'),
      h('button', { class: 'chip m-chip' + (e.date === y ? ' on' : ''), type: 'button', 'aria-pressed': String(e.date === y), onclick: () => { e.date = y; draw(); } }, 'Yesterday'),
      h('button', { class: 'chip m-chip' + (other ? ' on' : ''), type: 'button', 'aria-label': other ? `Day: ${dayName(e.date)}. Pick another` : 'Pick a day', onclick: () => {
        try { dateInput.showPicker(); } catch { dateInput.focus(); dateInput.click(); }
      } }, icon('today', 18), other ? shortDay(e.date) : null),
      statusBtn, sourceBtn);
    const st = STATUSES.find((x) => x.s === e.status) || STATUSES[0];
    set(statusBtn, h('span', { class: 'm-mark', 'aria-hidden': 'true' }, st.mark), ' ', st.label);
    statusBtn.className = 'chip m-chip m-status m-st' + (st.s === '*' ? 'c' : st.s === '!' ? 'p' : 'u');
    statusBtn.setAttribute('aria-label', `Status: ${st.label}. Tap to change.`);
  }

  function draw() {
    drawAmount();
    drawPayees();
    drawAccounts();
    drawDetails();
    const need = missing(e);
    saveBtn.disabled = !!need;
    saveAnother.disabled = !!need;
    saveBtn.title = need ? 'Needs the ' + need : '';
    preview();
  }

  // ----- what will be written -----
  let previewSeq = 0;
  const preview = debounce(async () => {
    const seq = ++previewSeq;
    const need = missing(e);
    if (need) { set(lines, h('span', { class: 'hint' }, needWords(need))); return; }
    if (!navigator.onLine) { set(lines, h('span', { class: 'hint' }, 'Offline: saved on the phone, written when it is back.')); return; }
    try {
      const j = await postJSON('/ledger/add', { Source: e.source || undefined, Txn: txnOf(e, comma()), DryRun: true });
      if (seq !== previewSeq) return;
      if (j && j.Off) { set(lines, h('span', { class: 'bad' }, j.Msg)); return; }
      const a = (j && j.Added && j.Added[0]) || null;
      const several = ((idx && idx.Targets) || []).length > 1;
      const where = several && j && j.Name ? h('div', { class: 'm-where' }, 'into ', h('b', {}, j.Name), a && a.Line ? ` at line ${a.Line}` : '') : null;
      set(lines,
        where,
        a ? fitted(a.Lines) : null,
        j && !j.Ok ? h('div', { class: 'bad' }, j.Msg || 'The server would not write this.') : null);
    } catch (err) {
      if (seq !== previewSeq) return;
      set(lines, h('span', { class: 'hint' }, err instanceof OfflineError ? 'Offline: saved on the phone, written when it is back.' : ''));
    }
  }, 350);

  const needWords = (need) => need === 'amount' ? 'Type the amount.' : `Choose the ${need}.`;

  // ----- saving -----
  async function save(another) {
    const need = missing(e);
    if (need) { toast(needWords(need)); return; }
    e.payee = e.payee.trim();
    const op = editing || { Kind: 'ledger' };
    op.entry = { ...e };
    op.Txn = txnOf(e, comma());
    op.Comma = comma();
    op.Source = e.source || '';
    if (editing) await amend(op); else await enqueue(op);
    await recordMoney(op, 'queued');
    await put('kv', e.from, e.income ? 'ledgerInto' : 'ledgerFrom');
    await put('kv', e.status, 'ledgerStatus');
    await put('kv', e.source, 'ledgerSource');
    if (e.income) remembered.into = e.from; else remembered.from = e.from;
    remembered.status = e.status; remembered.source = e.source;
    learn(op);
    const what = `${e.payee} ${showAmount(total(e.expr).value, commodity())}`;
    await flush().catch(() => null);
    const after = await get('outbox', op.Id);
    if (!after) toast(`Saved: ${what}`);
    else if (after.state !== 'pending') toast(`Not written: ${after.msg}`);
    else toast(`${what} saved on the phone. It goes when the server is back.`);
    ctx.changed();
    if (editing) { editing = null; history.replaceState(null, '', '#money'); }
    if (another || after && after.state !== 'pending') {
      e = fresh();
      touchedAccount = false;
      touchedFrom = false;
      payee.value = '';
      note.value = ''; note.hidden = true; noteBtn.classList.remove('on');
      saveBtn.textContent = 'Save';
      if (delBtn) delBtn.remove();
      draw();
      drawHistory();
      window.scrollTo({ top: 0 });
    } else {
      e = fresh();
      if (history.length > 1) history.back(); else ctx.go('today');
    }
  }

  // learn puts a saved entry's payee first in the kept index, so it is
  // offered offline and before the next sync.
  async function learn(op) {
    if (!idx) return;
    const t = total(op.entry.expr);
    const p = { Name: op.entry.payee, Count: 1, Last: op.entry.date, Account: op.entry.account,
      Amount: (op.entry.income ? '-' : '') + t.value };
    const old = findPayee(idx.Payees, p.Name);
    if (old) { p.Count = (old.Count || 0) + 1; if (old.Amount && numberOf(old.Amount)?.value === t.value) p.Amount = old.Amount; }
    idx = { ...idx, Payees: [p, ...(idx.Payees || []).filter((x) => x !== old)] };
    const c = await get('cache', INDEX);
    if (c) await put('cache', { ...c, data: idx }, INDEX);
  }

  // ----- the phone's own list -----
  async function drawHistory() {
    const hist = (await get('kv', 'ledgerHistory')) || [];
    const waiting = new Map((await ops()).filter((o) => o.Kind === 'ledger').map((o) => [o.Id, o]));
    // An op in the outbox is the truth about its state; the history fills in the rest.
    const rows = hist.map((x) => {
      const op = waiting.get(x.Id);
      const state = op ? (op.state === 'pending' ? 'queued' : 'refused') : x.state === 'queued' ? 'synced' : x.state;
      return { ...x, state, msg: op ? op.msg || '' : x.msg, entry: (op && op.entry) || x.entry };
    });
    for (const [id, op] of waiting) if (!hist.some((x) => x.Id === id)) rows.unshift({ Id: id, entry: op.entry, state: op.state === 'pending' ? 'queued' : 'refused', msg: op.msg });
    const queued = rows.filter((x) => x.state !== 'synced');
    const done = rows.filter((x) => x.state === 'synced').slice(0, 12);
    const row = (x) => {
      const en = x.entry || {};
      const amt = showAmount(total(en.expr || '').value || '0', commodity());
      const badge = { synced: ['synced', 'ok'], queued: ['queued', 'q'], refused: ['refused', 'bad'] }[x.state] || [x.state, ''];
      return h('li', { class: 'row m-row' + (x.state === 'refused' ? ' stuck' : x.state === 'queued' ? ' pending' : '') },
        h('button', { class: 'inner m-rowbtn', type: 'button', onclick: () => open(x) },
          h('div', { class: 'text' },
            h('div', { class: 'title' }, en.payee || '…'),
            h('div', { class: 'meta' },
              h('span', { class: 'badge m-b-' + badge[1] }, badge[0]),
              h('span', {}, shortNames([en.account || '']).get(en.account || '') || ''),
              h('span', {}, en.date === today() ? 'today' : en.date ? dayName(en.date) : ''),
              x.state === 'refused' && x.msg ? h('span', { class: 'bad m-msg' }, x.msg) : null)),
          h('span', { class: 'm-amt' + (en.income ? ' m-in' : '') }, (en.income ? '+' : '−') + amt)));
    };
    set(list,
      queued.length ? h('section', { class: 'group' }, h('h3', {}, `Waiting to send · ${queued.length}`, h('small', {}, 'tap to edit')),
        h('ul', { class: 'list' }, queued.map(row))) : null,
      done.length ? h('section', { class: 'group' }, h('h3', {}, 'Entered on this phone'), h('ul', { class: 'list' }, done.map(row))) : null);
  }

  async function open(x) {
    if (x.state !== 'synced') { ctx.go('money?edit=' + encodeURIComponent(x.Id)); return; }
    await sheet(`${x.entry?.payee || ''} · written`, [], () => h('div', { class: 'ask' },
      x.file ? h('div', { class: 'm-where' }, 'in ', h('b', {}, x.file), x.line ? ` at line ${x.line}` : '') : null,
      x.lines && x.lines.length ? fitted(x.lines) : h('div', { class: 'hint' }, 'Written (found in the journal after a cut-off send).')));
  }

  // ----- typing -----
  payee.addEventListener('input', () => {
    e.payee = payee.value;
    const p = findPayee(payees(), e.payee);
    if (p && p.Account && !touchedAccount) { e.account = p.Account; setSign(isIncome(p.Account)); }
    draw();
  });
  payee.addEventListener('keydown', (ev) => {
    if (ev.key !== 'Enter') return;
    ev.preventDefault();
    const first = payeeChips.querySelector('button');
    if (first && !findPayee(payees(), payee.value)) first.click(); else payee.blur();
  });
  const root = h('div', { class: 'money' + (editing ? ' m-editing' : '') },
    editing && editing.state !== 'pending' ? h('div', { class: 'notice m-refused' }, h('b', {}, 'The server refused this: '), editing.msg || '') : null,
    h('div', { class: 'm-card' },
      h('div', { class: 'm-top' }, signBtn, fromBtn),
      amountWrap),
    h('div', { class: 'm-sec' }, h('div', { class: 'm-payrow' }, payee, noteBtn), note, payeeChips, lastRow),
    h('div', { class: 'm-sec' }, acctLabel, acctChips),
    h('div', { class: 'm-sec' }, dates, dateInput),
    lines,
    keypad,
    h('div', { class: 'm-savebar' }, editing ? delBtn : saveAnother, saveBtn),
    list);
  // The keypad gives way to the phone's keyboard while a box is being typed in.
  root.addEventListener('focusin', (ev) => { if (ev.target.matches('input[type=text], input[type=search]')) root.classList.add('typing'); });
  amountInput.addEventListener('focus', () => amountWrap.classList.add('editing'));
  amountInput.addEventListener('blur', () => amountWrap.classList.remove('editing'));
  root.addEventListener('focusout', () => setTimeout(() => {
    if (!root.contains(document.activeElement) || !document.activeElement.matches('input[type=text], input[type=search]')) root.classList.remove('typing');
  }, 0));
  ctx.show(root);
  draw();
  drawHistory();
  // An entry sent behind the page (the 30 s sync, the network back) moves in the list.
  const off = onChange(() => { if (!root.isConnected) off(); else drawHistory(); });

  if (!keysBound) {
    keysBound = true;
    // A keyboard (a tablet's, a desktop) types on the keypad too.
    document.addEventListener('keydown', (ev) => {
      if (document.body.dataset.route !== 'money' || ev.metaKey || ev.ctrlKey || ev.altKey) return;
      if (ev.target.closest && ev.target.closest('input, textarea, #sheet')) return;
      const k = ev.key === 'Backspace' ? 'back' : ev.key === 'Escape' ? 'clear' : ev.key === ',' ? '.' : ev.key;
      if (/^[0-9.+=]$/.test(k) || k === 'back' || k === 'clear') {
        const b = document.querySelector(`.keypad [data-key="${k}"]`);
        if (b) { ev.preventDefault(); b.click(); }
      } else if (ev.key === 'Enter') {
        const b = document.querySelector('.m-save');
        if (b && !b.disabled) { ev.preventDefault(); b.click(); }
      }
    });
  }

  // Fresh names behind the drawn form: the kept index is drawn first.
  if (!editing && !e.from && idx) { e.from = moneyAccounts(idx)[0] || ''; draw(); }
  ledgerState(ctx, { fresh: true }).then((st) => {
    if (st.state === 'off' && root.isConnected) { ctx.show(empty('Money entry is off on this server.', st.msg)); return; }
    if (st.index && st.index !== idx) {
      idx = st.index;
      if (!e.from && !editing) e.from = moneyAccounts(idx)[0] || '';
      draw();
    }
  });
}

// moneyEntry is what the More screen shows about money: a way in when it is
// on, the one line saying how to turn it on when it is off, else nothing.
export async function moneyEntry(ctx) {
  const st = await ledgerState(ctx, { fresh: true });
  if (st.state === 'off') {
    return { line: h('li', { class: 'kv m-offline' }, h('span', {}, 'Money entry is off on the server: ', h('code', {}, 'orgs features ledger on'))) };
  }
  if (st.state !== 'on') return {};
  return { tile: h('button', { class: 'tile', onclick: () => ctx.go('money') }, icon('money'), h('span', {}, 'Money: add an expense')) };
}

export function describeMoney(o) {
  const en = o.entry || {};
  return `${en.income ? '+' : '−'}${total(en.expr || '').value || '?'} ${en.payee || ''} → ${en.account || '?'}`;
}
