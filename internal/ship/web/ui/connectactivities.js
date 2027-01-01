import { $, api, busy, el, prefs, state, toast } from './page.js';
import { accountError, esc, fmtDur, humanize, humanizeEnum, pace, plural } from './format.js';
import { navigate, routePath } from './routes.js';
import { focusRow, hideActivity, markActivity } from './activities.js';
import { confirmDialog } from './dialog.js';
import { readAgain, readWhenOpened } from './sections.js';

// The activities kept in Garmin Connect, which has them after the watch has deleted its files. In an
// address they are connect:ID, as in the MCP tools.
const pageSize = 40;
const found = { list: null, more: false, types: new Set(), asked: null }; // asked is the newest request that runs
const query = () => ({ search: $('#connect-q').value.trim(), type: $('#connect-type').value, to: $('#connect-to').value });
const when = (text) => new Date(text.replace(' ', 'T')).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
const km = (m) => `${(m / 1000).toFixed(2)} km`;
export async function loadConnectActivities(more) {
  const tb = $('#connect-table tbody'), asked = found.asked = {};
  if (!more) tb.innerHTML = '<tr><td colspan="7" class="muted">Loading from Garmin Connect…</td></tr>';
  const params = new URLSearchParams(Object.entries({ start: more ? found.list.length : 0, limit: pageSize, ...query() }).filter(([, v]) => v));
  try {
    const { activities } = await api('GET', '/api/connect/activities?' + params);
    if (found.asked !== asked) return; // another search is newer, or another account
    found.asked = null;
    found.list = more ? [...found.list, ...activities] : activities;
    found.more = activities.length === pageSize;
    renderConnectActivities();
    if (more) focusRow(tb, found.list.length - activities.length);
  } catch (e) {
    if (found.asked !== asked) return;
    found.asked = null;
    if (more) { toast(accountError(e), 'bad'); return; }
    found.list = null; tb.innerHTML = `<tr><td colspan="7" class="muted">${esc(accountError(e))}</td></tr>`;
  }
}
function renderConnectActivities() {
  const tb = $('#connect-table tbody'), select = $('#connect-type'), chosen = select.value;
  for (const a of found.list) found.types.add(a.type);
  select.innerHTML = '<option value="">any</option>' + [...found.types].sort().map((t) => `<option value="${esc(t)}"${t === chosen ? ' selected' : ''}>${esc(humanize(t))}</option>`).join('');
  tb.replaceChildren(...found.list.map((a) => el(`<tr class="act" data-item="connect:${a.id}"><td><a href="${routePath('health', 'connect:' + a.id)}">${esc(when(a.start))}</a></td><td>${esc(a.name)}</td><td>${esc(humanize(a.type))}</td><td class="num">${a.distanceM ? km(a.distanceM) : ''}</td><td class="num">${fmtDur(a.durationSec)}</td><td class="num">${Math.round(a.avgHr) || ''}</td><td class="num">${Math.round(a.calories) || ''}</td></tr>`)));
  if (!found.list.length) tb.innerHTML = '<tr><td colspan="7" class="muted">No activities found in Garmin Connect.</td></tr>';
  markActivity();
  if (!found.more) return;
  const tr = el('<tr><td colspan="7"><button class="btn small" type="button">Show more</button></td></tr>'), button = tr.querySelector('button');
  button.onclick = () => busy(button, () => loadConnectActivities(true));
  tb.append(tr);
}
// The list of Garmin Connect is read when it is shown, and again after a change.
export function showSource(source) {
  state.health.source = source;
  document.querySelectorAll('[data-source]').forEach((b) => { b.classList.toggle('active', b.dataset.source === source); b.setAttribute('aria-pressed', b.dataset.source === source); });
  const connect = source === 'connect';
  $('#acts-filters').hidden = $('#acts-watch').hidden = $('#acts-status').hidden = connect;
  $('#connect-filters').hidden = $('#acts-connect').hidden = !connect;
  if (connect && !found.list && !found.asked) loadConnectActivities(); else markActivity();
}
export function connectActivitiesChanged() { found.list = found.asked = null; if (state.health.source === 'connect' && state.tab === 'health') loadConnectActivities(); }

