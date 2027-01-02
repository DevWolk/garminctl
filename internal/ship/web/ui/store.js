import { $, api, el, isBelowList, prefs, state, toast } from './page.js';
import { esc, fmtCount, fmtDate, fmtSize, humanize, plural, stars } from './format.js';
import { appAddress, navigate, setRoute, storeParams } from './routes.js';
import { fetchApps } from './apps.js';

export function storeConnectionChanged() {
  const st = state.store;
  st.generation++; st.turn++;
  st.loaded = false; st.page = 0; st.apps = []; st.total = -1;
  if (state.tab === 'store' && !state.connected) loadStore(); // a connected page loads its tab after this
  if (st.selected) showStoreApp(st.selected);
}
export async function loadStore(more) {
  const st = state.store;
  const turn = ++st.turn; // the newest request wins; an earlier answer is dropped
  const page = more ? st.page + 1 : 0;
  $('#store-more').disabled = true;
  if (!more) { st.loaded = false; st.apps = []; $('#store-count').textContent = $('#store-filtered').textContent = ''; $('#store-more').hidden = true; $('#store-grid').innerHTML = '<p class="muted">Searching the store…</p>'; setRoute('store', st.selected, storeParams(), true); }
  try {
    const params = new URLSearchParams({ q: st.q, type: st.q ? st.type : (st.type || 'watchface'), sort: st.sort, page });
    const view = await api('GET', '/api/store?' + params.toString());
    if (turn !== st.turn) return;
    st.loaded = true; st.page = page;
    if (!st.typesRendered) { renderStoreControls(view); st.typesRendered = true; }
    st.apps = st.apps.concat(view.apps); st.total = view.total;
    $('#store-more').hidden = !view.more;
    renderStore();
    $('#store-count').textContent = st.total >= 0 ? `${st.apps.length} of ${plural(st.total, 'result')}` : `${st.apps.length} shown`;
  } catch (e) {
    if (turn !== st.turn) return;
    if (more) toast(e.message, 'bad'); else $('#store-grid').innerHTML = `<p class="muted">${esc(e.message)}</p>`;
  } finally { if (turn === st.turn) $('#store-more').disabled = false; }
}
function renderStoreControls(view) {
  const types = $('#store-types'); types.replaceChildren();
  for (const t of view.types) {
    const b = el(`<button class="chip${t.key === state.store.type ? ' active' : ''}" data-type="${esc(t.key)}">${esc(t.label)}</button>`);
    b.onclick = () => { state.store.type = t.key; prefs.set('storeType', t.key); document.querySelectorAll('#store-types .chip').forEach((x) => x.classList.toggle('active', x.dataset.type === t.key)); loadStore(); };
    types.appendChild(b);
  }
  const sort = $('#store-sort'); sort.innerHTML = view.sorts.map((s) => `<option value="${esc(s.key)}">${esc(s.label)}</option>`).join('');
  sort.value = state.store.sort;
}
function storeFilters() {
  return { rating: Number($('#sf-rating').value), reviews: Number($('#sf-reviews').value), price: $('#sf-price').value, state: $('#sf-state').value, fits: $('#sf-fits').checked, settings: $('#sf-settings').checked };
}
function storeMatches(a, f) {
  const free = !a.price || /^(free|0|0[.,]00.*)$/i.test(String(a.price).trim());
  if (f.rating && !(Number(a.rating) >= f.rating)) return false;
  if (f.reviews && !(Number(a.reviewCount) >= f.reviews)) return false;
  if (f.price === 'free' && !free) return false;
  if (f.price === 'paid' && free) return false;
  if (f.state === 'installed' && !a.installed) return false;
  if (f.state === 'update' && !a.updateAvailable) return false;
  if (f.state === 'new' && a.installed) return false;
  if (f.fits && state.summary && state.summary.storage && a.sizeBytes > state.summary.storage.freeBytes) return false;
  if (f.settings && !a.hasSettings) return false;
  return true;
}
function renderStore() {
  const grid = $('#store-grid'); grid.replaceChildren();
  const f = storeFilters();
  const shown = state.store.apps.filter((a) => storeMatches(a, f));
  $('#store-filtered').textContent = shown.length === state.store.apps.length ? '' : `${shown.length} of ${state.store.apps.length} loaded apps match`;
  for (const a of shown) {
    const badge = a.updateAvailable ? '<span class="tag new">Update</span>' : a.installed ? '<span class="tag ok">Installed</span>' : state.connected && !a.compatible ? '<span class="tag">Not for this watch</span>' : '';
    const card = el(`<button class="store-card${state.store.selected === a.id ? ' active' : ''}" data-id="${esc(a.id)}">
      ${a.iconUrl ? `<img src="${esc(a.iconUrl)}" alt="" loading="lazy">` : '<span class="app-ico">?</span>'}
      <span class="body"><span class="name">${esc(a.name)}</span><span class="dev">${esc(a.developer)}</span>
      <span class="meta"><b>${stars(a.rating)}</b> (${Number(a.reviewCount || 0).toLocaleString()})</span>
      <span class="meta">${fmtCount(a.downloads)} downloads · ${esc(a.price || 'Free')}${a.trialMode ? ' · trial' : ''}</span>${badge}</span></button>`);
    card.onclick = () => showStoreApp(a.id);
    grid.appendChild(card);
  }
  if (shown.length) return;
  const others = state.store.apps.length || !$('#store-more').hidden; // the filters or the next page may show some
  grid.innerHTML = `<p class="muted">${others ? 'No loaded apps match. Change the filters or select Show more.' : 'No apps found. Try another search or app type.'}</p>`;
}
export async function showStoreApp(id) {
  const generation = state.store.generation;
  state.store.selected = id;
  if (state.tab === 'store') setRoute('store', id, storeParams());
  document.querySelectorAll('.store-card').forEach((c) => c.classList.toggle('active', c.dataset.id === id));
  const box = $('#store-detail'); box.hidden = false; box.innerHTML = '<p class="muted">Loading…</p>'; if (isBelowList(box)) box.scrollIntoView();
  try {
    const d = await api('GET', '/api/store/apps/' + encodeURIComponent(id));
    if (generation !== state.store.generation || state.store.selected !== id) return;
    const status = !state.connected ? '<span class="tag">Connect a watch to check compatibility</span>' : d.watchError ? `<span class="tag" title="${esc(d.watchError)}">Matching with the watch failed</span>` : d.updateAvailable ? `<span class="tag new">Installed v${d.installedVersion} · store has v${d.internalVersion}</span>` : d.installed ? `<span class="tag ok">Installed v${d.installedVersion}</span>` : d.compatible ? '<span class="tag">Not installed</span>' : '<span class="tag">Not for this watch</span>';
    box.innerHTML = `
      <div class="head">${d.iconUrl ? `<img class="icon" src="${esc(d.iconUrl)}" alt="">` : ''}<div><h2>${esc(d.name)}</h2><div class="hint">${esc(d.developer)} · ${esc(d.type)}</div></div></div>
      <div>${status}</div>
      <dl class="facts">
        <dt>Rating</dt><dd>${stars(d.rating)} from ${plural(d.reviewCount || 0, 'review')}</dd>
        <dt>Downloads</dt><dd>${fmtCount(d.downloads)}</dd>
        <dt>Version</dt><dd>${esc(d.version)}${d.updated ? ' · ' + esc(fmtDate(d.updated)) : ''}</dd>
        <dt>Price</dt><dd>${esc(d.price || 'Free')}${d.trialMode ? ' (trial available)' : ''}</dd>
        ${d.sizeBytes ? `<dt>Size</dt><dd>${fmtSize(d.sizeBytes)}${state.connected ? ' on this watch' : ''}${state.connected && state.summary && state.summary.storage ? ` · ${fmtSize(state.summary.storage.freeBytes)} free` : ''}</dd>` : ''}
        ${d.hasSettings !== undefined && d.hasSettings !== null ? `<dt>Settings</dt><dd>${d.hasSettings ? 'editable here once installed' : 'none'}</dd>` : ''}
        ${d.permissions && d.permissions.length ? `<dt>Permissions</dt><dd>${esc(d.permissions.map(humanize).join(', '))}</dd>` : ''}
      </dl>
      <div class="btns"><a class="btn primary" href="${esc(d.storeUrl)}" target="garmin-store" rel="noopener">Open in store ↗</a>${d.installed && d.hasSettings ? '<button class="btn" id="store-edit">Edit settings</button>' : ''}</div>
      <p class="hint">${d.installed && !d.updateAvailable ? 'No update found.' : 'Queue the install or update in the Connect IQ phone app, then sync on the Garmin Connect tab.'}</p>
      ${d.description ? `<h3>About</h3><div class="text">${esc(d.description)}</div>` : ''}
      ${d.whatsNew ? `<h3>What's new</h3><div class="text">${esc(d.whatsNew)}</div>` : ''}
      ${d.reviews && d.reviews.length ? `<h3>Reviews</h3>${d.reviews.filter((r) => r.text).slice(0, 6).map((r) => `<div class="review"><b>${'★'.repeat(r.rating)}</b> ${esc(r.reviewer)}${r.version ? ' · v' + esc(r.version) : ''}<div>${esc(r.text)}</div></div>`).join('')}` : ''}`;
    if (isBelowList(box)) box.scrollIntoView(); // the page is longer now
    const edit = $('#store-edit');
    if (edit) edit.onclick = async () => { const apps = await fetchApps().catch(() => []); const a = apps.find((x) => x.fileName && x.name.toLowerCase().startsWith(d.name.toLowerCase().slice(0, 4))); navigate('apps', a ? appAddress(a) : ''); };
  } catch (e) { if (generation === state.store.generation && state.store.selected === id) box.innerHTML = `<p class="muted">${esc(e.message)}</p>`; }
}
let storeTimer = null;

export function start() {
  document.querySelectorAll('#store-filters select, #store-filters input').forEach((x) => x.addEventListener('change', () => { if (state.store.loaded) renderStore(); }));
  $('#store-q').addEventListener('input', () => { clearTimeout(storeTimer); storeTimer = setTimeout(() => { state.store.q = $('#store-q').value.trim(); loadStore(); }, 350); });
  $('#store-sort').addEventListener('change', () => { state.store.sort = $('#store-sort').value; prefs.set('storeSort', state.store.sort); loadStore(); });
  $('#store-more').onclick = () => loadStore(true);
}
