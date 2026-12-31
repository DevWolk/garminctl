'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const context = {window: {}};
vm.runInNewContext(readFileSync(path.join(__dirname, '../../internal/ship/web/ui/face.js'), 'utf8'), context);
const {render} = context.window.EasyFace;

// The palette value -11 stands for the first colour typed into the settings.
const background = typed => render({bg_color: -11, cust_color1: typed}, {}).match(/<circle [^>]*fill="([^"]*)"/)[1];

test('a typed colour is used only when it is one', () => {
  assert.equal(background('12Ab9F'), '#12Ab9F');
  for (const typed of [undefined, '', 'red', '12AB9', '12AB9F0', '#12AB9', '000000"/><image href="x" onerror="alert(1)']) {
    assert.equal(background(typed), '#FF0000', `typed ${typed}`);
  }
});

test('the face on the overview shows the settings of the watch', async () => {
  const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
  const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));
  const faces = [], face = {innerHTML: ''};
  const easy = {supports: id => id === 'easy', render: (values, options) => { faces.push([{...values}, options.systemIs24h]); return '<svg/>'; }};
  const page = {
    $: () => face, EasyFace: easy, window: {EasyFace: easy}, state: {rows: [{field: 'timeMode', value: 'hour24'}]},
    fetchApps: async () => [{id: 'other', fileName: 'OTHER'}, {id: 'easy', fileName: 'FACE'}],
    api: async (method, url) => { assert.equal(url, '/api/apps/FACE/settings'); return {items: [{key: 'bg_color', value: 3}, {key: 'title', value: 'A'}]}; },
  };
  vm.runInNewContext([
    between('async function loadHeroFace()', 'setInterval(() => { if (state.tab'), between('const settingValues = ', 'async function fetchApps('), 'this.loadHeroFace = loadHeroFace;',
  ].join('\n'), page);
  await page.loadHeroFace();
  assert.deepEqual(faces, [[{bg_color: 3, title: 'A'}, true]]);
  assert.equal(face.innerHTML, '<svg/>');
});
