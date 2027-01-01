import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadActivities, showActivity} from '../../internal/ship/web/ui/activities.js';
import {applyCloudChanges, loadCloud, pollSync, start as startCloud} from '../../internal/ship/web/ui/cloud.js';
import {pollStatus, resetWatchData, start as startConnection} from '../../internal/ship/web/ui/connection.js';
import {loadFiles, readFolderAgain} from '../../internal/ship/web/ui/files.js';
import {healthChanged, loadHealth, showDay} from '../../internal/ship/web/ui/health.js';
import {loadMusic} from '../../internal/ship/web/ui/music.js';
import {loadNavigation} from '../../internal/ship/web/ui/navigation.js';
import {loadRecentActs} from '../../internal/ship/web/ui/overview.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {loadNewFiles} from '../../internal/ship/web/ui/pending.js';
import {navigate, parseRoute, reloadTab, setRoute} from '../../internal/ship/web/ui/routes.js';
import {showTab, start} from '../../internal/ship/web/ui/tabs.js';
import {loadSatellite, start as startUpkeep} from '../../internal/ship/web/ui/upkeep.js';
import {createWorkout, loadWorkouts} from '../../internal/ship/web/ui/workouts.js';
import {openAnswers, openPage, settled} from './page.mjs';

const daily = '/api/health/daily?days=14', extras = '/api/health/extras', newFiles = '/api/files/pending';

test('without the watch the tabs that do not need it fill themselves, the others wait', () => {
  const asks = (tab, connected) => {
    const page = openAnswers();
    page.element('#apps-list').querySelector = () => null;
    state.connected = connected;
    showTab(tab, true);
    return page.open();
  };
  const store = ['GET /api/store?q=&type=watchface&sort=mostPopular&page=0'], cloud = ['GET /api/cloud/status'], workouts = ['GET /api/workouts'];
  for (const [tab, without, connected] of [
    ['settings', [], ['GET /api/settings']], ['apps', [], ['GET /api/apps']], ['installed', [], ['GET /api/apps']], ['files', [], ['GET /api/files?path=']],
    ['updates', [], ['GET /api/upkeep/satellite', 'GET /api/updates/software', 'GET /api/updates/apps', 'GET /api/software']], ['music', [], ['GET /api/music']],
    ['navigation', [], ['GET /api/navigation']],
    ['cloud', cloud, cloud], ['store', store, store], ['training', workouts, workouts],
    ['health', ['GET ' + daily], ['GET /api/health/activities', 'GET ' + daily]],
  ]) assert.deepEqual([asks(tab, false), asks(tab, true)], [without, connected], tab);
});

test('a link of the page changes the address and opens its tab once', () => {
  const page = openAnswers(), kinds = [];
  for (const kind of ['pushState', 'replaceState']) { const go = history[kind]; history[kind] = (...entry) => { kinds.push(kind); go(...entry); }; }
  start();
  navigate('training', '');
  assert.deepEqual([location.pathname, state.tab, page.open()], ['/training', 'training', ['GET /api/workouts']]);
  navigate('mcp', '', null, true);
  assert.deepEqual(kinds, ['pushState', 'replaceState']);
});

test('what waits for the unplug is shown as the server describes it', async () => {
  const waiting = [
    {path: 'GARMIN/NewFiles/a.FIT', size: 1234, modified: '2027-01-01T17:43:57', what: 'Settings changes', from: 'garminctl', changes: ['alarm.time: 420 → 360', '<b>1</b> have the value already']},
    {path: 'GARMIN/NewFiles/<i>.gpx', size: 9, what: 'Course: <b>Loop</b>'},
  ];
  const page = openPage((method, url) => url === newFiles ? waiting : {entries: [], order: []});
  state.connected = true;
  await loadNewFiles();
  assert.deepEqual([page.asked(), page.element('#badge-pending').textContent], [['GET ' + newFiles, 'GET /api/apps/pending'], 2]);
  const list = page.element('#newfiles').children;
  const rows = list.map(({html}) => html.replace(/<button.*/, '').replace(/<(?!b>|i>|\/b>)[^>]+>/g, '|').replace(/\|+/g, '|'));
  assert.deepEqual(rows, [
    '|Settings changes, from garminctl|alarm.time: 420 → 360|&lt;b&gt;1&lt;/b&gt; have the value already|2027-01-01 17:43:57 · 1,234 B · |a.FIT|',
    '|Course: &lt;b&gt;Loop&lt;/b&gt;| · 9 B · |&lt;i&gt;.gpx|',
  ]);

  page.dialog.decide = () => 'ok';
  await list[1].querySelector('button').onclick();
  assert.equal(page.asked()[2], 'DELETE /api/file?path=GARMIN%2FNewFiles%2F%3Ci%3E.gpx');
});

