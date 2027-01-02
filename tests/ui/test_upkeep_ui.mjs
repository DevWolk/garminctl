import {test} from 'node:test';
import assert from 'node:assert/strict';
import {resetWatchData} from '../../internal/ship/web/ui/connection.js';
import {loadFiles} from '../../internal/ship/web/ui/files.js';
import {fmtDate, fmtTime} from '../../internal/ship/web/ui/format.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {loadSatellite, start} from '../../internal/ship/web/ui/upkeep.js';
import {openAnswers, openPage, settled} from './page.mjs';

const plain = html => html.replace(/<[^>]+>/g, '|').replace(/[|\s]*\|[|\s]*/g, '|');
async function open(page, id) {
  state.connected = true;
  start();
  const section = page.element(id);
  section.open = true;
  section.dispatch('toggle');
  await settled();
  return () => plain(page.element(id + '-list').innerHTML);
}
const dump = more => ({path: 'GARMIN/Debug/dump/RAM.zip', size: 3000000, removable: false, ...more});
const storage = more => ({capacityBytes: 4e9, freeBytes: 2.5e9, kinds: [{kind: 'activities', bytes: 2e6, files: 3, folders: ['GARMIN/Activity']}, {kind: 'system', bytes: 1e9, files: 0}], dumps: [], removableBytes: 0, ...more});

test('the storage is shown by kind, and old memory dumps go only after a yes', async () => {
  let answer = storage({dumps: [dump(), dump({path: 'GARMIN/Debug/dump/old.zip', size: 2000000, removable: true})], removableBytes: 2e6});
  const page = openPage(method => (method === 'POST' ? {freedBytes: 2e6, copiedTo: '/home/a/dumps', removed: [], kept: [], notes: ['one was kept']} : answer));
  const shown = await open(page, '#files-storage'), button = () => page.element('#files-storage-list').children.find(child => child.html.startsWith('<button'));
  assert.equal(shown(), '|2.50 GB free of 4.00 GB|Kind|Size|Files|Folders|Activities|2.0 MB|3|GARMIN/Activity|System|1.00 GB|2 memory dumps of 5.0 MB from crashes.|Delete 1 old memory dump (2.0 MB)|');
  page.dialog.decide = () => 'cancel';
  await button().onclick();
  assert.deepEqual([page.asked().length, page.dialog.title.textContent], [1, 'Delete 1 old memory dump from the watch?']);
  assert.match(page.element('#dlg-body').innerHTML, /old\.zip.*copied to this computer first\. The newest dump stays/s);

  answer = storage({dumps: [dump()]});
  page.dialog.decide = () => 'ok';
  await button().onclick();
  assert.deepEqual(page.asked().slice(1), ['POST /api/upkeep/free-space', 'GET /api/upkeep/storage']);
  assert.match(shown(), /^\|Freed 2\.0 MB\. The copies are in \/home\/a\/dumps\.\|one was kept\|2\.50 GB/);
  assert.equal(button(), undefined);
});

const removable = () => storage({dumps: [dump({path: 'GARMIN/Debug/dump/old.zip', size: 2000000, removable: true})], removableBytes: 2e6});
const freeButton = page => page.element('#files-storage-list').children.find(child => child.html.startsWith('<button'));

test('after the dumps the crashes and the open folder are read again, and a refusal is said', async () => {
  let refused = true;
  const page = openPage((method, url) => {
    if (method === 'POST') { if (refused) throw new Error('no <space>'); return {freedBytes: 2e6, notes: []}; }
    return url.startsWith('/api/files') ? [] : url.endsWith('/crashes') ? {crashes: [], files: []} : removable();
  });
  page.dialog.decide = () => 'ok';
  const shown = await open(page, '#files-storage');
  await open(page, '#files-crashes');
  await loadFiles('GARMIN/Debug');
  await freeButton(page).onclick();
  assert.match(shown(), /^\|no &lt;space&gt;\|/);
  refused = false;
  const asked = page.asked().length;
  await freeButton(page).onclick();
  await settled();
  assert.deepEqual(page.asked().slice(asked), ['POST /api/upkeep/free-space', 'GET /api/upkeep/storage', 'GET /api/upkeep/crashes', 'GET /api/files?path=GARMIN%2FDebug']);
  assert.match(shown(), /^\|Freed 2\.0 MB\.\|/);
});

test('a question that outlives the watch does nothing and says so, and work that does says how it ended', async () => {
  const page = openAnswers(), gone = ['Nothing was deleted: the watch was disconnected.', 'warn'];
  await open(page, '#files-storage');
  await page.answer('/api/upkeep/storage', removable());
  const free = freeButton(page).onclick();
  resetWatchData();
  page.dialog.close('ok');
  await free; await settled();
  assert.deepEqual([page.toasts(), page.open(), page.element('#files-storage').open], [[gone], [], false]);

  await open(page, '#files-storage');
  await page.answer('/api/upkeep/storage', removable());
  page.dialog.decide = () => 'ok';
  freeButton(page).onclick();
  await settled();
  resetWatchData();
  await page.fail('/api/upkeep/free-space', 'watch disconnected', 503);
  assert.deepEqual([page.toasts(), page.open(), page.element('#files-storage-list').innerHTML], [[gone, ['watch disconnected', 'warn']], [], '']);
});

