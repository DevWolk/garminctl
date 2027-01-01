import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadSatellite, start} from '../../internal/ship/web/ui/upkeep.js';
import {openPage, settled} from './page.mjs';

const plain = html => html.replace(/<[^>]+>/g, '|').replace(/[|\s]*\|[|\s]*/g, '|');
async function open(page, id) {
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
  await loadSatellite();
  assert.deepEqual([plain(page.element('#satellite-list').innerHTML), page.element('#satellite-note').textContent, button.hidden, button.disabled], ['|GPE.bin|Out of date|90 kB · made 2026-12-01|', 'An update downloads.', false, false]);
  const press = async decision => { page.dialog.decide = () => decision; await button.onclick(); await settled(); return page.toasts().at(-1); };
  assert.equal(await press('cancel'), undefined);
  assert.deepEqual(await press('ok'), ['Satellite data written. The watch reads it.', '']);
  sent = {files: [{changed: false}]};
  assert.deepEqual(await press('ok'), ['The watch already has the newest satellite data.', '']);

  answer = status({blockedUntil: '2026-12-31T10:00:00Z'});
  await loadSatellite();
  assert.deepEqual([button.disabled, /An update downloads\. Garmin asked to wait until /.test(page.element('#satellite-note').textContent)], [true, true]);
  answer = status({files: [], updatable: []});
  await loadSatellite();
  assert.deepEqual([button.hidden, plain(page.element('#satellite-list').innerHTML)], [true, '|No satellite data file on the watch.|']);
});
