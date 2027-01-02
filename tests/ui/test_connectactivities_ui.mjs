import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadConnectActivities, showConnectActivity, showSource, start} from '../../internal/ship/web/ui/connectactivities.js';
import {resetWatchData} from '../../internal/ship/web/ui/connection.js';
import {accountChanged, healthChanged} from '../../internal/ship/web/ui/health.js';
import {discardUnsaved, state, unsaved} from '../../internal/ship/web/ui/page.js';
import {navigate} from '../../internal/ship/web/ui/routes.js';
import {start as startTabs} from '../../internal/ship/web/ui/tabs.js';
import {Element, clickLink, openAnswers, openPage, settled} from './page.mjs';

const plain = html => html.replace(/<[^>]+>/g, '|').replace(/[|\s]*\|[|\s]*/g, '|');
const activity = (id, more) => ({id, name: `Run ${id}`, type: 'running', start: '2026-12-31 10:00:00', durationSec: 600, distanceM: 2000, avgHr: 150, ...more});
const detail = more => ({...activity(7), laps: [], hrZones: [], ...more});
const list = '/api/connect/activities?limit=40';
const many = from => ({activities: Array.from({length: 40}, (_, i) => activity(from + i))});

// What the tab asks for besides the activities.
const noHealth = url => (url.includes('/daily') ? [] : {});

// The Health tab with the list of Garmin Connect, over answers that the test gives in any order.
function connectList() {
  const page = openAnswers(), table = page.element('#connect-table tbody');
  state.tab = 'health';
  connectActivitiesForgotten();
  showSource('connect');
  return {...page, table, rows: () => plain(table.innerHTML), more: () => table.children.at(-1).querySelector('button')};
}
// The list is kept between the tests, as the modules are.
function connectActivitiesForgotten() { state.health.source = 'watch'; healthChanged(); state.health.source = 'connect'; }

test('the list of Garmin Connect is read in parts, and the newest search wins', async () => {
  const page = connectList(), {table, rows} = page;
  assert.deepEqual([page.open().filter(text => text.includes('/connect/')), rows()], [['GET ' + list], '|Loading from Garmin Connect…|']);
  await page.answer(list, many(1));
  assert.match(table.children[0].html, /<a href="\/health\/connect:1">/);
  page.more().onclick();
  assert.equal(page.more().disabled, true);
  await page.answer('/api/connect/activities?start=40&limit=40', many(41));
  page.more().onclick();
  await page.answer('/api/connect/activities?start=80&limit=40', {activities: [activity(81, {type: 'yoga'})]});
  assert.match(rows(), /\|Run 1\|Running\|2\.00 km\|10:00\|150\|.*\|Run 81\|Yoga\|/);
  assert.equal(table.children.length, 81); // nothing more
  assert.match(page.element('#connect-type').innerHTML, /any.*Running.*Yoga/);

  page.element('#connect-q').value = 'lake';
  loadConnectActivities();
  Object.assign(page.element('#connect-type'), {value: 'yoga'});
  Object.assign(page.element('#connect-to'), {value: '2026-12-01'});
  loadConnectActivities();
  await page.answer('/api/connect/activities?limit=40&search=lake&type=yoga&to=2026-12-01', {activities: []});
  await page.fail('/api/connect/activities?limit=40&search=lake', 'HTTP 502', 502);
  assert.equal(rows(), '|No activities found in Garmin Connect.|');
  loadConnectActivities();
  await page.fail('/api/connect/activities?limit=40&search=lake&type=yoga&to=2026-12-01', 'not signed in to Garmin Connect', 401);
  assert.equal(rows(), '|Sign in on the Garmin Connect tab first.|');
});

test('a refused further part leaves the list, and a shown one takes the keyboard', async () => {
  const page = connectList();
  await page.answer(list, many(1));
  page.more().onclick();
  await page.fail('/api/connect/activities?start=40&limit=40', 'HTTP 502', 502);
  assert.deepEqual([page.table.children.length, page.toasts(), page.more().disabled], [41, [['HTTP 502', 'bad']], false]);
  page.more().onclick();
  await page.answer('/api/connect/activities?start=40&limit=40', {activities: [activity(41)]});
  assert.equal(Element.focused, page.table.children[40].querySelector('a'));
});

