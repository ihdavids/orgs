// Money entry's arithmetic and choices, kept free of the page and the
// database so it can be tested on its own (node --test, see
// docs/claude/mobile.md) and loaded by the service worker.
//
// Amounts are added up exactly: each term is read as a whole number of its
// smallest unit (BigInt), never as a float, so 0.1+0.2 is 0.3 and a
// commodity with eight decimals keeps them. The phone works out only what
// the keypad shows; laying the transaction out, the commodity's style and
// whether it balances are the server's (POST /ledger/add).

export const MAX_DECIMALS = 8;
const MAX_LEN = 32;

// press is the keypad: the expression after one more key. Keys are the
// digits, '.', '+', 'back' and 'clear'.
export function press(expr, key) {
  expr = expr || '';
  const term = expr.slice(expr.lastIndexOf('+') + 1);
  if (key === 'clear') return '';
  if (key === 'back') return expr.slice(0, -1);
  if (expr.length >= MAX_LEN) return expr;
  if (key === '+') {
    if (!term || term === '.') return expr;
    if (evalTerm(term) === null) return expr;
    return expr.replace(/\.$/, '') + '+';
  }
  if (key === '.' || key === ',') {
    if (term.includes('.')) return expr;
    return expr + (term ? '.' : '0.');
  }
  if (/^[0-9]$/.test(key)) {
    if (term.includes('.') && term.length - term.indexOf('.') > MAX_DECIMALS) return expr;
    // No leading zeros: "0" then "5" is "5", "0" then "0" stays "0".
    if (term === '0') return expr.slice(0, -1) + key;
    return expr + key;
  }
  return expr;
}

// evalTerm reads one term as [units, decimals], or null.
function evalTerm(t) {
  if (!/^(\d+\.?\d*|\.\d+)$/.test(t)) return null;
  const [w, f = ''] = t.split('.');
  return [BigInt((w || '0') + f), f.length];
}

// total adds an expression up. It answers {ok, value, terms, zero}: value is
// the sum as a plain decimal ("44.1"), terms how many numbers were added.
// A trailing '+' or '.' is ignored, so the total shows while typing.
export function total(expr) {
  const parts = (expr || '').replace(/[+.]$/, '').split('+').filter((x) => x !== '');
  if (!parts.length) return { ok: false, value: '', terms: 0, zero: true };
  const read = parts.map(evalTerm);
  if (read.some((x) => x === null)) return { ok: false, value: '', terms: parts.length, zero: true };
  const scale = Math.max(...read.map((x) => x[1]));
  let sum = 0n;
  for (const [u, d] of read) sum += u * 10n ** BigInt(scale - d);
  return { ok: true, value: decimal(sum, scale), terms: parts.length, zero: sum === 0n };
}

// decimal writes units with scale decimals, trailing zeros after the point
// dropped (the server writes the commodity's own number of places).
export function decimal(units, scale) {
  const neg = units < 0n;
  let s = (neg ? -units : units).toString().padStart(scale + 1, '0');
  if (scale > 0) {
    s = s.slice(0, -scale) + '.' + s.slice(-scale);
    s = s.replace(/0+$/, '').replace(/\.$/, '');
  }
  return (neg && s !== '0' ? '-' : '') + s;
}

// numberOf reads an amount as the server writes it ("$1,234.50", "-84.10 CAD",
// "1.234,50 €") into a plain decimal without its sign, and whether it was
// negative. comma: the journal writes a decimal comma.
export function numberOf(text, comma = false) {
  const s = String(text || '');
  const first = s.search(/\d/);
  const neg = first > 0 && s.slice(0, first).includes('-');
  let n = (s.match(/[0-9][0-9.,]*/) || [''])[0];
  n = comma ? n.replace(/\./g, '').replace(',', '.') : n.replace(/,/g, '');
  if (!/^\d+(\.\d+)?$/.test(n)) return null;
  return { value: total(n).value, neg };
}

