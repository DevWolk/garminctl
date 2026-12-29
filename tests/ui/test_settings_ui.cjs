'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

function settingsPage(api = async () => ({profiles: []})) {
  const list = {innerHTML: ''};
  const context = {list, api, $: () => list, esc: text => String(text).replaceAll('<', '&lt;')};
  vm.runInNewContext([
    'let watchEpoch = 0;',
    between('async function loadScreens(', "$('#settings-screens').addEventListener"),
    'Object.assign(this, {loadScreens, screensHTML, forgetWatch: () => { watchEpoch++; }});',
  ].join('\n'), context);
  return context;
}

test('data screens name their fields, mark the ones that are off and escape what the watch sends', () => {
  const {screensHTML} = settingsPage();
  assert.equal(screensHTML([
    {file: 'Walk.fit', name: '<Walk>', screens: [{kind: 'data', on: true, fields: ['timer', 'pace']}, {kind: 'lap ClimbPro', on: false, fields: []}]},
    {file: 'Bad.fit', error: 'not a <FIT> file', screens: []},
  ]), '<h3>&lt;Walk></h3><ol><li>timer, pace</li><li class="off">Lap ClimbPro<span class="tag">off</span></li></ol><h3>Bad.fit</h3><p class="muted">not a &lt;FIT> file</p>');
  assert.match(screensHTML([]), /no activity profiles/);
});

test('screens of a watch that was replaced meanwhile are not shown', async () => {
  let answer;
  const page = settingsPage(() => new Promise(resolve => { answer = resolve; }));
  const loading = page.loadScreens();
  page.forgetWatch(); page.list.innerHTML = '';
  answer({profiles: [{file: 'Old.fit', name: 'Old', screens: []}]});
  await loading;
  assert.equal(page.list.innerHTML, '');
});

test('a failed read is shown', async () => {
  const page = settingsPage(async () => { throw new Error('No <watch>'); });
  await page.loadScreens();
  assert.equal(page.list.innerHTML, '<p class="muted">No &lt;watch></p>');
});