test('a part of the name, a sport and a day ask for another list', async t => {
  t.mock.timers.enable({apis: ['setTimeout']});
  const page = openPage(() => ({activities: []})), last = () => page.asked().at(-1);
  start();
  const change = (id, event, value, valid = true) => { Object.assign(page.element(id), {value, validity: {valid}}).dispatch(event); t.mock.timers.tick(400); return last(); };
  assert.equal(change('#connect-q', 'input', ' lake '), 'GET /api/connect/activities?limit=40&search=lake');
  assert.equal(change('#connect-type', 'change', 'yoga'), 'GET /api/connect/activities?limit=40&search=lake&type=yoga');
  assert.equal(change('#connect-to', 'change', '2026-12-01'), 'GET /api/connect/activities?limit=40&search=lake&type=yoga&to=2026-12-01');
  const asked = page.asked().length;
  change('#connect-to', 'change', '0002-12-01', false); // the year is still being typed
  assert.equal(page.asked().length, asked);
});

test('a sync or another account lets the list be read again, and a list on its way for the account before is dropped', async () => {
  const page = connectList(), {rows} = page, asked = () => page.open().filter(text => text.includes('/connect/')).length;
  healthChanged();
  assert.equal(asked(), 2);
  await page.answer(list, {activities: [activity(1)]});
  assert.equal(rows(), '|Loading from Garmin Connect…|');
  await page.answer(list, {activities: [activity(2)]});
  assert.match(rows(), /\|Run 2\|/);

  state.tab = 'cloud';
  loadConnectActivities();
  healthChanged(); // not shown, so it is read when it is
  await page.answer(list, {activities: [activity(3)]});
  assert.deepEqual([asked(), rows()], [0, '|Loading from Garmin Connect…|']);
  showSource('connect'); showSource('connect');
  assert.equal(asked(), 1);
});

test('the switch shows one list, is remembered and closes the activity of the other', async () => {
  const kept = globalThis.localStorage = {setItem: (name, value) => { kept[name] = value; }, getItem: () => null};
  const page = openPage((method, url) => (url.startsWith('/api/health') ? noHealth(url) : url.endsWith('/7') ? detail() : {activities: [activity(7)]}));
  startTabs(); start();
  navigate('health', 'connect:7');
  await settled();
  const shown = () => ['#acts-watch', '#acts-filters', '#acts-connect', '#connect-filters'].map(id => !page.element(id).hidden);
  const [watch, connect] = document.querySelectorAll('[data-source]');
  const pressed = () => [watch, connect].map(b => b.attributes.at(-1));
  assert.deepEqual([shown(), pressed()], [[false, false, true, true], ['aria-pressed=false', 'aria-pressed=true']]);
  watch.dispatch('click');
  await settled();
  assert.deepEqual([shown(), pressed(), kept.actsSource], [[true, true, false, false], ['aria-pressed=true', 'aria-pressed=false'], 'watch']);
  assert.deepEqual([state.health.selAct, location.pathname, page.element('#act-detail').hidden], [null, '/health', true]);
  delete globalThis.localStorage;
});

// The activity 7, shown over the list that has it; answer gives the other answers.
async function opened(d, answer = () => ({})) {
  let now = d;
  const page = openPage((method, url, body) => {
    if (url === '/api/connect/activities/7' && method === 'GET') return now;
    if (url.startsWith(list)) return {activities: [activity(6), activity(7), activity(8)]};
    if (url.startsWith('/api/health')) return noHealth(url);
    const other = answer(method, url, body);
    if (method === 'PUT' && url.startsWith('/api/connect/')) return now = {...now, ...body};
    return other;
  });
  page.dialog.decide = () => 'ok';
  startTabs();
  state.tab = 'health';
  connectActivitiesForgotten();
  navigate('health', 'connect:7');
  await settled();
  const box = page.element('#act-detail'), press = async id => { await page.element(id).onclick(); await settled(); };
  return {
    ...page, box, press, shown: () => plain(box.innerHTML), changes: () => page.requests.filter(r => r.method !== 'GET'), rows: () => page.element('#connect-table tbody').children,
    form: async id => { await press(id); return box.children[0]; },
  };
}
const submit = async form => { await form.onsubmit({preventDefault() {}}); await settled(); };
function fillEdit(form, fields) { for (const [name, value] of Object.entries({name: 'Run 7', description: '', type: 'running', rpe: '3', feel: '', ...fields})) form.querySelector(`[name=${name}]`).value = value; }

