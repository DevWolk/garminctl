import {test} from 'node:test';
import assert from 'node:assert/strict';
import {applyAppChanges, loadAppSettings} from '../../internal/ship/web/ui/apps.js';
import {appButtons, appsAfterUnplug, queueAppChange} from '../../internal/ship/web/ui/installed.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {appChangeTexts, noAppChanges} from '../../internal/ship/web/ui/pending.js';
import {openAnswers, openPage} from './page.mjs';

const activity = (id, more) => ({id, name: id, typeName: 'activity', hidden: false, ...more});
const watch = () => [activity('walk'), activity('run', {hidden: true}), {id: 'walk', name: 'walk', typeName: 'glance', hidden: false}, activity('yoga')];
const pending = {
  entries: [{id: 'run', name: 'run', typeName: 'activity', hidden: false, favourite: true}],
  order: [{typeName: 'activity', apps: [{id: 'yoga', name: 'yoga'}, {id: 'walk', name: 'walk'}, {id: 'run', name: 'run'}]}],
};

test('the list shows the order and flags the unplug applies, each kind apart', () => {
  const after = appsAfterUnplug([...watch(), activity('new')], pending);
  assert.deepEqual(after.map(a => [a.typeName, a.id, a.hidden, Boolean(a.favourite), a.waiting]), [
    ['activity', 'yoga', false, false, true], ['activity', 'walk', false, false, true], ['activity', 'run', false, true, true], ['activity', 'new', false, false, true],
    ['glance', 'walk', false, false, false],
  ]);
});

test('the buttons of an entry name it and its visible neighbour', () => {
  const all = appsAfterUnplug(watch(), noAppChanges), [walk, run, yoga] = all;
  const buttons = (a, visible, movable) => appButtons(a, all, visible, movable).map(b => [b.name, b.body || null]);
  const arrange = change => ({kind: 'activity', ...change});
  assert.deepEqual(buttons(yoga, [walk, yoga], true), [
    ['top', arrange({order: ['activity:yoga']})], ['up', arrange({order: ['activity:yoga'], before: 'activity:walk'})], ['down', null],
    ['favourite', arrange({favourite: ['activity:yoga']})], ['hidden', {hidden: true}],
  ]);
  assert.deepEqual(buttons(walk, all, true).slice(0, 3), [['top', null], ['up', null], ['down', arrange({order: ['activity:run'], before: 'activity:walk'})]]);
  assert.deepEqual(buttons(yoga, [yoga], true)[0], ['top', arrange({order: ['activity:yoga']})], 'a search result can still go to the top');
  assert.deepEqual(buttons({...run, favourite: true}, all, false), [['favourite', arrange({unfavourite: ['activity:run']})], ['hidden', {hidden: false}]]);
  assert.equal(appButtons(run, all, all, false)[1].url, '/api/apps/activity%3Arun/hidden');
});

test('waiting changes are named one by one', () => {
  assert.deepEqual(appChangeTexts(pending), ['run → shown, favourite', 'Activities in a new order']);
});

test('a change is sent, then the page shows what is waiting now', async () => {
  const page = openPage((method, url) => url === '/api/apps/pending' ? pending : []);
  state.apps = watch();
  const change = queueAppChange('/api/apps/arrangement', {kind: 'activity'}, 'done');
  assert.deepEqual(page.element('#inst-table').attributes, ['aria-busy=true']);
  await change;
  assert.deepEqual(page.requests.slice(0, 2), [{method: 'PUT', url: '/api/apps/arrangement', body: {kind: 'activity'}}, {method: 'GET', url: '/api/apps/pending', body: undefined}]);
  assert.deepEqual(page.toasts(), [['done', '']]);
  assert.deepEqual(state.installed.pending, pending);
  assert.deepEqual(page.element('#inst-table tbody').children.map(({html}) => html.match(/<b>(.*?)<\/b>/)[1]), ['yoga', 'walk', 'run', 'walk']);
  assert.deepEqual(page.element('#inst-table').attributes, ['aria-busy=true', 'no aria-busy']);
});

test('a failed read of the queue is not shown as an empty one', async () => {
  const page = openPage((method, url) => { if (url === '/api/apps/pending') throw new Error('watch busy'); return []; });
  await queueAppChange('/api/apps/arrangement', {kind: 'activity'}, 'done');
  assert.deepEqual(page.toasts(), [['done', '']]);
  assert.deepEqual(appChangeTexts(state.installed.pending), ['the waiting changes could not be read: watch busy']);
  assert.equal(appsAfterUnplug(watch(), state.installed.pending).length, watch().length);
});

test('a click during a change is ignored, and a refused change is reported', async () => {
  const page = openAnswers();
  state.apps = watch();
  queueAppChange('/first', {}, 'done');
  queueAppChange('/second', {}, 'done');
  assert.deepEqual(page.open(), ['PUT /first']);
  await page.fail('/first', 'watch busy');
  assert.deepEqual(page.toasts(), [['watch busy', 'bad']]);
  assert.equal(state.installed.busy, false);
  assert.equal(page.element('#inst-table tbody').children.length, 4);
});

const face = {id: 'store-id', name: 'Face', typeName: 'watchface', fileName: 'FACE0001'};
// The rows of the settings as [key, control].
const rows = page => page.element('#app-groups').children.flatMap(group => group.querySelector('.rows').children)
  .map(({html}) => html.match(/<div class="key">(.*?)<\/div><\/div><div class="control">(.*?)<\/div>/).slice(1));

test('a saved setting replaces the one read before, the others stay', async () => {
  const page = openPage((method, url) => {
    if (method === 'PUT') return {items: [{key: 'Mode', value: 2}]};
    if (url.endsWith('/schema')) throw new Error('no answer');
    return {items: [{key: 'Mode', value: 1}, {key: 'Title', value: 'Old'}]};
  });
  page.dialog.decide = () => 'ok';
  const values = () => rows(page).map(([key, control]) => [key, control.match(/ value="(.*?)"/)[1]]);
  await loadAppSettings(face);
  assert.deepEqual(values(), [['Mode', '1'], ['Title', 'Old']]);
  state.appPending.set('Mode', {value: 2, label: 'Mode', from: '1', to: '2'});
  await applyAppChanges();
  assert.deepEqual(values(), [['Mode', '2'], ['Title', 'Old']]);
  assert.deepEqual([page.dialog.asked, page.requests.at(-1)], [['Save to Face?'], {method: 'PUT', url: '/api/apps/FACE0001/settings', body: {values: {Mode: 2}}}]);
});

test('only an app without a store form is read-only, not one the store could not be asked about', async () => {
  for (const [answer, control, notice] of [
    [{schemaError: 'no form', schemaMissing: true}, /^<span class="mono">1</, /read-only/],
    [{schemaError: 'GET https://apps.garmin.com/404: timeout'}, /^<input /, /Could not load/],
  ]) {
    const page = openPage(() => ({items: [{key: 'Mode', value: 1}], ...answer}));
    await loadAppSettings(face);
    assert.match(rows(page)[0][1], control);
    assert.match(page.element('#app-notice').textContent, notice);
  }
});
