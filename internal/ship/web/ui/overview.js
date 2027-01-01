import { $, api, el, prefs, state } from './page.js';
import { esc, fmtDur, fmtHM, fmtSize, humanize, pad2 } from './format.js';
import { lacks } from './charts.js';
import { appAddress, navigate, routePath } from './routes.js';
import { fetchApps, settingValues } from './apps.js';
import { EasyFace } from './face.js';

let hero24h = false;
let heroValues = null;
function renderFree() { const el2 = $('#apps-free'); if (el2 && state.summary && state.summary.storage) el2.textContent = `${fmtSize(state.summary.storage.freeBytes)} free on the watch.`; }
export function renderOverview(s) {
  renderFree();
  $('#overview-empty').hidden = true;
  $('#overview').hidden = false;
  $('#hero-model').textContent = s.model;
  $('#hero-sub').innerHTML = `<span>Software <span class="mono">${esc(s.software)}</span></span><span>Unit ID <span class="mono">${s.unitId}</span></span><span>Part <span class="mono">${esc(s.partNumber)}</span></span><button class="linkish" id="hero-apps" type="button">${s.appCount} apps and glances</button>`;
  $('#hero-apps').onclick = () => navigate('installed', '');
  const now = new Date();
  if (!heroValues) $('#hero-face').textContent = `${pad2(now.getHours())}\n${pad2(now.getMinutes())}`;
  $('#overview-when').textContent = `Read ${now.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}`;
  renderHeroState();
  loadHeroFace();
  loadToday();
  loadRecentActs();
}
// What Overview shows of the account. Without a watch nothing of it is on the page.
export function showAccount() { if (state.connected) { renderHeroState(); loadToday(); } }
// Show the connected watch's Easy+ settings with the editor's sample metrics.
export async function loadHeroFace() {
  try {
    const apps = await fetchApps();
    const app = apps.find((a) => a.fileName && EasyFace.supports(a.id));
    if (!app) return;
    const as = await api('GET', `/api/apps/${encodeURIComponent(app.fileName)}/settings`);
    let rows = state.rows;
    if (!rows.length) { try { rows = (await api('GET', '/api/settings')).rows; } catch (e) { rows = []; } }
    heroValues = settingValues(as.items);
    hero24h = (rows.find((r) => r.field === 'timeMode') || {}).value === 'hour24';
    renderHeroFace();
  } catch (e) {}
}
function renderHeroFace() {
  if (!heroValues) return;
  $('#hero-face').innerHTML = EasyFace.render(heroValues, { screen: 1, aod: false, systemIs24h: hero24h });
}
function storageLine(s) {
  if (!s || !s.storage) return '';
  const used = s.storage.capacityBytes - s.storage.freeBytes, pct = Math.round(used / s.storage.capacityBytes * 100);
  return `<span class="hint">Storage: ${fmtSize(s.storage.freeBytes)} free of ${fmtSize(s.storage.capacityBytes)}</span><span class="bar storage" title="${pct}% used"><i style="width:${pct}%"></i></span>`;
}
async function renderHeroState() {
  const st = $('#hero-state');
  st.innerHTML = '<span class="big"><span class="dot"></span>Connected over USB</span>' + storageLine(state.summary);
  try {
    const c = await api('GET', '/api/cloud/status');
    st.innerHTML += c.loggedIn ? `<span class="hint">Garmin Connect: ${esc(c.profile && c.profile.name ? c.profile.name : c.email)}</span>` : '<span class="hint">Garmin Connect: not signed in</span>';
  } catch (e) {}
}
export async function loadToday() {
  const box = $('#today');
  try {
    const rows = await api('GET', '/api/health/daily?days=2');
    const d = rows[rows.length - 1], y = rows[0];
    if (d.error) throw new Error(d.error);
    const tile = (k, v, unit, sub, pct, teal) => `<div class="tile"><div class="k">${k}</div><div class="v">${v}${unit ? `<small>${unit}</small>` : ''}</div>${pct !== undefined ? `<div class="bar"><i class="${teal ? 'teal' : ''}" style="width:${Math.max(0, Math.min(100, pct))}%"></i></div>` : ''}<div class="s">${sub}</div></div>`;
    // A value Connect has not reported yet is shown as missing, not as zero.
    const has = (...keys) => !keys.some((k) => lacks(d, k));
    const before = (text) => text || (y.error ? 'the day before could not be read' : '');
    // A bar is drawn only for a reported value; an empty bar would read as zero.
    box.innerHTML = tile('Steps today', has('steps') ? d.steps.toLocaleString() : '–', '', has('stepGoal') ? `goal ${d.stepGoal.toLocaleString()}` : '', has('steps', 'stepGoal') ? d.steps / Math.max(1, d.stepGoal) * 100 : undefined)
      + tile('Resting heart rate', d.restingHr || '–', d.restingHr ? 'bpm' : '', before(y.restingHr ? `yesterday ${y.restingHr}` : ''))
      + tile('Sleep', d.sleepSec ? fmtHM(d.sleepSec) : '–', '', before(y.sleepSec ? `night before ${fmtHM(y.sleepSec)}` : ''))
      + tile('Body battery', has('bodyBatteryLow', 'bodyBatteryHigh') ? `${d.bodyBatteryLow}–${d.bodyBatteryHigh}` : '–', '', has('avgStress') ? `stress avg ${d.avgStress}` : '', has('bodyBatteryHigh') ? d.bodyBatteryHigh : undefined, true)
      + tile('Calories', has('calories') ? d.calories.toLocaleString() : '–', has('calories') ? 'kcal' : '', has('activeCalories') ? `${d.activeCalories.toLocaleString()} active` : '');
  } catch (e) {
    box.innerHTML = `<div class="tile prompt"><div class="k">${e.status === 401 ? 'Sign in to Garmin Connect to view daily health.' : esc(e.message)}</div></div>`;
  }
}
let recentTimer = null;
export function forgetRecentActs() { $('#recent-acts').innerHTML = '<li class="muted">Connect the watch to see its activities.</li>'; }
export async function loadRecentActs() {
  if (!state.connected) return;
  const ul = $('#recent-acts'), epoch = state.epoch;
  clearTimeout(recentTimer);
  try {
    const list = await api('GET', '/api/health/activities');
    if (epoch !== state.epoch) return;
    const acts = list.activities.slice(0, 5);
    ul.innerHTML = acts.length ? '' : `<li class="muted">${list.pending ? 'Decoding activities from the watch…' : 'No activities on the watch.'}</li>`;
    for (const a of acts) {
      ul.appendChild(el(`<li><span><a class="sport" href="${esc(routePath('health', a.file))}">${esc(humanize(a.sport))}</a> <span class="when">${a.start ? esc(new Date(a.start).toLocaleDateString([], { month: 'short', day: 'numeric' })) : ''}</span></span><span class="num">${a.distanceM ? (a.distanceM / 1000).toFixed(2) + ' km' : ''}</span><span class="num">${a.timerSec ? fmtDur(a.timerSec) : ''}</span></li>`));
    }
    if (list.pending) recentTimer = setTimeout(loadRecentActs, 3000);
  } catch (e) {
    if (epoch !== state.epoch) return;
    ul.innerHTML = `<li class="muted">${esc(e.message)}</li>`;
    if (!e.status) recentTimer = setTimeout(loadRecentActs, 3000); // only the request was lost
  }
}

export function start() {
  setInterval(() => { if (state.tab === 'overview') renderHeroFace(); }, 30000);
  $('#hero-watch').onclick = () => navigate('apps', state.app ? appAddress(state.app) : '');
  $('#nav-online').open = prefs.get('navOnline', '0') === '1'; $('#nav-online').addEventListener('toggle', () => prefs.set('navOnline', $('#nav-online').open ? '1' : '0'));
}