// What was typed into a form is given up only after a yes.
export async function mayLeaveActivity() {
  if (!state.health.edited) return true;
  if (!await confirmDialog({ title: 'Discard unsaved changes?', body: '<p>Your changes to the activity are not saved in Garmin Connect.</p>', ok: 'Discard' })) return false;
  state.health.edited = false;
  return true;
}
function closeActivity() { state.health.selAct = null; hideActivity(); markActivity(); }
export function forgetConnectActivity() { if (state.health.selAct?.startsWith('connect:')) closeActivity(); }

export async function showConnectActivity(id) {
  const box = $('#act-detail'), item = state.health.selAct = 'connect:' + id;
  box.hidden = false; box.innerHTML = '<p class="muted">Loading from Garmin Connect…</p>';
  state.health.shown = null;
  try { const d = await api('GET', '/api/connect/activities/' + id); if (state.health.selAct === item) renderDetail(d); }
  catch (e) { if (state.health.selAct === item) box.innerHTML = `<p class="muted">${esc(accountError(e))}</p>`; }
}
const fact = (name, value) => (value ? `<dt>${name}</dt><dd>${esc(value)}</dd>` : '');
const some = (...parts) => parts.filter(Boolean).join(' · ');
const exerciseText = (s) => (s.type === 'REST' ? 'Rest' : humanizeEnum((s.exercise || s.category || 'unknown').toLowerCase()));
function renderDetail(d) {
  const box = $('#act-detail'), w = d.weather || {}, item = 'connect:' + d.id;
  state.health.shown = item; state.health.edited = false;
  box.innerHTML = `<h2>${esc(d.name)}</h2>
    <p class="hint">${esc(humanize(d.type))} · ${esc(when(d.start))}</p>
    <div class="act-export"><button class="btn small" id="connect-edit" type="button">Edit</button>${d.sets ? '<button class="btn small" id="connect-sets" type="button">Change sets</button>' : ''}<a class="btn small" href="https://connect.garmin.com/modern/activity/${d.id}" target="garmin-connect" rel="noopener">Garmin Connect ↗</a><button class="btn small danger" id="connect-delete" type="button">Delete</button></div>
    ${d.description ? `<p class="text">${esc(d.description)}</p>` : ''}
    <dl class="facts">${fact('Distance', d.distanceM && km(d.distanceM))}${fact('Time', fmtDur(d.durationSec))}${fact('Pace', d.distanceM && /run|walk|hik/.test(d.type) && pace(d.distanceM / d.durationSec))}${fact('Heart rate', some(d.avgHr && `${Math.round(d.avgHr)} avg`, d.maxHr && `${Math.round(d.maxHr)} max`))}${fact('Calories', Math.round(d.calories))}${fact('Ascent', d.ascentM && `${Math.round(d.ascentM)} m`)}${fact('Training effect', some(d.aerobicEffect && `${d.aerobicEffect.toFixed(1)} aerobic`, d.anaerobicEffect && `${d.anaerobicEffect.toFixed(1)} anaerobic`, d.effectLabel && humanize(d.effectLabel)))}${fact('Training load', Math.round(d.trainingLoad))}${fact('Effort', some(d.rpe && `${d.rpe} of 10`, d.feel && `felt ${d.feel}`))}${fact('Weather', some(w.description, w.tempC !== undefined && `${w.tempC} °C`, w.windKmh !== undefined && `wind ${w.windKmh} km/h`))}${fact('Heart rate zones', d.hrZones.some((z) => z.sec) && d.hrZones.map((z) => `${z.zone}: ${fmtDur(z.sec)}`).join(' · '))}</dl>
    <div class="toolbar tight" id="connect-gear"></div>
    ${d.sets ? `<table class="files"><thead><tr><th>Set</th><th>Exercise</th><th class="num">Reps</th><th class="num">Weight</th><th class="num">Time</th></tr></thead><tbody>${d.sets.map((s, i) => `<tr><td>${i + 1}</td><td>${esc(exerciseText(s))}</td><td class="num">${s.reps || ''}</td><td class="num">${s.weightKg ? s.weightKg + ' kg' : ''}</td><td class="num">${s.durationSec ? fmtDur(s.durationSec) : ''}</td></tr>`).join('')}</tbody></table>` : ''}
    ${d.laps.length > 1 ? `<table class="files"><thead><tr><th>Lap</th><th class="num">Time</th><th class="num">Distance</th><th class="num">HR</th></tr></thead><tbody>${d.laps.map((l) => `<tr><td>${l.index}</td><td class="num">${fmtDur(l.durationSec)}</td><td class="num">${l.distanceM ? km(l.distanceM) : ''}</td><td class="num">${Math.round(l.avgHr) || ''}</td></tr>`).join('')}</tbody></table>` : ''}
    ${d.errors ? `<p class="hint">${esc(d.errors.join(' · '))}</p>` : ''}`;
  renderGear(d);
  $('#connect-edit').onclick = () => editActivity(d);
  if (d.sets) $('#connect-sets').onclick = () => editSets(d);
  $('#connect-delete').onclick = async () => {
    if (!await confirmDialog({ title: `Delete “${d.name}” from Garmin Connect?`, body: `<p>The activity of ${esc(when(d.start))}. Garmin Connect cannot restore it. The file on the watch stays.</p>`, ok: 'Delete' })) return;
    try { await api('DELETE', '/api/connect/activities/' + d.id); } catch (e) { toast(accountError(e), 'bad'); return; }
    toast('Deleted ' + d.name);
    const at = (found.list || []).findIndex((a) => a.id === d.id);
    if (at >= 0) { found.list.splice(at, 1); renderConnectActivities(); }
    if (state.health.selAct !== item) return; // another one was opened meanwhile
    closeActivity();
    if (state.tab !== 'health') return;
    navigate('health', '', null, true);
    if (at >= 0) focusRow($('#connect-table tbody'), Math.min(at, found.list.length - 1));
  };
}
async function save(d, url, body, done) {
  let fresh;
  try { fresh = await api('PUT', url, body); } catch (e) { toast(accountError(e), 'bad'); return; }
  toast(done);
  const listed = found.list?.find((a) => a.id === d.id);
  if (listed) { Object.assign(listed, fresh); renderConnectActivities(); }
  if (state.health.selAct === 'connect:' + d.id) renderDetail(fresh);
}
function editActivity(d) {
  const choice = (list, now) => (now ? '' : '<option value="">not set</option>') + list.map((v) => `<option${String(v) === String(now) ? ' selected' : ''}>${v}</option>`).join('');
  const form = el(`<form class="form">
    <label>Name<input name="name" type="text" value="${esc(d.name)}" required></label>
    <label>Description<textarea name="description" rows="3">${esc(d.description || '')}</textarea></label>
    <label>Type<input name="type" type="text" list="connect-types" value="${esc(d.type)}" required></label>
    <datalist id="connect-types">${[...found.types].sort().map((t) => `<option>${esc(t)}</option>`).join('')}</datalist>
    <label>Effort, 1 to 10<select name="rpe">${choice([1, 2, 3, 4, 5, 6, 7, 8, 9, 10], d.rpe)}</select></label>
    <label>How it felt<select name="feel">${choice(['very weak', 'weak', 'normal', 'strong', 'very strong'], d.feel)}</select></label>
    <div class="act-export"><button class="btn small primary" type="submit">Save in Garmin Connect</button><button class="btn small" type="button">Cancel</button></div></form>`);
  form.querySelector('button[type=button]').onclick = () => renderDetail(d);
  form.addEventListener('input', () => { state.health.edited = true; });
  form.onsubmit = (ev) => {
    ev.preventDefault();
    const now = { name: d.name, description: d.description || '', type: d.type, rpe: String(d.rpe || ''), feel: d.feel || '' };
    // Only what was changed is sent; effort and feel cannot be taken back to "not set".
    const change = Object.fromEntries(Object.keys(now).map((k) => [k, form.querySelector(`[name=${k}]`).value]).filter(([k, v]) => v !== now[k]));
    if (change.rpe) change.rpe = Number(change.rpe);
    if (Object.keys(change).length) return busy(form.querySelector('button[type=submit]'), () => save(d, '/api/connect/activities/' + d.id, change, 'Saved in Garmin Connect'));
    renderDetail(d);
  };
  $('#act-detail').replaceChildren(form); form.querySelector('input').focus();
}
const setText = (s) => [exerciseText(s), s.reps && plural(s.reps, 'rep'), s.weightKg && `${s.weightKg} kg`, s.durationSec && fmtDur(s.durationSec)].filter(Boolean).join(' · ');
function editSets(d) {
  const ids = new Map(); // of the exercises, by what may be typed: the id, or a title that only one of them has
  const idOf = (input) => (input.value === input.defaultValue ? input.value : ids.get(input.value.trim().toLowerCase()));
  const number = (name, v, unit) => `<label class="check"><input type="number" name="${name}" min="0" step="${name === 'reps' ? 1 : 'any'}" value="${v || ''}"> ${unit}</label>`;
  const line = (s) => el(`<li data-type="${esc(s.type)}">${s.type === 'REST' ? '<span>Rest</span>' : `<input type="text" name="exercise" aria-label="Exercise" list="exercises" value="${esc([s.category, s.exercise].filter(Boolean).join('/'))}">${number('reps', s.reps, 'reps')}${number('weightKg', s.weightKg, 'kg')}`}${number('durationSec', s.durationSec, 's')}<button class="btn small danger" type="button">Remove</button></li>`);
  const form = el(`<form class="form"><p class="hint">Type a part of an exercise’s name and choose it.</p><datalist id="exercises"></datalist><ol class="sets"></ol>
    <div class="act-export"><button class="btn small primary" type="submit">Save in Garmin Connect</button><button class="btn small" type="button" id="sets-add">Add a set</button><button class="btn small" type="button" id="sets-cancel">Cancel</button></div></form>`);
  const list = form.querySelector('ol');
  const edited = () => { state.health.edited = true; };
  const exerciseOf = (li) => li.querySelector('[name=exercise]'); // a rest has none
  const add = (s) => {
    const li = line(s);
    li.querySelector('button').onclick = () => { li.remove(); edited(); };
    exerciseOf(li)?.addEventListener('input', (ev) => ev.target.setCustomValidity(''));
    list.append(li);
    return li;
  };
  d.sets.forEach(add);
  form.addEventListener('input', edited);
  form.querySelector('#sets-add').onclick = () => { edited(); add(d.sets.findLast((s) => s.type !== 'REST') || { type: 'ACTIVE' }).querySelector('input').focus(); };
  form.querySelector('#sets-cancel').onclick = () => renderDetail(d);
  form.onsubmit = async (ev) => {
    ev.preventDefault();
    for (const input of [...list.children].map(exerciseOf)) {
      if (!input?.value) continue;
      const id = idOf(input);
      if (!id) { input.setCustomValidity('Choose an exercise from the list.'); input.reportValidity(); return; }
      input.value = id;
    }
    const sets = [...list.children].map((li) => {
      const value = (name) => li.querySelector(`[name=${name}]`)?.value || '', [category, exercise] = value('exercise').split('/');
      return { type: li.dataset.type, category, exercise, reps: Number(value('reps')), weightKg: Number(value('weightKg')), durationSec: Number(value('durationSec')) };
    });
    const body = `<p>Garmin Connect keeps ${sets.length === 1 ? 'this set' : `these ${sets.length} sets`} instead of its ${d.sets.length}.</p><ol class="text">${sets.map((s) => `<li>${esc(setText(s))}</li>`).join('')}</ol>`;
    if (!await confirmDialog({ title: `Replace the sets of “${d.name}”?`, body, ok: 'Replace' })) return;
    await busy(form.querySelector('button[type=submit]'), () => save(d, `/api/connect/activities/${d.id}/sets`, { sets }, 'Sets saved in Garmin Connect'));
  };
  $('#act-detail').replaceChildren(form); form.querySelector('input').focus();
  api('GET', '/api/workouts/exercises').then(({ exercises }) => {
    form.querySelector('datalist').innerHTML = exercises.map((x) => `<option value="${esc(x.id)}">${esc(x.title || '')}</option>`).join('');
    for (const { id, title } of exercises) if (title) ids.set(title.toLowerCase(), ids.has(title.toLowerCase()) ? '' : id);
    for (const { id } of exercises) ids.set(id.toLowerCase(), id);
  }, (e) => toast(e.message, 'bad'));
}

