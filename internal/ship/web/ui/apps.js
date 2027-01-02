import { $, api, el, state, toast } from './page.js';
import { esc, fmtSize, hex6, humanize, kindName, plural } from './format.js';
import { appAddress, findApp, navigate, parseRoute, setRoute } from './routes.js';
import { updateActionBar } from './actionbar.js';
import { loadNewFiles } from './pending.js';
import { markAppUpdates } from './updates.js';
import { confirmDialog } from './dialog.js';
import { EasyFace } from './face.js';

// Of the selected app: its settings, their values by key, and the form of the store.
let appItems = [];
let appValues = {};
let appSchema = null;
let appReadOnly = false;

const sections = [
  ['📊', 'Progress bars'], ['⌚', 'Fields on the face'], ['🎨', 'Colors'], ['⚙️', 'Options'], ['🔄️', 'Second screen'], ['🔄', 'Second screen'],
  ['1️⃣', 'Fonts'], ['🌍', 'Time zones'],
];
function splitLabel(label) {
  for (const [emoji, title] of sections) if (label.startsWith(emoji)) return { section: title, text: label.slice(emoji.length).trim() };
  const m = label.match(/^(\p{Extended_Pictographic}️?)\s*/u);
  if (m) return { section: 'Other', text: label.slice(m[0].length) };
  return { section: 'General', text: label };
}
export async function fetchApps() {
  if (!state.apps.length) state.apps = await api('GET', '/api/apps');
  return state.apps;
}
export async function loadApps() {
  const root = $('#apps-list');
  root.innerHTML = '<p class="muted">Reading installed apps…</p>';
  try {
    await fetchApps();
    root.replaceChildren();
    const seen = new Set();
    for (const a of state.apps) {
      if (!a.fileName || seen.has(a.fileName)) continue;
      seen.add(a.fileName);
      const b = el(`<button class="app-item" data-file="${esc(a.fileName)}"><span class="app-ico">${esc(a.name.slice(0, 2).toUpperCase())}</span><span class="body"><span class="app-name">${esc(a.name)}</span><span class="app-sub">${esc(kindName(a.typeName))} · v${a.version}</span></span></button>`);
      b.onclick = () => selectApp(a);
      root.appendChild(b);
    }
    markAppUpdates();
    const natives = state.apps.filter((a) => !a.fileName).length;
    const note = el(`<p class="apps-note">${plural(natives, 'built-in entry', 'built-in entries')} in <button class="linkish" type="button">Apps &amp; glances</button>.</p>`);
    note.querySelector('button').onclick = () => navigate('installed', '');
    root.appendChild(note);
    if (!state.app) {
      // The app named in the URL, else the watch face, else the first one.
      const want = parseRoute(), shown = state.apps.filter((a) => seen.has(a.fileName));
      const pick = (want.tab === 'apps' && want.item && findApp(want.item)) || shown.find((a) => a.typeName === 'watchface') || shown[0];
      if (pick) await selectApp(pick, true);
    }
  } catch (e) { root.innerHTML = `<p class="muted">${esc(e.message)}</p>`; }
}
let appSelection = 0, appDiscardPrompt = null;
export async function selectApp(app, replace) {
  const selection = ++appSelection;
  if (state.app && state.app.fileName === app.fileName) return true;
  const current = state.app;
  if (current && state.appPending.size) {
    if (!appDiscardPrompt) {
      appDiscardPrompt = confirmDialog({
        title: 'Discard unsaved changes?',
        body: `<p>Not applied yet: ${plural(state.appPending.size, 'change')} to ${esc(current.name)}.</p>`,
        ok: 'Discard',
      }).finally(() => { appDiscardPrompt = null; });
    }
    const discard = await appDiscardPrompt;
    if (selection !== appSelection || state.app !== current) return false;
    if (!discard) { navigate('apps', appAddress(current), null, true); return false; }
  }
  document.querySelectorAll('.app-item').forEach((x) => x.classList.toggle('active', x.dataset.file === app.fileName));
  loadAppSettings(app);
  setRoute('apps', appAddress(app), null, replace);
  return true;
}
export const settingValues = (items) => Object.fromEntries((items || []).map((i) => [i.key, i.value]));
export async function loadAppSettings(app) {
  state.app = app; state.appPending.clear(); appSchema = null; appItems = []; updateActionBar();
  $('#app-store').href = 'https://apps.garmin.com/apps/' + app.id; $('#app-store').hidden = !app.id;
  $('#app-title').textContent = app.name;
  $('#app-hint').textContent = `${kindName(app.typeName)} · ${app.fileName}.SET`;
  $('#app-filter').hidden = false;
  $('#app-remove').hidden = app.native || !app.fileName || /^toystore$/i.test(app.fileName);
  $('#app-remove').onclick = () => removeApp(app);
  $('#app-groups').innerHTML = '<p class="muted">Reading settings…</p>';
  const notice = $('#app-notice'); notice.hidden = true; appReadOnly = false;
  try {
    const as = await api('GET', `/api/apps/${encodeURIComponent(app.fileName)}/settings`);
    if (state.app !== app) return;
    appItems = as.items || []; appValues = settingValues(as.items);
    if (!appItems.length) {
      notice.hidden = false;
      notice.textContent = `No settings available for ${app.name}.`;
    } else if (as.schemaMissing) {
      appReadOnly = true; notice.hidden = false;
      notice.textContent = 'No settings page found in the store. These values are read-only.';
    } else if (as.schemaError) {
      notice.hidden = false;
      notice.textContent = `Could not load setting labels from the store: ${as.schemaError}. Showing raw values.`;
    } else {
      const schema = await api('GET', `/api/apps/${encodeURIComponent(app.fileName)}/schema`).catch(() => null);
      if (state.app !== app) return;
      appSchema = schema;
    }
    renderAppSettings();
    setupPreview(app);
  } catch (e) {
    if (state.app !== app) return;
    if (e.status === 404) {
      notice.hidden = false;
      notice.textContent = `No settings file found for ${app.name}.`;
      $('#app-hint').textContent = kindName(app.typeName);
      $('#app-groups').replaceChildren();
      setupPreview(app);
    } else $('#app-groups').innerHTML = `<p class="muted">${esc(e.message)}</p>`;
  }
}
export async function removeApp(app) {
  const ok = await confirmDialog({
    title: `Remove ${app.name} from the watch?`,
    body: '<p>Permanently deletes the app, its settings and data. Unplug the watch to finish removal.</p><p class="note">If this is your current watch face, choose another face on the watch afterwards.</p>',
    ok: 'Remove',
  });
  if (!ok) return;
  try {
    const r = await api('DELETE', `/api/apps/${encodeURIComponent(app.fileName)}`);
    toast(`${app.name}: ${plural(r.removed.length, 'file')} deleted. Unplug the watch to finish.`);
  } catch (e) { toast(e.message, 'bad'); }
}
function schemaFor(key) { return appSchema ? appSchema.settings.find((s) => s.key === key) || null : null; }
export function renderAppSettings() {
  const root = $('#app-groups');
  const q = $('#app-filter').value.trim().toLowerCase();
  root.replaceChildren();
  const order = appSchema ? appSchema.settings.map((s) => s.key).filter((k) => k in appValues) : appItems.map((i) => i.key);
  const groups = new Map();
  let scope = '';
  for (const k of order) {
    const sc = schemaFor(k);
    const v = appValues[k];
    if (sc && sc.readOnly && /^=+$/.test(sc.label || '')) { // separators in the store form, e.g. "=== Screen 2 settings ==="
      const m = String(v || sc.default || '').replace(/=/g, '').trim();
      scope = /end/i.test(m) ? '' : m.replace(/\s*settings\s*$/i, '');
      continue;
    }
    const { section, text } = splitLabel(sc && sc.label ? sc.label : humanize(k));
    if (q && !k.toLowerCase().includes(q) && !text.toLowerCase().includes(q)) continue;
    const title = scope ? `${section} · ${scope}` : section;
    if (!groups.has(title)) groups.set(title, []);
    groups.get(title).push({ k, sc, v, text });
  }
  if (!groups.size) { root.innerHTML = order.length ? '<p class="muted">No settings match.</p>' : ''; return; }
  for (const [section, items] of groups) {
    const g = el(`<section class="group"><div class="group-head"><h2>${esc(section)}</h2><span class="count">${items.length}</span></div><div class="rows"></div></section>`);
    const list = g.querySelector('.rows');
    for (const it of items) list.appendChild(appRow(it));
    root.appendChild(g);
  }
}
function appRow({ k, sc, v, text }) {
  const t = typeof v;
  const colorKey = /color|_bg$/i.test(k);
  let control; let readonly = false;
  if (appReadOnly || (sc && sc.readOnly)) {
    readonly = true;
    control = `<span class="${appReadOnly ? 'mono' : 'muted'}">${esc(String(v ?? ''))}</span>`;
  } else if (sc && sc.type === 'select') {
    const cur = String(v);
    const sw = colorKey && t === 'number' && v >= 0 ? `<span class="swatch" style="background:#${hex6(v)}"></span>` : '';
    control = `${sw}<select data-key="${esc(k)}">${sc.options.map((o) => `<option value="${esc(o.value)}" ${cur === o.value ? 'selected' : ''}>${esc(o.label)}</option>`).join('')}</select>`;
  } else if (sc && sc.type === 'number') {
    const range = sc.min || sc.max ? `${sc.min || ''} to ${sc.max || ''}` : '';
    control = `<input type="number" data-key="${esc(k)}" value="${v}" ${sc.min ? `min="${esc(sc.min)}"` : ''} ${sc.max ? `max="${esc(sc.max)}"` : ''} step="${esc(sc.step || 'any')}" title="${esc(range)}">${range ? `<span class="muted">${esc(range)}</span>` : ''}`;
  } else if (t === 'boolean' || (sc && sc.type === 'toggle')) {
    control = `<input type="checkbox" class="switch" data-key="${esc(k)}" ${v ? 'checked' : ''}>`;
  } else if (t === 'string' && colorKey && /^[0-9A-Fa-f]{6}$/.test(v)) {
    control = `<input type="color" data-color="${esc(k)}" value="#${esc(v)}"><input data-key="${esc(k)}" value="${esc(v)}" maxlength="6" class="mono">`;
  } else if (t === 'number') {
    control = `<input type="number" data-key="${esc(k)}" value="${v}" step="any">`;
  } else {
    control = `<input data-key="${esc(k)}" value="${esc(String(v ?? ''))}" ${sc && sc.maxLength ? `maxlength="${sc.maxLength}"` : ''}>`;
  }
  const row = el(`<div class="row app-row ${readonly ? 'readonly' : ''}"><div><div class="label">${esc(text)}</div><div class="key">${esc(k)}</div></div><div class="control">${control}</div></div>`);
  const ctl = row.querySelector('[data-key]');
  if (!ctl) return row;
  ctl.setAttribute('aria-label', text);
  const picker = row.querySelector('[data-color]');
  if (picker) picker.setAttribute('aria-label', text + ', colour picker');
  const isBool = ctl.type === 'checkbox';
  if (state.appPending.has(k)) { ctl.classList.add('changed'); if (isBool) ctl.checked = state.appPending.get(k).value; else ctl.value = state.appPending.get(k).value; }
  const onChange = () => {
    let nv = isBool ? ctl.checked : (ctl.type === 'number' || (sc && sc.type === 'select' && t === 'number') ? Number(ctl.value) : ctl.value);
    if (picker && /^[0-9A-Fa-f]{6}$/.test(ctl.value)) picker.value = '#' + ctl.value;
    const same = nv === v || (ctl.type === 'number' && ctl.value === ''); // Number('') is 0
    if (same) { state.appPending.delete(k); ctl.classList.remove('changed'); }
    else {
      const toLabel = sc && sc.type === 'select' ? (sc.options.find((o) => o.value === String(nv)) || {}).label || String(nv) : (isBool ? (nv ? 'On' : 'Off') : String(nv));
      const fromLabel = sc && sc.type === 'select' ? (sc.options.find((o) => o.value === String(v)) || {}).label || String(v) : (isBool ? (v ? 'On' : 'Off') : String(v));
      state.appPending.set(k, { value: nv, label: text, from: fromLabel, to: toLabel });
      ctl.classList.add('changed');
    }
    updateActionBar();
    const sw = row.querySelector('.swatch');
    if (sw && typeof nv === 'number') sw.style.background = nv >= 0 ? '#' + hex6(nv) : 'transparent';
    renderPreview();
  };
  // Track typing before Back or a captured link can switch the selected app.
  ctl.addEventListener(isBool || ctl.tagName === 'SELECT' ? 'change' : 'input', onChange);
  // The message waits for the end of the typing: between two numbers the field is empty too.
  if (ctl.type === 'number') ctl.addEventListener('change', () => { if (ctl.value === '') toast(`${text}: cannot parse ""`, 'bad'); });
  if (picker) picker.addEventListener('input', () => { ctl.value = picker.value.slice(1).toUpperCase(); onChange(); });
  return row;
}
function previewValues() {
  const v = Object.assign({}, appValues);
  for (const [k, c] of state.appPending) v[k] = c.value;
  return v;
}
function setupPreview(app) {
  const box = $('#face-preview');
  const ok = EasyFace.supports(app.id);
  box.hidden = !ok;
  if (state.preview.timer) { clearInterval(state.preview.timer); state.preview.timer = null; }
  if (!ok) return;
  state.preview.screen = 1;
  document.querySelectorAll('[data-screen]').forEach((b) => b.classList.toggle('active', b.dataset.screen === '1'));
  renderPreview();
  state.preview.timer = setInterval(() => { if (!box.hidden && state.tab === 'apps') renderPreview(); }, 1000);
}
export function renderPreview() {
  const box = $('#face-preview');
  if (box.hidden || !state.app) return;
  const v = previewValues();
  $('#seg-screen2').disabled = !v.secondscreen;
  if (!v.secondscreen && state.preview.screen === 2) { state.preview.screen = 1; document.querySelectorAll('[data-screen]').forEach((b) => b.classList.toggle('active', b.dataset.screen === '1')); }
  const labelFor = (key, id) => { const sc = schemaFor(key); const o = sc && sc.options.find((x) => x.value === String(id)); return o ? o.label : id; };
  const systemIs24h = (state.rows.find((r) => r.field === 'timeMode') || {}).value === 'hour24';
  $('#face').innerHTML = EasyFace.render(v, { screen: state.preview.screen, aod: state.preview.aod, labelFor, systemIs24h });
}
export async function applyAppChanges() {
  const app = state.app, epoch = state.epoch;
  if (!app) return;
  const list = [...state.appPending.entries()];
  const body = `<ul class="changes">${list.map(([, c]) => `<li><span>${esc(c.label)}</span><span><span class="from">${esc(c.from)}</span><span class="to">${esc(c.to)}</span></span></li>`).join('')}</ul><p class="note">Changes are saved directly to the watch.</p>`;
  if (!await confirmDialog({ title: `Save to ${app.name}?`, body, ok: 'Save to watch' })) return;
  if (epoch !== state.epoch || state.app !== app) { toast('Not saved: the watch was reloaded or disconnected.', 'warn'); return; }
  const values = Object.fromEntries(list.map(([k, c]) => [k, c.value]));
  try {
    const as = await api('PUT', `/api/apps/${encodeURIComponent(app.fileName)}/settings`, { values });
    if (state.app === app) {
      Object.assign(appValues, settingValues(as.items)); state.appPending.clear(); updateActionBar();
      renderAppSettings(); renderPreview();
    }
    toast(`Saved ${plural(list.length, 'setting')} to ${app.name}`);
  } catch (e) { toast(e.message, 'bad'); }
}

