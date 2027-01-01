import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadActivities, renderActivities, showActivity} from '../../internal/ship/web/ui/activities.js';
import {fmtHM, humanizeEnum, pace, plural} from '../../internal/ship/web/ui/format.js';
import {healthChanged, loadHealth, renderDaily, renderExtras, showDay, start} from '../../internal/ship/web/ui/health.js';
import {loadRecentActs, loadToday} from '../../internal/ship/web/ui/overview.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {Element, openAnswers, openPage, recorded, settled} from './page.mjs';

const day = date => '/api/health/day?date=' + date;
const range = days => '/api/health/daily?days=' + days;
const file = name => '/api/health/activities/' + name;

const activity = sport => ({sport, start: '2026-12-01T10:00:00Z', points: [], laps: []});

test('a name from a list becomes words, one written for people stays, and one of a thing is not many', () => {
  assert.deepEqual(['keyAndMessages', 'auto_lap', 'English (US)', 'Ant+', 'Monday to Friday', 5].map(humanizeEnum), ['Key and messages', 'Auto lap', 'English (US)', 'Ant+', 'Monday to Friday', '5']);
  assert.deepEqual([plural(0, 'place'), plural(1, 'place'), plural(1200, 'activity', 'activities')], ['0 places', '1 place', '1,200 activities']);
});

test('the seconds of a pace and the minutes of a night never read 60', () => {
  assert.equal(pace(1000 / 299.7), '5:00 /km');
  assert.equal(pace(1000 / 299.4), '4:59 /km');
  assert.equal(pace(0), '');
  assert.equal(fmtHM(28790), '8h 00m');
  assert.equal(fmtHM(28760), '7h 59m');
  assert.equal(fmtHM(3595), '1h 00m');
  assert.equal(fmtHM(540), '9m');
});

test('the activity chosen last is shown, whatever order the answers come in', async () => {
  const page = openAnswers();
  showActivity('first.fit');
  showActivity('second.fit');
  await page.answer(file('second.fit'), activity('swimming'));
  const shown = page.element('#act-detail').innerHTML;
  assert.match(shown, /Swimming/);
  await page.answer(file('first.fit'), activity('running'));
  assert.equal(page.element('#act-detail').innerHTML, shown);

  showActivity('third.fit');
  showActivity('fourth.fit');
  await page.answer(file('fourth.fit'), activity('rowing'));
  await page.fail(file('third.fit'), 'cannot be read');
  assert.match(page.element('#act-detail').innerHTML, /Rowing/);
});

test('the day chosen last is shown, whatever order the answers come in', async () => {
  const page = openAnswers();
  showDay('2026-12-01');
  showDay('2026-12-02');
  await page.answer(day('2026-12-02'), {});
  await page.answer(day('2026-12-01'), {});
  assert.match(page.element('#day-detail').innerHTML, /<h2>2026-12-02<\/h2>/);

  showDay('2026-12-03');
  showDay('2026-12-04');
  await page.answer(day('2026-12-04'), {});
  await page.fail(day('2026-12-03'), 'cannot be read');
  assert.match(page.element('#day-detail').innerHTML, /<h2>2026-12-04<\/h2>/);
});

test('the chosen day and activity show why they cannot be read', async () => {
  const page = openAnswers();
  showDay('2026-12-01');
  showActivity('first.fit');
  await page.fail(day('2026-12-01'), 'no such day');
  await page.fail(file('first.fit'), 'no such file');
  assert.match(page.element('#day-detail').innerHTML, /no such day/);
  assert.match(page.element('#act-detail').innerHTML, /no such file/);
});

test('the range chosen last is shown, whatever order the answers come in', async () => {
  const page = openAnswers();
  state.connected = true;
  const choose = days => { page.element('#health-days').value = days; state.health.daily = null; loadHealth(); };
  choose('90');
  choose('7');
  await page.answer(range(7), [{date: '2026-12-07'}]);
  await page.answer(range(90), [{date: '2026-12-09'}]);
  assert.deepEqual([state.health.loadedDays, state.health.daily], [7, [{date: '2026-12-07'}]]);

  choose('30');
  choose('14');
  await page.answer(range(14), [{date: '2026-12-14'}]);
  await page.fail(range(30), 'cannot be read');
  assert.deepEqual(state.health.daily, [{date: '2026-12-14'}]);
  assert.doesNotMatch(page.element('#health-charts').innerHTML, /cannot be read/);
});

