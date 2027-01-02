import { $, api, el, state, toast } from './page.js';
import { esc, fmt, fmtSize, fmtWhen, plural } from './format.js';
import { routePath, setRoute } from './routes.js';
import { confirmDialog } from './dialog.js';

let listing = null; // { path, entries } of the open folder
let sort = { key: 'name', dir: 1 };
let decoded = null; // { path } of the file whose content is open
let filesRequest = 0;
export function forgetFiles() {
  filesRequest++;
  listing = decoded = null;
  $('#decode-panel').hidden = true;
  $('#files-table tbody').innerHTML = '<tr><td colspan="4" class="muted">Connect the watch to see its files.</td></tr>';
}
// The open folder, after something in it changed.
export function readFolderAgain() { if (listing) loadFiles(listing.path, state.decodePath); }
export async function loadFiles(path, decodePath = '') {
  const request = ++filesRequest;
  state.path = path;
  state.decodePath = decodePath;
  setRoute('files', decodePath || path, decodePath ? new URLSearchParams({ view: 'decode' }) : null);
  loadDecode(decodePath);
  const parts = path ? path.split('/') : [];
  let acc = '';
  const crumbs = ['<a href="/files">Watch</a>'];
  for (const p of parts) { acc += (acc ? '/' : '') + p; crumbs.push(`<span class="sep">/</span><a href="${esc(routePath('files', acc))}">${esc(p)}</a>`); }
  $('#crumbs').innerHTML = crumbs.join('');
  const tb = $('#files-table tbody');
  tb.innerHTML = '<tr><td colspan="4" class="muted">Reading…</td></tr>';
  try {
    const entries = await api('GET', '/api/files?path=' + encodeURIComponent(path));
    if (request !== filesRequest) return;
    listing = { path, entries };
    renderFiles();
  } catch (e) { if (request === filesRequest) tb.innerHTML = `<tr><td colspan="4" class="muted">${esc(e.message)}</td></tr>`; }
}
function renderFiles() {
  const { path, entries } = listing;
  const tb = $('#files-table tbody');
  const { key, dir } = sort;
  document.querySelectorAll('#files-table th[data-sort]').forEach((th) => th.setAttribute('aria-sort', th.dataset.sort !== key ? 'none' : dir === 1 ? 'ascending' : 'descending'));
  entries.sort((a, b) => {
    if (a.dir !== b.dir) return a.dir ? -1 : 1;
    const v = key === 'size' ? (a.size || 0) - (b.size || 0) : key === 'modified' ? String(a.modified || '').localeCompare(String(b.modified || '')) : a.name.localeCompare(b.name);
    return v * dir;
  });
  {
    tb.innerHTML = entries.length ? '' : '<tr><td colspan="4" class="muted">Empty folder.</td></tr>';
    for (const e of entries) {
      const full = (path ? path + '/' : '') + e.name, modified = e.modified ? esc(fmtWhen(e.modified)) : '';
      const tr = document.createElement('tr');
      if (e.dir) {
        tr.className = 'dir';
        tr.innerHTML = `<td class="long"><a href="${esc(routePath('files', full))}">${esc(e.name)}/</a><div class="when">${modified}</div></td><td class="num"></td><td class="muted line">${modified}</td><td></td>`;
      } else {
        const isFit = /\.fit$/i.test(e.name);
        tr.innerHTML = `<td class="long">${esc(e.name)}<div class="when">${modified}</div></td><td class="num" title="${plural(e.size, 'byte')}">${fmtSize(e.size)}</td><td class="muted line">${modified}</td><td><div class="side-btns">${isFit ? `<a class="btn small" href="${esc(routePath('files', full, new URLSearchParams({ view: 'decode' })))}" aria-label="Decode ${esc(e.name)}">Decode</a>` : ''}<a class="btn small" href="/api/file?path=${encodeURIComponent(full)}" aria-label="Download ${esc(e.name)}">Download</a><button class="btn small danger" aria-label="Delete ${esc(e.name)}">Delete</button></div></td>`;
        tr.querySelector('button').onclick = async () => {
          if (!await confirmDialog({ title: 'Delete from the watch?', body: `<p>${esc(full)} will be removed permanently.</p>`, ok: 'Delete' })) return;
          try { await api('DELETE', '/api/file?path=' + encodeURIComponent(full)); toast('Deleted ' + e.name); if (state.decodePath === full) state.decodePath = ''; } catch (err) { toast(err.message, 'bad'); }
          readFolderAgain();
        };
      }
      tb.appendChild(tr);
    }
  }
}
async function loadDecode(path) {
  const panel = $('#decode-panel'), groups = $('#decode-groups'), status = $('#decode-status');
  panel.hidden = !path;
  if (!path) { decoded = null; groups.replaceChildren(); return; }
  if (decoded && decoded.path === path) return;
  const view = decoded = { path };
  $('#decode-title').textContent = path.split('/').pop();
  $('#decode-download').href = '/api/decode?path=' + encodeURIComponent(path);
  $('#decode-download').download = path.split('/').pop() + '.json';
  $('#decode-close').href = routePath('files', state.path);
  status.textContent = 'Decoding FIT…';
  groups.replaceChildren();
  try {
    const messages = await api('GET', '/api/decode?path=' + encodeURIComponent(path)) || [];
    if (decoded !== view) return;
    const byName = new Map();
    for (const message of messages) {
      const name = message.name || `Message ${message.num}`;
      if (!byName.has(name)) byName.set(name, []);
      byName.get(name).push(message);
    }
    status.textContent = `${messages.length.toLocaleString()} messages in ${byName.size} groups. Expand a group to view its values.`;
    for (const [name, records] of byName) {
      const details = el(`<details><summary>${esc(name)} <span class="muted">(${records.length.toLocaleString()})</span></summary></details>`);
      let rendered = false;
      details.addEventListener('toggle', () => {
        if (!details.open || rendered) return;
        rendered = true;
        renderDecodeGroup(details, name, records);
      });
      groups.appendChild(details);
    }
  } catch (e) { if (decoded === view) status.textContent = e.message; }
}
function renderDecodeGroup(details, name, records) {
  const fields = new Map();
  for (const m of records) for (const f of m.fields || []) if (!fields.has(f.num)) fields.set(f.num, f);
  const columns = [...fields.values()];
  const wrapper = el(`<div class="table-wrap tall" tabindex="0" role="region" aria-label="${esc(name)} messages">
    <table class="files decode-table"><caption>${esc(name)} messages</caption><thead><tr><th scope="col">#</th>${columns.map((f) => `<th scope="col">${esc(f.name || 'Field ' + f.num)}${f.units ? ` (${esc(f.units)})` : ''}</th>`).join('')}</tr></thead><tbody></tbody></table>
  </div>`);
  details.appendChild(wrapper);
  // Paginate large activity files to limit DOM size.
  const pageSize = 100;
  let offset = 0;
  const pager = el('<div class="toolbar decode-pager"><button type="button" class="btn small">Previous</button><span role="status"></span><button type="button" class="btn small">Next</button></div>');
  const [previous, next] = pager.querySelectorAll('button');
  function renderPage() {
    wrapper.querySelector('tbody').innerHTML = records.slice(offset, offset + pageSize).map((m, i) => {
      const values = new Map((m.fields || []).map((f) => [f.num, f.value]));
      return `<tr><th scope="row">${m.index === undefined ? offset + i + 1 : m.index + 1}</th>${columns.map((f) => `<td>${esc(values.get(f.num) == null ? '–' : fmt(values.get(f.num)))}</td>`).join('')}</tr>`;
    }).join('');
    previous.disabled = offset === 0;
    next.disabled = offset + pageSize >= records.length;
    pager.querySelector('span').textContent = `${offset + 1}–${Math.min(offset + pageSize, records.length)} of ${records.length.toLocaleString()}`;
    wrapper.scrollTop = 0;
  }
  previous.onclick = () => { offset -= pageSize; renderPage(); };
  next.onclick = () => { offset += pageSize; renderPage(); };
  if (records.length > pageSize) details.appendChild(pager);
  renderPage();
}

export function start() {
  document.querySelectorAll('#files-table th[data-sort]').forEach((th) => th.querySelector('button').onclick = () => {
    const k = th.dataset.sort;
    sort = { key: k, dir: sort.key === k ? -sort.dir : (k === 'name' ? 1 : -1) };
    if (listing) renderFiles();
  });
  $('#upload-file').addEventListener('change', async () => {
    const f = $('#upload-file').files[0];
    if (!f) return;
    const full = (state.path ? state.path + '/' : '') + f.name;
    if (!await confirmDialog({ title: 'Upload to the watch?', body: `<p>${esc(f.name)} (${fmtSize(f.size)}) will be written to <code>${esc(full)}</code>, replacing any file with that name.</p>`, ok: 'Upload' })) { $('#upload-file').value = ''; return; }
    try { await api('POST', '/api/file?path=' + encodeURIComponent(full), await f.arrayBuffer(), true); toast('Uploaded ' + f.name); } catch (e) { toast(e.message, 'bad'); }
    $('#upload-file').value = '';
    readFolderAgain();
  });
}