test('an address names its item again, whatever characters the name has', () => {
  openPage();
  const names = ['Easy+', 'a/b', 'a\\b', '50% #1?', 'Zeit für'];
  assert.deepEqual(names.map(name => { setRoute('store', name); return parseRoute().item; }), names);
});

test('the open tab is filled again when a part of the page asks for it', () => {
  const page = openAnswers();
  start();
  state.tab = 'training';
  reloadTab();
  assert.deepEqual(page.open(), ['GET /api/workouts']);
});

test('health comes without the watch, its activities with it, and nothing is asked twice', async () => {
  const page = openAnswers(), table = page.element('#acts-table tbody');
  loadHealth();
  assert.deepEqual(page.open(), ['GET ' + daily]);
  assert.match(table.innerHTML, /Connect the watch to see its activities/);

  // The watch is found while Garmin Connect still answers.
  state.connected = true;
  loadHealth();
  assert.deepEqual(page.open(), ['GET ' + daily, 'GET /api/health/activities']);
  assert.match(table.innerHTML, /Loading…/);
  await page.answer(daily, [{date: '2026-12-01', steps: 100}]);
  assert.deepEqual(page.open(), ['GET /api/health/activities', 'GET ' + extras]);
  assert.match(page.element('#health-charts').innerHTML, /today 100/);

  // Unplugged, the list goes: its links would lead nowhere.
  state.connected = false;
  state.health.acts = {activities: []};
  resetWatchData();
  assert.match(table.innerHTML, /Connect the watch to see its activities/);
  loadHealth();
  assert.deepEqual([state.health.acts, page.open().length], [null, 2]);
});

test('a range chosen while another one loads is asked for once', async () => {
  const page = openAnswers();
  loadHealth();
  page.element('#health-days').value = '30';
  loadHealth();
  await page.answer(daily, []);
  loadHealth();
  assert.deepEqual(page.open(), ['GET /api/health/daily?days=30']);
});

test('after a sync health is read again, at once when it is shown', async () => {
  const page = openAnswers();
  const read = async () => { loadHealth(); await page.answer(daily, []); await page.answer(extras, {}); };
  await read();
  state.tab = 'files';
  healthChanged();
  assert.deepEqual([page.open(), state.health.extras], [[], null]);
  await read();
  state.tab = 'health';
  healthChanged();
  assert.deepEqual(page.open(), ['GET ' + daily]);
});

test('what health asked for before a sync is not shown after it', async () => {
  const page = openAnswers();
  state.tab = 'health';
  loadHealth();
  healthChanged();
  assert.deepEqual(page.open(), ['GET ' + daily, 'GET ' + daily]);
  await page.answer(daily, [{date: 'before the sync'}]);
  assert.equal(state.health.daily, null);
  await page.answer(daily, [{date: 'after the sync'}]);
  assert.deepEqual([state.health.daily, page.open()], [[{date: 'after the sync'}], ['GET ' + extras]]);

  state.tab = 'files';
  healthChanged();
  await page.answer(extras, {vo2max: 50});
  assert.deepEqual([state.health.extras, page.open()], [null, []]);
});

