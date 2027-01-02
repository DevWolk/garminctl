import {test} from 'node:test';
import assert from 'node:assert/strict';
import {start} from '../../internal/ship/web/ui/goals.js';
import {healthChanged} from '../../internal/ship/web/ui/health.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {resetWatchData} from '../../internal/ship/web/ui/connection.js';
import {openAnswers, openPage, settled} from './page.mjs';

const plain = html => html.replace(/<[^>]+>/g, '|').replace(/[|\s]*\|[|\s]*/g, '|');
const opened = []; // the sections of the tests before; they share the modules with this one
async function open(page, id) {
  for (const section of opened.splice(0)) section.open = false;
  start();
  const section = page.element(id);
  opened.push(section);
  section.open = true;
  section.dispatch('toggle');
  await settled();
  return {shown: () => plain(page.element(id + '-list').innerHTML), pick: async (group, value) => { document.querySelectorAll(`[data-${group}]`).find(chip => chip.dataset[group] === value).dispatch('click'); await settled(); }};
}

test('a goal says how much of its measure is done, and a shape the page does not know keeps its name', async () => {
  const days = {startDate: '2026-12-01', endDate: '2026-12-31'};
  const goals = [
    {name: 'Ride', distanceInMeters: 160934, progress: {percent: 17, distanceInMeters: 28089}, ...days}, {name: '<Hours>', durationInSeconds: 36000, progress: {percent: 0}},
    {name: 'Burn', caloriesInKiloCalories: 5000, progress: {caloriesInKiloCalories: 1200}}, {name: 'Twelve', numberOfActivities: 12, progress: {numberOfActivities: 5, percent: 41}}, {goalType: 'STEPS', startDate: '2026-12-01'}, {},
  ];
  const page = openPage((method, url) => ({goals: url.endsWith('active') ? goals : []})), section = await open(page, '#goals');
  assert.equal(section.shown(), '|Ride|28.1 of 160.9 km · Dec 1, 2026 to Dec 31, 2026|17%|&lt;Hours&gt;|10h 00m|0%|Burn|1,200 of 5,000 kcal|Twelve|5 of 12 activities|41%|Steps|Dec 1, 2026|Goal|');
  const chosen = () => document.querySelectorAll('[data-goals]').map(chip => [chip.dataset.goals, chip.classes.has('active'), chip.attributes.at(-1)]);
  assert.deepEqual(chosen(), [['active', true, 'aria-pressed=true'], ['future', false, 'aria-pressed=false'], ['past', false, 'aria-pressed=false']]);
  await section.pick('goals', 'past');
  assert.deepEqual([section.shown(), page.asked()], ['|No goals here.|', ['GET /api/health/goals?status=active', 'GET /api/health/goals?status=past']]);
  assert.deepEqual(chosen(), [['active', false, 'aria-pressed=false'], ['future', false, 'aria-pressed=false'], ['past', true, 'aria-pressed=true']]);
});

test('the goals of the last chosen status are shown, whatever order the answers come in', async () => {
  const page = openAnswers(), section = await open(page, '#goals'), goals = '/api/health/goals?status=';
  await section.pick('goals', 'future');
  await section.pick('goals', 'past');
  await page.answer(goals + 'past', {goals: [{name: 'Old'}]});
  await page.answer(goals + 'active', {goals: [{name: 'New'}]});
  await page.fail(goals + 'future', 'HTTP 502', 502);
  assert.equal(section.shown(), '|Old|');
});

test('challenges are read once and shown by status, with what could not be read', async () => {
  const page = openPage(() => ({errors: ['badge completed: HTTP 502'], challenges: [
    {status: 'in progress', name: '<Streak>', start: '2026-12-01', end: '2026-12-31', progress: 21000, target: 50000, unit: 'm', points: 2},
    {status: 'available', name: 'Steps', target: 10000, unit: 'steps', points: 1, premium: true}, {status: 'completed', name: 'Climb', earned: '2026-11-02', points: 4}, {status: 'past', name: 'Duel', rank: 1, players: 2},
  ]}));
  const section = await open(page, '#challenges'), rest = 'Not read: badge completed: HTTP 502|', head = '|Challenge|Dates|Progress|Points|';
  assert.equal(section.shown(), `${head}&lt;Streak&gt;|Dec 1, 2026 to Dec 31, 2026|21 of 50 km|2|${rest}`);
  const rows = {available: 'Steps|Connect+|10,000 steps|1|', completed: 'Climb|earned Nov 2, 2026|4|', past: 'Duel|rank 1 of 2|'};
  for (const [status, row] of Object.entries(rows)) { await section.pick('challenges', status); assert.equal(section.shown(), head + row + rest); }
  assert.equal(page.requests.length, 1);
});

test('a status chosen before the challenges are there is the one shown', async () => {
  const page = openAnswers(), section = await open(page, '#challenges');
  await section.pick('challenges', 'completed');
  assert.equal(section.shown(), '|Loading from Garmin Connect…|');
  await page.answer('/api/health/challenges', {challenges: [{status: 'in progress', name: 'Streak'}, {status: 'completed', name: 'Climb'}]});
  assert.match(section.shown(), /\|Climb\|/);
  assert.doesNotMatch(section.shown(), /Streak/);
});

test('what comes from the account stays when the watch leaves', async () => {
  const page = openPage(() => ({goals: [{name: 'Ride'}]})), section = await open(page, '#goals');
  state.connected = true;
  resetWatchData();
  assert.deepEqual([page.element('#goals').open, section.shown()], [true, '|Ride|']);
});

test('a sync or another account lets an open section be read again, a closed one when it is opened', async () => {
  const page = openPage(() => ({goals: [], challenges: []})), goals = '#goals', asked = () => page.asked().filter(text => /goals|challenges/.test(text));
  await open(page, goals);
  page.element('#challenges').dispatch('toggle'); // stays closed
  healthChanged();
  await settled();
  assert.deepEqual(asked(), ['GET /api/health/goals?status=active', 'GET /api/health/goals?status=active']);
});
