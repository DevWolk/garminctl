import { $, api, el, state, toast } from './page.js';
import { esc, fmtSize, plural } from './format.js';
import { loadNewFiles } from './pending.js';
import { confirmDialog } from './dialog.js';

let shown = false; // the lists of this watch
function say(text) { shown = false; for (const id of ['#nav-courses', '#nav-places', '#nav-waiting']) $(id).innerHTML = `<li class="muted">${esc(text)}</li>`; }
export function forgetNavigation() {
  say('Connect the watch to see its courses and places.');
  $('#nav-warning').hidden = true;
  $('#nav-status').textContent = '';
}
export async function loadNavigation() {
  if (!state.connected) return;
  if (!shown) say('Loading…');
  const epoch = state.epoch;
  try { const lib = await api('GET', '/api/navigation'); if (epoch === state.epoch) renderNavigation(lib); }
  catch (e) { if (epoch === state.epoch) say(e.message); }
}
function renderNavigation(lib) {
  shown = true;
  // The watch says what it takes; the list offers the rest as not possible.
  const can = { places: true, course: !lib.warning, gpx: !!lib.gpxInput }, as = $('#nav-as');
  for (const o of as.options) o.disabled = !can[o.value];
  if (!can[as.value]) as.value = 'places';
  $('#nav-warning').hidden = !lib.warning;
  $('#nav-warning').textContent = lib.warning || '';
  $('#nav-waiting').closest('.panel').hidden = !lib.gpxInput;
  fill('#nav-courses', lib.courses, 'No courses on the watch.', (c, file) => ({
    what: c.name || file, from: c.origin === 'connect' ? 'from Garmin Connect' : '', title: `Delete course “${c.name || file}”?`, body: `${c.path} will be removed permanently.`,
  }));
  fill('#nav-places', lib.locations, 'No saved places on the watch.', (l, file) => (l.waiting
    ? { what: l.names.join(', ') || file, tag: 'Waiting for unplug', title: 'Delete the places that wait for the unplug?', body: 'The watch will not add them. Its saved places stay.' }
    : { what: l.names.join(', ') || file, title: 'Delete the saved places of the watch?', body: `The watch loses the ${plural(l.names.length, 'place')} of ${l.path}, kept nowhere else.` }));
  fill('#nav-waiting', lib.waiting, 'None.', (f, file) => ({ what: file, title: `Delete ${file}?`, body: 'The watch will not get it.' }));
}
function fill(id, files, empty, describe) {
  const ul = $(id); ul.innerHTML = files.length ? '' : `<li class="muted">${empty}</li>`;
  for (const f of files) {
    const file = f.path.split('/').pop(), d = describe(f, file);
    const li = el(`<li><div><div class="what">${esc(d.what)}${d.tag ? `<span class="tag new">${d.tag}</span>` : ''}</div><div class="meta">${d.from ? d.from + ' · ' : ''}${fmtSize(f.size)} · <a class="mono" href="/api/file?path=${encodeURIComponent(f.path)}">${esc(f.path)}</a></div></div><button class="btn small danger" aria-label="Delete ${esc(f.path)}">Delete</button></li>`);
    li.querySelector('button').onclick = async () => {
      if (!await confirmDialog({ title: d.title, body: `<p>${esc(d.body)}</p>`, ok: 'Delete' })) return;
      try { await api('DELETE', `/api/navigation?path=${encodeURIComponent(f.path)}&size=${f.size}`); toast('Deleted ' + file); } catch (e) { toast(e.message, 'bad'); }
      loadNavigation(); loadNewFiles();
    };
    ul.appendChild(li);
  }
}
// What became of the file, then what the server says to do next.
function sentText(as, r) {
  const what = as === 'course' ? `Course “${r.name}”, ${(r.distanceM / 1000).toFixed(1)} km${r.leftOut ? `; too far from the path and left out: ${r.leftOut.join(', ')}` : ''}.`
    : as === 'places' ? `Places: ${r.places.join(', ')}.${r.shortened ? ' Long names were shortened.' : ''}`
      : `${r.path.split('/').pop()} written.`;
  return `${what} ${r.note}`;
}

export function start() {
  forgetNavigation();
  $('#nav-file').addEventListener('change', async () => {
    const f = $('#nav-file').files[0], as = $('#nav-as').value, status = $('#nav-status');
    if (!f) return;
    status.textContent = `Sending ${f.name}…`;
    try { status.textContent = sentText(as, await api('POST', `/api/navigation/${as}?name=${encodeURIComponent(f.name)}`, await f.arrayBuffer(), true)); }
    catch (e) { status.textContent = ''; toast(`${f.name}: ${e.message}`, 'bad'); }
    $('#nav-file').value = '';
    loadNavigation(); loadNewFiles();
  });
}