function showGear({ gear }, list) {
  if (!gear.length) { list.innerHTML = '<p class="muted">No gear in Garmin Connect.</p>'; return; }
  list.append(el(`<ul class="pending">${gear.map((g) => `<li><div><div class="what">${esc(g.name)}${g.status === 'retired' ? '<span class="tag">Retired</span>' : ''}</div><div class="meta">${esc(some(g.type, g.name === `${g.make} ${g.model}` ? '' : [g.make, g.model].filter(Boolean).join(' '), g.since && `since ${g.since}`))}</div></div><span class="num">${g.statsMissing ? 'totals could not be read' : `${g.distanceKm.toFixed(0)}${g.maxKm ? ` of ${g.maxKm.toFixed(0)}` : ''} km · ${plural(g.activities, 'activity', 'activities')}`}</span></li>`).join('')}</ul>`));
}
function renderGear(d) {
  const box = $('#connect-gear'), on = d.gear || [];
  const link = async (method, id) => {
    try { await api(method, `/api/gear/${encodeURIComponent(id)}/activities/${d.id}`); } catch (e) { toast(accountError(e), 'bad'); return; }
    readAgain('#gear');
    if (state.health.selAct === 'connect:' + d.id) showConnectActivity(d.id);
  };
  box.innerHTML = `<span class="muted">Gear${on.length ? '' : ': none'}</span>`;
  for (const g of on) {
    const line = el(`<span>${esc(g.name)} <button class="btn small" type="button" aria-label="Remove ${esc(g.name)}">Remove</button></span>`);
    const remove = line.querySelector('button');
    remove.onclick = () => busy(remove, () => link('DELETE', g.id));
    box.append(line);
  }
  const add = el('<button class="btn small" type="button">Add gear</button>');
  add.onclick = () => busy(add, async () => {
    let free;
    try { free = (await api('GET', '/api/gear')).gear.filter((g) => g.status !== 'retired' && !on.some((o) => o.id === g.id)); } catch (e) { toast(accountError(e), 'bad'); return; }
    if (!free.length) { toast('No other gear in Garmin Connect.', 'warn'); return; }
    if (await confirmDialog({ title: `Add gear to “${d.name}”`, body: `<label class="form">Gear<select id="gear-pick" autofocus>${free.map((g) => `<option value="${esc(g.id)}">${esc(g.name)}</option>`).join('')}</select></label>`, ok: 'Add' })) await link('PUT', $('#gear-pick').value);
  });
  box.append(add);
}