// decimalComma says whether the journal writes 1.234,50: the index's
// DecimalMark, else a guess from the amounts it shows (an older server).
export function decimalComma(index) {
  if (index && index.DecimalMark) return index.DecimalMark === ',';
  let comma = 0, point = 0;
  const seen = [...(index?.Payees || []).map((p) => p.Amount),
    ...(index?.Accounts || []).flatMap((a) => (a.Balance || []).map((b) => b.Text))];
  for (const t of seen) {
    if (!t) continue;
    if (/\d,\d{1,2}(?!\d)/.test(t) && !/\d\.\d{1,2}(?!\d)/.test(t)) comma++;
    else if (/\d\.\d/.test(t)) point++;
  }
  return comma > point;
}

// wireAmount is the total as the journal reads it, signed.
export function wireAmount(value, negative, comma = false) {
  if (!value) return '';
  const v = comma ? value.replace('.', ',') : value;
  return (negative ? '-' : '') + v;
}

// showAmount is the total for people: grouped, with the commodity where the
// journal puts it ("$44.10", "44.10 CAD"). Money shows two places at least.
export function showAmount(value, commodity, opts = {}) {
  const { negative = false } = opts;
  const v = value || '0';
  const [w, f = ''] = v.replace(/^-/, '').split('.');
  const places = Math.max(f.length, opts.places ?? 2);
  const group = (w || '0').replace(/^0+(?=\d)/, '').replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  const n = (places ? group + '.' + f.padEnd(places, '0') : group);
  const sign = negative ? '−' : '';
  const c = commodity || '';
  if (!c) return sign + n;
  if (c.length === 1 && !/[A-Za-z]/.test(c)) return sign + c + n;
  return sign + n + ' ' + c;
}

// ---------------------------------------------------------------------------
// Accounts.
// ---------------------------------------------------------------------------

export const isExpense = (a) => /^expenses?(:|$)/i.test(a || '');
export const isIncome = (a) => /^(income|revenues?)(:|$)/i.test(a || '');
// Where money is kept: what a purchase is paid from (the server's moneyAccount, less equity).
export const isMoney = (a) => /^(assets|liabilities)(:|$)/i.test(a || '');

// categories is the accounts a purchase (or, with income, a payment) goes to,
// most used first. Journals with other top names fall back to every account
// that is not a bank, card or equity.
export function categories(index, income) {
  const all = (index?.Accounts || []).filter((a) => !a.Closed);
  let list = all.filter((a) => (income ? isIncome(a.Name) : isExpense(a.Name)));
  if (!list.length) list = all.filter((a) => !isMoney(a.Name) && !/^equity/i.test(a.Name));
  return byUse(list).map((a) => a.Name);
}

export function moneyAccounts(index) {
  const all = (index?.Accounts || []).filter((a) => !a.Closed);
  return byUse(all.filter((a) => isMoney(a.Name))).map((a) => a.Name);
}

function byUse(list) {
  return [...list].sort((x, y) => (y.Count || 0) - (x.Count || 0) || String(y.Last || '').localeCompare(String(x.Last || '')) || x.Name.localeCompare(y.Name));
}

// shortNames gives each account the fewest trailing parts that tell it from
// the others: Groceries, but Car › Insurance beside Home › Insurance.
export function shortNames(names) {
  const out = new Map();
  const parts = names.map((n) => n.split(':'));
  for (let i = 0; i < names.length; i++) {
    let k = 1;
    const p = parts[i];
    while (k < p.length) {
      const tail = p.slice(-k).join(':');
      const clash = parts.some((q, j) => j !== i && q.slice(-k).join(':') === tail);
      if (!clash) break;
      k++;
    }
    out.set(names[i], p.slice(-k).join(' › '));
  }
  return out;
}

// ---------------------------------------------------------------------------
// Payees: recent first, then fuzzy.
// ---------------------------------------------------------------------------