test('a finished sync lets health be read again, also when it failed in the end', async () => {
  // What the page says, whether health is forgotten and what is asked for.
  const poll = async (ask, url, job, connected = true) => {
    const page = openAnswers();
    Object.assign(state, {connected, connection: 1});
    state.health.daily = [];
    ask();
    await page.answer(url, job);
    return [page.element('#sync-status').textContent, state.health.daily === null, page.open()];
  };
  const sync = job => poll(pollSync, '/api/cloud/sync', job), read = ['GET /api/cloud/messages', 'GET ' + newFiles];
  const unplugged = {endedAt: '2026-12-01T10:00:00Z', error: 'watch disconnected', result: {upload: {uploaded: 3}}};
  assert.deepEqual(await sync(unplugged), ['Failed: watch disconnected', true, read]);
  assert.deepEqual(await sync(unplugged), ['Failed: watch disconnected', false, []]);
  assert.deepEqual(await sync({endedAt: '2026-12-01T10:05:00Z', error: 'not signed in'}), ['Failed: not signed in', false, []]);
  assert.deepEqual((await sync({endedAt: '2026-12-01T10:10:00Z', result: {}})).slice(1), [true, read]);

  assert.deepEqual(await poll(pollSync, '/api/cloud/sync', {...unplugged, endedAt: '2026-12-01T10:12:00Z'}, false), ['Failed: watch disconnected', true, []]); // the watch is left alone

  // On the watch; there, but Connect was not told; not there; not a file for the watch.
  const pulled = [{path: 'GARMIN/NewFiles/1.FIT'}, {path: 'GARMIN/NewFiles/2.FIT', error: 'HTTP 503'}, {error: 'too large'}, {skipped: 'unknown type'}];
  assert.match((await sync({endedAt: '2026-12-01T10:15:00Z', result: {pulled}}))[0], /: 1 item written to the watch$/);

  // The same after a plug-in, whose events the page sees in the status. Each is newer than the last.
  const after = (kind, at) => poll(pollStatus, '/api/status', {connected: true, connection: 1, auto: {events: [{at, kind, text: kind}]}});
  assert.deepEqual(await after('synced', '2999-12-01T10:00:00Z'), ['', true, ['GET ' + newFiles]]);
  assert.deepEqual(await after('error', '2999-12-01T10:05:00Z'), ['', true, ['GET ' + newFiles]]);
  assert.deepEqual(await after('plugged', '2999-12-01T10:10:00Z'), ['', false, []]);
});

test('settings saved in Garmin Connect are read again only from a watch that is there', async () => {
  for (const [connected, read] of [[true, ['GET /api/cloud/settings', 'GET /api/cloud/messages', 'GET ' + newFiles]], [false, []]]) {
    const page = openAnswers();
    state.connected = true;
    state.cloudPending.set('autoSyncSteps', 1);
    page.dialog.decide = () => 'ok';
    applyCloudChanges();
    await settled();
    state.connected = connected;
    await page.answer('/api/cloud/settings', {note: 'Saved.'});
    assert.deepEqual([page.open(), page.toasts()], [read, [['Saved.', 'warn']]]);
  }
});

test('a day can be chosen while the range is being read again', () => {
  const page = openAnswers();
  showDay('2026-12-01');
  state.health.daily = [];
  showDay('2026-12-02');
  assert.deepEqual(page.open(), ['GET /api/health/day?date=2026-12-01', 'GET /api/health/day?date=2026-12-02']);
  assert.match(page.element('#health-charts').innerHTML, /No health data available/);
});

test('health that could not be read is asked for again', async () => {
  const page = openAnswers();
  loadHealth();
  await page.fail(daily, 'not signed in to Garmin Connect', 401);
  assert.match(page.element('#health-charts').innerHTML, /not signed in to Garmin Connect \(sign in on the Garmin Connect tab\)/);
  loadHealth();
  assert.deepEqual(page.open(), ['GET ' + daily]);
});

test('a workout is saved in Connect without the watch, and sent when it is there', async () => {
  const unwritten = openAnswers();
  unwritten.element('#wk-spec').value = 'no JSON yet';
  loadWorkouts();
  assert.deepEqual(unwritten.open(), ['GET /api/workouts']);

  const written = {path: 'GARMIN/NewFiles/1.FIT'};
  // Returns whether a watch was looked for, what was asked and the last message.
  const save = async ({connected = false, pluggedIn = false, local = false}, note, pulled) => {
    const page = openAnswers(), buttons = () => [page.element('#wk-create').disabled, page.element('#wk-local').disabled];
    state.connected = connected;
    page.element('#wk-spec').value = '{"name":"Run"}';
    createWorkout(local);
    assert.deepEqual(buttons(), [true, true]);
    const looked = page.open().includes('POST /api/connect');
    if (looked) await (pluggedIn ? page.answer('/api/connect', {connection: 1, summary: {model: 'Watch'}}) : page.fail('/api/connect', 'no watch found'));
    const {spec, ...asked} = page.waiting.find(request => request.method === 'POST' && request.url === '/api/workouts').body;
    assert.deepEqual(spec, {name: 'Run'});
    await page.answer('/api/workouts', {note, pulled});
    assert.deepEqual(buttons(), [false, false]);
    return [looked, asked, page.toasts().at(-1)];
  };
  const sent = {send: true, local: false};
  assert.deepEqual(await save({}, 'Saved.'), [true, {send: false, local: false}, ['Saved. Connect the watch and use “Send to watch” to put it there.', 'warn']]);
  assert.deepEqual(await save({connected: true}, 'Saved and written.', [written]), [false, sent, ['Saved and written.', '']]);
  assert.deepEqual(await save({connected: true}, 'Saved, half written.', [written, {error: 'unplugged'}]), [false, sent, ['Saved, half written.', 'warn']]);
  assert.deepEqual(await save({connected: true}, 'Saved and queued.', null), [false, sent, ['Saved and queued.', 'warn']]);
  assert.deepEqual(await save({pluggedIn: true}, 'Saved and written.', [written]), [true, sent, ['Saved and written.', '']]); // nobody had opened it
  assert.deepEqual(await save({local: true}, 'Written.'), [false, {send: false, local: true}, ['Written.', '']]); // the route opens the watch
});

