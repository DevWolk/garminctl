import { $, api, el, keepKeyboard, prefs, state } from './page.js';
import { esc, fmtDur, fmtWhen, humanize, pace, plural } from './format.js';
import { seriesChartT } from './charts.js';
import { routePath, setRoute } from './routes.js';

let actsTimer = null;
export function forgetActivities() {
  state.health.acts = null;
  $('#acts-sports').replaceChildren();
  $('#acts-status').textContent = '';
  $('#acts-table tbody').innerHTML = '<tr><td colspan="7" class="muted">Connect the watch to see its activities.</td></tr>';
  if (state.health.source === 'watch') hideActivity(); // the address keeps its name, and the next connection shows it
}
export function hideActivity() { $('#act-detail').hidden = true; state.health.shown = null; state.health.edited = false; }
// Both lists keep their rows when an activity is opened: drawing them again would take the
// keyboard off the row it is on. When a list is drawn again, focusRow puts it back.
export const focusRow = (tb, i) => tb.children[i]?.querySelector('a')?.focus();
export function markActivity() {
  for (const table of ['#acts-table', '#connect-table']) {
    for (const tr of $(table + ' tbody').children) tr.classList.toggle('sel', tr.dataset.item === state.health.selAct);
  }
}
export async function loadActivities() {
  clearTimeout(actsTimer);
  if (!state.connected) return;
  const epoch = state.epoch;
  try {
    const list = await api('GET', '/api/health/activities');
    if (epoch !== state.epoch) return;
    state.health.acts = list;
    renderActivities();
    if (state.health.selAct && $('#act-detail').hidden) showActivity(state.health.selAct);
    if (list.pending > 0) { $('#acts-status').textContent = `Decoding ${list.pending} of ${plural(list.total, 'file')} from the watch…`; actsTimer = setTimeout(loadActivities, 3000); }
    else $('#acts-status').textContent = plural(list.total, 'activity', 'activities');
  } catch (e) {
    if (epoch !== state.epoch) return;
    $('#acts-table tbody').innerHTML = `<tr><td colspan="7" class="muted">${esc(e.message)}</td></tr>`;
    if (!e.status) actsTimer = setTimeout(loadActivities, 3000); // only the request was lost
  }
}
// While the watch's files are decoded the list is drawn again every few seconds.
export function renderActivities() { keepKeyboard(drawActivities); }
function drawActivities() {
  const tb = $('#acts-table tbody'); tb.replaceChildren();
  const everything = state.health.acts.activities;
  const counts = {};
  for (const a of everything) counts[a.sport] = (counts[a.sport] || 0) + 1;
  const chips = $('#acts-sports'); chips.replaceChildren();
  if (!counts[state.health.sport] && state.health.sport !== 'all') state.health.sport = 'all';
  for (const sp of ['all', ...Object.keys(counts).sort((a, b) => counts[b] - counts[a])]) {
    const c = el(`<button class="chip${state.health.sport === sp ? ' active' : ''}" type="button" data-item="sport:${esc(sp)}" aria-pressed="${state.health.sport === sp}">${sp === 'all' ? 'All' : esc(humanize(sp))} <span class="muted">${sp === 'all' ? everything.length : counts[sp]}</span></button>`);
    c.onclick = () => { state.health.sport = sp; state.health.actsShown = 40; renderActivities(); };
    chips.appendChild(c);
  }
  const all = everything.filter((a) => state.health.sport === 'all' || a.sport === state.health.sport);
  const key = state.health.actsSort;
  const num = (v) => Number(v) || 0;
  const time = (a) => a.start ? new Date(a.start).getTime() : 0; // a file that cannot be read has none
  all.sort((a, b) => key === 'date-asc' ? time(a) - time(b) : key === 'distance' ? num(b.distanceM) - num(a.distanceM) : key === 'time' ? num(b.timerSec) - num(a.timerSec) : key === 'hr' ? num(b.avgHr) - num(a.avgHr) : key === 'kcal' ? num(b.calories) - num(a.calories) : time(b) - time(a));
  for (const a of all.slice(0, state.health.actsShown)) {
    const tr = el(`<tr class="act${state.health.selAct === a.file ? ' sel' : ''}" data-item="${esc(a.file)}"><td class="line"><a href="${esc(routePath('health', a.file))}">${esc(a.start ? fmtWhen(a.start) : a.file)}</a></td><td>${esc(humanize(a.sport))}${a.subSport ? ' · ' + esc(humanize(a.subSport)) : ''}</td><td class="num">${a.distanceM ? (a.distanceM / 1000).toFixed(2) + ' km' : ''}</td><td class="num">${a.timerSec ? fmtDur(a.timerSec) : ''}</td><td class="num pace">${speed(a)}</td><td class="num">${a.avgHr || ''}</td><td class="num">${a.calories || ''}</td></tr>`);
    tb.appendChild(tr);
  }
  if (!all.length) tb.innerHTML = '<tr><td colspan="7" class="muted">No activities available in this view.</td></tr>';
  if (all.length > state.health.actsShown) {
    const shown = state.health.actsShown, tr = el(`<tr data-item="more"><td colspan="7"><button class="btn small">Show ${Math.min(60, all.length - shown)} more of ${all.length}</button></td></tr>`);
    tr.querySelector('button').onclick = () => { state.health.actsShown += 60; renderActivities(); focusRow(tb, shown); };
    tb.appendChild(tr);
  }
}
const onFoot = (a) => /^(running|walking|hiking)$/.test(a.sport);
const speed = (a) => (!a.avgSpeedMs ? '' : onFoot(a) ? pace(a.avgSpeedMs) : `${(a.avgSpeedMs * 3.6).toFixed(1)} km/h`);
export async function showActivity(file) {
  state.health.selAct = file; markActivity();
  setRoute('health', file);
  const box = $('#act-detail'), epoch = state.epoch; box.hidden = false; box.innerHTML = '<p class="muted">Reading the activity from the watch…</p>';
  state.health.shown = null;
  const late = () => state.health.selAct !== file || epoch !== state.epoch; // another activity was chosen meanwhile, or the watch left
  try {
    const d = await api('GET', '/api/health/activities/' + encodeURIComponent(file));
    if (late()) return;
    state.health.shown = file;
    const gps = d.points.filter((p) => p.lat && p.lon);
    const hr = d.points.filter((p) => p.hr).map((p) => [p.t * 1000, p.hr]);
    const alt = d.points.filter((p) => p.alt !== undefined).map((p) => [p.t * 1000, Math.round(p.alt)]);
    const spd = d.points.filter((p) => p.spd > 0).map((p) => [p.t * 1000, Math.round(p.spd * 36) / 10]);
    const cad = d.points.filter((p) => p.cad > 0).map((p) => [p.t * 1000, p.cad]);
    const avgSpd = spd.length ? spd.reduce((a, p) => a + p[1], 0) / spd.length : 0;
    const fact = (name, value) => value ? `<dt>${name}</dt><dd>${value}</dd>` : ''; // what was measured
    const exportURL = (f) => `/api/health/activities/${encodeURIComponent(file)}/export?format=${f}`;
    const exports = (gps.length ? ['gpx', 'tcx', 'csv'] : ['tcx', 'csv']).map((f) => `<a class="btn small" href="${exportURL(f)}" download="${esc(file.replace(/\.fit$/i, '') + '.' + f)}">Download ${f.toUpperCase()}</a>`).join('');
    box.innerHTML = `<h2>${esc(humanize(d.sport))}${d.start ? ` · ${esc(fmtWhen(d.start))}` : ''}</h2>
      <div class="act-export">${exports}</div>
      <dl class="facts">${fact('Distance', d.distanceM && `${(d.distanceM / 1000).toFixed(2)} km`)}${fact('Time', [d.timerSec && fmtDur(d.timerSec), d.elapsedSec && `(${fmtDur(d.elapsedSec)} elapsed)`].filter(Boolean).join(' '))}${fact(onFoot(d) ? 'Pace' : 'Speed', speed(d))}${fact('Heart rate', [d.avgHr && `${d.avgHr} avg`, d.maxHr && `${d.maxHr} max`].filter(Boolean).join(' · '))}${fact('Calories', d.calories)}${fact('Ascent', d.ascentM && `${d.ascentM} m`)}</dl>
      ${gps.length ? '<div class="map" id="act-map"></div>' : ''}
      ${hr.length ? `<div class="chart"><h3>Heart rate</h3>${seriesChartT(hr)}</div>` : ''}
      ${alt.length && d.ascentM ? `<div class="chart"><h3>Elevation</h3>${seriesChartT(alt, true)}</div>` : ''}
      ${spd.length > 5 ? `<div class="chart"><h3>Speed · avg ${avgSpd.toFixed(1)} km/h${/run|walk|hik/i.test(d.sport) ? ` (${pace(avgSpd / 3.6)})` : ''}</h3>${seriesChartT(spd)}</div>` : ''}
      ${cad.length > 5 ? `<div class="chart"><h3>Cadence</h3>${seriesChartT(cad)}</div>` : ''}
      ${d.laps && d.laps.length > 1 ? `<table class="files"><thead><tr><th>Lap</th><th class="num">Time</th><th class="num">Distance</th><th class="num">HR</th></tr></thead><tbody>${d.laps.map((l, i) => `<tr><td>${i + 1}</td><td class="num">${l.elapsedSec ? fmtDur(l.elapsedSec) : ''}</td><td class="num">${l.distanceM ? (l.distanceM / 1000).toFixed(2) + ' km' : ''}</td><td class="num">${l.avgHr || ''}</td></tr>`).join('')}</tbody></table>` : ''}`;
    if (gps.length) drawMap(gps);
  } catch (e) { if (!late()) box.innerHTML = `<p class="muted">${esc(e.message)}</p>`; }
}
function drawMap(gps) {
  const box = $('#act-map');
  if (window.L) {
    const map = L.map(box, { zoomControl: false, attributionControl: true });
    L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', { maxZoom: 18, attribution: '© OpenStreetMap' }).addTo(map);
    const line = L.polyline(gps.map((p) => [p.lat, p.lon]), { color: '#ff7a2a', weight: 3 }).addTo(map);
    map.fitBounds(line.getBounds(), { padding: [12, 12] });
    return;
  }
  const lats = gps.map((p) => p.lat), lons = gps.map((p) => p.lon);
  const minLat = Math.min(...lats), maxLat = Math.max(...lats), minLon = Math.min(...lons), maxLon = Math.max(...lons);
  const k = Math.cos((minLat + maxLat) / 2 * Math.PI / 180);
  const w = (maxLon - minLon) * k || 1e-6, h = (maxLat - minLat) || 1e-6, sc = Math.min(380 / w, 260 / h);
  const pts = gps.map((p) => `${(10 + (p.lon - minLon) * k * sc).toFixed(1)},${(10 + (maxLat - p.lat) * sc).toFixed(1)}`);
  box.innerHTML = `<svg viewBox="0 0 400 280"><polyline points="${pts.join(' ')}" fill="none" stroke="#ff7a2a" stroke-width="2.5" stroke-linejoin="round"/></svg>`;
}

export function start() {
  $('#acts-sort').value = state.health.actsSort;
  $('#acts-sort').addEventListener('change', () => { state.health.actsSort = $('#acts-sort').value; prefs.set('actsSort', state.health.actsSort); if (state.health.acts) renderActivities(); });
}