test('an address opens the activity in Garmin Connect, and its row is marked without drawing the list again', async () => {
  const page = await opened(detail(), (method, url) => (url.endsWith('/6') ? {...detail(), id: 6} : {})), [first, row] = page.rows();
  assert.deepEqual([state.health.source, state.health.selAct, page.box.hidden], ['connect', 'connect:7', false]);
  assert.match(page.box.innerHTML, /<h2>Run 7<\/h2>/);
  const marked = () => page.rows().map(tr => tr.classes.has('sel'));
  assert.deepEqual(marked(), [false, true, false]);
  navigate('health', 'connect:6');
  await settled();
  assert.deepEqual([marked(), page.rows()[0] === first, page.rows()[1] === row], [[true, false, false], true, true]);
  navigate('health', '');
  await settled();
  assert.deepEqual([marked(), page.box.hidden], [[false, false, false], true]);
  navigate('health', 'connect:6');
  await settled();
  assert.deepEqual([marked(), page.box.hidden], [[true, false, false], false]);
});

test('a form stays when the watch leaves', async () => {
  const page = await opened(detail()), form = await page.form('#connect-edit');
  form.dispatch('input');
  state.connected = true;
  resetWatchData();
  assert.deepEqual([page.box.hidden, page.box.children[0] === form, unsaved()], [false, true, true]);
});

test('an activity says what it has, and what Garmin did not give', async () => {
  const laps = [{index: 1, durationSec: 300, distanceM: 1000, avgHr: 140}, {index: 2, durationSec: 290}];
  const page = await opened(detail({laps, errors: ['weather: HTTP 502']}));
  assert.match(page.shown(), /\|Lap\|Time\|Distance\|HR\|1\|5:00\|1\.00 km\|140\|2\|4:50\|weather: HTTP 502\|$/);
  assert.doesNotMatch((await opened(detail({laps: laps.slice(0, 1)}))).shown(), /Lap/);
});

test('an activity and a save that end late do not draw over the activity opened since', async () => {
  const page = openAnswers(), one = id => '/api/connect/activities/' + id;
  const title = () => page.element('#act-detail').innerHTML.match(/<h2>(.*?)<\/h2>/)?.[1];
  state.health.source = 'connect';
  showConnectActivity(7); showConnectActivity(8);
  await page.answer(one(8), activity(8, {laps: [], hrZones: []}));
  await page.answer(one(7), detail());
  assert.equal(title(), 'Run 8');
  page.element('#connect-edit').onclick();
  const form = page.element('#act-detail').children[0];
  fillEdit(form, {name: 'Late', rpe: ''});
  form.onsubmit({preventDefault() {}});
  showConnectActivity(7);
  await page.answer(one(7), detail());
  await page.answer(one(8), activity(8, {name: 'Late', laps: [], hrZones: []}));
  assert.deepEqual([title(), page.toasts()], ['Run 7', [['Saved in Garmin Connect', '']]]);
});

test('only what was changed is sent, and the new answer is shown, in the list too', async () => {
  const page = await opened(detail({rpe: 3}));
  const edit = async fields => { const form = await page.form('#connect-edit'); fillEdit(form, fields); await submit(form); };
  await edit({});
  assert.deepEqual(page.changes(), []);
  await edit({name: 'Easy <run>', rpe: '5'});
  assert.deepEqual(page.changes(), [{method: 'PUT', url: '/api/connect/activities/7', body: {name: 'Easy <run>', rpe: 5}}]);
  assert.match(page.shown(), /^\|Easy &lt;run&gt;\|.*\|Effort\|5 of 10\|/);
  assert.match(page.rows()[1].html, /Easy &lt;run&gt;/);
  assert.deepEqual(page.toasts(), [['Saved in Garmin Connect', '']]);
});