test('a sign-in and a sign-out forget the health of the account before', async () => {
  const page = openPage((method, url) => (url === '/api/cloud/status' ? {loggedIn: false} : url === '/api/cloud/login' ? {needsMfa: page.element('#login-email').value === 'mfa'} : {}));
  page.dialog.decide = () => 'ok';
  page.element('#mfa-code').focus = () => {};
  startCloud();
  const submitted = form => page.element(form).dispatch('submit', {preventDefault() {}});
  const forgets = async act => { Object.assign(state.health, {daily: [{date: '2026-12-31'}], selAct: 'connect:7', edited: true}); await act(); await settled(); return state.health.daily === null && state.health.selAct === null; };
  assert.equal(await forgets(() => submitted('#login-form')), true);
  page.element('#login-email').value = 'mfa';
  assert.equal(await forgets(() => submitted('#login-form')), false); // not signed in yet
  assert.equal(await forgets(() => submitted('#mfa-form')), true);
  assert.equal(await forgets(() => page.element('#btn-logout').onclick()), true);
  assert.match(page.element('#dlg-body').innerHTML, /Nothing on the watch changes\. Changes for Garmin Connect that you have not saved are lost\.<\/p>$/);
  await page.element('#btn-logout').onclick();
  assert.match(page.element('#dlg-body').innerHTML, /Nothing on the watch changes\.<\/p>$/);
  assert.deepEqual(page.toasts(), [['Signed in', ''], ['Signed in', '']]);

  const today = () => page.asked().filter(text => text === 'GET /api/health/daily?days=2').length;
  assert.equal(today(), 0);
  state.connected = true; // Overview shows the account only beside a watch
  await submitted('#mfa-form');
  await settled();
  assert.equal(today(), 1);
});

test('a lost request does not end the reading of the activities, a refusal does', async t => {
  t.mock.timers.enable({apis: ['setTimeout']});
  const activities = '/api/health/activities';
  for (const load of [loadActivities, loadRecentActs]) {
    const page = openAnswers();
    state.connected = true;
    load();
    await page.lose(activities);
    t.mock.timers.tick(3000);
    assert.deepEqual(page.open(), ['GET ' + activities]);
    await page.fail(activities, 'no watch connected', 503);
    t.mock.timers.tick(60000);
    assert.deepEqual(page.open(), []);
  }
});

test('the account tab claims nothing about a watch that nobody asked', async () => {
  const who = async status => {
    const page = openAnswers();
    loadCloud();
    await page.answer('/api/cloud/status', {loggedIn: true, email: 'a@example.com', ...status});
    return page.element('#cloud-who').innerHTML;
  };
  assert.equal(await who({}), 'Signed in as <b>a@example.com</b> <span class="hint"></span>');
  assert.equal(await who({deviceRegistered: false}), 'Signed in as <b>a@example.com</b> <span class="hint">· this watch is not on the account</span>');
  assert.equal(await who({deviceRegistered: true, deviceName: 'Watch', error: 'late'}), 'Signed in as <b>a@example.com</b> <span class="hint">· watch registered as “Watch” · late</span>');
});

