// Money entries waiting to go: ops of Kind 'ledger' in the outbox (outbox.js),
// sent one at a time and in the order made through POST /ledger/add, not
// through /mobile/batch. The history (kv 'ledgerHistory') is the phone's own
// list of what it entered, each marked queued, synced or refused.
//
// What an answer means:
//   Ok          - written: the op leaves the outbox, the history keeps the lines.
//   Off         - features.ledger is off on the server: the op waits, untouched,
//                 and nothing after it is tried (it goes once the feature is on).
//   Ok false    - refused (it does not balance, no such journal): the op stays,
//                 marked with the server's words, until it is edited or dropped.
//                 The ones after it still go.
//   no answer   - offline, or the server failed on the way: everything waits.
//
// Every op is sent with its own id as /ledger/add's Id, so a send cut off
// after the server wrote it is simply sent again: the server answers the
// first write (Repeat) and writes nothing twice. Kept free of the page so
// the service worker and node tests load it.

export const HISTORY_MAX = 40;

// sendLedger sends the pending ledger ops. deps:
//   post(body)       -> the answer of POST /ledger/add (throws when there is none)
//   save(op), remove(op), record(op, state, extra)
//   isTransient(err) -> true when an error means "try again later"
// It answers {sent, written, refused, offline, off}.
export async function sendLedger(ops, deps) {
  const out = { sent: 0, written: 0, refused: 0, offline: false, off: false };
  const list = ops.filter((o) => o.Kind === 'ledger' && o.state === 'pending').sort((a, b) => (a.Id < b.Id ? -1 : 1));
  for (const op of list) {
    op.inflight = true;
    await deps.save(op);
    let res;
    try {
      out.sent++;
      res = await deps.post({ Source: op.Source || undefined, Txn: op.Txn, Id: 'm-' + op.Id });
    } catch (e) {
      // The server may have written it before the line dropped: the retry
      // carries the same Id.
      if (deps.isTransient(e)) { out.offline = true; return out; }
      op.inflight = false;
      op.msg = e.message || String(e);
      await deps.save(op);
      out.offline = true;
      return out;
    }
    op.inflight = false;
    if (res && res.Ok) {
      await deps.remove(op);
      const a = (res.Added || [])[0] || {};
      await deps.record(op, 'synced', { lines: a.Lines || [], file: res.Name || '', line: a.Line || 0 });
      out.written++;
    } else if (res && res.Off) {
      op.msg = res.Msg || 'Money entry is off on the server.';
      await deps.save(op);
      out.off = true;
      return out;
    } else {
      op.state = 'error';
      op.msg = (res && res.Msg) || 'the server did not take it';
      await deps.save(op);
      await deps.record(op, 'refused', { msg: op.msg });
      out.refused++;
    }
  }
  return out;
}

// historyWith answers the history with op's entry put first (or updated where
// it is), trimmed to HISTORY_MAX. state: queued, synced, refused or gone.
export function historyWith(history, op, state, extra = {}) {
  const list = (history || []).filter((x) => x.Id !== op.Id);
  if (state === 'gone') return list;
  const old = (history || []).find((x) => x.Id === op.Id) || {};
  const item = {
    ...old,
    Id: op.Id,
    at: old.at || Date.now(),
    entry: op.entry || old.entry,
    Txn: op.Txn || old.Txn,
    state,
    msg: state === 'refused' ? extra.msg || op.msg || '' : '',
  };
  if (extra.lines) { item.lines = extra.lines; item.file = extra.file || ''; item.line = extra.line || 0; }
  const at = (history || []).findIndex((x) => x.Id === op.Id);
  if (at >= 0) { list.splice(Math.min(at, list.length), 0, item); return list.slice(0, HISTORY_MAX); }
  return [item, ...list].slice(0, HISTORY_MAX);
}
