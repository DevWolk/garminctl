import { $, api, busy, el, prefs, state, toast } from './page.js';
import { accountError, esc, fmtDate, fmtDay, fmtHM, humanize, plural } from './format.js';
import { barChart, lacks, lineChart, seriesChart } from './charts.js';
import { loadActivities } from './activities.js';
import { connectActivitiesChanged, forgetConnectActivity } from './connectactivities.js';
import { readAccountSectionsAgain } from './sections.js';
import { routePath } from './routes.js';
import { confirmDialog } from './dialog.js';

const healthDays = () => Number($('#health-days').value) || 14;
// The requests that failed for some of the days, each named once.
const failures = (rows) => [...new Set(rows.flatMap((r) => (r.error || '').split('; ')).filter(Boolean))].join('; ');
// The activities come from the watch and everything else from Garmin Connect.
export async function loadHealth() {
  if (!state.health.acts) $('#acts-table tbody').innerHTML = `<tr><td colspan="7" class="muted">${state.connected ? 'Loading…' : 'Connect the watch to see its activities.'}</td></tr>`;
  if (state.connected) loadActivities();
  const days = healthDays(), today = new Date().toDateString();
  if (state.health.readOn !== today) { state.health.readOn = today; state.health.daily = state.health.extras = null; } // their last day was today
  if (state.health.asked?.days === days) return; // the answer is on its way
  if (!state.health.daily || state.health.loadedDays !== days) {
    $('#health-status').textContent = 'Loading from Garmin Connect…';
    const asked = state.health.asked = { days };
    const outdated = () => state.health.asked !== asked; // by another range or a sync
    try {
      const daily = await api('GET', '/api/health/daily?days=' + days);
      if (outdated()) return;
      state.health.daily = daily; state.health.loadedDays = days;
      const failed = failures(daily);
      $('#health-status').textContent = [days > 14 ? 'Calories are unavailable for ranges over 14 days.' : '', failed ? `Some values are missing: ${failed}` : ''].filter(Boolean).join(' ');
      loadExtras();
    } catch (e) { if (outdated()) return; $('#health-charts').innerHTML = `<p class="muted">${esc(accountError(e))}</p>`; $('#health-status').textContent = ''; if (!state.health.extras) renderExtras({}); }
    finally { if (!outdated()) state.health.asked = null; }
  }
  if (state.health.daily) renderDaily();
}
// A sync brings what the watch has recorded, so what the tab read or asked for before is old.
export function healthChanged() {
  state.health.daily = state.health.extras = state.health.asked = state.health.askedExtras = null;
  connectActivitiesChanged();
  readAccountSectionsAgain();
  if (state.tab === 'health') loadHealth();
}
// Another account, or none: what the page shows of the one before goes.
export function accountChanged() {
  forgetConnectActivity();
  state.health.selDay = null; $('#day-detail').hidden = true; $('#health-day').value = '';
  $('#water-status').textContent = '';
  healthChanged();
}
export function renderDaily() {
  const rows = state.health.daily;
  if (!rows.some((r) => Object.keys(r).some((k) => k !== 'date' && k !== 'error'))) { $('#health-charts').innerHTML = `<p class="muted">${failures(rows) ? 'Could not be read from Garmin Connect.' : 'No health data available for these days.'}</p>`; return; }
  const last = rows[rows.length - 1];
  const goal = rows.findLast((r) => r.stepGoal)?.stepGoal;
  // Each title shows the newest day Connect reported for that chart, named by its date
  // unless it is the last day of the range.
  const latest = (keys, text) => {
    const r = rows.findLast((x) => !keys.some((k) => lacks(x, k)));
    if (!r) return 'no data';
    const when = r === last ? '' : `${fmtDay(r.date)}: `;
    return when + text(r, r === last);
  };
  $('#health-charts').innerHTML = `
    <div class="chart"><h3>Steps · ${latest(['steps'], (r, today) => `${today ? 'today ' : ''}${r.steps.toLocaleString()}${r.stepGoal ? ` of ${r.stepGoal.toLocaleString()}` : ''}`)}</h3>${barChart(rows, 'steps', { goal })}</div>
    <div class="chart"><h3>Resting heart rate · ${latest(['restingHr'], (r) => `${r.restingHr} bpm`)}</h3>${lineChart(rows, 'restingHr', { unit: ' bpm' })}</div>
    <div class="chart"><h3>Sleep · ${latest(['sleepSec'], (r, today) => `${fmtHM(r.sleepSec)}${today ? ' last night' : ''}`)}</h3>${barChart(rows.map((r) => ({ date: r.date, h: lacks(r, 'sleepSec') ? undefined : Math.round(r.sleepSec / 360) / 10 })), 'h', { unit: 'h', max: 9 })}</div>
    <div class="chart"><h3>Stress (avg) · ${latest(['avgStress'], (r) => r.avgStress)}</h3>${barChart(rows, 'avgStress', { max: 100 })}</div>
    <div class="chart"><h3>Body battery · ${latest(['bodyBatteryLow', 'bodyBatteryHigh'], (r) => `${r.bodyBatteryLow}–${r.bodyBatteryHigh}`)}</h3>${barChart(rows, 'bodyBatteryHigh', { low: 'bodyBatteryLow', max: 100 })}</div>
    ${rows.some((r) => r.calories) ? `<div class="chart"><h3>Calories · ${latest(['calories'], (r) => `${r.calories.toLocaleString()} kcal`)}</h3>${barChart(rows, 'calories', { unit: ' kcal' })}</div>` : ''}`;
  document.querySelectorAll('#health-charts .day').forEach((day) => { day.onclick = () => openDay(day.dataset.date); });
}
async function loadExtras() {
  if (state.health.extras) return;
  $('#extras-status').textContent = 'Loading from Garmin Connect…';
  const asked = state.health.askedExtras = {};
  const outdated = () => state.health.askedExtras !== asked; // by a sync, another account or a weigh-in
  try {
    const extras = await api('GET', '/api/health/extras');
    if (outdated()) return;
    state.health.extras = extras; $('#extras-status').textContent = ''; renderExtras();
  } catch (e) { if (outdated()) return; $('#extras-status').textContent = accountError(e); renderExtras({}); }
}
export function renderExtras(x = state.health.extras) {
  const tile = (k, v, s) => `<div class="tile"><div class="k">${k}</div><div class="v">${v}</div><div class="s">${s}</div></div>`;
  $('#extras-tiles').innerHTML = (x.vo2max ? tile('VO2 max', x.vo2max.toFixed(1), `as of ${esc(fmtDate(x.vo2maxDate))}`) : '')
    + (x.fitnessAge ? tile('Fitness age', Math.round(x.fitnessAge), x.chronologicalAge ? `you are ${x.chronologicalAge}` : '') : '')
    + (x.hrv ? tile('HRV last night', x.hrv.lastNight ? `${x.hrv.lastNight}<small>ms</small>` : '–', [x.hrv.weeklyAvg ? `weekly ${x.hrv.weeklyAvg} ms` : '', x.hrv.status ? esc(humanize(x.hrv.status.toLowerCase())) : ''].filter(Boolean).join(' · ')) : '')
    + (x.badges?.length ? tile('Badges', x.badges.length, plural(x.badges.reduce((a, b) => a + b.points, 0), 'point')) : '');
  const notRead = 'Could not be read from Garmin Connect.'; // the list is missing then
  const tb = $('#records-table tbody'); tb.replaceChildren();
  for (const r of x.records || []) {
    const label = r.activityId ? `<a href="${routePath('health', 'connect:' + r.activityId)}">${esc(r.label)}</a>` : esc(r.label);
    tb.appendChild(el(`<tr${r.activityId ? ' class="act"' : ''}><td>${label}</td><td class="num"><b>${esc(r.display.replace(/^\d{4,}/, (n) => Number(n).toLocaleString()))}</b></td><td class="line">${esc(fmtDate(r.date))}</td></tr>`));
  }
  if (!x.records?.length) tb.innerHTML = `<tr><td colspan="3" class="muted">${x.records ? 'No personal records yet.' : notRead}</td></tr>`;
  const wl = $('#weight-list'); wl.innerHTML = x.weight?.length ? '' : `<li class="muted">${x.weight ? 'No weigh-ins in the last year. Log your weight above.' : notRead}</li>`;
  for (const w of (x.weight || []).slice(-8).reverse()) {
    const li = el(`<li><span><span class="what">${w.kg.toFixed(1)} kg</span>${w.bmi ? ` <span class="meta">BMI ${w.bmi.toFixed(1)}</span>` : ''}</span><span class="side-btns"><span class="meta">${esc(fmtDate(w.date))}</span><button class="btn small danger" type="button" aria-label="Delete the weigh-in of ${esc(fmtDate(w.date))}">Delete</button></span></li>`);
    li.querySelector('button').onclick = () => deleteWeighIn(w);
    wl.appendChild(li);
  }
  const bl = $('#badges-list'); bl.innerHTML = x.badges?.length ? '' : `<li class="muted">${x.badges ? 'No badges yet.' : notRead}</li>`;
  for (const b of (x.badges || []).slice(0, 8)) bl.appendChild(el(`<li><span class="what">${esc(b.name)}${b.count > 1 ? `<span class="tag">×${b.count}</span>` : ''}</span><span class="meta">${esc(fmtDate(b.date))} · ${plural(b.points, 'point')}</span></li>`));
  for (const e of x.errors || []) toast(e, 'warn');
}
// The list has no ids and a day can have several weigh-ins, so the day is asked first.
async function deleteWeighIn({ date, kg }) {
  try {
    const { entries } = await api('GET', '/api/health/weight?date=' + date);
    const text = (e) => esc([`${e.kg.toFixed(1)} kg`, e.time, humanize((e.source || '').toLowerCase())].filter(Boolean).join(' · '));
    if (entries.length) {
      const body = `<label class="form">Weigh-in<select id="weigh-in" autofocus>${entries.map((e) => `<option value="${e.id}"${e.kg === kg ? ' selected' : ''}>${text(e)}</option>`).join('')}</select></label>`;
      if (!await confirmDialog({ title: `Delete the weigh-in of ${fmtDate(date)}?`, body, ok: 'Delete' })) return;
      await api('DELETE', `/api/health/weight?date=${date}&id=${$('#weigh-in').value}`);
    }
    toast(entries.length ? 'Weigh-in deleted' : `Garmin Connect has no weigh-in of ${fmtDate(date)} any more.`, entries.length ? '' : 'warn');
  } catch (e) { toast(accountError(e), 'bad'); return; }
  state.health.extras = null; loadExtras();
}
// The day is below the charts, which may fill the window.
async function openDay(date) { await showDay(date); $('#day-detail').scrollIntoView({ block: 'nearest' }); }
export async function showDay(date) {
  state.health.selDay = date; $('#health-day').value = date;
  if (state.health.daily) renderDaily(); // else it is being read again
  const box = $('#day-detail'); box.hidden = false; box.innerHTML = `<p class="muted">Loading ${esc(fmtDate(date))}…</p>`;
  try {
    const d = await api('GET', '/api/health/day?date=' + date);
    if (state.health.selDay !== date) return; // another day was chosen meanwhile
    const samples = d.samples || {};
    const sl = d.sleep ? nightChart(d.sleep, samples.sleep || []) : '';
    const h = d.hydration || {}, water = h.ml === undefined ? '' : `<p class="hint">Water: ${h.ml.toLocaleString()}${h.goalMl ? ` of ${h.goalMl.toLocaleString()}` : ''} ml</p>`;
    box.innerHTML = `<h2>${esc(fmtDate(date))}</h2>${water}<div class="charts">
      <div class="chart"><h3>Heart rate</h3>${seriesChart(samples.heartRate, {})}</div>
      <div class="chart"><h3>Stress</h3>${seriesChart(samples.stress, { max: 100, zero: true, area: true, teal: true })}</div>
      <div class="chart"><h3>Body battery</h3>${seriesChart(samples.bodyBattery, { max: 100, zero: true, teal: true })}</div>${sl}</div>${d.errors && d.errors.length ? `<p class="hint">${esc(d.errors.join(' · '))}</p>` : ''}`;
  } catch (e) { if (state.health.selDay === date) box.innerHTML = `<p class="muted">${esc(accountError(e))}</p>`; }
}

