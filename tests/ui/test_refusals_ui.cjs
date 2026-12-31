'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

// The page's own requests to a server that gives every address one answer, on elements
// that only remember what was put into them.
function page(status, answer) {
  const elements = new Map();
  const element = id => {
    if (!elements.has(id)) elements.set(id, {innerHTML: '', textContent: '', hidden: true, replaceChildren() { this.innerHTML = ''; }});
    return elements.get(id);
  };
  const toasts = [];
  // A control of a settings row that is changed to another value at once.
  const control = {value: '7', classList: {add() {}, remove() {}}, addEventListener(name, listener) { control.change = listener; }};
  const context = {
    $: element, esc: String, humanize: String, fmt: String, rowKey: row => row.field, isEditable: () => true, groupTitles: {},
    el: () => ({querySelector: () => control}), document: {querySelectorAll: () => []},
    fetch: async () => ({ok: status < 400, status, json: async () => answer}),
    state: {pending: new Map(), appPending: new Map()}, watchEpoch: 1, confirmDialog: async () => true, toast: (text, kind) => toasts.push([text, kind]),
    updateActionBar() {}, loadNewFiles() {}, renderAppSettings() {}, setupPreview() {}, removeApp() {},
  };
  vm.runInNewContext([
    between('async function api(', 'function esc('),
    between('async function loadToday()', 'async function loadRecentActs()'),
    between('function settingRow(', "$('#settings-filter').addEventListener"),
    between('async function applySettings()', '// ---------- apps ----------'),
    between('const settingValues = ', 'async function fetchApps('),
    between('async function loadAppSettings(app)', 'async function removeApp(app)'),
    'Object.assign(this, {loadToday, settingRow, applySettings, loadAppSettings});',
  ].join('\n'), context);
  return {...context, element, toasts, control};
}

test('today asks for the sign-in only when nobody is signed in', async () => {
  for (const [status, shown] of [[401, /Sign in to Garmin Connect to view daily health/], [500, /Garmin answered HTTP 502/]]) {
    const today = page(status, {error: 'Garmin answered HTTP 502'});
    await today.loadToday();
    assert.match(today.element('#today').innerHTML, shown);
  }
});

test('an app without a settings file says so, any other failure is shown', async () => {
  const app = {name: 'Face', id: 'store-id', fileName: 'FACE', typeName: 'watch face'};
  const missing = page(404, {error: 'read GARMIN/Apps/SETTINGS/FACE.SET: not found'});
  await missing.loadAppSettings(app);
  assert.equal(missing.element('#app-notice').textContent, 'No settings file found for Face.');
  const failed = page(500, {error: 'watch disconnected'});
  await failed.loadAppSettings(app);
  assert.match(failed.element('#app-groups').innerHTML, /watch disconnected/);
  assert.equal(failed.element('#app-notice').hidden, true);
});

test('values are read-only when the store has no settings page, not when it did not answer', async () => {
  const app = {name: 'Face', id: 'store-id', fileName: 'FACE', typeName: 'watch face'};
  for (const [schemaMissing, notice] of [[true, /No settings page found in the store/], [false, /Could not load setting labels from the store: no answer/]]) {
    const shown = page(200, {items: [{key: 'Mode', value: 1}], schemaError: 'no answer', schemaMissing});
    await shown.loadAppSettings(app);
    assert.equal(shown.state.appReadOnly, schemaMissing);
    assert.match(shown.element('#app-notice').textContent, notice);
  }
});

test('saving a setting that Garmin Connect manages too is a warning', async () => {
  for (const [managedByConnect, kind] of [[true, 'warn'], [undefined, '']]) {
    const saved = page(200, {note: 'Unplug the watch.'});
    saved.settingRow({mesg: 'userProfile', mesgNum: 3, index: 0, field: 'weight', fieldNum: 4, value: 5, known: true, managedByConnect}, false);
    saved.control.change();
    await saved.applySettings();
    assert.deepEqual(saved.toasts, [['Unplug the watch.', kind]]);
  }
});
