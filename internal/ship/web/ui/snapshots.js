import { $, api, busy, el, toast } from './page.js';
import { esc, humanize, humanizeEnum, plural } from './format.js';
import { settingName } from './settings.js';
import { readWhenOpened } from './sections.js';

const when = (time) => new Date(time).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
// The server answers with the names and values of the settings list; a switch is true or false there.
const nameOf = (c, element) => settingName(c, c.index) + (element === undefined ? '' : ` [${element + 1}]`);
const valueOf = (v) => (v === null || v === undefined ? 'no value' : typeof v === 'boolean' ? (v ? 'On' : 'Off') : humanizeEnum(v));
const colours = { applied: 'ok', 'not applied': 'crit', pending: 'new' };
function showVerified({ plans, note }, list) {
  list.append(el(`<p class="hint">${esc(note)}</p>`));
  for (const p of plans) {
    list.append(el(`<h3>Saved ${esc(when(p.applied))}</h3>`), el(`<ul class="changes">${p.changes.map((c) => `<li><span>${esc(nameOf(c, c.arrayIndex))}</span><span><span class="to">${esc(valueOf(c.value))}</span><span class="tag ${colours[c.status] || ''}">${esc(humanize(c.status))}</span>${['applied', 'pending'].includes(c.status) ? '' : `<span class="hint"> now ${esc(valueOf(c.current))}</span>`}</span></li>`).join('')}</ul>`));
  }
}

function showSnapshots({ snapshots }, list) {
  const options = snapshots.map((s) => `<option value="${esc(s.id)}">${esc(when(s.created))} · ${plural(s.files.length, 'file')}</option>`).join('');
  list.append(el('<p class="hint">A snapshot keeps the settings files of the watch on this computer, to see later what a sync, an update or the watch itself changed.</p>'),
    el(`<div class="toolbar tight"><button class="btn small" id="snapshot-save" type="button">Save a snapshot</button>${snapshots.length ? `<label class="check">Compare <select id="diff-from">${options}</select></label><label class="check">with <select id="diff-to"><option value="watch">the watch now</option>${options}</select></label><button class="btn small" id="diff-run" type="button">Compare</button>` : '<span class="hint">No snapshots yet.</span>'}</div>`),
    el('<div id="diff" role="status"></div>'));
  $('#snapshot-save').onclick = () => busy($('#snapshot-save'), async () => {
    try { const s = await api('POST', '/api/settings/snapshots'); toast(`Snapshot of ${plural(s.files.length, 'file')} saved`); section.again(); } catch (e) { toast(e.message, 'bad'); }
  });
  if (snapshots.length) $('#diff-run').onclick = () => busy($('#diff-run'), compare);
}
async function compare() {
  const box = $('#diff');
  box.innerHTML = '<p class="muted">Comparing…</p>';
  try {
    const d = await api('GET', `/api/settings/diff?from=${encodeURIComponent($('#diff-from').value)}&to=${encodeURIComponent($('#diff-to').value)}`);
    const size = (f) => (f.change === 'changed' ? `${f.beforeBytes.toLocaleString()} → ${f.afterBytes.toLocaleString()} B` : f.change);
    box.innerHTML = !d.files.length ? '<p class="muted">Nothing changed.</p>' : `<ul class="pending">${d.files.map((f) => `<li><span class="mono">${esc(f.path)}</span><span class="meta">${esc(size(f))}</span></li>`).join('')}</ul>${d.fields.length ? `
      <div class="table-wrap tall" tabindex="0" role="region" aria-label="Changed values"><table class="files"><thead><tr><th>Setting</th><th>Before</th><th>After</th><th>File</th></tr></thead><tbody>${d.fields.map((f) => `<tr><td>${esc(nameOf(f, f.element))}</td><td>${esc(valueOf(f.before))}</td><td><b>${esc(valueOf(f.after))}</b></td><td class="muted">${esc(f.file.split('/').pop())}</td></tr>`).join('')}</tbody></table></div>` : ''}`;
  } catch (e) { box.innerHTML = `<p class="muted">${esc(e.message)}</p>`; }
}

let section;
export function start() {
  readWhenOpened('#settings-verify', 'Reading the settings of the watch…', () => '/api/settings/verify', showVerified);
  section = readWhenOpened('#settings-snapshots', 'Loading…', () => '/api/settings/snapshots', showSnapshots);
}