// fuzzy scores q as a subsequence of s (both lower case): higher is better,
// -1 when it is not one. Runs and word starts score more.
export function fuzzy(q, s) {
  let score = 0, run = 0, j = 0;
  for (let i = 0; i < s.length && j < q.length; i++) {
    if (s[i] === q[j]) {
      run++;
      score += 1 + run * 2 + (i === 0 || /[\s\-_:./&]/.test(s[i - 1]) ? 4 : 0);
      j++;
    } else run = 0;
  }
  return j === q.length ? score - s.length * 0.05 : -1;
}

// payeeMatches is the payees to offer for what is typed: with nothing typed,
// the most recent; then names that start with it, then names with a word that
// does (both in the index's order, which is most recent first), then the
// rest by fuzzy score.
export function payeeMatches(payees, typed, n = 8) {
  const list = (payees || []).filter((p) => p && p.Name);
  const q = (typed || '').trim().toLowerCase();
  if (!q) return list.slice(0, n);
  const starts = [], words = [], fuzz = [];
  for (const p of list) {
    const s = p.Name.toLowerCase();
    if (s === q) continue;
    if (s.startsWith(q)) starts.push(p);
    else if (s.split(/[\s\-_&/.]+/).some((w) => w.startsWith(q)) || s.includes(' ' + q)) words.push(p);
    else {
      const f = fuzzy(q, s);
      if (f > 0) fuzz.push([f, p]);
    }
  }
  fuzz.sort((a, b) => b[0] - a[0]);
  const exact = list.filter((p) => p.Name.toLowerCase() === q);
  return [...exact, ...starts, ...words, ...fuzz.map((x) => x[1])].slice(0, n);
}

export function findPayee(payees, name) {
  const q = (name || '').trim().toLowerCase();
  return q ? (payees || []).find((p) => (p.Name || '').toLowerCase() === q) || null : null;
}

// ---------------------------------------------------------------------------
// The transaction.
// ---------------------------------------------------------------------------

// txnOf is what POST /ledger/add takes for an entry. An expense posts the
// total to its category and leaves the paid-from side for the journal to
// balance; income posts it negated to the income account and the rest into
// the account it went to.
export function txnOf(e, comma = false) {
  const t = total(e.expr);
  const txn = {
    Date: e.date,
    Status: e.status || '',
    Payee: (e.payee || '').trim(),
    Postings: [
      { Account: (e.account || '').trim(), Amount: wireAmount(t.value, !!e.income, comma) },
      { Account: (e.from || '').trim() },
    ],
  };
  if ((e.note || '').trim()) txn.Note = e.note.trim();
  return txn;
}

// missing says what an entry still needs before it can be saved, or ''.
export function missing(e) {
  const t = total(e.expr);
  if (!t.ok || t.zero) return 'amount';
  if (!(e.payee || '').trim()) return 'payee';
  if (!(e.account || '').trim()) return e.income ? 'income account' : 'category';
  if (!(e.from || '').trim()) return e.income ? 'account it went to' : 'account it was paid from';
  if (!/^\d{4}-\d{2}-\d{2}$/.test(e.date || '')) return 'date';
  return '';
}

// sameTxn says whether a transaction the server lists (GET
// /ledger/transactions, its Txn) is the one an entry would write: used only
// when a send was cut off before its answer came back, so a retry does not
// write it twice.
export function sameTxn(listed, txn, comma = false) {
  if (!listed || !txn) return false;
  if ((listed.Date || '') !== txn.Date) return false;
  if ((listed.Payee || '').trim().toLowerCase() !== (txn.Payee || '').trim().toLowerCase()) return false;
  const want = txn.Postings.map((p) => p.Account).sort().join('|');
  const got = (listed.Postings || []).map((p) => p.Account).sort().join('|');
  if (want !== got) return false;
  const amt = txn.Postings.find((p) => p.Amount);
  const had = (listed.Postings || []).find((p) => p.Account === amt.Account && p.Amount);
  if (!had) return false;
  const a = numberOf(amt.Amount, comma), b = numberOf(had.Amount, comma);
  return !!a && !!b && a.value === b.value && a.neg === b.neg;
}