// Every polyline or bar of a chart, and what a test must never find on the page.
const count = (html, what) => html.split(what).length - 1;
const nothingMadeUp = html => assert.doesNotMatch(html, /undefined|NaN|Infinity|null/);

test('a day shows the curves, the night and the score that the server sends', async () => {
  const page = openAnswers();
  showDay('2000-01-02');
  await page.answer(day('2000-01-02'), recorded('day'));
  const html = page.element('#day-detail').innerHTML;
  assert.equal(count(html, '<polyline'), 3);
  assert.equal(count(html, '<rect class="sleep-'), 3);
  assert.match(html, /Sleep · 7:00:00 · score 85 GOOD/);
  assert.match(html, /deep 1:00:00 · light 4:00:00 · REM 2:00:00 · awake 5:00/);
  nothingMadeUp(html);
});

test('a day without samples and a night without a score say so', async () => {
  const page = openAnswers();
  showDay('2000-01-02');
  await page.answer(day('2000-01-02'), {date: '2000-01-02', sleep: {endMs: 946789200000, totalSec: 25200, lightSec: 25000, awakeSec: 0}});
  const html = page.element('#day-detail').innerHTML;
  assert.equal(count(html, 'No data.'), 4);
  assert.match(html, /Sleep · 7:00:00 </);
  assert.match(html, />light 6:56:40 · awake 0:00</);
  nothingMadeUp(html);
});

test('the stages of a night whose end is missing are not drawn', async () => {
  const page = openAnswers();
  showDay('2000-01-02');
  await page.answer(day('2000-01-02'), {date: '2000-01-02', sleep: {totalSec: 25200}, samples: {sleep: [[946771200000, 1], [946774800000, 0]]}});
  const html = page.element('#day-detail').innerHTML;
  assert.equal(count(html, '<rect class="sleep-'), 0);
  nothingMadeUp(html);
});

test('an activity shows what its file has', async () => {
  const page = openAnswers();
  const facts = async detail => {
    showActivity('a.fit');
    await page.answer(file('a.fit'), detail);
    const html = page.element('#act-detail').innerHTML;
    nothingMadeUp(html);
    return [...html.matchAll(/<dt>(.*?)<\/dt><dd>(.*?)<\/dd>/g)].map(([, name, value]) => `${name}: ${value}`);
  };
  const run = recorded('activity');
  assert.deepEqual(await facts(run), ['Distance: 0.18 km', 'Time: 0:55 (1:00 elapsed)', 'Heart rate: 110 avg · 120 max', 'Calories: 42', 'Ascent: 12 m']);
  assert.equal(count(page.element('#act-detail').innerHTML, '<polyline'), 4);

  const bare = {...activity('training'), elapsedSec: 60, timerSec: 55, laps: [{startSec: 0}, {startSec: 30, elapsedSec: 30, distanceM: 1000, avgHr: 90}]};
  assert.deepEqual(await facts(bare), ['Time: 0:55 (1:00 elapsed)']);
  assert.deepEqual([...page.element('#act-detail').innerHTML.matchAll(/<td class="num">(.*?)<\/td>/g)].map(m => m[1]), ['', '', '', '0:30', '1.00 km', '90']);
  assert.deepEqual((await facts({...bare, avgHr: 100})).slice(1), ['Heart rate: 100 avg']);
  assert.deepEqual((await facts({...bare, maxHr: 150})).slice(1), ['Heart rate: 150 max']);
  assert.deepEqual(await facts({sport: 'training', timerSec: 55, points: [], laps: []}), ['Time: 0:55']);
  assert.match(page.element('#act-detail').innerHTML, /<h2>Training<\/h2>/);
});

