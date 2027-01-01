import { $, state } from './page.js';
import { esc, fmtHM } from './format.js';
import { readWhenOpened } from './sections.js';

// What is done of a target, or the target alone: "28.1 of 160.9 km".
function amount(done, target, unit) {
  const show = (n) => (unit === 's' ? fmtHM(n) : unit === 'm' ? (n / 1000).toLocaleString([], { maximumFractionDigits: 1 }) : n.toLocaleString());
  const name = { m: 'km', s: '' }[unit] ?? unit;
  return [done ? `${show(done)} of ${show(target)}` : show(target), name].filter(Boolean).join(' ');
}
const dates = (x) => [x.start || x.startDate, x.end || x.endDate].filter(Boolean).join(' to ');
// A goal is passed on as Garmin Connect has it. One of these fields has its target, and the same one in progress what is done.
const targets = [['distanceInMeters', 'm'], ['durationInSeconds', 's'], ['caloriesInKiloCalories', 'kcal'], ['numberOfActivities', 'activities']];
function showGoals({ goals }, list) {
  list.innerHTML = `<ul class="pending">${goals.map((g) => {
    const [key, unit] = targets.find(([k]) => g[k]) || [], done = g.progress || {};
    const target = key ? amount(done[key], g[key], unit) : '';
    return `<li><div><div class="what">${esc(g.name || g.goalType || 'Goal')}</div><div class="meta">${esc([target, dates(g)].filter(Boolean).join(' · '))}</div></div><span class="num">${done.percent === undefined ? '' : `${done.percent}%`}</span></li>`;
  }).join('') || '<li class="muted">No goals here.</li>'}</ul>`;
}
let challenges = null;
function showChallenges(answer, list) {
  challenges = { ...answer, list };
  renderChallenges();
}
function renderChallenges() {
  const rows = challenges.challenges.filter((c) => c.status === picked('challenges'));
  const progress = (c) => (c.rank ? `rank ${c.rank} of ${c.players}` : c.target ? amount(c.progress, c.target, c.unit) : '');
  challenges.list.innerHTML = `<div class="table-wrap tall" tabindex="0" role="region" aria-label="Challenges"><table class="files"><thead><tr><th>Challenge</th><th>Dates</th><th class="num">Progress</th><th class="num">Points</th></tr></thead><tbody>${rows.map((c) => `<tr><td>${esc(c.name)}${c.premium ? '<span class="tag">Connect+</span>' : ''}${c.joined && c.status === 'available' ? '<span class="tag ok">Joined</span>' : ''}</td><td>${esc(c.earned ? `earned ${c.earned}` : dates(c))}</td><td class="num">${esc(progress(c))}</td><td class="num">${c.points || ''}</td></tr>`).join('') || '<tr><td colspan="4" class="muted">No challenges here.</td></tr>'}</tbody></table></div>${challenges.errors ? `<p class="hint">Not read: ${esc(challenges.errors.join('; '))}</p>` : ''}`;
}

const picked = (group) => state.health[group];
function chips(group, first, changed) {
  const all = document.querySelectorAll(`[data-${group}]`);
  const pick = (value) => { state.health[group] = value; all.forEach((b) => b.classList.toggle('active', b.dataset[group] === value)); };
  pick(first);
  all.forEach((b) => b.addEventListener('click', () => { pick(b.dataset[group]); changed(); }));
}
export function start() {
  const again = readWhenOpened('#goals', 'Loading from Garmin Connect…', () => '/api/health/goals?status=' + picked('goals'), showGoals, { account: true });
  chips('goals', 'active', again);
  readWhenOpened('#challenges', 'Loading from Garmin Connect…', () => '/api/health/challenges', showChallenges, { account: true });
  chips('challenges', 'in progress', () => { if (challenges) renderChallenges(); });
}
