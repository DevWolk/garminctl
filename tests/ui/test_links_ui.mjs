import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {loadActivities} from '../../internal/ship/web/ui/activities.js';
import {loadAppSettings} from '../../internal/ship/web/ui/apps.js';
import {loadCloud} from '../../internal/ship/web/ui/cloud.js';
import {loadFiles, start as startFiles} from '../../internal/ship/web/ui/files.js';
import {showDay, start as startHealth} from '../../internal/ship/web/ui/health.js';
import {loadMusic} from '../../internal/ship/web/ui/music.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {settingRow} from '../../internal/ship/web/ui/settings.js';
import {start} from '../../internal/ship/web/ui/tabs.js';
import {clickLink, openPage, settled} from './page.mjs';

const index = readFileSync(new URL('../../internal/ship/web/ui/index.html', import.meta.url), 'utf8');

test('every control of the page has a name, and a file can be chosen with the keyboard', () => {
  const outside = index.replace(/<label(?![^>]* for=)[^>]*>.*?<\/label>/gs, '');
  const labelled = new Set(Array.from(index.matchAll(/<label for="([^"]+)"/g), ([, id]) => id));
  const nameless = Array.from(outside.matchAll(/<(?:input|select|textarea)[^>]*>/g), ([tag]) => tag)
    .filter(tag => !/aria-label=/.test(tag) && !labelled.has(tag.match(/id="([^"]+)"/)?.[1]));
  assert.deepEqual(nameless, []);
  assert.deepEqual(index.match(/<input type="file"[^>]* hidden/g), null);
});

test('a number, a list and a switch of the watch settings say what they set', () => {
  openPage();
  const row = more => settingRow({mesg: 'deviceSettings', mesgNum: 2, index: 0, field: 'utcOffset', fieldNum: 1, known: true, raw: 1, value: 1, ...more}, true).html;
  for (const html of [row({}), row({options: ['off', 'on'], value: 'on'}), row({type: 'bool'})]) assert.match(html, /<(input|select)[^>]* aria-label="1\. UTC offset"/);
});

test('a documented setting shows its unit and note, and any other one that it is not documented', () => {
  openPage();
  const meta = more => settingRow({mesg: 'deviceSettings', mesgNum: 2, index: 0, field: 'utcOffset', fieldNum: 1, raw: 1, value: 1, ...more}, false).html.match(/<div class="meta">(.*?)<\/div>/)[1].replace(/<[^>]+>/g, '');
  assert.deepEqual([meta({known: true, units: 's', note: 'From GPS.'}), meta({known: true}), meta({note: 'Seen.'}), meta({})], ['s · From GPS.', '', 'Undocumented. Seen.', 'Undocumented.']);
});

test('the controls that are made for a list say what they set', async () => {
  const names = html => Array.from(html.matchAll(/<(?:input|select|textarea)[^>]*>/g), ([tag]) => tag.match(/aria-label="(.*?)"/)?.[1]);
  const page = openPage((method, url) => (url.endsWith('/settings') && url.startsWith('/api/apps') ? {items: [{key: 'RefreshMinutes', value: 30}, {key: 'ShowSteps', value: true}, {key: 'City', value: 'Kyiv'}]}
    : url.endsWith('/schema') ? null : url === '/api/cloud/settings' ? [{key: 'autoSyncSteps', value: 2000, type: 'number'}]
      : url === '/api/cloud/status' ? {loggedIn: true} : url === '/api/music' ? {tracks: [{title: '<Song>', path: 'a.mp3', folder: 'Music', size: 1}], playlists: [], bytes: 1} : []));
  state.connected = true;
  await loadAppSettings({name: 'Face', fileName: 'FACE', typeName: 'watchface'});
  await loadCloud(); await loadMusic(); await settled();
  const rows = page.element('#app-groups').children.flatMap(group => group.querySelector('.rows').children);
  assert.deepEqual(rows.map(row => row.querySelector('[data-key]').attributes), [['aria-label=Refresh minutes'], ['aria-label=Show steps'], ['aria-label=City']]);
  const [control] = page.element('#cloud-settings').children[0].querySelector('.control').children;
  assert.deepEqual(control.attributes, ['aria-label=Auto sync steps']);
  assert.deepEqual(names(page.element('#music-table tbody').children[0].html), ['Select &lt;Song&gt;']);
});

test('a folder, a file and an activity are links that open here', async () => {
  const page = openPage((method, url) => url.startsWith('/api/activities') ? {total: 1, pending: 0, activities: [{file: 'a b.fit', sport: 'running'}]}
    : [{name: 'Activity', dir: true}, {name: 'Device.fit', size: 1}]);
  state.connected = true;
  await loadFiles('GARMIN');
  const [folder, file] = page.element('#files-table tbody').children.map(row => row.innerHTML);
  assert.match(folder, /<a href="\/files\/GARMIN\/Activity">Activity\//);
  assert.match(file, /href="\/files\/GARMIN\/Device\.fit\?view=decode" aria-label="Decode Device\.fit"/);
  assert.match(page.element('#crumbs').innerHTML, /^<a href="\/files">Watch<\/a>.*<a href="\/files\/GARMIN">GARMIN<\/a>$/);
  await loadActivities();
  assert.match(page.element('#acts-table tbody').innerHTML, /<a href="\/health\/a%20b\.fit">a b\.fit<\/a>/);

  start();
  assert.equal(clickLink('/files/GARMIN/Activity'), false);
  assert.deepEqual([state.tab, state.path], ['files', 'GARMIN/Activity']);
  assert.deepEqual(document.querySelectorAll('.nav-item[data-tab]').filter(item => item.attributes.at(-1) === 'aria-current=page').map(item => item.dataset.tab), ['files']);
  for (const key of ['ctrlKey', 'metaKey', 'shiftKey', 'altKey']) assert.equal(clickLink('/files/Music', {[key]: true}), true, key);
  assert.equal(clickLink('/api/file?path=a'), true);
  assert.equal(state.path, 'GARMIN/Activity');
});

test('the decoded file leads back to its folder, and a deleted one is not read again', async () => {
  const page = openPage((method, url) => (url.startsWith('/api/files') ? [{name: 'a.fit', size: 1}] : []));
  state.connected = true;
  page.dialog.decide = () => 'ok';
  await loadFiles('GARMIN/Activity', 'GARMIN/Activity/a.fit');
  assert.deepEqual([page.element('#decode-close').href, page.element('#decode-panel').hidden], ['/files/GARMIN/Activity', false]);
  await page.element('#files-table tbody').children[0].querySelector('button').onclick();
  await settled();
  assert.deepEqual(page.asked().slice(2), ['DELETE /api/file?path=GARMIN%2FActivity%2Fa.fit', 'GET /api/files?path=GARMIN%2FActivity']);
  assert.deepEqual([page.element('#decode-panel').hidden, location.pathname], [true, '/files/GARMIN/Activity']);
});

test('the order of a folder is changed with a button and told', async () => {
  const page = openPage(() => [{name: 'a', size: 1}, {name: 'b', size: 2000, modified: '2026-12-31T18:05:00'}]);
  await loadFiles('');
  startFiles();
  assert.deepEqual(page.element('#files-table tbody').children.map(row => [...row.innerHTML.matchAll(/<(?:div|td) class="(?:num|when|muted line)"(?: title="(.*?)")?>(.*?)</g)].map(m => m.slice(1).filter(Boolean).join(' '))), [['', '1 byte 1 B', ''], ['Dec 31, 2026, 6:05 PM', '2,000 bytes 2 kB', 'Dec 31, 2026, 6:05 PM']]);
  const heads = document.querySelectorAll('#files-table th[data-sort]'), names = () => page.element('#files-table tbody').children.map(row => row.innerHTML.match(/<td class="long">(.*?)</)[1]);
  assert.deepEqual(names(), ['a', 'b']);
  heads[1].querySelector('button').onclick();
  assert.deepEqual([names(), heads.map(head => head.attributes.at(-1))], [['b', 'a'], ['aria-sort=none', 'aria-sort=descending', 'aria-sort=none']]);
});

test('a day can be chosen without the charts', async () => {
  const page = openPage(() => ({samples: {}}));
  startHealth();
  const day = page.element('#health-day');
  day.value = '2026-12-01';
  day.dispatch('change');
  day.value = '';
  day.dispatch('change'); // emptied
  Object.assign(day, {value: '0002-12-01', validity: {valid: false}}).dispatch('change'); // the year is still being typed
  day.validity = {valid: true};
  await settled();
  assert.deepEqual(page.asked(), ['GET /api/health/day?date=2026-12-01']);
  showDay('2026-12-02');
  assert.equal(day.value, '2026-12-02');
});