// The stages of a night, each drawn from its time on, and how long they lasted.
function nightChart(night, levels) {
  const start = levels[0]?.[0], end = night.endMs, x = (t) => (t - start) / (end - start) * 800;
  const bars = end ? levels.map(([from, level], i) => {
    const stage = Math.min(3, Math.round(level)), y = [10, 6, 2, 0][stage];
    return `<rect class="${['sleep-deep', 'sleep-light', 'sleep-rem', 'sleep-awake'][stage]}" x="${x(from).toFixed(1)}" y="${y}" width="${(x(levels[i + 1]?.[0] ?? end) - x(from)).toFixed(1)}" height="${40 - y}"/>`;
  }).join('') : '';
  const stages = [['deep', night.deepSec], ['light', night.lightSec], ['rem', night.remSec], ['awake', night.awakeSec]].filter(([, sec]) => sec !== undefined).map(([name, sec]) => `<span><i class="sleep-${name}"></i>${name === 'rem' ? 'REM' : name} ${fmtHM(sec)}</span>`);
  return `<div class="chart"><h3>Sleep · ${fmtHM(night.totalSec)}${lacks(night, 'score') ? '' : ` · score ${night.score}`}${night.quality ? ` · ${esc(humanize(night.quality.toLowerCase()))}` : ''}</h3>
    ${bars ? `<svg viewBox="0 0 800 40" preserveAspectRatio="none">${bars}</svg>` : '<p class="muted">No data.</p>'}<div class="hint stages">${stages.join('')}</div></div>`;
}

