import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadConnectActivities, showConnectActivity, showSource, start} from '../../internal/ship/web/ui/connectactivities.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {navigate} from '../../internal/ship/web/ui/routes.js';
import {start as startTabs} from '../../internal/ship/web/ui/tabs.js';
import {openAnswers, openPage, settled} from './page.mjs';

const plain = html => html.replace(/<[^>]+>/g, '|').replace(/[|\s]*\|[|\s]*/g, '|');
const activity = (id, more) => ({id, name: `Run ${id}`, type: 'running', start: '2026-12-31 10:00:00', durationSec: 600, distanceM: 2000, avgHr: 150, ...more});
const detail = more => ({...activity(7), laps: [], hrZones: [], ...more});
const list = '/api/connect/activities?limit=40';

test('the list of Garmin Connect is read in parts, and the newest search wins', async () => {
  const page = openAnswers(), rows = () => plain(page.element('#connect-table tbody').innerHTML);
  showSource('connect');
  assert.deepEqual([page.open(), rows()], [['GET ' + list], '|Loading from Garmin Connect…|']);
  await page.answer(list, {activities: Array.from({length: 40}, (_, i) => activity(i + 1))});
  assert.match(page.element('#connect-table tbody').innerHTML, /<a href="\/health\/connect:1">/);
  const more = page.element('#connect-table tbody').children[0];
  more.querySelector('button').onclick();
  assert.deepEqual(page.open(), ['GET /api/connect/activities?start=40&limit=40']);
  await page.answer('/api/connect/activities?start=40&limit=40', {activities: [activity(41, {type: 'yoga'})]});
  assert.match(rows(), /\|Run 1\|Running\|2\.00 km\|10:00\|150\|.*\|Run 41\|Yoga\|/);
  assert.equal(page.element('#connect-table tbody').children.length, 0); // nothing more
  assert.match(page.element('#connect-type').innerHTML, /any.*Running.*Yoga/);

  page.element('#connect-q').value = 'lake';
  loadConnectActivities();
  Object.assign(page.element('#connect-type'), {value: 'yoga'});
  Object.assign(page.element('#connect-to'), {value: '2026-12-01'});
  loadConnectActivities();
  await page.answer('/api/connect/activities?limit=40&search=lake&type=yoga&to=2026-12-01', {activities: []});
  await page.answer('/api/connect/activities?limit=40&search=lake', {activities: [activity(1)]});
  assert.equal(rows(), '|No activities found in Garmin Connect.|');
  loadConnectActivities();
  await page.fail('/api/connect/activities?limit=40&search=lake&type=yoga&to=2026-12-01', 'not signed in to Garmin Connect', 401);
  assert.equal(rows(), '|not signed in to Garmin Connect (sign in on the Garmin Connect tab)|');
});

// The activity 7, shown; answer gives the other answers.
async function opened(d, answer = () => ({})) {
  let now = d;
  const page = openPage((method, url, body) => {
    if (url === '/api/connect/activities/7' && method === 'GET') return now;
    if (method === 'PUT' && url.startsWith('/api/connect/')) return now = {...now, ...body};
    return answer(method, url, body);
  });
  page.dialog.decide = () => 'ok';
  state.health.source = 'connect';
  state.tab = 'health';
  await showConnectActivity(7);
  return {...page, box: page.element('#act-detail'), shown: () => plain(page.element('#act-detail').innerHTML), changes: () => page.requests.filter(r => r.method !== 'GET')};
}

test('an address opens the activity in Garmin Connect', async () => {
  const page = openPage((method, url) => (url.endsWith('/7') ? detail() : url.startsWith('/api/connect') ? {activities: []} : []));
  startTabs();
  navigate('health', 'connect:7');
  await settled();
  assert.deepEqual([state.health.source, state.health.selAct, page.element('#act-detail').hidden], ['connect', 'connect:7', false]);
  assert.match(page.element('#act-detail').innerHTML, /<h2>Run 7<\/h2>/);
});

test('only what was changed is sent, and the new answer is shown', async () => {
  const page = await opened(detail({rpe: 3}));
  const edit = async fields => {
    page.element('#connect-edit').onclick();
    const form = page.box.children[0];
    for (const [name, value] of Object.entries({name: 'Run 7', description: '', type: 'running', rpe: '3', feel: '', ...fields})) form.querySelector(`[name=${name}]`).value = value;
    form.onsubmit({preventDefault() {}});
    await settled();
  };
  await edit({});
  assert.deepEqual(page.changes(), []);
  await edit({name: 'Easy <run>', rpe: '5'});
  assert.deepEqual(page.changes(), [{method: 'PUT', url: '/api/connect/activities/7', body: {name: 'Easy <run>', rpe: 5}}]);
  assert.match(page.shown(), /^\|Easy &lt;run&gt;\|.*\|Effort\|5 of 10\|/);
  assert.deepEqual(page.toasts(), [['Saved in Garmin Connect', '']]);
});

