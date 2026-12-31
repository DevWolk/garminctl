'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

// Parts of the page on elements that only remember what was put into them. answer
// settles the oldest open request of an address.
function page(parts, exported, stubs, more) {
  const elements = new Map();
  const element = id => {
    if (!elements.has(id)) elements.set(id, {value: '', innerHTML: '', textContent: '', hidden: false, addEventListener() {}, appendChild() {}});
    return elements.get(id);
  };
  const requests = [];
  const calls = [];
  const called = name => () => { calls.push(name); };
  const context = {
    $: element, esc: String, setTimeout, clearTimeout, document: {querySelectorAll: () => []}, window: {},
    api: (method, url, body) => new Promise((resolve, reject) => requests.push({method, url, body, resolve, reject})),
    prefs: {get: (key, fallback) => fallback, set() {}}, toast: text => calls.push(text), updateActionBar() {},
    state: {connected: false, rows: [], updates: {}, store: {loaded: false}, health: {daily: null, acts: null, loadedDays: 0, askedDays: 0}},
    ...Object.fromEntries(stubs.map(name => [name, called(name)])),
    ...more,
  };
  vm.runInNewContext([...parts.map(([from, to]) => between(from, to)), `Object.assign(this, {${exported}});`].join('\n'), context);
  const answer = async (url, value) => {
    const index = requests.findIndex(request => request.url === url);
    assert.notEqual(index, -1, `${url} is not among ${requests.map(request => request.url)}`);
    requests.splice(index, 1)[0].resolve(value);
    await new Promise(setImmediate);
  };
  return {...context, element, calls, answer, open: () => requests.map(request => `${request.method} ${request.url}`), requests};
}

test('without the watch the tabs that do not need it fill themselves, the others wait', () => {
  const loaders = ['loadSettings', 'loadApps', 'loadInstalled', 'loadFiles', 'loadUpdates', 'loadCloud', 'loadStore', 'loadHealth', 'loadWorkouts', 'loadMusic'];
  const tabs = page([['const tabsWithoutWatch = ', '// ---------- routes ----------']], 'showTab', loaders);
  tabs.element('#apps-list').querySelector = () => null;
  const shown = tab => { tabs.calls.length = 0; tabs.showTab(tab, true); return [...tabs.calls]; };
  const names = ['settings', 'apps', 'installed', 'files', 'updates', 'cloud', 'store', 'health', 'training', 'music'];
  assert.deepEqual(names.map(shown), [[], [], [], [], [], ['loadCloud'], ['loadStore'], ['loadHealth'], ['loadWorkouts'], []]);

  tabs.state.connected = true;
  assert.deepEqual(names.map(shown), loaders.map(name => [name]));
});

test('health comes without the watch, its activities with it, and nothing is asked twice', async () => {
  const health = page([['const healthDays = ', 'function renderDaily()']], 'loadHealth', ['renderDaily', 'loadExtras', 'loadActivities']);
  const daily = '/api/health/daily?days=14';
  health.loadHealth();
  assert.deepEqual(health.open(), ['GET ' + daily]);
  assert.match(health.element('#acts-table tbody').innerHTML, /Connect the watch to see its activities/);

  // The watch is found while Garmin Connect still answers.
  health.state.connected = true;
  health.loadHealth();
  assert.deepEqual([health.calls, health.open()], [['loadActivities'], ['GET ' + daily]]);
  assert.match(health.element('#acts-table tbody').innerHTML, /Loading…/);
  await health.answer(daily, [{date: '2026-12-01'}]);
  assert.deepEqual(health.calls, ['loadActivities', 'loadExtras', 'renderDaily']);

  // Unplugged, the tab keeps the list it has.
  health.state.connected = false;
  health.state.health.acts = {activities: []};
  health.element('#acts-table tbody').innerHTML = 'the list';
  health.loadHealth();
  assert.deepEqual([health.element('#acts-table tbody').innerHTML, health.open()], ['the list', []]);
});

test('a range chosen while another one loads is asked for once', async () => {
  const health = page([['const healthDays = ', 'function renderDaily()']], 'loadHealth', ['renderDaily', 'loadExtras', 'loadActivities']);
  health.loadHealth();
  health.element('#health-days').value = '30';
  health.loadHealth();
  await health.answer('/api/health/daily?days=14', []);
  health.loadHealth();
  assert.deepEqual(health.open(), ['GET /api/health/daily?days=30']);
});

