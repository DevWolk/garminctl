import { $, api, el, state, toast } from './page.js';
import { esc, humanize, humanizeEnum } from './format.js';
import { settingName } from './settings.js';
import { readWhenOpened } from './sections.js';

const when = (time) => new Date(time).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
// The page saves a change with the numbers of its field; the row has the names and the type.
const rowOf = (c) => state.rows.find((r) => r.mesgNum === c.mesgNum && r.fieldNum === c.fieldNum) || c;
const valueOf = (c, v) => (rowOf(c).type === 'bool' ? (Number(v) ? 'On' : 'Off') : humanizeEnum(v));
const colours = { applied: 'ok', 'not applied': 'crit', pending: 'new' };
function showVerified({ plans, note }, list) {
  list.append(el(`<p class="hint">${esc(note)}</p>`));
  for (const p of plans) {
    list.append(el(`<h3>Saved ${esc(when(p.applied))}</h3>`), el(`<ul class="changes">${p.changes.map((c) => `<li><span>${esc(settingName(rowOf(c), c.index))}</span><span><span class="to">${esc(valueOf(c, c.value))}</span><span class="tag ${colours[c.status] || ''}">${esc(humanize(c.status))}</span>${['applied', 'pending'].includes(c.status) ? '' : `<span class="hint"> now ${esc(valueOf(c, c.current))}</span>`}</span></li>`).join('')}</ul>`));
  }
}

function showSnapshots({ snapshots }, list) {
  const options = snapshots.map((s) => `<option value="${esc(s.id)}">${esc(when(s.created))} · ${s.files.length} files</option>`).join('');
  list.append(el('<p class="hint">A snapshot keeps the settings files of the watch on this computer, to see later what a sync, an update or the watch itself changed.</p>'),
    el(`<div class="toolbar tight"><button class="btn small" id="snapshot-save" type="button">Save a snapshot</button>${snapshots.length ? `<label class="check">Compare <select id="diff-from">${options}</select></label><label class="check">with <select id="diff-to"><option value="watch">the watch now</option>${options}</select></label><button class="btn small" id="diff-run" type="button">Compare</button>` : '<span class="hint">No snapshots yet.</span>'}</div>`),
    el('<div id="diff" role="status"></div>'));
  $('#snapshot-save').onclick = async () => {
    try { const s = await api('POST', '/api/settings/snapshots'); toast(`Snapshot of ${s.files.length} files saved`); loadSnapshots(); } catch (e) { toast(e.message, 'bad'); }
  };
  if (snapshots.length) $('#diff-run').onclick = compare;
}
async function compare() {
  const box = $('#diff'), button = $('#diff-run');
  box.innerHTML = '<p class="muted">Comparing…</p>'; button.disabled = true;
  try {
    const d = await api('GET', `/api/settings/diff?from=${encodeURIComponent($('#diff-from').value)}&to=${encodeURIComponent($('#diff-to').value)}`);
    const size = (f) => (f.change === 'changed' ? `${f.beforeBytes.toLocaleString()} → ${f.afterBytes.toLocaleString()} B` : f.change);
    const value = (v) => (v === null ? '–' : humanizeEnum(v));
    box.innerHTML = !d.files.length ? '<p class="muted">Nothing changed.</p>' : `<ul class="pending">${d.files.map((f) => `<li><span class="mono">${esc(f.path)}</span><span class="meta">${esc(size(f))}</span></li>`).join('')}</ul>${d.fields.length ? `
      <div class="table-wrap tall" tabindex="0" role="region" aria-label="Changed values"><table class="files"><thead><tr><th>Setting</th><th>Before</th><th>After</th><th>File</th></tr></thead><tbody>${d.fields.map((f) => `<tr><td>${esc(settingName(f, f.index))}${f.element === undefined ? '' : ` [${f.element + 1}]`}</td><td>${esc(value(f.before))}</td><td><b>${esc(value(f.after))}</b></td><td class="muted">${esc(f.file.split('/').pop())}</td></tr>`).join('')}</tbody></table></div>` : ''}`;
  } catch (e) { box.innerHTML = `<p class="muted">${esc(e.message)}</p>`; }
  button.disabled = false;
}

let loadSnapshots;
export function start() {
  readWhenOpened('#settings-verify', 'Reading the settings of the watch…', () => '/api/settings/verify', showVerified);
  loadSnapshots = readWhenOpened('#settings-snapshots', 'Loading…', () => '/api/settings/snapshots', showSnapshots);
}