test('the sets are replaced as a whole, after a yes', async () => {
  const sets = [{type: 'ACTIVE', category: 'BENCH_PRESS', exercise: 'BARBELL_BENCH_PRESS', reps: 10, weightKg: 40, durationSec: 45}, {type: 'REST', durationSec: 90}];
  const page = await opened(detail({sets}), () => ({exercises: [{id: 'CURL/<A>', title: 'Arm "curl"'}]}));
  assert.match(page.shown(), /\|1\|Barbell bench press\|10\|40 kg\|0:45\|2\|Rest\|1:30\|/);
  page.element('#connect-sets').onclick();
  const form = page.box.children[0], [bench, rest] = form.querySelector('ol').children;
  await settled();
  assert.equal(form.querySelector('datalist').innerHTML, '<option value="CURL/&lt;A&gt;">Arm &quot;curl&quot;</option>');
  const fill = (li, values) => { li.dataset.type = li.html.match(/data-type="(\w+)"/)[1]; for (const [name, value] of Object.entries(values)) li.querySelector(`[name=${name}]`).value = value; };
  fill(bench, {exercise: 'BENCH_PRESS/BARBELL_BENCH_PRESS', reps: '12', weightKg: '42.5', durationSec: '45'});
  fill(rest, {durationSec: '90'});
  await form.onsubmit({preventDefault() {}});
  assert.equal(page.dialog.title.textContent, 'Replace the sets of “Run 7”?');
  assert.deepEqual(page.changes(), [{method: 'PUT', url: '/api/connect/activities/7/sets', body: {sets: [
    {type: 'ACTIVE', category: 'BENCH_PRESS', exercise: 'BARBELL_BENCH_PRESS', reps: 12, weightKg: 42.5, durationSec: 45}, {type: 'REST', category: '', reps: 0, weightKg: 0, durationSec: 90},
  ]}}]);
});

test('gear is added and removed, and the activity is read again', async () => {
  const shoes = {id: 'g 1', name: 'Shoes'}, page = await opened(detail({gear: [shoes]}), (method, url) => (url === '/api/gear' ? {gear: [shoes, {id: 'g2', name: 'Bike'}, {id: 'g3', name: 'Old', status: 'retired'}]} : {ok: true}));
  const parts = () => page.element('#connect-gear').children;
  assert.deepEqual(parts().map(part => plain(part.html)), ['|Shoes|Remove|', '|Add gear|']);
  const press = async button => { await button.onclick(); await settled(); return [page.changes().at(-1), page.asked().at(-1)]; };
  page.element('#gear-pick').value = 'g2';
  assert.deepEqual(await press(parts()[1]), [{method: 'PUT', url: '/api/gear/g2/activities/7', body: undefined}, 'GET /api/connect/activities/7']);
  assert.equal(plain(page.element('#dlg-body').innerHTML), '|Gear|Bike|');
  assert.deepEqual(await press(parts()[0].querySelector('button')), [{method: 'DELETE', url: '/api/gear/g%201/activities/7', body: undefined}, 'GET /api/connect/activities/7']);
});

test('an activity is deleted from Garmin Connect only after a yes', async () => {
  const page = await opened(detail(), () => ({deleted: {}}));
  page.dialog.decide = () => 'cancel';
  await page.element('#connect-delete').onclick();
  assert.deepEqual([page.changes(), page.dialog.title.textContent], [[], 'Delete “Run 7” from Garmin Connect?']);
  assert.match(page.element('#dlg-body').innerHTML, /cannot restore it\. The file on the watch stays\./);
  page.dialog.decide = () => 'ok';
  await page.element('#connect-delete').onclick();
  assert.deepEqual([page.changes().map(r => r.method + ' ' + r.url), page.toasts(), location.pathname], [['DELETE /api/connect/activities/7'], [['Deleted Run 7', '']], '/health']);
});

test('a file is imported after a yes, and the page says what became of it', async () => {
  const take = async (answer, decision = 'ok') => {
    const page = openPage((method) => { if (method === 'GET') return {activities: []}; if (answer instanceof Error) throw answer; return answer; });
    page.dialog.decide = () => decision;
    start();
    page.element('#connect-file').files = [{name: 'a b.tcx', size: 1000, arrayBuffer: async () => '{}'}];
    await page.element('#connect-file').dispatch('change');
    return [page.asked().filter(text => text.startsWith('POST')), page.toasts(), page.element('#connect-file').value];
  };
  const asked = ['POST /api/connect/import?name=a%20b.tcx'], started = ['Importing a b.tcx…', ''];
  assert.deepEqual(await take({}, 'cancel'), [[], [], '']);
  assert.deepEqual(await take({activities: [7]}), [asked, [started, ['Imported a b.tcx', '']], '']);
  assert.equal(location.pathname, '/health/connect:7');
  assert.deepEqual(await take({duplicate: true, messages: 'Garmin Connect already has this activity.'}), [asked, [started, ['Garmin Connect already has this activity.', 'warn']], '']);
  assert.deepEqual(await take(new Error('not a TCX file')), [asked, [started, ['not a TCX file', 'bad']], '']);
});