export function start() {
  $('#water-form').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    await busy($('#water-add'), async () => {
      try {
        const r = await api('POST', '/api/health/hydration', { ml: Number($('#water-ml').value) });
        $('#water-status').textContent = `${(r.ml || 0).toLocaleString()}${r.goalMl ? ` of ${r.goalMl.toLocaleString()}` : ''} ml today`;
        $('#water-ml').value = '';
        if (state.health.selDay === r.date) showDay(r.date);
      } catch (e) { toast(accountError(e), 'bad'); }
    });
  });
  $('#weight-form').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const kg = Number($('#weight-kg').value);
    const ok = await confirmDialog({ title: `Log ${kg.toFixed(1)} kg in Garmin Connect?`, body: '<p>Adds a manual weigh-in with the current date and time.</p>', ok: 'Log weight' });
    if (!ok) return;
    try {
      await api('POST', '/api/health/weight', { kg });
      toast(`Logged ${kg.toFixed(1)} kg`);
      $('#weight-kg').value = ''; state.health.extras = null; loadExtras();
    } catch (e) { toast(accountError(e), 'bad'); }
  });
  // While a year is typed, the field has dates of the first centuries; its min refuses them.
  $('#health-day').addEventListener('change', () => { const day = $('#health-day'); if (day.value && day.validity.valid) openDay(day.value); });
  $('#health-days').value = prefs.get('healthDays', '14');
  $('#health-days').addEventListener('change', () => { prefs.set('healthDays', $('#health-days').value); state.health.daily = null; loadHealth(); });
}