export function start() {
  $('#app-filter').addEventListener('input', renderAppSettings);

  $('#face').addEventListener('click', (ev) => {
    const hit = ev.target.closest('[data-key]');
    if (hit) {
      const key = hit.dataset.key;
      const row = document.querySelector(`#app-groups [data-key="${CSS.escape(key)}"]`);
      if (row) {
        const r = row.closest('.row');
        r.scrollIntoView({ behavior: 'smooth', block: 'center' });
        r.classList.remove('flash'); void r.offsetWidth; r.classList.add('flash');
        row.focus({ preventScroll: true });
        ev.stopPropagation();
        return;
      }
    }
    const v = previewValues();
    if (!v.secondscreen) return;
    state.preview.screen = state.preview.screen === 1 ? 2 : 1;
    document.querySelectorAll('[data-screen]').forEach((b) => b.classList.toggle('active', b.dataset.screen === String(state.preview.screen)));
    renderPreview();
  });
  document.querySelectorAll('[data-screen]').forEach((b) => b.addEventListener('click', () => {
    state.preview.screen = Number(b.dataset.screen);
    document.querySelectorAll('[data-screen]').forEach((x) => x.classList.toggle('active', x === b));
    renderPreview();
  }));
  $('#preview-aod').addEventListener('change', () => { state.preview.aod = $('#preview-aod').checked; renderPreview(); });

  $('#prg-file').addEventListener('change', async () => {
    const f = $('#prg-file').files[0];
    if (!f) return;
    const ok = await confirmDialog({ title: 'Install app on the watch?', body: `<p>Copy ${esc(f.name)} (${fmtSize(f.size)}) to the watch. Unplug it to finish installation.</p>`, ok: 'Install' });
    if (ok) {
      try { const res = await api('POST', '/api/apps/install', await f.arrayBuffer(), true); toast(res.note); state.apps = []; loadNewFiles(); } catch (e) { toast(e.message, 'bad'); }
    }
    $('#prg-file').value = '';
  });
}
