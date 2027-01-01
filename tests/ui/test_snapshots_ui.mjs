import {test} from 'node:test';
import assert from 'node:assert/strict';
import {state} from '../../internal/ship/web/ui/page.js';
import {settingRow} from '../../internal/ship/web/ui/settings.js';
import {start} from '../../internal/ship/web/ui/snapshots.js';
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

test('each saved change says what became of it, with the names of the field', async () => {
  const change = (status, more) => ({mesg: '2', field: '36', mesgNum: 2, fieldNum: 36, value: '1', current: 0, status, ...more});
  const page = openPage(() => ({note: 'Some <changes> wait.', plans: [{applied: '2026-12-31T10:00:00Z', changes: [
    change('applied'), change('not applied'), change('pending', {mesg: 'alarm', field: 'enabled', mesgNum: 222, fieldNum: 2, index: 1, value: 'on'}), change('replaced', {value: 'keyAndMessages', fieldNum: 12, field: '12', current: 'manual'}),
  ]}]}));
  state.rows = [{mesg: 'deviceSettings', mesgNum: 2, field: 'moveAlertEnabled', fieldNum: 36, type: 'bool'}, {mesg: 'deviceSettings', mesgNum: 2, field: 'backlightMode', fieldNum: 12}];
  const shown = await open(page, '#settings-verify');
  assert.match(shown(), /^\|Some &lt;changes&gt; wait\.\|Saved .*?\|Watch · Move alert enabled\|On\|Applied\|Watch · Move alert enabled\|On\|Not applied\|now Off\|Alarms · 2\. Enabled\|On\|Pending\|Watch · Backlight mode\|Key and messages\|Replaced\|now Manual\|$/);
});

test('a snapshot is saved and two sides are compared', async () => {
  let snapshots = [], diff = {files: [], fields: []};
  const page = openPage((method, url) => {
    if (method === 'POST') { const saved = {id: 'b', created: '2026-12-31T10:00:00Z', files: [{}, {}]}; snapshots = [saved, ...snapshots]; return saved; }
    return url.includes('/diff') ? diff : {snapshots};
  });
  const shown = await open(page, '#settings-snapshots');
  assert.match(shown(), /\|Save a snapshot\|No snapshots yet\.\|$/);
  await page.element('#snapshot-save').onclick();
  await settled();
  assert.deepEqual(page.toasts(), [['Snapshot of 2 files saved', '']]);
  assert.match(shown(), /\|Compare\|[^|]* · 2 files\|with\|the watch now\|[^|]* · 2 files\|Compare\|$/);

  Object.assign(page.element('#diff-from'), {value: 'b'});
  Object.assign(page.element('#diff-to'), {value: 'watch'});
  const compared = async () => { await page.element('#diff-run').onclick(); return plain(page.element('#diff').innerHTML); };
  assert.equal(await compared(), '|Nothing changed.|');
  assert.equal(page.asked().at(-1), 'GET /api/settings/diff?from=b&to=watch');
  diff = {files: [{path: 'GARMIN/Settings/Settings.fit', change: 'changed', beforeBytes: 1000, afterBytes: 1010}, {path: 'GARMIN/Apps/OUT.BIN', change: 'added'}], fields: [{file: 'GARMIN/Settings/Settings.fit', mesg: 'alarm', index: 1, field: 'time', element: 0, change: 'changed', before: null, after: 420}]};
  assert.equal(await compared(), '|GARMIN/Settings/Settings.fit|1,000 → 1,010 B|GARMIN/Apps/OUT.BIN|added|Setting|Before|After|File|Alarms · 2. Time [1]|–|420|Settings.fit|');
});

test('an undocumented field with named values opens its list once it is asked for', async () => {
  const page = openPage(() => [{num: 9, options: ['x']}, {num: 11, options: ['off', 'tone']}]);
  const field = {mesg: 'deviceSettings', mesgNum: 2, index: 0, field: 'alertTones', fieldNum: 11, known: false, confidence: 'inferred', raw: 0, value: 0, meaning: 'off'};
  const row = settingRow(field);
  assert.match(row.html, /off<\/span><button[^>]*aria-label="Change Alert tones"/);
  for (const more of [{meaning: undefined}, {raw: [0, 0]}]) assert.doesNotMatch(settingRow({...field, ...more}).html, /<button/);
  await row.querySelector('button').onclick();
  assert.deepEqual(page.asked(), ['GET /api/schema?mesg=2']);
  assert.match(row.replaced.html, /undocumented.*<select[^>]*aria-label="Alert tones">.*<option value="off" selected>Off<\/option><option value="tone" >Tone</s);
  const list = row.replaced.querySelector('[data-key]');
  Object.assign(list, {tagName: 'SELECT', value: 'tone'}).dispatch('change');
  assert.deepEqual([...state.pending.values()].map(({mesg, field: name, value, from, to}) => [mesg, name, value, from, to]), [['2', '11', 'tone', 'Off', 'Tone']]);
});