test('the charts of a range keep the place of a day without a value', () => {
  const page = openAnswers();
  state.health.daily = [
    {date: '2026-12-01', steps: 100, bodyBatteryLow: 0, bodyBatteryHigh: 80, sleepSec: 3600},
    {date: '2026-12-02', steps: 200, bodyBatteryLow: 20, bodyBatteryHigh: 90, error: 'sleep: no answer'},
    {date: '2026-12-03', error: 'steps: no answer'},
    {date: '2026-12-04', steps: 0, bodyBatteryLow: 10, bodyBatteryHigh: 70},
  ];
  renderDaily();
  const charts = Object.fromEntries(page.element('#health-charts').innerHTML.split('<div class="chart">').slice(1).map(c => [c.match(/<h3>(\w+)/)[1], c]));
  assert.deepEqual(Object.keys(charts), ['Steps', 'Resting', 'Sleep', 'Stress', 'Body']);
  assert.deepEqual([count(charts.Steps, '<rect'), count(charts.Sleep, '<rect'), count(charts.Stress, '<rect')], [3, 1, 0]);
  assert.match(charts.Resting, /no data.*No data\./);
  assert.deepEqual([...charts.Body.matchAll(/points="(.*?)"/g)].map(m => m[1].split(' ').map(p => p.split(',')[0])), [['18.0', '145.3', '400.0'], ['18.0', '145.3', '400.0']]);
  nothingMadeUp(Object.values(charts).join(''));
});

test('a range that ends with a day without values does not call an earlier day today', () => {
  const page = openAnswers();
  state.health.daily = [{date: '2026-12-01', steps: 100, stepGoal: 7000}, {date: '2026-12-02'}];
  renderDaily();
  const html = page.element('#health-charts').innerHTML;
  assert.match(html, /Steps · [^:<]+: 100 of/);
  assert.match(html, /<line class="goal"/);
  assert.doesNotMatch(html, /today/);
});

test('a range without any value says whether it could be read', () => {
  const page = openAnswers();
  const shown = rows => { state.health.daily = rows; renderDaily(); return page.element('#health-charts').innerHTML; };
  assert.match(shown([{date: '2026-12-01'}, {date: '2026-12-02'}]), /No health data available for these days\./);
  assert.match(shown([{date: '2026-12-01', error: 'HTTP 503'}, {date: '2026-12-02', error: 'HTTP 503'}]), /Could not be read from Garmin Connect\./);
});

test('a single measured day is a dot in the chart', () => {
  const page = openAnswers();
  state.health.daily = [{date: '2026-12-01'}, {date: '2026-12-02', restingHr: 50}, {date: '2026-12-03'}];
  renderDaily();
  assert.match(page.element('#health-charts').innerHTML, /points="209\.0,102\.0 209\.0,102\.0"/);
});

test('the range is read again on another day', async () => {
  const page = openAnswers();
  page.element('#health-days').value = '7';
  const asked = () => state.health.asked?.days;
  loadHealth();
  await page.answer(range(7), [{date: '2026-12-01', steps: 100}]);
  loadHealth();
  assert.equal(asked(), undefined);
  state.health.readOn = 'yesterday';
  state.health.extras = {};
  loadHealth();
  assert.deepEqual([asked(), state.health.extras], [7, null]);
});

test('a range names every request that failed once', async () => {
  const page = openAnswers();
  page.element('#health-days').value = '30';
  loadHealth();
  await page.answer(range(30), [{date: '2026-11-01', error: 'sleep: HTTP 503'}, {date: '2026-12-01', steps: 100, error: 'sleep: HTTP 503; stress: HTTP 500'}, {date: '2026-12-02', steps: 100}]);
  assert.equal(page.element('#health-status').textContent, 'Calories are unavailable for ranges over 14 days. Some values are missing: sleep: HTTP 503; stress: HTTP 500');
});

