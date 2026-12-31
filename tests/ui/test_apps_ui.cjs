'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

function appsPage(api = async () => ({entries: [], order: []})) {
  const calls = [], toasts = [], renders = [], busy = [];
  const context = {
    $: () => ({setAttribute: (name, value) => busy.push(`${name}=${value}`), removeAttribute: name => busy.push(`no ${name}`)}),
    state: {installed: {busy: false, pending: null}}, toast: (msg, kind) => toasts.push([msg, kind]),
    api: async (method, url, body) => { calls.push([method, url, body]); return api(method, url); },
    renderInstalled: () => renders.push(1), loadNewFiles: () => {},
  };
  vm.runInNewContext([
    between('const kindLabel = ', 'async function loadInstalled('),
    between('async function queueAppChange(', "$('#inst-filter').addEventListener"),
    'Object.assign(this, {appChangeTexts, appsAfterUnplug, appButtons, queueAppChange});',
  ].join('\n'), context);
  return {...context, calls, toasts, renders, busy};
}

const activity = (id, more) => ({id, name: id, typeName: 'activity', hidden: false, ...more});
const watch = () => [activity('walk'), activity('run', {hidden: true}), {id: 'walk', name: 'walk', typeName: 'glance', hidden: false}, activity('yoga')];
const pending = {
  entries: [{id: 'run', name: 'run', typeName: 'activity', hidden: false, favourite: true}],
  order: [{typeName: 'activity', apps: [{id: 'yoga', name: 'yoga'}, {id: 'walk', name: 'walk'}, {id: 'run', name: 'run'}]}],
};
const plain = value => JSON.parse(JSON.stringify(value));

test('the list shows the order and flags the unplug applies, each kind apart', () => {
  const after = appsPage().appsAfterUnplug([...watch(), activity('new')], pending);
  assert.deepEqual(plain(after.map(a => [a.typeName, a.id, a.hidden, Boolean(a.favourite), a.waiting])), [
    ['activity', 'yoga', false, false, true], ['activity', 'walk', false, false, true], ['activity', 'run', false, true, true], ['activity', 'new', false, false, true],
    ['glance', 'walk', false, false, false],
  ]);
});

test('the buttons of an entry name it and its visible neighbour', () => {
  const page = appsPage(), all = page.appsAfterUnplug(watch(), {entries: [], order: []}), [walk, run, yoga] = all;
  const buttons = (a, visible, movable) => plain(page.appButtons(a, all, visible, movable).map(b => [b.name, b.body || null]));
  const arrange = change => ({kind: 'activity', ...change});
  assert.deepEqual(buttons(yoga, [walk, yoga], true), [
    ['top', arrange({order: ['activity:yoga']})], ['up', arrange({order: ['activity:yoga'], before: 'activity:walk'})], ['down', null],
    ['favourite', arrange({favourite: ['activity:yoga']})], ['hidden', {hidden: true}],
  ]);
  assert.deepEqual(buttons(walk, all, true).slice(0, 3), [['top', null], ['up', null], ['down', arrange({order: ['activity:run'], before: 'activity:walk'})]]);
  assert.deepEqual(buttons(yoga, [yoga], true)[0], ['top', arrange({order: ['activity:yoga']})], 'a search result can still go to the top');
  assert.deepEqual(buttons({...run, favourite: true}, all, false), [['favourite', arrange({unfavourite: ['activity:run']})], ['hidden', {hidden: false}]]);
  assert.equal(page.appButtons(run, all, all, false)[1].url, '/api/apps/activity%3Arun/hidden');
});

test('waiting changes are named one by one', () => {
  assert.deepEqual(plain(appsPage().appChangeTexts(pending)), ['run → shown, favourite', 'Activities in a new order']);
});