test('a disconnected watch is left alone, and unsaved edits are asked about first', async () => {
  let status = {connected: true, connection: 1, summary: {model: 'Watch'}, auto: {enabled: false, events: []}};
  const page = openPage((method, url) => (url === '/api/status' ? status : {activities: [], entries: [], order: []})), button = page.element('#btn-disconnect');
  startConnection();
  await pollStatus();
  await settled();
  assert.deepEqual([state.connected, button.hidden, page.element('#btn-connect').textContent], [true, false, 'Reconnect']);
  state.pending.set('backlight', 1);
  page.dialog.decide = () => 'cancel';
  await button.onclick();
  assert.deepEqual([state.connected, page.dialog.title.textContent, page.asked().includes('POST /api/disconnect')], [true, 'Discard unsaved changes?', false]);

  page.dialog.decide = () => 'ok';
  await button.onclick();
  const asked = page.asked().length;
  // What their timers call, and what follows the work that the watch was busy with.
  for (const load of [loadRecentActs, loadActivities, loadNewFiles, loadSatellite, loadNavigation, loadMusic, readFolderAgain]) await load();
  assert.equal(page.element('#btn-connect').textContent, 'Connect watch');
  assert.deepEqual([state.connected, button.hidden, page.element('#conn-text').textContent, page.element('#hero-state .big').removed, page.asked().length - asked, page.toasts()], [false, true, 'Disconnected', true, 0, []]);

  status = {...status, connection: 2, auto: {enabled: true, events: []}}; // the server opens the watch by itself
  await pollStatus();
  assert.deepEqual([state.connected, button.hidden], [true, true]);
});

test('a status asked for before Disconnect does not connect the watch again', async () => {
  const page = openAnswers(), watch = {connected: true, connection: 1, summary: {model: 'Watch'}};
  startConnection();
  Object.assign(state, {connected: true, connection: 1});
  pollStatus();
  page.element('#btn-disconnect').onclick();
  await page.answer('/api/disconnect', {});
  await page.answer('/api/status', watch);
  assert.deepEqual([state.connected, page.element('#conn-text').textContent, page.open()], [false, 'Disconnected', []]);
});

test('a refused Disconnect says so and changes nothing', async () => {
  const page = openPage((method, url) => { if (url === '/api/disconnect') throw new Error('The watch is busy'); return []; });
  startConnection();
  Object.assign(state, {connected: true, connection: 1});
  state.pending.set('backlight', 1);
  page.dialog.decide = () => 'ok';
  await page.element('#btn-disconnect').onclick();
  assert.deepEqual([state.connected, state.pending.size, page.toasts()], [true, 1, [['Could not disconnect: The watch is busy', 'bad']]]);
});

test('nothing that the page shows of a watch stays when it leaves', async () => {
  const activity = {file: 'a.fit', sport: 'running'}, track = {title: 'Song', path: 'GARMIN/Music/a.mp3', folder: 'Music', size: 1};
  const answers = {
    '/api/health/activities': {total: 10, pending: 3, activities: [activity]}, '/api/health/activities/a.fit': {sport: 'running', points: []},
    '/api/files?path=GARMIN': [{name: 'Activity', dir: true}], '/api/decode?path=GARMIN%2Fa.fit': [], '/api/music': {tracks: [track], playlists: [], providers: [{name: 'App', version: 1, cacheBytes: 1}], bytes: 1},
    [newFiles]: [{path: 'GARMIN/NewFiles/a.FIT', size: 1, what: 'Course'}], '/api/apps/pending': {entries: [], order: []},
  };
  const page = openPage((method, url) => answers[url] ?? []);
  state.connected = true;
  await loadActivities(); await showActivity('a.fit'); await loadRecentActs(); await loadNewFiles(); await loadMusic(); await loadFiles('GARMIN', 'GARMIN/a.fit');
  await settled();
  page.element('#music-table tbody').children[0].querySelector('input').onchange({target: {checked: true}});
  const text = id => page.element(id).innerHTML.replace(/<[^>]+>/g, ''), hidden = id => page.element(id).hidden;
  const lists = ['#acts-table tbody', '#recent-acts', '#newfiles', '#music-table tbody', '#music-playlists', '#files-table tbody'];
  const rest = () => [page.element('#acts-sports').children.length, page.element('#acts-status').textContent, page.element('#music-status').textContent, page.element('#music-delete').disabled, ...['#act-detail', '#badge-pending', '#music-providers', '#decode-panel'].map(hidden)];
  assert.deepEqual(rest(), [2, 'Decoding 3 of 10 files from the watch…', '1 tracks · 1 B', false, false, false, false, false]);
  state.connected = false;
  resetWatchData();
  assert.deepEqual(lists.map(text), ['Connect the watch to see its activities.', 'Connect the watch to see its activities.', 'Connect the watch to see what waits for the unplug.', 'Connect the watch to list its music.', 'Connect the watch to list its playlists.', 'Connect the watch to see its files.']);
  assert.deepEqual([rest(), state.health.selAct], [[0, '', '', true, true, true, true, true], 'a.fit']);

  // The same watch again shows what the address names.
  Object.assign(state, {connected: true}).health.source = 'watch';
  const asked = page.asked().length;
  readFolderAgain(); // no folder is open yet
  await loadActivities(); await loadFiles('GARMIN', 'GARMIN/a.fit'); await settled();
  assert.deepEqual([page.element('#act-detail').hidden, page.asked().slice(asked)], [false, ['GET /api/health/activities', 'GET /api/health/activities/a.fit', 'GET /api/decode?path=GARMIN%2Fa.fit', 'GET /api/files?path=GARMIN']]);
  start();
  navigate('health', 'a.fit'); await settled(); // it is open already
  assert.equal(page.asked().filter(text => text.endsWith('/a.fit')).length, 2);
});

