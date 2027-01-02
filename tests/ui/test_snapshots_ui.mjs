import {test} from 'node:test';
import assert from 'node:assert/strict';
import {state} from '../../internal/ship/web/ui/page.js';
import {applySettings, settingRow} from '../../internal/ship/web/ui/settings.js';
import {start} from '../../internal/ship/web/ui/snapshots.js';
import {Element, openAnswers, openPage, settled} from './page.mjs';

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

test('each saved change says what became of it, with the names of the field', async () => {
  const change = (status, more) => ({mesg: 'deviceSettings', field: 'moveAlertEnabled', value: true, current: false, status, ...more});
  const page = openPage(() => ({note: 'Some <changes> wait.', plans: [{applied: '2026-12-31T10:00:00Z', changes: [
    change('applied'), change('not applied'), change('pending', {mesg: 'alarm', field: 'enabled', index: 1, current: null}), change('replaced', {value: 'keyAndMessages', field: 'backlightMode', current: 'manual'}),
    change('not applied', {field: 'showPace', arrayIndex: 2, value: 1, current: null}),
  ]}]}));
  const shown = await open(page, '#settings-verify');
  assert.match(shown(), /^\|Some &lt;changes&gt; wait\.\|Saved .*?\|Watch · Move alert enabled\|On\|Applied\|Watch · Move alert enabled\|On\|Not applied\|now Off\|Alarms · 2\. Enabled\|On\|Pending\|Watch · Backlight mode\|Key and messages\|Replaced\|now Manual\|Watch · Show pace \[3\]\|1\|Not applied\|now no value\|$/);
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
  diff = {files: [{path: 'GARMIN/Settings/Settings.fit', change: 'changed', beforeBytes: 1000, afterBytes: 1010}, {path: 'GARMIN/Apps/OUT.BIN', change: 'added'}], fields: [{file: 'GARMIN/Settings/Settings.fit', mesg: 'alarm', index: 1, field: 'time', element: 0, change: 'changed', before: null, after: 420}, {file: 'GARMIN/Settings/Settings.fit', mesg: 'alarm', index: 1, field: 'enabled', change: 'changed', before: false, after: true}]};
  assert.equal(await compared(), '|GARMIN/Settings/Settings.fit|1,000 → 1,010 B|GARMIN/Apps/OUT.BIN|added|Setting|Before|After|File|Alarms · 2. Time [1]|no value|420|Settings.fit|Alarms · 2. Enabled|Off|On|Settings.fit|');
});

test('what runs is not started twice, and a refusal is said', async () => {
  const page = openAnswers(), saved = {id: 'b', created: '2026-12-31T10:00:00Z', files: [{}]}, list = '/api/settings/snapshots';
  const shown = await open(page, '#settings-snapshots');
  await page.answer(list, {snapshots: [saved]});
  assert.match(shown(), / · 1 file\|/);
  for (const [id, url] of [['#snapshot-save', list], ['#diff-run', '/api/settings/diff?from=&to=']]) {
    page.element(id).onclick();
    assert.equal(page.element(id).disabled, true, id);
    await page.fail(url, 'No <watch>');
    assert.equal(page.element(id).disabled, false, id);
  }
  assert.deepEqual([page.toasts(), plain(page.element('#diff').innerHTML)], [[['No &lt;watch&gt;', 'bad']], '|No &lt;watch&gt;|']);
});

test('the saved changes are read again after another change is saved, when they are on the page', async () => {
  const page = openPage((method, url) => (method === 'POST' ? {note: 'Unplug the watch.'} : url === '/api/files/pending' ? [] : {plans: [], entries: [], order: []}));
  page.dialog.decide = () => 'ok';
  const reads = async () => { await applySettings(); await settled(); return page.asked().filter(text => text === 'GET /api/settings/verify').length; };
  await open(page, '#settings-verify');
  assert.equal(await reads(), 2);
  page.element('#settings-verify').open = false;
  assert.equal(await reads(), 2);
  Object.assign(page.element('#settings-verify'), {open: true}).dispatch('toggle');
  assert.equal(page.asked().at(-1), 'GET /api/settings/verify');
});

test('an undocumented field with named values opens its list once it is asked for', async () => {
  const page = openPage(() => [{num: 9, options: ['x']}, {num: 11, options: ['off', 'tone']}]);
  const field = {mesg: 'deviceSettings', mesgNum: 2, index: 0, field: 'alertTones', fieldNum: 11, known: false, confidence: 'inferred', raw: 0, value: 0, meaning: 'off'};
  const row = settingRow(field);
  assert.match(row.html, /off<\/span><button[^>]*aria-label="Change Alert tones"/);
  assert.match(settingRow({...field, note: 'A <tone> for alerts.'}).html, /<div class="meta">Undocumented\. A &lt;tone&gt; for alerts\.<\/div>/);
  for (const more of [{meaning: undefined}, {raw: [0, 0]}]) assert.doesNotMatch(settingRow({...field, ...more}).html, /<button/);
  await row.querySelector('button').onclick();
  assert.deepEqual(page.asked(), ['GET /api/schema?mesg=2']);
  assert.match(row.replaced.html, /<select[^>]*aria-label="Alert tones">.*<option value="off" selected>Off<\/option><option value="tone" >Tone<.*Undocumented\./s);
  assert.equal(Element.focused, row.replaced.querySelector('select'));
  const list = row.replaced.querySelector('[data-key]');
  Object.assign(list, {tagName: 'SELECT', value: 'tone'}).dispatch('change');
  assert.deepEqual([...state.pending.values()].map(({mesg, field: name, value, from, to}) => [mesg, name, value, from, to]), [['2', '11', 'tone', 'Off', 'Tone']]);
});
