import { $, api, el, state, toast } from './page.js';
import { esc, fmtSize, fmtTime, humanize, kindName, plural } from './format.js';
import { loadNewFiles } from './pending.js';
import { confirmDialog } from './dialog.js';
import { loadSatellite } from './upkeep.js';

export async function loadUpdates() {
  if (state.updates.busy) return;
  if (!state.connected) { toast('Connect the watch first', 'warn'); return; }
  const epoch = state.epoch;
  state.updates.busy = true;
  $('#btn-check-updates').disabled = true;
  $('#updates-status').textContent = 'Checking for updates…';
  $('#sw-list').innerHTML = '<li class="muted">Checking Garmin\'s update service…</li>';
  $('#app-updates').innerHTML = '<li class="muted">Checking the Connect IQ store…</li>';
  loadSatellite();
  const [sw, apps, inv] = await Promise.allSettled([api('GET', '/api/updates/software'), api('GET', '/api/updates/apps'), api('GET', '/api/software')]);
  const u = state.updates;
  u.busy = false;
  $('#btn-check-updates').disabled = false;
  if (epoch !== state.epoch) { if (state.connected && state.tab === 'updates') loadUpdates(); return; } // the answers are about a connection that is gone
  u.software = sw.status === 'fulfilled' ? sw.value : null; u.softwareError = sw.reason && sw.reason.message;
  u.apps = apps.status === 'fulfilled' ? apps.value : null; u.appsError = apps.reason && apps.reason.message;
  u.inventory = inv.status === 'fulfilled' ? inv.value : null; u.inventoryError = inv.reason && inv.reason.message;
  u.checkedAt = new Date();
  renderUpdates();
}
function renderUpdates() {
  const u = state.updates;
  const swAvail = (u.software || []).filter((x) => !x.isProductInstalled && !x.onWatch);
  const appAvail = (u.apps || []).filter((x) => x.updateAvailable);
  const n = swAvail.length + appAvail.length;
  $('#badge-updates').hidden = n === 0; $('#badge-updates').textContent = n;
  const result = [n ? `${plural(n, 'update')} available` : '', u.softwareError || u.appsError || u.inventoryError || (u.apps || []).some((a) => a.error) ? 'some checks failed' : ''].filter(Boolean);
  $('#updates-status').textContent = [`Checked ${fmtTime(u.checkedAt)}`, ...(result.length ? result : ['no updates found'])].join(' · ');

  const sw = $('#sw-list'); sw.replaceChildren();
  if (u.softwareError) sw.innerHTML = `<li class="muted">${esc(u.softwareError)}</li>`;
  else if (!u.software.length) sw.innerHTML = '<li class="muted">No software updates found.</li>';
  for (const x of u.software || []) {
    const tag = x.onWatch ? '<span class="tag new">On the watch · unplug to install</span>' : x.isProductInstalled ? '' : '<span class="tag new">Update</span>';
    const kind = x.isPrimaryFirmware ? 'Watch firmware' : x.dataType || 'Data';
    const sev = x.severity && !/^(unspecified|low|normal|optional)$/i.test(x.severity) ? `<span class="tag${/mandatory|critical|high/i.test(x.severity) ? ' crit' : ''}">${esc(humanize(x.severity))}</span>` : '';
    const notes = (x.releaseNotes || []).filter(Boolean);
    const li = el(`<li><div><div class="what"><b>${esc(x.productName)}</b><span class="ver">${esc(x.version)}</span>${tag}${sev}</div>
      <div class="meta">${esc([kind, fmtSize(x.sizeBytes), x.isProductInstalled && !x.onWatch && 'installed', x.isRestartRequired && 'restarts the watch'].filter(Boolean).join(' · '))}</div><div class="meta mono">${esc(x.installPath)}/${esc(x.fileName)}</div>
      ${notes.length ? `<details><summary>What changed</summary><ul>${notes.slice(0, 20).map((l) => `<li>${esc(l)}</li>`).join('')}</ul></details>` : ''}</div>
      <div class="side-btns"></div></li>`);
    const b = el(`<button class="btn small${x.isProductInstalled || x.onWatch ? '' : ' primary'}">${x.onWatch ? 'Write again' : x.isProductInstalled ? 'Reinstall' : 'Install'}</button>`);
    b.onclick = () => installUpdate(x);
    li.querySelector('.side-btns').appendChild(b);
    if (x.onWatch) {
      const remove = el('<button class="btn small danger">Remove file</button>');
      remove.onclick = () => removeUpdateFile(x);
      li.querySelector('.side-btns').appendChild(remove);
    }
    sw.appendChild(li);
  }

  const al = $('#app-updates'); al.replaceChildren();
  if (u.appsError) al.innerHTML = `<li class="muted">${esc(u.appsError)}</li>`;
  else if (!(u.apps || []).length) al.innerHTML = '<li class="muted">No store apps installed.</li>';
  for (const a of u.apps || []) {
    const tag = a.updateAvailable ? '<span class="tag new">Update available</span>' : '';
    const ver = a.updateAvailable ? `v${a.installedVersion} → v${a.latestVersion}${a.latestName ? ' (' + esc(a.latestName) + ')' : ''}` : `v${a.installedVersion}`;
    al.appendChild(el(`<li><div><div class="what"><b>${esc(a.app.name)}</b><span class="ver">${ver}</span>${tag}</div><div class="meta">${esc([kindName(a.app.typeName), a.error || (a.updateAvailable ? '' : 'up to date')].filter(Boolean).join(' · '))}</div></div>
      <div class="side-btns"><a class="btn small" href="${esc(a.storeUrl)}" target="_blank" rel="noopener">Store ↗</a></div></li>`));
  }

  const inv = u.inventory || [];
  const part = (p) => `<div class="part"><span class="mono">${esc(p.partNumber)}</span><b>${p.version.toFixed(2)}</b></div>`;
  const head = inv.slice(0, 12), rest = inv.slice(12);
  $('#sw-inventory').innerHTML = head.length ? head.map(part).join('') : `<span class="muted">${esc(u.inventoryError || 'Nothing reported.')}</span>`;
  $('#sw-inventory-more').hidden = !rest.length;
  $('#sw-inventory-more').querySelector('summary').textContent = plural(rest.length, 'more component');
  $('#sw-inventory-rest').innerHTML = rest.map(part).join('');
  markAppUpdates();
}
export function markAppUpdates() {
  const byFile = new Map((state.updates.apps || []).map((a) => [a.app.fileName, a]));
  document.querySelectorAll('.app-item').forEach((b) => {
    const a = byFile.get(b.dataset.file);
    const old = b.querySelector('.tag'); if (old) old.remove();
    if (a && a.updateAvailable) b.querySelector('.app-sub').appendChild(el(`<span class="tag new">v${a.latestVersion} in store</span>`));
  });
}
async function removeUpdateFile(x) {
  if (!await confirmDialog({ title: `Remove the file of ${x.productName} ${x.version}?`, body: `<p>${esc(x.fileName)} is deleted from the watch. A file that is still there after an unplug was not installed. You can write it again.</p>`, ok: 'Remove file' })) return;
  try {
    const res = await api('DELETE', '/api/updates/software?part=' + encodeURIComponent(x.partNumber));
    toast('Removed ' + res.path);
    for (const offer of state.updates.software || []) if (offer.partNumber === x.partNumber) offer.onWatch = false;
    if (state.updates.checkedAt) renderUpdates();
    loadNewFiles();
  } catch (e) { toast(e.message, 'bad'); }
}
export async function installUpdate(x) {
  const notes = (x.releaseNotes || []).filter(Boolean).slice(0, 15);
  const restart = x.isRestartRequired || x.isPrimaryFirmware;
  const ok = await confirmDialog({
    title: `${x.isProductInstalled ? 'Reinstall' : 'Install'} ${x.productName} ${x.version}?`,
    body: `<p>Download ${fmtSize(x.sizeBytes)} from Garmin. Unplug the watch to install the update.${restart ? ' The watch will restart. Keep it charged and let the restart finish.' : ''}</p>${notes.length ? `<ul class="notes">${notes.map((l) => `<li>${esc(l)}</li>`).join('')}</ul>` : ''}`,
    ok: 'Download and install',
  });
  if (!ok) return;
  toast(`Downloading ${x.productName}…`);
  try {
    const res = await api('POST', '/api/updates/software/install', { partNumber: x.partNumber });
    for (const offer of state.updates.software || []) if (offer.partNumber === x.partNumber) offer.onWatch = true;
    toast(res.note);
    if (state.updates.checkedAt) renderUpdates(); // else the list was dropped or is being read again
    loadNewFiles();
  } catch (e) { toast(e.message, 'bad'); }
}

export function start() {
  $('#btn-check-updates').onclick = loadUpdates;
}