test('after a sync health is read again, at once when it is shown', async () => {
  const health = page([['const healthDays = ', 'function renderDaily()']], 'loadHealth, healthChanged', ['renderDaily', 'loadExtras', 'loadActivities']);
  const read = async () => { health.loadHealth(); await health.answer('/api/health/daily?days=14', []); };
  await read();
  health.state.tab = 'files';
  health.healthChanged();
  assert.deepEqual([health.open(), health.state.health.extras], [[], null]);
  await read();
  health.state.tab = 'health';
  health.healthChanged();
  assert.deepEqual(health.open(), ['GET /api/health/daily?days=14']);
});

test('health that could not be read is asked for again', async () => {
  const health = page([['const healthDays = ', 'function renderDaily()']], 'loadHealth', ['renderDaily', 'loadExtras', 'loadActivities']);
  health.loadHealth();
  health.requests.pop().reject(new Error('not signed in to Garmin Connect'));
  await new Promise(setImmediate);
  assert.match(health.element('#health-charts').innerHTML, /not signed in to Garmin Connect \(sign in on the Garmin Connect tab\)/);
  health.loadHealth();
  assert.deepEqual(health.open(), ['GET /api/health/daily?days=14']);
});

test('a workout is saved in Connect without the watch, and sent when it is there', async () => {
  let pluggedIn = false;
  const connect = async () => { workouts.calls.push('connect'); workouts.state.connected = pluggedIn; };
  const workouts = page([['async function loadWorkouts()', '// ---------- music ----------']], 'loadWorkouts, createWorkout', ['loadNewFiles'], {connect});
  workouts.element('#wk-spec').value = 'no JSON yet';
  workouts.loadWorkouts();
  assert.deepEqual(workouts.open(), ['GET /api/workouts']);
  await workouts.answer('/api/workouts', []);

  const buttons = () => [workouts.element('#wk-create').disabled, workouts.element('#wk-local').disabled];
  const save = async (connected, local, note) => {
    workouts.state.connected = connected;
    workouts.element('#wk-spec').value = '{"name":"Run"}';
    workouts.calls.length = workouts.requests.length = 0;
    workouts.createWorkout(local);
    assert.deepEqual(buttons(), [true, true]);
    await new Promise(setImmediate);
    const asked = {...workouts.requests[0].body, spec: undefined};
    await workouts.answer('/api/workouts', {note});
    assert.deepEqual(buttons(), [false, false]);
    return [asked, workouts.calls.filter(call => call !== 'loadNewFiles')];
  };
  const body = (send, local) => ({spec: undefined, send, local});
  assert.deepEqual(await save(false, false, 'Saved.'), [body(false, false), ['connect', 'Saved. Connect the watch and use “Send to watch” to put it there.']]);
  assert.deepEqual(await save(true, false, 'Saved and written.'), [body(true, false), ['Saved and written.']]);
  pluggedIn = true; // but nobody opened it
  assert.deepEqual(await save(false, false, 'Saved and written.'), [body(true, false), ['connect', 'Saved and written.']]);
  assert.deepEqual(await save(false, true, 'Written.'), [body(false, true), ['Written.']]); // the route opens the watch
});

test('the account tab claims nothing about a watch that nobody asked', async () => {
  const cloud = page([['state.cloud = {', 'async function loadCloudMessages()']], 'loadCloud', []);
  const who = async status => {
    cloud.loadCloud();
    await cloud.answer('/api/cloud/status', {loggedIn: true, email: 'a@example.com', ...status});
    return cloud.element('#cloud-who').innerHTML;
  };
  assert.equal(await who({}), 'Signed in as <b>a@example.com</b> <span class="hint"></span>');
  assert.equal(await who({deviceRegistered: false}), 'Signed in as <b>a@example.com</b> <span class="hint">· this watch is not on the account</span>');
  assert.equal(await who({deviceRegistered: true, deviceName: 'Watch', error: 'late'}), 'Signed in as <b>a@example.com</b> <span class="hint">· watch registered as “Watch” · late</span>');
});