test('the form offers "not set" only for what is not set, and Cancel shows the activity again', async () => {
  const page = await opened(detail({rpe: 3})), form = await page.form('#connect-edit');
  assert.match(form.html, /<select name="rpe"><option>1<.*<option selected>3<.*<select name="feel"><option value="">not set<\/option>/s);
  form.querySelector('button[type=button]').onclick();
  assert.match(page.shown(), /^\|Run 7\|/);
});

test('a refused save keeps the form and says why', async () => {
  const page = await opened(detail(), () => { throw new Error('HTTP 502'); }), form = await page.form('#connect-edit'), save = form.querySelector('button[type=submit]');
  form.dispatch('input');
  fillEdit(form, {name: 'New', rpe: ''});
  const saving = form.onsubmit({preventDefault() {}});
  assert.equal(save.disabled, true);
  await saving;
  assert.deepEqual([page.box.children[0], save.disabled, unsaved(), page.toasts()], [form, false, true, [['HTTP 502', 'bad']]]);
});

test('typed changes are given up only after a yes, and the address goes back after a no', async () => {
  const page = await opened(detail(), (method, url) => { if (url.endsWith('/8')) throw new Error('HTTP 502'); return {}; }), asked = page.dialog.asked, [watch] = document.querySelectorAll('[data-source]');
  page.dialog.decide = null;
  start();
  const form = await page.form('#connect-edit');
  const follow = async (href, answer) => { page.dialog.decide = () => answer; clickLink(href, {list: {}}); await settled(); return [asked.length, location.pathname, page.box.children[0] === form, unsaved()]; };
  form.dispatch('input');
  Element.scrolled = null;
  clickLink('/health/connect:8');
  await settled();
  page.dialog.close('cancel');
  await settled();
  assert.deepEqual([asked, location.pathname, state.health.selAct, Element.scrolled], [['Discard unsaved changes?'], '/health/connect:7', 'connect:7', null]);
  page.dialog.decide = null;
  watch.dispatch('click');
  await settled();
  assert.deepEqual([asked.length, state.health.source], [2, 'connect']);
  page.dialog.close('cancel');
  await settled();
  assert.deepEqual([state.health.source, page.box.children[0] === form], ['connect', true]);
  // The form waits behind another tab, and the row that is open asks nothing.
  assert.deepEqual(await follow('/files', 'cancel'), [2, '/files', true, true]);
  assert.deepEqual(await follow('/health/connect:7', 'cancel'), [2, '/health/connect:7', true, true]);
  assert.deepEqual(await follow('/health/connect:8', 'ok'), [3, '/health/connect:8', false, false]);
  await follow('/health/connect:7');
  page.element('#connect-edit').onclick();
  assert.equal((await follow('/health/connect:8', 'cancel'))[0], 3); // nothing was typed
});

test('a question whose answer comes after the next address does not lead back', async () => {
  const page = await opened(detail()), form = await page.form('#connect-edit');
  form.dispatch('input');
  page.dialog.decide = null;
  clickLink('/health/connect:8');
  await settled();
  navigate('files', '');
  page.dialog.close('cancel');
  await settled();
  assert.deepEqual([location.pathname, state.tab, state.health.selAct], ['/files', 'files', 'connect:7']);
});

test('the browser asks before the page goes while something is not saved', () => {
  openPage();
  startTabs();
  const asks = () => { const event = new Event('beforeunload', {cancelable: true}); window.dispatchEvent(event); return event.defaultPrevented; };
  assert.equal(asks(), false);
  for (const edits of [state.pending, state.appPending, state.cloudPending]) { edits.set('a', 1); assert.equal(asks(), true); edits.clear(); }
  state.health.edited = true;
  assert.equal(asks(), true);
  for (const edits of [state.pending, state.appPending, state.cloudPending]) edits.set('a', 1);
  discardUnsaved();
  assert.equal(asks(), false);
});

