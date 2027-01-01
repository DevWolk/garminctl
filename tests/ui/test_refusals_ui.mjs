import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadAppSettings} from '../../internal/ship/web/ui/apps.js';
import {loadCloud} from '../../internal/ship/web/ui/cloud.js';
import {loadToday} from '../../internal/ship/web/ui/overview.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {applySettings, settingRow} from '../../internal/ship/web/ui/settings.js';
import {openPage, settled} from './page.mjs';

const refusal = (status, text) => () => { throw Object.assign(new Error(text), {status}); };
const app = {name: 'Face', id: 'store-id', fileName: 'FACE', typeName: 'watch face'};

test('today asks for the sign-in only when nobody is signed in', async () => {
  for (const [status, shown] of [[401, /Sign in to Garmin Connect to view daily health/], [500, /Garmin answered HTTP 502/]]) {
    const page = openPage(refusal(status, 'Garmin answered HTTP 502'));
    await loadToday();
    assert.match(page.element('#today').innerHTML, shown);
  }
});

test('an app without a settings file says so, any other failure is shown', async () => {
  const missing = openPage(refusal(404, 'read GARMIN/Apps/SETTINGS/FACE.SET: not found'));
  await loadAppSettings(app);
  assert.equal(missing.element('#app-notice').textContent, 'No settings file found for Face.');
  const failed = openPage(refusal(500, 'watch disconnected'));
  await loadAppSettings(app);
  assert.match(failed.element('#app-groups').innerHTML, /watch disconnected/);
  assert.equal(failed.element('#app-notice').hidden, true);
});

test('saving a setting that Garmin Connect manages too is a warning', async () => {
  for (const [managedByConnect, kind] of [[true, 'warn'], [undefined, '']]) {
    const page = openPage(() => ({note: 'Unplug the watch.'}));
    page.dialog.decide = () => 'ok';
    const row = settingRow({mesg: 'userProfile', mesgNum: 3, index: 0, field: 'weight', fieldNum: 4, value: 5, known: true, managedByConnect}, false);
    const control = row.querySelector('[data-key]');
    control.value = '7';
    control.dispatch('change');
    await applySettings();
    assert.deepEqual(page.toasts(), [['Unplug the watch.', kind]]);
  }
});

// What the server says about an emptied number of the watch settings, after the name of the field.
const noNumber = name => [`${name}: cannot parse &quot;&quot;`, 'bad'];

test('an emptied number of an app is refused when the typing is over, and nothing waits to be saved', async () => {
  const page = openPage((method, url) => { if (url.endsWith('/schema')) throw new Error('no answer'); return {items: [{key: 'RefreshMinutes', value: 30}]}; });
  await loadAppSettings(app);
  const control = page.element('#app-groups').children[0].querySelector('.rows').children[0].querySelector('[data-key]');
  const type = value => { control.value = value; control.dispatch('input'); return [...state.appPending.values()].map(change => change.value); };
  assert.deepEqual([type('45'), type(''), page.toasts()], [[45], [], []]);
  control.dispatch('change');
  assert.deepEqual([state.appPending.size, page.toasts()], [0, [noNumber('Refresh minutes')]]);

  assert.deepEqual(type('0'), [0]);
  control.dispatch('change');
  assert.equal(page.toasts().length, 1);
});

test('an emptied number of the Connect settings is refused, and nothing waits to be saved', async () => {
  const answers = {'/api/cloud/status': {loggedIn: true}, '/api/cloud/settings': [{key: 'autoSyncSteps', value: 2000, type: 'number'}]};
  const page = openPage((method, url) => answers[url] ?? []);
  state.connected = true;
  await loadCloud(); await settled();
  const [control] = page.element('#cloud-settings').children[0].querySelector('.control').children;
  const change = value => { control.value = value; control.dispatch('change'); return [...state.cloudPending]; };
  assert.deepEqual([change('3000'), page.toasts()], [[['autoSyncSteps', 3000]], []]);
  assert.deepEqual([change(''), page.toasts()], [[], [noNumber('Auto sync steps')]]);
  assert.deepEqual([change('0'), page.toasts().length], [[['autoSyncSteps', 0]], 1]);
});
