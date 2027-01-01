import {test} from 'node:test';
import assert from 'node:assert/strict';
import {connect, pollStatus, resetWatchData} from '../../internal/ship/web/ui/connection.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {renderSettings, screensHTML, start} from '../../internal/ship/web/ui/settings.js';
import {openAnswers, openPage, settled} from './page.mjs';

test('data screens name their fields, mark the ones that are off and escape what the watch sends', () => {
  assert.equal(screensHTML([
    {file: 'Walk.fit', name: '<Walk>', screens: [{kind: 'data', on: true, fields: ['timer', '<pace>']}, {kind: 'lap <ClimbPro>', on: false, fields: []}]},
    {file: 'Bad.fit', error: 'not a <FIT> file', screens: []},
  ]), '<h3>&lt;Walk&gt;</h3><ol><li>timer, &lt;pace&gt;</li><li class="off">Lap &lt;ClimbPro&gt;<span class="tag">off</span></li></ol><h3>Bad.fit</h3><p class="muted">not a &lt;FIT&gt; file</p>');
  assert.match(screensHTML([]), /no activity profiles/);
});

// The section of the data screens, closed and not read yet.
function screensSection(page) {
  start();
  const section = page.element('#settings-screens');
  return {
    section, shown: () => page.element('#settings-screens-list').innerHTML,
    toggle: async open => { section.open = open; section.dispatch('toggle'); await settled(); },
  };
}
const walk = {profiles: [{file: 'Walk.fit', name: 'Walk', screens: []}]};

test('the screens are read when the section is opened, once until the watch data is dropped', async () => {
  const page = openPage(() => walk), screens = screensSection(page);
  state.connected = true;
  await screens.toggle(false);
  assert.equal(page.requests.length, 0);
  await screens.toggle(true); await screens.toggle(false); await screens.toggle(true);
  assert.deepEqual(page.asked(), ['GET /api/settings/screens']);
  assert.match(screens.shown(), /Walk/);
  resetWatchData();
  assert.deepEqual([screens.section.open, screens.shown()], [false, '']);
  await screens.toggle(true);
  assert.equal(page.requests.length, 2);
});

test('a failed read is shown and tried again the next time', async () => {
  let busy = true;
  const screens = screensSection(openPage(() => { if (busy) throw new Error('The <watch> is busy'); return walk; }));
  state.connected = true;
  await screens.toggle(true);
  assert.equal(screens.shown(), '<p class="muted">The &lt;watch&gt; is busy</p>');
  busy = false;
  await screens.toggle(false); await screens.toggle(true);
  assert.match(screens.shown(), /Walk/);
});

test('screens of a watch that was replaced meanwhile are not shown', async () => {
  const page = openAnswers(), screens = screensSection(page);
  state.connected = true;
  await screens.toggle(true);
  resetWatchData();
  await page.answer('/api/settings/screens', walk);
  assert.equal(screens.shown(), '');
});

test('settings show the meaning and the numbers of an undocumented field and leave out hidden rows', () => {
  const page = openPage();
  const row = extra => ({mesg: 'alarm', mesgNum: 222, index: 0, field: 'repeat', fieldNum: 1, raw: 31, value: 31, ...extra});
  state.rows = [row({meaning: '<weekdays>', confidence: 'inferred'}), row({index: 1, hidden: true}), row({mesg: 'deviceSettings', mesgNum: 2, field: 'timeMode', fieldNum: 3, known: true, type: 'string'})];
  const groups = () => { renderSettings(); return page.element('#settings-groups').children.map(group => ({html: group.html, rows: group.querySelector('.rows').children.map(({html}) => html)})); };
  const [watch, alarms] = groups();
  assert.equal(alarms.rows.length, 1);
  assert.doesNotMatch(alarms.html, /entries/);
  assert.match(alarms.rows[0], /alarm\.repeat · 222\.1</);
  assert.match(alarms.rows[0], /<span title="31">&lt;weekdays&gt;<\/span>/);
  assert.match(watch.rows[0], /deviceSettings\.timeMode</);
  page.element('#settings-unknown').checked = true;
  assert.equal(groups()[1].rows.length, 2);
  assert.match(groups()[1].html, /2 entries/);
});

test('a connect that fails keeps the edits, and a watch with another connection drops them', async () => {
  let answer = {connected: true, connection: 1, summary: {model: 'Watch'}};
  const page = openPage(() => { if (answer instanceof Error) throw answer; return answer; });
  await connect();
  state.pending.set('backlight', 1);
  const again = async next => { answer = next; await connect(); return [state.connected, state.pending.size]; };
  assert.deepEqual(await again(new Error('The watch is busy')), [false, 1]);
  assert.deepEqual(await again({connected: true, connection: 1, summary: {model: 'Watch'}}), [true, 1]);
  assert.deepEqual(await again(new Error('The watch is busy')), [false, 1]);
  assert.deepEqual(await again({connected: true, connection: 2, summary: {model: 'Watch'}}), [true, 0]);
  assert.equal(page.toasts().length, 3);
});

for (const ask of [connect, pollStatus]) {
  test(`unsaved edits stay over the same connection and are dropped with a new one: ${ask.name}`, async () => {
    let connection = 1;
    const page = openPage(() => ({connected: true, connection, summary: {model: 'Watch'}}));
    await ask();
    state.pending.set('backlight', 1);
    await ask();
    assert.deepEqual([state.pending.size, page.toasts()], [1, []]);
    connection = 2;
    await ask();
    assert.equal(state.pending.size, 0);
    assert.deepEqual(page.toasts(), [['Unsaved watch and app settings changes were discarded: the watch disconnected.', 'warn']]);
  });
}