test('the crashes are listed with a link to their files, and none is said', async () => {
  let answer = {crashes: [{time: '2026-12-31T10:00:00Z', cause: '<Assert>', softwareVersion: '12.34', count: 2}, {cause: 'unknown', count: 1}], files: [{}, {}], notes: ['a log was too large']};
  const page = openPage(() => answer);
  const shown = await open(page, '#files-crashes');
  assert.match(shown(), /\|&lt;Assert&gt;\|12\.34\|2\|–\|unknown\|1\|2 files in\|GARMIN\/Debug\|\.\|a log was too large\|$/);
  assert.match(page.element('#files-crashes-list').innerHTML, /<a href="\/files\/GARMIN\/Debug">/);
  answer = {crashes: [], files: []};
  const empty = openPage(() => answer);
  assert.equal((await open(empty, '#files-crashes'))(), '|The watch recorded no crashes.|');
});

test('satellite data is updated after a yes, and not while Garmin asks to wait', async () => {
  const status = more => ({files: [{name: 'GPE.bin', size: 90000, created: '2026-12-01T00:00:00Z', outdated: true}], updatable: ['GPE.bin'], note: 'An update downloads.', ...more});
  let answer = status(), sent = {note: 'The watch reads it.', files: [{changed: true}]};
  const page = openPage(method => (method === 'POST' ? sent : answer)), button = page.element('#satellite-update');
  state.connected = true;
  await loadSatellite();
  assert.deepEqual([plain(page.element('#satellite-list').innerHTML), page.element('#satellite-note').textContent, button.hidden, button.disabled], [`|GPE.bin|Out of date|90 kB · made ${fmtDate('2026-12-01T00:00:00Z')}|`, 'An update downloads.', false, false]);
  const press = async decision => { page.dialog.decide = () => decision; await button.onclick(); await settled(); return page.toasts().at(-1); };
  assert.equal(await press('cancel'), undefined);
  assert.deepEqual(await press('ok'), ['Satellite data written. The watch reads it.', '']);
  sent = {files: [{changed: false}]};
  assert.deepEqual(await press('ok'), ['The watch already has the newest satellite data.', '']);

  const until = '2026-12-31T10:00:00Z';
  answer = status({blockedUntil: until, files: [{name: 'GPE.bin', size: 90000, created: until}]});
  await loadSatellite();
  assert.deepEqual([button.disabled, page.element('#satellite-note').textContent], [true, `An update downloads. Garmin asked to wait until ${fmtTime(until)}.`]);
  assert.equal(plain(page.element('#satellite-list').innerHTML), `|GPE.bin|90 kB · made ${fmtDate(until)} · up to date|`);
  answer = status({files: [], updatable: []});
  await loadSatellite();
  assert.deepEqual([button.hidden, plain(page.element('#satellite-list').innerHTML)], [true, '|No satellite data file on the watch.|']);
});

test('the satellite data of a watch that left is not shown, and its update leaves no work on the page', async () => {
  const page = openAnswers(), satellite = '/api/upkeep/satellite', note = page.element('#satellite-note'), button = page.element('#satellite-update'), list = () => plain(page.element('#satellite-list').innerHTML);
  const files = {files: [{name: 'GPE.bin', size: 90000}], updatable: ['GPE.bin'], note: 'An update downloads.'}, none = ['|Connect the watch to see its satellite data.|', 'Helps the watch find its position faster.', true];
  const shown = () => [list(), note.textContent, button.hidden];
  state.connected = true;
  loadSatellite();
  resetWatchData();
  await page.answer(satellite, files);
  assert.deepEqual(shown(), none);

  loadSatellite();
  await page.answer(satellite, files);
  page.dialog.decide = () => 'ok';
  button.onclick();
  await settled();
  assert.deepEqual([note.textContent, button.disabled, page.open()], ['Downloading from Garmin…', true, ['POST ' + satellite]]);
  state.connected = false;
  resetWatchData();
  await page.fail(satellite, 'watch disconnected', 503);
  assert.deepEqual([shown(), page.open(), page.toasts()], [none, [], [['watch disconnected', 'bad']]]);

  state.connected = true;
  loadSatellite();
  await page.answer(satellite, files);
  page.dialog.decide = null;
  const question = button.onclick();
  state.connected = false;
  resetWatchData();
  page.dialog.close('ok');
  await question;
  assert.deepEqual([shown(), page.open(), page.toasts().at(-1)], [none, [], ['Not updated: the watch was disconnected.', 'warn']]);
});
