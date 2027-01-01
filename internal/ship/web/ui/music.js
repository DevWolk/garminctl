import { $, api, el, state, toast } from './page.js';
import { esc, fmtSize } from './format.js';
import { confirmDialog, promptDialog } from './dialog.js';

const music = { lib: null, sel: new Set() };
export function forgetMusic() {
  music.lib = null; music.sel.clear(); updateMusicButtons();
  $('#music-table tbody').innerHTML = '<tr><td colspan="5" class="muted">Connect the watch to list its music.</td></tr>';
  $('#music-playlists').innerHTML = '<li class="muted">Connect the watch to list its playlists.</li>';
  $('#music-providers').hidden = true;
  $('#music-status').textContent = '';
}
export async function loadMusic() {
  if (!state.connected) return;
  const epoch = state.epoch;
  try { const lib = await api('GET', '/api/music'); if (epoch === state.epoch) { music.lib = lib; renderMusic(); } }
  catch (e) { if (epoch === state.epoch) $('#music-table tbody').innerHTML = `<tr><td colspan="5" class="muted">${esc(e.message)}</td></tr>`; }
}
function renderMusic() {
  const lib = music.lib, tb = $('#music-table tbody'); tb.replaceChildren();
  const mq = ($('#music-q').value || '').trim().toLowerCase();
  for (const t of lib.tracks.filter((t) => !mq || `${t.artist || ''} ${t.album || ''} ${t.title}`.toLowerCase().includes(mq))) {
    const tr = el(`<tr><td class="chk"><input type="checkbox" aria-label="Select ${esc(t.title)}" data-path="${esc(t.path)}"${music.sel.has(t.path) ? ' checked' : ''}></td><td>${esc(t.artist || '')}</td><td>${esc(t.album || '')}</td><td title="${esc(t.path)}">${esc(t.title)}${t.folder !== 'Music' ? ` <span class="tag">${esc(t.folder)}</span>` : ''}</td><td class="num">${fmtSize(t.size)}</td></tr>`);
    tr.querySelector('input').onchange = (ev) => { if (ev.target.checked) music.sel.add(t.path); else music.sel.delete(t.path); updateMusicButtons(); };
    tb.appendChild(tr);
  }
  const prov = lib.providers || [];
  if (!lib.tracks.length) tb.innerHTML = `<tr><td colspan="5" class="muted">${prov.length ? 'No audio files found. Streaming downloads appear only in their apps.' : 'No audio files found. Add MP3, M4A, AAC, WAV or FLAC files above.'}</td></tr>`;
  const pv = $('#music-providers'); pv.hidden = !prov.length;
  if (prov.length) pv.innerHTML = `<h2>Streaming apps</h2><ul class="pending">${prov.map((p) => `<li><span><div class="what">${esc(p.name)} <span class="tag">v${p.version}</span></div><div class="meta">Download cache</div></span><span class="num">${fmtSize(p.cacheBytes)}</span></li>`).join('')}</ul><p class="hint">Manage downloads in each app on the watch.</p>`;
  $('#music-status').textContent = `${lib.tracks.length} tracks · ${fmtSize(lib.bytes)}${state.summary && state.summary.storage ? ` · ${fmtSize(state.summary.storage.freeBytes)} free on the watch` : ''}`;
  const ul = $('#music-playlists'); ul.innerHTML = lib.playlists.length ? '' : '<li class="muted">Select tracks, then choose “Create playlist”.</li>';
  for (const p of lib.playlists) {
    const li = el(`<li><div><div class="what">${esc(p.name)}</div><div class="meta">${p.tracks.length} tracks · <span class="mono">${esc(p.path)}</span></div></div><button class="btn small danger">Delete</button></li>`);
    li.querySelector('button').onclick = async () => { if (!await confirmDialog({ title: `Delete playlist “${p.name}”?`, body: '<p>The tracks stay on the watch.</p>', ok: 'Delete' })) return; try { await api('DELETE', '/api/music?path=' + encodeURIComponent(p.path)); loadMusic(); } catch (e) { toast(e.message, 'bad'); } };
    ul.appendChild(li);
  }
  updateMusicButtons();
}
function updateMusicButtons() { const n = music.sel.size; $('#music-playlist').disabled = n === 0; $('#music-delete').disabled = n === 0; }

export function start() {
  $('#music-q').addEventListener('input', () => { if (music.lib) renderMusic(); });
  $('#music-files').addEventListener('change', async () => {
    const files = [...$('#music-files').files]; if (!files.length) return;
    const folder = $('#music-folder').value;
    let done = 0;
    for (const f of files) {
      $('#music-status').textContent = `Copying ${f.name} (${done + 1}/${files.length})…`;
      try { await api('POST', `/api/music?folder=${encodeURIComponent(folder)}&name=${encodeURIComponent(f.name)}`, await f.arrayBuffer(), true); done++; }
      catch (e) { toast(`${f.name}: ${e.message}`, 'bad'); }
    }
    $('#music-files').value = '';
    toast(`${done} file${done === 1 ? '' : 's'} copied to the watch`);
    loadMusic();
  });
  $('#music-playlist').onclick = async () => {
    const tracks = music.lib.tracks.map((t) => t.path).filter((p) => music.sel.has(p));
    const name = await promptDialog('New playlist', 'Playlist name', 'My playlist', 'Create playlist');
    if (!name) return;
    try { await api('PUT', '/api/music/playlists/' + encodeURIComponent(name), { tracks }); toast(`Playlist “${name}” written`); music.sel.clear(); loadMusic(); } catch (e) { toast(e.message, 'bad'); }
  };
  $('#music-delete').onclick = async () => {
    const paths = [...music.sel];
    if (!await confirmDialog({ title: `Delete ${paths.length} file${paths.length > 1 ? 's' : ''} from the watch?`, body: `<ul class="changes">${paths.map((p) => `<li><span>${esc(p)}</span></li>`).join('')}</ul>`, ok: 'Delete' })) return;
    for (const p of paths) { try { await api('DELETE', '/api/music?path=' + encodeURIComponent(p)); } catch (e) { toast(e.message, 'bad'); } }
    music.sel.clear(); loadMusic();
  };
}