test('the start page says that the day before could not be read', async () => {
  const page = openAnswers();
  const today = {date: '2026-12-02', steps: 100, restingHr: 51, sleepSec: 25200};
  for (const [before, shown] of [[{error: 'HTTP 503'}, ['the day before could not be read', 'the day before could not be read']], [{restingHr: 50, sleepSec: 3600}, ['yesterday 50', 'night before 1h 00m']], [{}, ['', '']]]) {
    loadToday();
    await page.answer(range(2), [{date: '2026-12-01', ...before}, today]);
    assert.deepEqual([...page.element('#today').innerHTML.matchAll(/<div class="s">(.*?)<\/div>/g)].map(m => m[1]).slice(1, 3), shown);
  }
});

test('what could not be read from Garmin Connect is not called empty', () => {
  const page = openAnswers();
  const lists = () => ['#records-table tbody', '#weight-list', '#badges-list'].map(id => page.element(id).innerHTML);
  state.health.extras = {fitnessAge: 35, errors: ['records: HTTP 503', 'badges: HTTP 503', 'weight: HTTP 503']};
  renderExtras();
  for (const html of lists()) assert.match(html, /Could not be read from Garmin Connect\./);
  nothingMadeUp(page.element('#extras-tiles').innerHTML);
  state.health.extras = {fitnessAge: 35, chronologicalAge: 40, records: [], badges: [], weight: []};
  renderExtras();
  assert.deepEqual(lists().map(html => html.match(/>(No [^.]*\.)/)[1]), ['No personal records yet.', 'No weigh-ins in the last year.', 'No badges yet.']);
  assert.match(page.element('#extras-tiles').innerHTML, /you are 40/);
});

test('nothing of the account before stays when its health cannot be read again', async () => {
  const page = openAnswers(), lists = () => ['#extras-tiles', '#records-table tbody', '#weight-list', '#badges-list'].map(id => page.element(id).innerHTML.replace(/<.*?>/g, ''));
  const unread = 'Could not be read from Garmin Connect.', old = {fitnessAge: 35, records: [{label: 'Longest run', display: '22 km', date: '2026-12-01'}], weight: [{date: '2026-12-01', kg: 78}], badges: []};
  const show = () => { state.health.extras = old; renderExtras(); healthChanged(); loadHealth(); };
  show();
  await page.fail(range(14), 'not signed in to Garmin Connect', 401);
  assert.deepEqual(lists(), ['', unread, unread, unread]);
  show();
  await page.answer(range(14), [{date: '2026-12-31', steps: 1}]);
  assert.match(lists()[1], /22 km/); // until the new ones are there
  await page.fail('/api/health/extras', 'HTTP 502', 502);
  assert.deepEqual(lists(), ['', unread, unread, unread]);
});

test('a file that cannot be read has no date and no time, and comes last', async () => {
  const page = openAnswers();
  state.connected = true;
  const activities = [{file: 'broken.fit', sport: 'unreadable'}, {file: 'a.fit', sport: 'running', start: '2026-12-01T10:00:00Z', timerSec: 55}];
  state.health.acts = {activities: [...activities]};
  renderActivities();
  const table = page.element('#acts-table tbody').innerHTML;
  assert.ok(table.indexOf('Running') < table.indexOf('Unreadable'));
  loadRecentActs();
  await page.answer('/api/health/activities', {activities, pending: 0});
  for (const html of [table, page.element('#recent-acts').innerHTML]) {
    assert.doesNotMatch(html, /Invalid Date|>0:00</);
    assert.match(html, /0:55/);
    nothingMadeUp(html);
  }
});

