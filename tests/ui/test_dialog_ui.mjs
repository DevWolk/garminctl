import {test} from 'node:test';
import assert from 'node:assert/strict';
import {applyAppChanges, selectApp} from '../../internal/ship/web/ui/apps.js';
import {refreshFromWatch, resetWatchData} from '../../internal/ship/web/ui/connection.js';
import {confirmDialog, promptDialog} from '../../internal/ship/web/ui/dialog.js';
import {start as startOverview} from '../../internal/ship/web/ui/overview.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {start as startTabs} from '../../internal/ship/web/ui/tabs.js';
import {openPage, settled} from './page.mjs';

const stateOf = async promise => Promise.race([promise, new Promise(done => setImmediate(() => done('pending')))]);

test('a second confirmation cancels the open one, and one answer reaches only its own request', async () => {
  const {dialog, element} = openPage();
  const save = confirmDialog({title: 'Save watch settings?', body: '<p>1 change</p>', ok: 'Save changes'});
  const discard = confirmDialog({title: 'Discard unsaved changes?', body: '<p>Not applied</p>', ok: 'Discard'});
  assert.equal(await stateOf(save), false);
  assert.equal(element('#dlg-title').textContent, 'Discard unsaved changes?');
  assert.equal(dialog.open, true);
  dialog.close('ok'); await settled();
  assert.equal(await discard, true);
});

test('a close queued before the dialog reopened does not answer the new request', async () => {
  const {dialog, element} = openPage();
  const first = confirmDialog({title: 'Remove app?', body: '', ok: 'Remove'});
  dialog.close('ok');
  const second = confirmDialog({title: 'Discard unsaved changes?', body: '', ok: 'Discard'});
  await settled();
  assert.equal(await stateOf(first), false);
  assert.equal(await stateOf(second), 'pending');
  dialog.close(); await settled();
  assert.equal(await second, false);
});

test('Escape after an accepted dialog does not reuse its answer', async () => {
  const {dialog, element} = openPage();
  const accepted = confirmDialog({title: 'Log weight?', body: '', ok: 'Log weight'});
  dialog.close('ok'); await settled();
  assert.equal(await accepted, true);
  const name = promptDialog('New playlist', 'Playlist name', 'My playlist', 'Create playlist');
  dialog.close(); await settled();
  assert.equal(await name, null);
  const confirmEscaped = confirmDialog({title: 'Delete?', body: '', ok: 'Delete'});
  dialog.close(); await settled();
  assert.equal(await confirmEscaped, false);
});

test('Enter in the prompt accepts the typed name, but not while an IME is composing', async () => {
  const {dialog, element} = openPage();
  const name = promptDialog('New playlist', 'Playlist name', 'My playlist', 'Create playlist');
  assert.equal(element('#dlg-ok').textContent, 'Create playlist');
  const [field] = element('#dlg-body').children, input = field.children[1];
  assert.equal(input.selected, true);
  input.value = '  Runs  ';
  let prevented = 0;
  input.dispatch('keydown', {key: 'Enter', isComposing: true, keyCode: 229, preventDefault: () => prevented++});
  await settled();
  assert.equal(dialog.open, true);
  input.dispatch('keydown', {key: 'Enter', isComposing: false, keyCode: 13, preventDefault: () => prevented++});
  await settled();
  assert.equal(prevented, 2);
  assert.equal(await name, 'Runs');
});

// A page with an unsaved change of the watch and one of an app.
function editedPage(answer) {
  const page = openPage(answer), app = {name: 'Easy+', fileName: 'EASY', typeName: 'watchface'};
  Object.assign(state, {connected: true, tab: 'apps', rows: [{}], apps: [app], app});
  state.updates.checkedAt = new Date();
  state.pending.set('s', {});
  state.appPending.set('k', {value: 1, label: 'Key', from: '0', to: '1'});
  page.element('#apps-list').innerHTML = 'stale';
  return page;
}

test('Cancel keeps the selected app, also when another one has its name', async () => {
  const page = editedPage(), app = state.app, twin = {...app, fileName: 'TWIN'}, other = {...app, name: 'Other', fileName: 'OTHER'};
  Object.assign(state, {apps: [app, twin, other], app: twin});
  page.dialog.decide = () => 'cancel';
  startTabs();
  await selectApp(other); await settled();
  assert.deepEqual([page.dialog.asked, state.app, location.pathname], [['Discard unsaved changes?'], twin, '/apps/TWIN']);

  startOverview();
  page.element('#hero-watch').onclick(); await settled();
  assert.deepEqual([page.dialog.asked.length, state.app], [1, twin]);
});

test('Reload asks before dropping unsaved edits and keeps them when declined', async () => {
  const page = editedPage();
  page.dialog.decide = () => 'cancel';
  await refreshFromWatch();
  assert.deepEqual([page.dialog.asked, page.requests], [['Discard unsaved changes?'], []]);
  assert.equal(state.appPending.size, 1);
  assert.equal(state.app.name, 'Easy+');
});

test('a failed reload is reported and keeps the edits and the selected app', async () => {
  const refresh = 'POST /api/refresh', status = 'GET /api/status?connect=1';
  for (const [failing, asked] of [[refresh, [refresh]], [status, [refresh, status]]]) {
    const page = editedPage((method, url) => { if (`${method} ${url}` === failing) throw new Error('watch busy'); return {}; });
    page.dialog.decide = () => 'ok';
    await refreshFromWatch();
    assert.deepEqual(page.asked(), asked);
    assert.deepEqual(page.toasts(), [['Could not reload from the watch: watch busy', 'bad']]);
    assert.deepEqual([state.pending.size, state.appPending.size, state.app.name], [1, 1, 'Easy+']);
  }
});

const reloaded = {connected: true, connection: 2, summary: {model: 'Watch B'}};

test('a reload empties the app panel so the app list and settings are read again', async () => {
  const page = editedPage((method, url) => url === '/api/status?connect=1' ? reloaded : []);
  page.dialog.decide = () => 'ok';
  let reloads = 0;
  window.addEventListener('reload-tab', () => { reloads++; });
  await refreshFromWatch();
  assert.equal(state.app, null);
  assert.equal(state.pending.size + state.appPending.size, 0);
  assert.equal(state.updates.checkedAt, null);
  assert.doesNotMatch(page.element('#apps-list').innerHTML, /stale/);
  assert.equal(page.element('#app-filter').hidden, true);
  assert.equal(reloads, 1);
  assert.deepEqual(page.toasts(), [['Reloaded from the watch', '']]);
});

test('Reload shows the watch that answers now, asks the store again and keeps the address', async () => {
  const page = openPage((method, url) => url === '/api/status?connect=1' ? reloaded : []);
  Object.assign(state, {connected: true, connection: 1, tab: 'apps'});
  page.goTo('/apps/Tracker');
  page.element('#devname').textContent = 'Watch A';
  Object.assign(state.store, {loaded: true, selected: 'store-id'}); // both name what the watch had installed
  await refreshFromWatch();
  assert.deepEqual([page.element('#devname').textContent, state.connection, state.store.loaded], ['Watch B', 2, false]);
  assert.deepEqual([page.asked().includes('GET /api/store/apps/store-id'), location.pathname], [true, '/apps/Tracker']);
});

test('a save confirmed after the watch data was reset writes nothing', async () => {
  const page = editedPage();
  page.dialog.decide = () => { resetWatchData(); return 'ok'; };
  await applyAppChanges();
  assert.deepEqual(page.requests, []);
  assert.match(page.toasts()[0][0], /Not saved/);
});