const bench = {type: 'ACTIVE', category: 'BENCH_PRESS', exercise: 'BARBELL_BENCH_PRESS', reps: 10, weightKg: 40, durationSec: 45}, rest = {type: 'REST', durationSec: 90};
const exercises = [{id: 'BENCH_PRESS/BARBELL_BENCH_PRESS', title: 'Barbell Bench Press'}, {id: 'CURL/<A>', title: 'Arm "curl"'}, {id: 'PLANK/PLANK', title: 'Plank'}, {id: 'CORE/PLANK', title: 'plank'}];
const sent = sets => [{method: 'PUT', url: '/api/connect/activities/7/sets', body: {sets}}], none = {category: '', reps: 0, weightKg: 0};
const openedSets = (first = bench) => opened(detail({sets: [first, rest]}), () => ({exercises}));

test('the sets are replaced as a whole, after a yes that names them', async () => {
  const page = await openedSets();
  assert.match(page.shown(), /\|1\|Barbell bench press\|10\|40 kg\|0:45\|2\|Rest\|1:30\|/);
  const form = await page.form('#connect-sets'), [first] = form.querySelector('ol').children;
  assert.match(form.querySelector('datalist').innerHTML, /<option value="CURL\/&lt;A&gt;">Arm &quot;curl&quot;<\/option>/);
  first.querySelector('[name=reps]').value = '1'; first.querySelector('[name=weightKg]').value = '42.5';
  page.dialog.decide = () => 'cancel';
  await submit(form);
  assert.deepEqual([page.changes(), page.dialog.title.textContent], [[], 'Replace the sets of “Run 7”?']);
  assert.equal(plain(page.element('#dlg-body').innerHTML), '|Garmin Connect keeps these 2 sets instead of its 2.|Barbell bench press · 1 rep · 42.5 kg · 0:45|Rest · 1:30|');
  page.dialog.decide = () => 'ok';
  await submit(form);
  assert.deepEqual(page.changes(), sent([{...bench, reps: 1, weightKg: 42.5}, {...rest, ...none}]));
  assert.match(page.shown(), /\|42\.5 kg\|/);
});

test('an exercise is typed by its id or its title, and nothing else is sent', async () => {
  const own = {...bench, category: 'OTHER', exercise: 'ODD'}; // one that only Garmin Connect knows
  const page = await openedSets(own), form = await page.form('#connect-sets'), field = form.querySelector('ol').children[0].querySelector('[name=exercise]');
  const save = async value => { Element.reported = null; field.value = value; field.dispatch('input'); await submit(form); return [field.value, field.problem, Element.reported === field]; };
  page.dialog.decide = () => 'cancel';
  for (const unknown of ['Bench', 'plank']) assert.deepEqual(await save(unknown), [unknown, 'Choose an exercise from the list.', true]); // a part of a title, and one that two have
  assert.deepEqual(page.dialog.asked, []);
  for (const [text, id] of [['OTHER/ODD', 'OTHER/ODD'], ['plank/plank', 'PLANK/PLANK'], [' barbell bench press', 'BENCH_PRESS/BARBELL_BENCH_PRESS']]) assert.deepEqual(await save(text), [id, '', false]);
  page.dialog.decide = () => 'ok';
  await submit(form);
  assert.deepEqual(page.changes(), sent([bench, {...rest, ...none}]));
});

test('a set is added like the last one and taken out, and Cancel shows the activity again', async () => {
  const page = await openedSets(), form = await page.form('#connect-sets'), sets = form.querySelector('ol');
  const edits = act => { state.health.edited = false; act(); return unsaved(); };
  assert.equal(unsaved(), false);
  assert.equal(edits(form.querySelector('#sets-add').onclick), true);
  assert.deepEqual([sets.children.length, sets.children[2].querySelector('[name=exercise]').value, Element.focused], [3, 'BENCH_PRESS/BARBELL_BENCH_PRESS', sets.children[2].querySelector('input')]);
  assert.equal(edits(sets.children[1].querySelector('button').onclick), true);
  assert.deepEqual(sets.children.map(li => li.removed), [undefined, true, undefined]);
  assert.equal(edits(() => form.dispatch('input')), true);
  form.querySelector('#sets-cancel').onclick();
  assert.match(page.shown(), /^\|Run 7\|/);
  assert.equal(unsaved(), false);
});

