'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

function appsPage(api = async () => ({entries: [], order: []})) {
  const calls = [], toasts = [], renders = [];
  const context = {
    state: {installed: {busy: false, pending: null}}, toast: (msg, kind) => toasts.push([msg, kind]),
    api: async (method, url, body) => { calls.push([method, url, body]); return api(method, url); },
    renderInstalled: () => renders.push(1), loadNewFiles: () => {},
  };
  vm.runInNewContext([
    between('const kindLabel = ', 'async function loadInstalled('),
    between('const setAppHidden = ', "$('#inst-filter').addEventListener"),
    'Object.assign(this, {appChangeTexts, appsAfterUnplug, movedOrder, arrangeApps, setAppHidden});',
  ].join('\n'), context);
  return {...context, calls, toasts, renders};
}

const activity = (id, more) => ({id, name: id, typeName: 'activity', hidden: false, ...more});
const watch = () => [activity('walk'), activity('run', {hidden: true}), {id: 'walk', name: 'walk', typeName: 'glance', hidden: false}, activity('yoga')];
const pending = {
  entries: [{id: 'run', name: 'run', typeName: 'activity', hidden: false, favourite: true}],
  order: [{typeName: 'activity', apps: [{id: 'yoga', name: 'yoga'}, {id: 'walk', name: 'walk'}, {id: 'run', name: 'run'}]}],
};
const plain = value => JSON.parse(JSON.stringify(value));

test('the list shows the order and flags the unplug applies, each kind apart', () => {
  const after = appsPage().appsAfterUnplug(watch(), pending);
  assert.deepEqual(plain(after.map(a => [a.typeName, a.id, a.hidden, Boolean(a.favourite), Boolean(a.change)])), [
    ['activity', 'yoga', false, false, false], ['activity', 'walk', false, false, false], ['activity', 'run', false, true, true],
    ['glance', 'walk', false, false, false],
  ]);
});

test('a move passes the visible neighbour and keeps the rows a filter hides', () => {
  const page = appsPage(), all = page.appsAfterUnplug(watch(), {entries: [], order: []});
  const [walk, run, yoga] = all, shown = [walk, yoga];
  assert.deepEqual(plain(page.movedOrder(all, shown, yoga, true)), ['activity:yoga', 'activity:walk', 'activity:run']);
  assert.deepEqual(plain(page.movedOrder(all, all, walk, false)), ['activity:run', 'activity:walk', 'activity:yoga']);
  assert.equal(page.movedOrder(all, shown, walk, true), null);
  assert.equal(page.movedOrder(all, shown, yoga, false), null);
  assert.equal(run.id, 'run');
});

test('waiting changes are named one by one', () => {
  assert.deepEqual(plain(appsPage().appChangeTexts(pending)), ['run → shown, favourite', 'Activities in a new order']);
});

test('a second change waits for the first, and a refused one is reported', async () => {
  let release;
  const page = appsPage(method => method === 'PUT' ? new Promise((resolve, reject) => { release = reject; }) : pending);
  const first = page.arrangeApps(activity('walk'), {favourite: ['activity:walk']}, 'done');
  await page.setAppHidden(activity('run'), true);
  assert.deepEqual(plain(page.calls), [['PUT', '/api/apps/arrangement', {kind: 'activity', favourite: ['activity:walk']}]]);
  release(new Error('watch busy'));
  await first;
  assert.deepEqual(page.toasts, [['watch busy', 'bad']]);
  assert.equal(page.state.installed.busy, false);
  assert.equal(page.renders.length, 1);
});