test('an address that names an activity of the watch waits for the watch', async () => {
  const page = openPage((method, url) => (url.startsWith('/api/health/daily') ? [] : url.endsWith('/a.fit') ? {sport: 'running', points: []} : {total: 1, pending: 0, activities: []})), box = page.element('#act-detail');
  start();
  Object.assign(state.health, {selAct: 'connect:7', shown: 'connect:7', source: 'connect'});
  navigate('health', 'a.fit');
  await settled();
  const asked = () => page.asked().filter(text => text.endsWith('/a.fit')).length;
  assert.deepEqual([box.hidden, asked(), state.health.source], [true, 0, 'watch']);
  state.connected = true;
  reloadTab();
  await settled();
  assert.deepEqual([box.hidden, asked()], [false, 1]);
});

for (const how of ['answer', 'fail']) {
  test(`what comes after the watch left is not shown: ${how}`, async () => {
    const page = openAnswers(), text = id => page.element(id).innerHTML.replace(/<[^>]+>/g, ''), activities = '/api/health/activities';
    state.connected = true;
    for (const load of [loadActivities, loadRecentActs, loadNewFiles, loadMusic, () => loadFiles('GARMIN'), () => showActivity('a.fit')]) load();
    Object.assign(state, {connected: false});
    resetWatchData();
    page.element('#act-detail').innerHTML = 'of the next watch';
    const all = {total: 1, pending: 0, activities: [{file: 'a.fit', sport: 'running'}]};
    for (const [url, value] of [[activities, all], [activities, all], [newFiles, [{path: 'a.FIT', size: 1, what: 'Course'}]], ...(how === 'fail' ? [] : [['/api/apps/pending', {entries: [], order: []}]]),
      ['/api/music', {tracks: [], playlists: [], bytes: 0}], ['/api/files?path=GARMIN', []], [activities + '/a.fit', {sport: 'running', points: []}]]) await page[how](url, how === 'fail' ? 'no watch' : value, 503);
    assert.deepEqual(['#acts-table tbody', '#recent-acts', '#newfiles', '#music-table tbody', '#files-table tbody', '#act-detail'].map(text),
      ['Connect the watch to see its activities.', 'Connect the watch to see its activities.', 'Connect the watch to see what waits for the unplug.', 'Connect the watch to list its music.', 'Connect the watch to see its files.', 'of the next watch']);
  });
}

test('what is opened without the watch waits for it, and what was done meanwhile stays when it is there', async () => {
  let status = {connected: true, connection: 1, summary: {model: 'Watch'}};
  const page = openPage((method, url) => (url === '/api/status' ? status : url === '/api/upkeep/crashes' ? {crashes: [], files: []} : url.startsWith('/api/health/daily') ? [] : {activities: [], entries: [], order: []}));
  startConnection(); startUpkeep();
  const section = page.element('#files-crashes'), shown = () => page.element('#files-crashes-list').innerHTML.replace(/<[^>]+>/g, '');
  await pollStatus();
  await page.element('#btn-disconnect').onclick();
  Object.assign(section, {open: true}).dispatch('toggle');
  Object.assign(page.element('#nav-status'), {textContent: 'a.gpx written.'});
  assert.equal(shown(), 'Connect the watch to see this.');
  status = {...status, connection: 2};
  await pollStatus(); await settled();
  assert.deepEqual([section.open, shown(), page.element('#nav-status').textContent], [true, 'The watch recorded no crashes.', 'a.gpx written.']);
});
