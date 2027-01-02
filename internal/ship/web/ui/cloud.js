import { $, api, el, state, toast } from './page.js';
import { delivered, esc, fmt, fmtTime, humanize, plural, writtenCount } from './format.js';
import { updateActionBar } from './actionbar.js';
import { loadNewFiles } from './pending.js';
import { accountChanged, healthChanged } from './health.js';
import { showAccount } from './overview.js';
import { confirmDialog } from './dialog.js';

let accountSettings = [];
let syncSeen = null; // the end of the sync whose result was taken in last
let cloudTimer = null;
export async function loadCloud() {
  let st;
  try { st = await api('GET', '/api/cloud/status'); } catch (e) { toast(e.message, 'bad'); return; }
  $('#cloud-login').hidden = st.loggedIn;
  $('#cloud-main').hidden = !st.loggedIn;
  if (!st.loggedIn) { $('#mfa-form').hidden = true; $('#login-form').hidden = false; return; }
  const name = st.profile && st.profile.name ? `${st.profile.name} · ${st.email}` : st.email;
  const reg = st.deviceRegistered ? `watch registered as “${st.deviceName}”` : st.deviceRegistered === false ? 'this watch is not on the account' : '';
  $('#cloud-who').innerHTML = `Signed in as <b>${esc(name)}</b> <span class="hint">${[reg, st.error].filter(Boolean).map((text) => '· ' + esc(text)).join(' ')}</span>`;
  if (!state.connected) { $('#cloud-messages').innerHTML = '<li class="muted">Connect the watch to see its queue.</li>'; $('#cloud-settings').innerHTML = '<p class="muted">Connect the watch to load its settings.</p>'; return; }
  loadCloudMessages();
  loadCloudSettings();
  pollSync();
}
async function loadCloudMessages() {
  if (!state.connected) return;
  const ul = $('#cloud-messages');
  try {
    const msgs = await api('GET', '/api/cloud/messages');
    const fresh = msgs.filter((m) => m.messageStatus === 'new');
    $('#badge-cloud').hidden = fresh.length === 0; $('#badge-cloud').textContent = fresh.length;
    if (!msgs.length) { ul.innerHTML = '<li class="muted">No items queued.</li>'; return; }
    ul.innerHTML = msgs.map((m) => `<li><div><div class="what">${esc(m.metaData.messageName || humanize(m.messageType))}<span class="tag${m.messageStatus === 'new' ? ' new' : ''}">${esc(humanize(m.messageStatus))}</span></div><div class="meta">${esc([m.metaData.messageName && humanize(m.messageType), m.metaData.fileType].filter(Boolean).join(' · '))}</div></div></li>`).join('');
  } catch (e) { ul.innerHTML = `<li class="muted">${esc(e.message)}</li>`; }
}
async function loadCloudSettings() {
  if (!state.connected) return;
  const root = $('#cloud-settings');
  try { accountSettings = await api('GET', '/api/cloud/settings'); renderCloudSettings(); }
  catch (e) { root.innerHTML = `<p class="muted">${esc(e.message)}</p>`; }
}
export function renderCloudSettings() {
  const root = $('#cloud-settings'); root.replaceChildren();
  for (const it of accountSettings) {
    const pending = state.cloudPending.get(it.key);
    const cur = pending !== undefined ? pending : it.value;
    let ctl;
    if (it.options && it.options.length) {
      ctl = el(`<select>${it.options.map((o) => `<option value="${esc(JSON.stringify(o.value))}">${esc(o.label)}</option>`).join('')}</select>`);
      ctl.value = JSON.stringify(cur);
      if (ctl.value !== JSON.stringify(cur)) { ctl.appendChild(el(`<option value="${esc(JSON.stringify(cur))}">${esc(fmt(cur))}</option>`)); ctl.value = JSON.stringify(cur); }
    } else if (it.type === 'bool') {
      ctl = el(`<input type="checkbox" class="switch"${cur ? ' checked' : ''}>`);
    } else if (it.type === 'number') {
      ctl = el(`<input type="number" value="${esc(cur)}">`);
    } else if (it.type === 'list' || it.type === 'object') {
      ctl = el(`<textarea spellcheck="false">${esc(JSON.stringify(cur, null, 1))}</textarea>`);
    } else {
      ctl = el(`<input type="text" value="${esc(cur)}">`);
    }
    const row = el(`<div class="row cloud-row${pending !== undefined ? ' changed' : ''}"><div><div class="label">${esc(humanize(it.key))}</div><div class="key">${esc(it.key)}</div>${it.hint ? `<div class="meta">${esc(it.hint)}</div>` : ''}</div><div class="control"></div></div>`);
    ctl.setAttribute('aria-label', humanize(it.key));
    row.querySelector('.control').appendChild(ctl);
    ctl.addEventListener('change', () => {
      let v;
      if (it.options && it.options.length) v = JSON.parse(ctl.value);
      else if (it.type === 'bool') v = ctl.checked;
      else if (it.type === 'number' && ctl.value === '') { v = it.value; toast(`${humanize(it.key)}: cannot parse ""`, 'bad'); } // Number('') is 0
      else if (it.type === 'number') v = Number(ctl.value);
      else if (it.type === 'list' || it.type === 'object') { try { v = JSON.parse(ctl.value); } catch (e) { toast('Enter valid JSON for ' + humanize(it.key), 'bad'); return; } }
      else v = ctl.value;
      if (JSON.stringify(v) === JSON.stringify(it.value)) state.cloudPending.delete(it.key); else state.cloudPending.set(it.key, v);
      row.classList.toggle('changed', state.cloudPending.has(it.key));
      updateActionBar();
    });
    root.appendChild(row);
  }
  if (!accountSettings.length) root.innerHTML = '<p class="muted">Connect has no settings record for this watch.</p>';
}
export async function applyCloudChanges() {
  const list = [...state.cloudPending.entries()];
  const body = `<ul class="changes">${list.map(([k, v]) => { const it = accountSettings.find((s) => s.key === k) || {}; return `<li><span>${esc(humanize(k))}</span><span><span class="from">${esc(fmt(it.value))}</span><span class="to">${esc(typeof v === 'object' ? JSON.stringify(v) : fmt(v))}</span></span></li>`; }).join('')}</ul><p class="note">Save in Garmin Connect and download any settings file it queues. Unplug the watch to apply downloaded changes.</p>`;
  if (!await confirmDialog({ title: 'Save in Garmin Connect?', body, ok: 'Save' })) return;
  try {
    const res = await api('PUT', '/api/cloud/settings', { changes: Object.fromEntries(list) });
    state.cloudPending.clear(); updateActionBar();
    toast(res.note, delivered(res.pulled) ? '' : 'warn');
    loadCloudSettings(); loadCloudMessages(); loadNewFiles();
  } catch (e) { toast(e.message, 'bad'); }
}
export async function pollSync() {
  clearTimeout(cloudTimer);
  let j;
  try { j = await api('GET', '/api/cloud/sync'); } catch (e) { cloudTimer = setTimeout(pollSync, 1000); return; } // the sync goes on without this answer
  const log = $('#sync-log');
  const lines = j.log || [];
  if (String(lines.length) !== log.dataset.lines) {
    // Files Garmin already has are routine: one count keeps the other lines readable.
    const duplicates = lines.filter((l) => /: duplicate/.test(l)).length;
    const rows = lines.filter((l) => !/: duplicate/.test(l))
      .map((l) => `<li class="${/: uploaded|->/.test(l) ? 'ok' : /failed|error|: .*\(.*\)$/.test(l) ? 'bad' : ''}">${esc(l)}</li>`);
    if (duplicates) rows.push(`<li>${plural(duplicates, 'file')} already in Garmin Connect</li>`);
    log.innerHTML = rows.join('');
    log.dataset.lines = String(lines.length);
    log.scrollTop = log.scrollHeight;
  }
  $('#btn-sync').disabled = !!j.running;
  if (j.running) { $('#sync-status').textContent = `Syncing… ${plural(lines.length, 'file')} so far`; cloudTimer = setTimeout(pollSync, 1000); return; }
  // A sync that failed in the end has a result too: what it did until then.
  if (j.result && syncSeen !== j.endedAt) { syncSeen = j.endedAt; healthChanged(); loadCloudMessages(); loadNewFiles(); if ((j.result.pulled || []).length) { state.apps = []; } }
  if (j.error) { $('#sync-status').textContent = 'Failed: ' + j.error; return; }
  if (j.result) {
    const u = j.result.upload;
    const parts = [];
    if (u) parts.push(`uploaded ${u.uploaded}, already in Connect ${u.duplicate}, failed ${u.failed}, unchanged ${u.skipped}`);
    const pulled = writtenCount(j.result.pulled);
    parts.push(`${plural(pulled, 'item')} written to the watch`);
    $('#sync-status').textContent = `Done ${fmtTime(j.endedAt)}: ${parts.join('; ')}`;
  } else $('#sync-status').textContent = '';
}

