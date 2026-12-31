import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadAppSettings} from '../../internal/ship/web/ui/apps.js';
import {loadToday} from '../../internal/ship/web/ui/overview.js';
import {applySettings, settingRow} from '../../internal/ship/web/ui/settings.js';
import {openPage} from './page.mjs';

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