test('the list of the watch keeps its rows when one is opened, and a shown part takes the keyboard', async () => {
  const activities = Array.from({length: 41}, (_, i) => ({file: `${i}.fit`, sport: i ? 'running' : 'yoga', start: new Date(1e12 - i * 1e6).toISOString()}));
  const page = openPage((method, url) => (url.endsWith('/activities') ? {total: 41, pending: 0, activities} : {sport: 'running', points: []})), table = page.element('#acts-table tbody');
  state.connected = true;
  await loadActivities();
  const [first, second] = table.children, marked = () => table.children.flatMap((row, i) => (row.classes.has('sel') ? [i] : []));
  await showActivity('0.fit');
  assert.deepEqual(marked(), [0]);
  await showActivity('1.fit');
  assert.deepEqual([marked(), table.children[0] === first, table.children[1] === second], [[1], true, true]);
  table.children[40].querySelector('button').onclick();
  assert.deepEqual([table.children.length, Element.focused], [41, table.children[40].querySelector('a')]);
  const chips = () => page.element('#acts-sports').children.map(chip => chip.html.match(/aria-pressed="(\w+)">(\w+)/).slice(1));
  assert.deepEqual(chips(), [['true', 'All'], ['false', 'Running'], ['false', 'Yoga']]);
  page.element('#acts-sports').children[2].onclick();
  assert.deepEqual([chips(), table.children.length], [[['false', 'All'], ['false', 'Running'], ['true', 'Yoga']], 1]);
});

test('water is added to today, and the day that is open shows it', async () => {
  let day = {ml: 1000, goalMl: 2000, date: '2026-12-31'};
  const page = openPage((method, url, body) => { if (method !== 'POST') return {hydration: day, samples: {}}; if (!body.ml) throw Object.assign(new Error('ml must not be 0'), {status: 400}); return day; });
  start();
  const field = page.element('#water-ml'), status = page.element('#water-status');
  const add = async ml => { field.value = ml; await page.element('#water-form').dispatch('submit', {preventDefault() {}}); await settled(); return [status.textContent, field.value]; };
  assert.deepEqual(await add('250'), ['1,000 of 2,000 ml today', '']);
  assert.deepEqual(page.requests, [{method: 'POST', url: '/api/health/hydration', body: {ml: 250}}]);
  assert.deepEqual([await add('0'), page.toasts()], [['1,000 of 2,000 ml today', '0'], [['ml must not be 0', 'bad']]]);
  state.health.selDay = '2026-12-31';
  day = {ml: 750, date: '2026-12-31'};
  assert.deepEqual(await add('-250'), ['750 ml today', '']);
  assert.match(page.element('#day-detail').innerHTML, /Water: 750 ml/);
});

test('a second click on Add water waits for the first', async () => {
  const page = openAnswers(), button = page.element('#water-add');
  start();
  page.element('#water-ml').value = '250';
  page.element('#water-form').dispatch('submit', {preventDefault() {}});
  assert.equal(button.disabled, true);
  await page.answer('/api/health/hydration', {ml: 250});
  assert.equal(button.disabled, false);
});

test('a weigh-in is deleted by its id, chosen from those of its day', async () => {
  let entries = [{id: 5, kg: 78.4, time: '07:10', source: 'MANUAL'}, {id: 6, kg: 78.9}];
  const page = openPage((method, url) => (url.startsWith('/api/health/weight?date') ? (method === 'GET' ? {entries} : {deleted: {}}) : {weight: [{date: '2026-12-31', kg: 78.4}]}));
  state.health.extras = {weight: [{date: '2026-12-31', kg: 78.4}]};
  renderExtras();
  const remove = async decision => { page.dialog.decide = () => decision; await page.element('#weight-list').children[0].querySelector('button').onclick(); await settled(); return page.requests.filter(r => r.method === 'DELETE').map(r => r.url); };
  assert.deepEqual(await remove('cancel'), []);
  assert.equal(page.element('#dlg-body').innerHTML, '<label class="form">Weigh-in<select id="weigh-in" autofocus><option value="5" selected>78.4 kg · 07:10 · Manual</option><option value="6">78.9 kg</option></select></label>');
  page.element('#weigh-in').value = '6';
  assert.deepEqual(await remove('ok'), ['/api/health/weight?date=2026-12-31&id=6']);
  assert.deepEqual([page.toasts(), page.asked().at(-1)], [[['Weigh-in deleted', '']], 'GET /api/health/extras']);
  entries = [];
  assert.equal((await remove('ok')).length, 1);
  assert.deepEqual(page.toasts().at(-1), ['Garmin Connect has no weigh-in of 2026-12-31 any more.', 'warn']);
});