// What the page read belongs to the account that was signed in before.
function signedInOrOut() { accountChanged(); showAccount(); loadCloud(); }

export function start() {
  $('#login-form').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    $('#btn-login').disabled = true;
    try {
      const res = await api('POST', '/api/cloud/login', { email: $('#login-email').value.trim(), password: $('#login-password').value });
      $('#login-password').value = '';
      if (res.needsMfa) { $('#login-form').hidden = true; $('#mfa-form').hidden = false; $('#mfa-hint').textContent = `Garmin sent a verification code by ${res.mfaMethod}.`; $('#mfa-code').focus(); }
      else { toast('Signed in'); signedInOrOut(); }
    } catch (e) { toast(e.message, 'bad'); }
    finally { $('#btn-login').disabled = false; }
  });
  $('#mfa-form').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    try { await api('POST', '/api/cloud/mfa', { code: $('#mfa-code').value.trim() }); $('#mfa-code').value = ''; toast('Signed in'); signedInOrOut(); }
    catch (e) { toast(e.message, 'bad'); }
  });
  $('#btn-logout').onclick = async () => {
    const lost = state.cloudPending.size || state.health.edited ? ' Changes for Garmin Connect that you have not saved are lost.' : '';
    if (!await confirmDialog({ title: 'Sign out of Garmin Connect?', body: `<p>The saved session token is deleted. Nothing on the watch changes.${lost}</p>`, ok: 'Sign out' })) return;
    try { await api('POST', '/api/cloud/logout'); state.cloudPending.clear(); updateActionBar(); signedInOrOut(); } catch (e) { toast(e.message, 'bad'); }
  };
  $('#btn-sync').onclick = async () => {
    try {
      await api('POST', '/api/cloud/sync', { upload: $('#sync-upload').checked, download: $('#sync-download').checked });
      $('#sync-log').replaceChildren();
      delete $('#sync-log').dataset.lines;
      pollSync();
    } catch (e) { toast(e.message, 'bad'); }
  };
}