test('a change is sent, then the page shows what is waiting now', async () => {
  const page = appsPage(async method => method === 'GET' ? pending : {});
  await page.queueAppChange('/api/apps/arrangement', {kind: 'activity'}, 'done');
  assert.deepEqual(plain(page.calls), [['PUT', '/api/apps/arrangement', {kind: 'activity'}], ['GET', '/api/apps/pending', null]]);
  assert.deepEqual(page.toasts, [['done', undefined]]);
  assert.equal(page.state.installed.pending, pending);
  assert.deepEqual(page.busy, ['aria-busy=true', 'no aria-busy']);
  assert.equal(page.renders.length, 1);
});

test('a failed read of the queue is not shown as an empty one', async () => {
  const page = appsPage(async method => { if (method === 'GET') throw new Error('watch busy'); return {}; });
  await page.queueAppChange('/api/apps/arrangement', {kind: 'activity'}, 'done');
  assert.deepEqual(page.toasts, [['done', undefined]]);
  assert.deepEqual(plain(page.appChangeTexts(page.state.installed.pending)), ['the waiting changes could not be read: watch busy']);
  assert.equal(page.appsAfterUnplug(watch(), page.state.installed.pending).length, watch().length);
});

test('a click during a change is ignored, and a refused change is reported', async () => {
  let refuse;
  const page = appsPage(method => method === 'PUT' ? new Promise((resolve, reject) => { refuse = reject; }) : pending);
  const first = page.queueAppChange('/first', {}, 'done');
  await page.queueAppChange('/second', {}, 'done');
  assert.deepEqual(page.calls.map(c => c[1]), ['/first']);
  refuse(new Error('watch busy'));
  await first;
  assert.deepEqual(page.toasts, [['watch busy', 'bad']]);
  assert.equal(page.state.installed.busy, false);
  assert.equal(page.renders.length, 1);
});

// The page's own code that reads the settings of an app and saves the changed ones.
function settingsPage(answers) {
  const elements = new Map(), requests = [];
  const element = id => {
    if (!elements.has(id)) elements.set(id, {replaceChildren() {}});
    return elements.get(id);
  };
  const context = {
    $: element, esc: String, humanize: String, watchEpoch: 0, state: {appPending: new Map()},
    api: async (method, url, body) => { requests.push([method, url, body]); return answers.shift(); },
    confirmDialog: async () => true, toast: () => {}, removeApp: () => {},
    updateActionBar: () => {}, renderAppSettings: () => {}, renderPreview: () => {}, setupPreview: () => {},
  };
  vm.runInNewContext([
    between('const settingValues = ', 'async function fetchApps('),
    between('async function loadAppSettings(', 'async function removeApp('),
    between('async function applyAppChanges(', '// ---------- files ----------'),
    'Object.assign(this, {loadAppSettings, applyAppChanges});',
  ].join('\n'), context);
  return {...context, element, requests};
}
const face = {id: 'store-id', name: 'Face', typeName: 'watchface', fileName: 'FACE0001'};

test('a saved setting replaces the one read before, the others stay', async () => {
  const page = settingsPage([{items: [{key: 'Mode', value: 1}, {key: 'Title', value: 'Old'}]}, {settings: []}, {items: [{key: 'Mode', value: 2}]}]);
  await page.loadAppSettings(face);
  assert.deepEqual(plain(page.state.appValues), {Mode: 1, Title: 'Old'});
  page.state.appPending.set('Mode', {value: 2, label: 'Mode', from: '1', to: '2'});
  await page.applyAppChanges();
  assert.deepEqual(plain(page.state.appValues), {Mode: 2, Title: 'Old'});
  assert.deepEqual(plain(page.requests[2]), ['PUT', '/api/apps/FACE0001/settings', {values: {Mode: 2}}]);
});

test('only an app without a store form is read-only, not one the store could not be asked about', async () => {
  for (const [answer, readOnly, notice] of [
    [{schemaError: 'no form', schemaMissing: true}, true, /read-only/],
    [{schemaError: 'GET https://apps.garmin.com/404: timeout'}, false, /Could not load/],
  ]) {
    const page = settingsPage([{items: [{key: 'Mode', value: 1}], ...answer}]);
    await page.loadAppSettings(face);
    assert.equal(page.state.appReadOnly, readOnly);
    assert.match(page.element('#app-notice').textContent, notice);
  }
});
