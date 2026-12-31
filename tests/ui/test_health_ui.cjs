'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

// The page's own time formats and details of a day and an activity. The answers
// to its requests are given by address, in any order.
function healthPage() {
  const elements = new Map();
  const element = id => {
    if (!elements.has(id)) elements.set(id, {innerHTML: '', hidden: true});
    return elements.get(id);
  };
  const answers = new Map();
  const context = {
    $: element, esc: String, humanize: String, setRoute() {}, renderDaily() {}, renderActivities() {}, loadExtras() {}, loadActivities() {}, drawMap() {},
    seriesChart: () => '', seriesChartT: () => '',
    api: (method, url) => new Promise((resolve, reject) => answers.set(url.split(/[/=]/).pop(), {resolve, reject})),
    state: {health: {selDay: null, selAct: null}},
  };
  vm.runInNewContext([
    between('function fmtDur(sec)', "$('#health-days').value = "),
    between('function pace(spd)', 'state.health.actsShown'),
    between('async function showActivity(file)', 'function seriesChartT('),
    between('const healthDays = ', 'function renderDaily()'),
    'Object.assign(this, {fmtDur, fmtHM, pace, showDay, showActivity, loadHealth});',
  ].join('\n'), context);
  const settle = async (key, how, value) => { answers.get(key)[how](value); await new Promise(setImmediate); };
  return {...context, element, answer: (key, value) => settle(key, 'resolve', value), fail: (key, text) => settle(key, 'reject', new Error(text))};
}

const activity = sport => ({sport, start: '2026-12-01T10:00:00Z', points: [], laps: []});

test('the seconds of a pace and the minutes of a night never read 60', () => {
  const {fmtHM, pace} = healthPage();
  assert.equal(pace(1000 / 299.7), '5:00 /km');
  assert.equal(pace(1000 / 299.4), '4:59 /km');
  assert.equal(pace(0), '');
  assert.equal(fmtHM(28790), '8h 00m');
  assert.equal(fmtHM(28760), '7h 59m');
  assert.equal(fmtHM(3595), '1h 00m');
  assert.equal(fmtHM(540), '9m');
});

test('the activity chosen last is shown, whatever order the answers come in', async () => {
  const page = healthPage();
  page.showActivity('first.fit');
  page.showActivity('second.fit');
  await page.answer('second.fit', activity('swimming'));
  const shown = page.element('#act-detail').innerHTML;
  assert.match(shown, /swimming/);
  await page.answer('first.fit', activity('running'));
  assert.equal(page.element('#act-detail').innerHTML, shown);

  page.showActivity('third.fit');
  page.showActivity('fourth.fit');
  await page.answer('fourth.fit', activity('rowing'));
  await page.fail('third.fit', 'cannot be read');
  assert.match(page.element('#act-detail').innerHTML, /rowing/);
});

test('the day chosen last is shown, whatever order the answers come in', async () => {
  const page = healthPage();
  page.showDay('2026-12-01');
  page.showDay('2026-12-02');
  await page.answer('2026-12-02', {});
  await page.answer('2026-12-01', {});
  assert.match(page.element('#day-detail').innerHTML, /<h2>2026-12-02<\/h2>/);

  page.showDay('2026-12-03');
  page.showDay('2026-12-04');
  await page.answer('2026-12-04', {});
  await page.fail('2026-12-03', 'cannot be read');
  assert.match(page.element('#day-detail').innerHTML, /<h2>2026-12-04<\/h2>/);
});

test('the chosen day and activity show why they cannot be read', async () => {
  const page = healthPage();
  page.showDay('2026-12-01');
  page.showActivity('first.fit');
  await page.fail('2026-12-01', 'no such day');
  await page.fail('first.fit', 'no such file');
  assert.match(page.element('#day-detail').innerHTML, /no such day/);
  assert.match(page.element('#act-detail').innerHTML, /no such file/);
});

test('the range chosen last is shown, whatever order the answers come in', async () => {
  const page = healthPage();
  page.state.connected = true;
  const choose = days => { page.element('#health-days').value = days; page.state.health.daily = null; page.loadHealth(); };
  choose('90');
  choose('7');
  await page.answer('7', 'one week');
  await page.answer('90', 'ninety days');
  assert.deepEqual([page.state.health.loadedDays, page.state.health.daily], [7, 'one week']);

  choose('30');
  choose('14');
  await page.answer('14', 'two weeks');
  await page.fail('30', 'cannot be read');
  assert.equal(page.state.health.daily, 'two weeks');
  assert.doesNotMatch(page.element('#health-charts').innerHTML, /cannot be read/);
});
