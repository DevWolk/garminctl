'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));
const esc = text => String(text).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('"', '&quot;');

// The page's own code from the reset of the watch data to the setting rows, on
// elements that only remember what was put into them.
function settingsPage(api = async () => ({profiles: []})) {
  const elements = new Map();
  const element = id => {
    if (!elements.has(id)) {
      elements.set(id, {
        innerHTML: '', value: '', checked: false, children: [], listeners: {},
        replaceChildren() { this.innerHTML = ''; this.children = []; }, appendChild(child) { this.children.push(child); },
        addEventListener(name, listener) { this.listeners[name] = listener; },
      });
    }
    return elements.get(id);
  };
  const requests = [];
  const context = {
    $: element, esc, fmt: String, humanize: text => text, updateActionBar: () => {}, clearInterval: () => {},
    api: (method, url) => { requests.push(url); return api(); },
    el: html => { const rows = []; return {html, rows, querySelector: selector => (selector === '.rows' ? {appendChild: row => rows.push(row.html)} : null)}; },
    state: {rows: [], pending: new Map(), appPending: new Map(), updates: {}, preview: {}},
    toasts: [], toast: text => context.toasts.push(text),
    setConn: () => {}, storeConnectionChanged: () => {}, renderOverview: () => {}, loadNewFiles: () => {}, loadTab: () => {},
  };
  vm.runInNewContext([
    between('async function connect()', 'function renderFree()'),
    between('let autoSeen = ', 'setInterval(pollStatus'),
    between('let watchEpoch = 0;', '// Reload rereads the watch.'),
    between('const groupTitles = ', 'async function loadSettings('),
    between('// Reading every activity profile', "$('#settings-filter').addEventListener"),
    'Object.assign(this, {connect, pollStatus, resetWatchData, screensHTML, renderSettings});',
  ].join('\n'), context);
  const section = element('#settings-screens');
  const toggle = open => { section.open = open; section.listeners.toggle({target: section}); };
  return {...context, element, requests, toggle, screens: () => element('#settings-screens-list').innerHTML, settled: () => new Promise(setImmediate)};
}

test('data screens name their fields, mark the ones that are off and escape what the watch sends', () => {
  const {screensHTML} = settingsPage();
  assert.equal(screensHTML([
    {file: 'Walk.fit', name: '<Walk>', screens: [{kind: 'data', on: true, fields: ['timer', '<pace>']}, {kind: 'lap <ClimbPro>', on: false, fields: []}]},
    {file: 'Bad.fit', error: 'not a <FIT> file', screens: []},
  ]), '<h3>&lt;Walk></h3><ol><li>timer, &lt;pace></li><li class="off">Lap &lt;ClimbPro><span class="tag">off</span></li></ol><h3>Bad.fit</h3><p class="muted">not a &lt;FIT> file</p>');
  assert.match(screensHTML([]), /no activity profiles/);
});

test('the screens are read when the section is opened, once until the watch data is dropped', async () => {
  const page = settingsPage(async () => ({profiles: [{file: 'Walk.fit', name: 'Walk', screens: []}]}));
  page.toggle(false);
  assert.equal(page.requests.length, 0);
  page.toggle(true); await page.settled();
  page.toggle(false); page.toggle(true); await page.settled();
  assert.deepEqual(page.requests, ['/api/settings/screens']);
  assert.match(page.screens(), /Walk/);
  page.resetWatchData();
  assert.equal(page.element('#settings-screens').open, false);
  assert.equal(page.screens(), '');
  page.toggle(true); await page.settled();
  assert.equal(page.requests.length, 2);
});

test('a failed read is shown and tried again the next time', async () => {
  let connected = false;
  const page = settingsPage(async () => { if (!connected) throw new Error('No <watch>'); return {profiles: [{file: 'Walk.fit', name: 'Walk', screens: []}]}; });
  page.toggle(true); await page.settled();
  assert.equal(page.screens(), '<p class="muted">No &lt;watch></p>');
  connected = true;
  page.toggle(false); page.toggle(true); await page.settled();
  assert.match(page.screens(), /Walk/);
});

test('screens of a watch that was replaced meanwhile are not shown', async () => {
  let answer;
  const page = settingsPage(() => new Promise(resolve => { answer = resolve; }));
  page.toggle(true);
  page.resetWatchData();
  answer({profiles: [{file: 'Old.fit', name: 'Old', screens: []}]});
  await page.settled();
  assert.equal(page.screens(), '');
});

test('settings show the meaning and the numbers of an undocumented field and leave out hidden rows', () => {
  const page = settingsPage();
  const row = extra => ({mesg: 'alarm', mesgNum: 222, index: 0, field: 'repeat', fieldNum: 1, raw: 31, value: 31, ...extra});
  page.state.rows = [row({meaning: '<weekdays>', confidence: 'inferred'}), row({index: 1, hidden: true}), row({mesg: 'deviceSettings', mesgNum: 2, field: 'timeMode', fieldNum: 3, known: true, type: 'string'})];
  const groups = () => { page.element('#settings-groups').children = []; page.renderSettings(); return page.element('#settings-groups').children; };
  const [watch, alarms] = groups();
  assert.equal(alarms.rows.length, 1);
  assert.doesNotMatch(alarms.html, /entries/);
  assert.match(alarms.rows[0], /alarm\.repeat · 222\.1</);
  assert.match(alarms.rows[0], /<span title="31">&lt;weekdays><\/span>/);
  assert.match(watch.rows[0], /deviceSettings\.timeMode</);
  page.element('#settings-unknown').checked = true;
  assert.equal(groups()[1].rows.length, 2);
  assert.match(groups()[1].html, /2 entries/);
});

for (const ask of ['connect', 'pollStatus']) {
  test(`unsaved edits stay over the same connection and are dropped with a new one: ${ask}`, async () => {
    let connection = 1;
    const page = settingsPage(async () => ({connected: true, connection, summary: {model: 'Watch'}}));
    await page[ask]();
    page.state.pending.set('backlight', 1);
    await page[ask]();
    assert.equal(page.state.pending.size, 1);
    assert.equal(page.toasts.length, 0);
    connection = 2;
    await page[ask]();
    assert.equal(page.state.pending.size, 0);
    assert.equal(page.toasts.length, 1);
    assert.match(page.toasts[0], /discarded/);
  });
}
