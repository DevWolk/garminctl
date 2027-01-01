import { $, api, el, state, toast } from './page.js';
import { esc, fmtSize, humanize } from './format.js';
import { confirmDialog } from './dialog.js';
import { readWhenOpened } from './sections.js';

const notes = (list) => (list || []).map((n) => el(`<p class="hint">${esc(n)}</p>`));
const plural = (n, one) => `${n} ${one}${n === 1 ? '' : 's'}`;
function showStorage(s, list) {
  if (s.capacityBytes) list.append(el(`<p>${fmtSize(s.freeBytes)} free of ${fmtSize(s.capacityBytes)}</p>`));
  list.append(el(`<div class="table-wrap"><table class="files"><thead><tr><th>Kind</th><th class="num">Size</th><th class="num">Files</th><th>Folders</th></tr></thead><tbody>${s.kinds.map((k) => `<tr><td>${esc(humanize(k.kind))}</td><td class="num">${fmtSize(k.bytes)}</td><td class="num">${k.files || ''}</td><td class="muted">${esc((k.folders || []).join(', '))}</td></tr>`).join('')}</tbody></table></div>`));
  const old = s.dumps.filter((d) => d.removable);
  if (s.dumps.length) list.append(el(`<p>${plural(s.dumps.length, 'memory dump')} of ${fmtSize(s.dumps.reduce((sum, d) => sum + d.size, 0))} from crashes.</p>`));
  if (old.length) {
    const b = el(`<button class="btn small danger self-start" type="button">Delete ${plural(old.length, 'old memory dump')} (${fmtSize(s.removableBytes)})</button>`);
    b.onclick = () => freeSpace(old);
    list.append(b);
  }
  list.append(...notes(s.notes));
}
async function freeSpace(old) {
  const body = `<ul class="changes">${old.map((d) => `<li><span class="mono">${esc(d.path)}</span><span>${fmtSize(d.size)}</span></li>`).join('')}</ul><p class="note">They are copied to this computer first. The newest dump stays on the watch.</p>`;
  if (!await confirmDialog({ title: `Delete ${plural(old.length, 'old memory dump')} from the watch?`, body, ok: 'Copy and delete' })) return;
  const list = $('#files-storage-list'), epoch = state.epoch;
  list.innerHTML = '<p class="muted">Copying the dumps to this computer…</p>';
  let done;
  try { const f = await api('POST', '/api/upkeep/free-space'); done = [`Freed ${fmtSize(f.freedBytes)}.${f.copiedTo ? ` The copies are in ${f.copiedTo}.` : ''}`, ...(f.notes || [])]; } catch (e) { done = [e.message]; }
  if (epoch !== state.epoch) return;
  await loadStorage();
  list.prepend(...notes(done));
}
function showCrashes(r, list) {
  if (r.crashes.length) {
    list.append(el(`<div class="table-wrap"><table class="files"><thead><tr><th>When</th><th>Cause</th><th>Software</th><th class="num">Times</th></tr></thead><tbody>${r.crashes.map((c) => `<tr><td>${c.time ? esc(new Date(c.time).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' })) : '–'}</td><td>${esc(c.cause)}</td><td>${esc(c.softwareVersion || '')}</td><td class="num">${c.count}</td></tr>`).join('')}</tbody></table></div>`));
  } else list.append(el('<p class="muted">The watch recorded no crashes.</p>'));
  if (r.files.length) list.append(el(`<p class="hint">${plural(r.files.length, 'file')} in <a href="/files/GARMIN/Debug">GARMIN/Debug</a>.</p>`));
  list.append(...notes(r.notes));
}

export async function loadSatellite() {
  const ul = $('#satellite-list'), button = $('#satellite-update'), epoch = state.epoch;
  let s;
  ul.innerHTML = '<li class="muted">Reading…</li>';
  try { s = await api('GET', '/api/upkeep/satellite'); } catch (e) { if (epoch === state.epoch) ul.innerHTML = `<li class="muted">${esc(e.message)}</li>`; return; }
  if (epoch !== state.epoch) return;
  ul.innerHTML = s.files.map((f) => `<li><div><div class="what">${esc(f.name)}${f.created ? `<span class="tag ${f.outdated ? 'new' : 'ok'}">${f.outdated ? 'Out of date' : 'Up to date'}</span>` : ''}</div><div class="meta">${fmtSize(f.size)}${f.created ? ` · made ${esc(f.created.slice(0, 10))}` : ''}</div></div></li>`).join('') || '<li class="muted">No satellite data file on the watch.</li>';
  const wait = s.blockedUntil ? ` Garmin asked to wait until ${new Date(s.blockedUntil).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}.` : '';
  $('#satellite-note').textContent = s.note + wait;
  button.hidden = !s.updatable.length; button.disabled = !!wait;
  button.onclick = async () => {
    if (!await confirmDialog({ title: 'Update the satellite data?', body: `<p>Downloads ${esc(s.updatable.join(' and '))} from Garmin and writes it over the file on the watch. The watch reads it after you unplug it.</p>`, ok: 'Download and write' })) return;
    button.disabled = true; $('#satellite-note').textContent = 'Downloading from Garmin…';
    try { const r = await api('POST', '/api/upkeep/satellite'); toast(r.files.some((f) => f.changed) ? `Satellite data written. ${r.note}` : 'The watch already has the newest satellite data.'); } catch (e) { toast(e.message, 'bad'); }
    loadSatellite();
  };
}

let loadStorage;
export function start() {
  loadStorage = readWhenOpened('#files-storage', 'Adding up the folders of the watch…', () => '/api/upkeep/storage', showStorage);
  readWhenOpened('#files-crashes', 'Reading the crash logs…', () => '/api/upkeep/crashes', showCrashes);
}