test('gear is added and removed, and the activity and the totals are read again', async () => {
  const shoes = {id: 'g 1', name: 'Shoes', distanceKm: 1, activities: 1};
  const gear = [shoes, {id: 'g2', name: 'Bike', statsMissing: true}, {id: 'g3', name: 'Old', status: 'retired', distanceKm: 10, maxKm: 800, activities: 2}];
  const page = await opened(detail({gear: [shoes]}), (method, url) => (url === '/api/gear' ? {gear} : {ok: true}));
  start();
  Object.assign(page.element('#gear'), {open: true}).dispatch('toggle');
  await settled();
  assert.equal(plain(page.element('#gear-list').innerHTML), '|Shoes|1 km · 1 activity|Bike|totals could not be read|Old|Retired|10 of 800 km · 2 activities|');
  const parts = () => page.element('#connect-gear').children;
  assert.deepEqual(parts().map(part => plain(part.html)), ['|Shoes|Remove|', '|Add gear|']);
  const press = async button => { const before = page.asked().length, work = button.onclick(); assert.equal(button.disabled, true); await work; await settled(); return [page.changes().at(-1), page.asked().slice(before).filter(text => text.startsWith('GET'))]; };
  const again = ['GET /api/gear', 'GET /api/connect/activities/7'];
  page.element('#gear-pick').value = 'g2';
  assert.deepEqual(await press(parts()[1]), [{method: 'PUT', url: '/api/gear/g2/activities/7', body: undefined}, ['GET /api/gear', ...again]]);
  assert.equal(plain(page.element('#dlg-body').innerHTML), '|Gear|Bike|');
  assert.deepEqual(await press(parts()[0].querySelector('button')), [{method: 'DELETE', url: '/api/gear/g%201/activities/7', body: undefined}, again]);
  gear.splice(1);
  await press(parts()[1]);
  assert.deepEqual(page.toasts().at(-1), ['No other gear in Garmin Connect.', 'warn']);
});

test('an activity is deleted from Garmin Connect only after a yes', async () => {
  let refused = true;
  const page = await opened(detail(), () => { if (refused) throw new Error('HTTP 502'); return {deleted: {}}; });
  page.dialog.decide = () => 'cancel';
  await page.press('#connect-delete');
  assert.deepEqual([page.changes(), page.dialog.title.textContent], [[], 'Delete “Run 7” from Garmin Connect?']);
  assert.match(page.element('#dlg-body').innerHTML, /^<p>The activity of Dec 31, 2026, 10:00\sAM\. Garmin Connect cannot restore it\. The file on the watch stays\.<\/p>$/);
  page.dialog.decide = () => 'ok';
  await page.press('#connect-delete');
  assert.deepEqual([page.toasts(), location.pathname, page.rows().length], [[['HTTP 502', 'bad']], '/health/connect:7', 3]);
  refused = false;
  await page.press('#connect-delete');
  assert.deepEqual([page.changes().map(r => r.method + ' ' + r.url).at(-1), page.toasts().at(-1), location.pathname], ['DELETE /api/connect/activities/7', ['Deleted Run 7', ''], '/health']);
  assert.deepEqual([page.rows().map(tr => tr.dataset.item), Element.focused, page.box.hidden], [['connect:6', 'connect:8'], page.rows()[1].querySelector('a'), true]);
});

test('a deletion that ends late leaves the activity opened since', async () => {
  const page = openAnswers();
  page.dialog.decide = () => 'ok';
  Object.assign(state, {tab: 'health'}).health.source = 'connect';
  showConnectActivity(7);
  await page.answer('/api/connect/activities/7', detail());
  page.goTo('/health/connect:7');
  page.element('#connect-delete').onclick();
  await settled();
  showConnectActivity(8);
  page.goTo('/health/connect:8');
  await page.answer('/api/connect/activities/7', {deleted: {}});
  assert.deepEqual([state.health.selAct, location.pathname, page.element('#act-detail').hidden], ['connect:8', '/health/connect:8', false]);
});

