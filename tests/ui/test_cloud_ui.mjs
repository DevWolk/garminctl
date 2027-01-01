import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadCloud, pollSync} from '../../internal/ship/web/ui/cloud.js';
import {fmtTime} from '../../internal/ship/web/ui/format.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {openPage, settled} from './page.mjs';

const text = html => html.replace(/<[^>]+>/g, '|').replace(/\|+/g, '|');

test('what waits in Garmin Connect is named by its name, or by what it is', async () => {
  const messages = [
    {messageType: 'workouts', messageStatus: 'new', metaData: {messageName: '<Intervals>', fileType: 'FIT'}},
    {messageType: 'settings-change', messageStatus: 'acknowledged', metaData: {}},
  ];
  const page = openPage((method, url) => ({'/api/cloud/status': {loggedIn: true}, '/api/cloud/messages': messages})[url] ?? []);
  state.connected = true;
  await loadCloud(); await settled();
  assert.equal(text(page.element('#cloud-messages').innerHTML), '|&lt;Intervals&gt;|New|Workouts · FIT|Settings-change|Acknowledged|Settings-change|');
  assert.deepEqual([page.element('#badge-cloud').textContent, page.element('#badge-cloud').hidden], [1, false]);
});

test('the result of a sync counts what Garmin Connect had already and what came to the watch', async () => {
  const endedAt = '2026-12-31T18:05:00', upload = {uploaded: 1, duplicate: 2, failed: 0, skipped: 3};
  const sync = async (log, pulled) => {
    const page = openPage((method, url) => (url === '/api/cloud/sync' ? {log, endedAt, result: {upload, pulled}} : []));
    await pollSync(); await settled();
    return [text(page.element('#sync-log').innerHTML), page.element('#sync-status').textContent];
  };
  const done = `Done ${fmtTime(endedAt)}: uploaded 1, already in Connect 2, failed 0, unchanged 3; `, file = {path: 'GARMIN/NewFiles/a.fit'};
  assert.deepEqual(await sync(['a.fit: duplicate', 'b.fit: uploaded'], [file]), ['|b.fit: uploaded|1 file already in Garmin Connect|', done + '1 item written to the watch']);
  assert.deepEqual(await sync(['a.fit: duplicate', 'c.fit: duplicate'], [file, file]), ['|2 files already in Garmin Connect|', done + '2 items written to the watch']);
});
