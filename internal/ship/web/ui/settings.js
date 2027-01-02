import { $, api, el, state, toast } from './page.js';
import { esc, fmt, humanize, humanizeEnum, plural } from './format.js';
import { updateActionBar } from './actionbar.js';
import { loadNewFiles } from './pending.js';
import { confirmDialog } from './dialog.js';
import { readAgain, readWhenOpened } from './sections.js';

const groupTitles = {
  deviceSettings: 'Watch', userProfile: 'User profile', zonesTarget: 'Zone targets', hrZone: 'Heart rate zones',
  bikeProfile: 'Bike', hrmProfile: 'Heart rate strap', connectivity: 'Connectivity', ohrSettings: 'Wrist heart rate',
  alarm: 'Alarms', sleepSchedule: 'Sleep schedule', sensorPairing: 'Paired sensors',
  deviceSettings2: 'Watch, more settings', morningReport: 'Morning report', music: 'Music', audioPrompts: 'Audio prompts',
  autoActivityStartRules: 'Automatic activity start', jetLagAdviser: 'Jet lag adviser', timeZones: 'Time zones',
};
const groupOrder = ['deviceSettings', 'deviceSettings2', 'userProfile', 'ohrSettings', 'connectivity', 'alarm', 'sleepSchedule', 'morningReport', 'audioPrompts', 'music', 'timeZones', 'autoActivityStartRules', 'hrZone', 'zonesTarget', 'bikeProfile', 'hrmProfile', 'sensorPairing'];
export async function loadSettings() {
  $('#settings-groups').innerHTML = '<p class="muted">Loading watch settings…</p>';
  try {
    const data = await api('GET', '/api/settings');
    state.rows = data.rows;
    renderSettings();
  } catch (e) { $('#settings-groups').innerHTML = `<p class="muted">${esc(e.message)}</p>`; }
}
export function screensHTML(profiles) {
  if (!profiles.length) return '<p class="muted">The watch has no activity profiles.</p>';
  return profiles.map((p) => `<h3>${esc(p.name || p.file)}</h3>` + (p.error ? `<p class="muted">${esc(p.error)}</p>` : `<ol>${p.screens.map((s) => {
    const text = [s.kind === 'data' ? '' : s.kind[0].toUpperCase() + s.kind.slice(1), s.fields.join(', ')].filter(Boolean).join(': ');
    return `<li${s.on ? '' : ' class="off"'}>${esc(text)}${s.on ? '' : '<span class="tag">off</span>'}</li>`;
  }).join('')}</ol>`)).join('');
}
export const settingName = (r, index = 0) => `${groupTitles[r.mesg] || humanize(r.mesg)} · ${index ? `${index + 1}. ` : ''}${humanize(r.field)}`;
function rowKey(r) { return `${r.mesgNum}[${r.index}].${r.fieldNum}`; }
function isEditable(r) {
  return (r.known || r.offered) && !Array.isArray(r.raw) && r.type !== 'string' && r.mesgNum !== 0 && r.mesgNum !== 49 && r.value !== undefined;
}
export function renderSettings() {
  const root = $('#settings-groups');
  const q = $('#settings-filter').value.trim().toLowerCase();
  const showUnknown = $('#settings-unknown').checked;
  root.replaceChildren();
  const counts = {};
  for (const r of state.rows) if (showUnknown || !r.hidden) counts[r.mesg] = Math.max(counts[r.mesg] || 0, r.index + 1);
  const groups = new Map();
  for (const r of state.rows) {
    if (r.mesgNum === 0 || r.mesgNum === 49) continue;
    if (!showUnknown && r.hidden) continue;
    const label = humanize(r.field);
    const hay = `${r.mesg} ${label} ${r.field} ${fmt(r.value)} ${r.meaning || ''} ${r.note || ''}`.toLowerCase();
    if (q && !hay.includes(q)) continue;
    if (!groups.has(r.mesg)) groups.set(r.mesg, []);
    groups.get(r.mesg).push(r);
  }
  const names = [...groups.keys()].sort((a, b) => {
    const ia = groupOrder.indexOf(a), ib = groupOrder.indexOf(b);
    return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || a.localeCompare(b);
  });
  const jump = $('#settings-jump'); jump.replaceChildren(); jump.hidden = names.length < 2;
  if (!names.length) { root.innerHTML = '<p class="muted">No settings match.</p>'; return; }
  for (const name of names) {
    const rows = groups.get(name);
    const title = groupTitles[name] || (name.startsWith('mesg') || name.startsWith('unknown') ? `Undocumented message ${rows[0].mesgNum}` : humanize(name));
    const chip = el(`<button class="chip" type="button">${esc(title)} <span class="muted">${rows.length}</span></button>`);
    jump.appendChild(chip);
    const g = el(`<section class="group" aria-label="${esc(title)}"><div class="group-head"><h2>${esc(title)}</h2><span class="count">${plural(rows.length, 'field')}${counts[name] > 1 ? ` · ${counts[name]} entries` : ''}</span></div><div class="rows"></div></section>`);
    const list = g.querySelector('.rows');
    for (const r of rows) list.appendChild(settingRow(r, counts[name] > 1));
    root.appendChild(g);
    chip.onclick = () => g.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }
}
export function settingRow(r, repeated) {
  const key = rowKey(r);
  const label = (repeated ? `${r.index + 1}. ` : '') + humanize(r.field);
  const tags = [];
  if (r.managedByConnect) tags.push('<span class="tag connect" title="Also update this setting in Garmin Connect">Garmin Connect</span>');
  if (r.confidence && (r.known || r.confidence === 'guess')) tags.push(`<span class="tag guess">${esc(r.confidence)}</span>`);
  const meta = r.known ? [r.units, r.note].filter(Boolean).join(' · ') : ['Undocumented.', r.note].filter(Boolean).join(' ');
  let control;
  const isBool = isEditable(r) && r.type === 'bool';
  if (isEditable(r) && r.options && r.options.length) {
    const cur = fmt(r.value);
    // A value outside the named options (for example a bit mask) stays selectable as a number.
    const named = r.options.includes(cur);
    const opts = named ? r.options : [cur, ...r.options];
    control = `<select data-key="${esc(key)}" aria-label="${esc(label)}">${opts.map((o) => `<option value="${esc(o)}" ${o === cur ? 'selected' : ''}>${esc(!named && o === cur ? `${o} (unnamed value)` : humanizeEnum(o))}</option>`).join('')}</select>`;
  } else if (isBool) {
    // WebView2 lacks the switch attribute; role="switch" carries the same semantics and the class draws it.
    control = `<input type="checkbox" class="switch" switch role="switch" data-key="${esc(key)}" aria-label="${esc(label)}" ${Number(r.raw) ? 'checked' : ''}>`;
  } else if (isEditable(r)) {
    control = `<input type="number" step="any" data-key="${esc(key)}" aria-label="${esc(label)}" value="${esc(fmt(r.value))}">`;
  } else {
    const change = r.meaning && !Array.isArray(r.raw) ? `<button class="btn small" type="button" aria-label="Change ${esc(label)}">Change</button>` : '';
    control = `<div class="fixed">${r.meaning ? `<span title="${esc(fmt(r.value))}">${esc(r.meaning)}</span>` : `<span class="num">${esc(fmt(r.value)) || '–'}</span>`}${change}</div>`;
  }
  const row = el(`<div class="row ${isEditable(r) ? '' : 'readonly'}"><div><div class="label">${esc(label)}${tags.join('')}</div><div class="key">${esc(r.mesg)}.${esc(r.field)}${r.known ? '' : ` · ${r.mesgNum}.${r.fieldNum}`}</div></div><div class="control">${control}</div><div class="meta">${esc(meta)}</div></div>`);
  const change = row.querySelector('button'), ctl = row.querySelector('[data-key]');
  if (change) change.onclick = () => offerValues(r, row, repeated);
  if (ctl) {
    // Switches submit 1 or 0, which the settings encoder accepts for bool fields.
    const read = () => (isBool ? (ctl.checked ? '1' : '0') : ctl.value);
    const shown = (v) => (isBool ? (v === '1' ? 'On' : 'Off') : ctl.tagName === 'SELECT' ? humanizeEnum(v) : v);
    if (state.pending.has(key)) {
      const v = state.pending.get(key).value;
      if (isBool) ctl.checked = v === '1'; else ctl.value = v;
      ctl.classList.add('changed');
    }
    ctl.addEventListener('change', () => {
      const orig = isBool ? (Number(r.raw) ? '1' : '0') : fmt(r.value);
      const value = read();
      if (value === orig) { state.pending.delete(key); ctl.classList.remove('changed'); }
      else {
        state.pending.set(key, { mesg: String(r.mesgNum), index: r.index, field: String(r.fieldNum), value, label: `${groupTitles[r.mesg] || humanize(r.mesg)} · ${label}`, from: shown(orig), to: shown(value), managed: r.managedByConnect });
        ctl.classList.add('changed');
      }
      updateActionBar();
    });
  }
  return row;
}
// The values of a field that Garmin does not document are named in the schema of its message.
async function offerValues(r, row, repeated) {
  try {
    const { options } = (await api('GET', '/api/schema?mesg=' + r.mesgNum)).find((f) => f.num === r.fieldNum);
    Object.assign(r, { value: r.meaning, options, offered: true });
  } catch (e) { toast(e.message, 'bad'); return; }
  const open = settingRow(r, repeated);
  row.replaceWith(open);
  open.querySelector('select').focus();
}
export async function applySettings() {
  const list = [...state.pending.values()], epoch = state.epoch;
  const body = `<ul class="changes">${list.map((c) => `<li><span>${esc(c.label)}</span><span><span class="from">${esc(c.from)}</span><span class="to">${esc(c.to)}</span></span></li>`).join('')}</ul><p class="note">Unplug the watch after saving to apply these changes.</p>`;
  if (!await confirmDialog({ title: 'Save watch settings?', body, ok: 'Save changes' })) return;
  if (epoch !== state.epoch) { toast('Not saved: the watch was reloaded or disconnected.', 'warn'); return; }
  try {
    const res = await api('POST', '/api/settings/apply', { changes: list.map(({ mesg, index, field, value }) => ({ mesg, index, field, value })) });
    state.pending.clear(); updateActionBar();
    toast(res.note, list.some((c) => c.managed) ? 'warn' : '');
    loadNewFiles(); readAgain('#settings-verify');
  } catch (e) { toast(e.message, 'bad'); }
}

export function start() {
  readWhenOpened('#settings-screens', 'Reading the activity profiles…', () => '/api/settings/screens', ({ profiles }, list) => { list.innerHTML = screensHTML(profiles); });
  $('#settings-filter').addEventListener('input', renderSettings);
  $('#settings-unknown').addEventListener('change', renderSettings);
}