export function start() {
  readWhenOpened('#gear', 'Loading from Garmin Connect…', () => '/api/gear', showGear, { account: true });
  document.querySelectorAll('[data-source]').forEach((b) => b.addEventListener('click', async () => {
    if (!await mayLeaveActivity()) return;
    prefs.set('actsSource', b.dataset.source);
    if (state.health.selAct) navigate('health', '');
    showSource(b.dataset.source);
  }));
  let timer = null;
  $('#connect-q').addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(loadConnectActivities, 400); });
  $('#connect-type').addEventListener('change', () => loadConnectActivities());
  $('#connect-to').addEventListener('change', () => { if ($('#connect-to').validity.valid) loadConnectActivities(); });
  $('#connect-file').addEventListener('change', async () => {
    const f = $('#connect-file').files[0];
    if (!f) return;
    const before = state.health.selAct;
    const ok = await confirmDialog({ title: 'Import into Garmin Connect?', body: `<p>${esc(f.name)} (${f.size.toLocaleString()} bytes) becomes a new activity of your account.</p>`, ok: 'Import' });
    try {
      if (ok) {
        toast(`Importing ${f.name}…`);
        const r = await api('POST', '/api/connect/import?name=' + encodeURIComponent(f.name), await f.arrayBuffer(), true);
        toast(r.messages || `Imported ${f.name}`, r.duplicate || !r.activities ? 'warn' : '');
        connectActivitiesChanged();
        // Who went on to something else meanwhile stays there.
        if (r.activities && state.tab === 'health' && state.health.source === 'connect' && state.health.selAct === before && !state.health.edited) navigate('health', 'connect:' + r.activities[0]);
      }
    } catch (e) { toast(accountError(e), 'bad'); }
    $('#connect-file').value = '';
  });
}