test('a file is imported after a yes, and the page says what became of it', async () => {
  const take = async (answer, {decision = 'ok', meanwhile = () => {}} = {}) => {
    const page = openPage(method => { if (method === 'GET') return {activities: []}; meanwhile(); if (answer instanceof Error) throw answer; return answer; });
    page.dialog.decide = () => decision;
    start();
    Object.assign(state, {tab: 'health'}).health.source = 'connect';
    Object.assign(page.element('#connect-file'), {files: [{name: 'a b.tcx', size: 1000, arrayBuffer: async () => '{}'}], value: 'a b.tcx'});
    await page.element('#connect-file').dispatch('change');
    assert.equal(page.element('#connect-file').value, '');
    assert.equal(page.element('#dlg-body').innerHTML, '<p>a b.tcx (1 kB) becomes a new activity of your account.</p>');
    return [page.asked(), page.toasts(), location.pathname];
  };
  const asked = ['POST /api/connect/import?name=a%20b.tcx'], started = ['Importing a b.tcx…', ''], reads = [...asked, 'GET ' + list], stays = '/';
  assert.deepEqual(await take({}, {decision: 'cancel'}), [[], [], stays]);
  assert.deepEqual(await take({activities: [7]}), [reads, [started, ['Imported a b.tcx', '']], '/health/connect:7']);
  assert.deepEqual(await take({duplicate: true, messages: 'Garmin Connect already has this activity.'}), [reads, [started, ['Garmin Connect already has this activity.', 'warn']], stays]);
  assert.deepEqual(await take(new Error('not a TCX file')), [asked, [started, ['not a TCX file', 'bad']], stays]);
  for (const meanwhile of [() => { state.tab = 'settings'; }, () => { state.health.source = 'watch'; }, () => { state.health.selAct = 'connect:5'; }, () => { state.health.edited = true; }]) {
    assert.equal((await take({activities: [7]}, {meanwhile}))[2], stays);
  }
});

test('nothing of an account stays for the next one', async () => {
  const page = await opened(detail());
  Object.assign(page.element('#water-status'), {textContent: '250 of 2,000 ml today'});
  Object.assign(state.health, {selDay: '2026-12-31', edited: true});
  state.tab = 'cloud';
  accountChanged();
  assert.deepEqual([page.box.hidden, state.health.selAct, unsaved(), page.element('#water-status').textContent, page.element('#day-detail').hidden, state.health.selDay], [true, null, false, '', true, null]);
});

test('the row that is open adds nothing to the history, and a link from elsewhere brings the activity into view', async () => {
  const page = await opened(detail()), push = history.pushState, pushed = [];
  history.pushState = (...entry) => { pushed.push(entry[2]); push(...entry); };
  Element.scrolled = Element.focused = null;
  const follow = async (href, list = null) => { clickLink(href, {list}); await settled(); return [pushed, Element.scrolled, Element.focused]; };
  assert.deepEqual(await follow('/health/connect:7', {}), [[], null, null]);
  assert.deepEqual(await follow('/health/connect:8', {}), [['/health/connect:8'], null, null]);
  Element.narrow = true; // then it is below the list
  assert.deepEqual(await follow('/health/connect:7', {}), [['/health/connect:8', '/health/connect:7'], page.box, page.box]);
  Element.narrow = false;
  Element.scrolled = Element.focused = null;
  assert.deepEqual(await follow('/health/connect:6'), [['/health/connect:8', '/health/connect:7', '/health/connect:6'], page.box, page.box]);
  Element.scrolled = null;
  await follow('/files');
  assert.equal(Element.scrolled, null);
});

test('an activity opened from elsewhere is brought into view at once and when it is drawn, unless it is left before', async () => {
  const page = openAnswers(), box = page.element('#act-detail'), one = id => '/api/connect/activities/' + id;
  const scrolled = () => { const at = Element.scrolled; Element.scrolled = null; return at === box; };
  startTabs();
  for (const [id, meanwhile, drawn] of [[7, () => {}, true], [8, () => navigate('files', ''), false]]) {
    Element.scrolled = null;
    clickLink('/health/connect:' + id);
    await settled();
    assert.equal(scrolled(), true);
    meanwhile();
    await page.answer(one(id), activity(id, {laps: [], hrZones: []}));
    assert.equal(scrolled(), drawn);
  }
});
