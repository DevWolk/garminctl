'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

// The page's own store code on elements that only remember what was put into
// them. answer settles the request at an index, in any order.
function storePage() {
  const elements = new Map();
  const element = id => {
    if (!elements.has(id)) {
      elements.set(id, {value: '', innerHTML: '', textContent: '', hidden: false, disabled: false, checked: false, addEventListener() {}, replaceChildren() {}, appendChild() {}});
    }
    return elements.get(id);
  };
  const requests = [];
  const context = {
    URLSearchParams, setTimeout, clearTimeout,
    $: element, esc: String, document: {querySelectorAll: () => []},
    api: (method, url) => new Promise((resolve, reject) => requests.push({query: new URL(url, 'http://page').searchParams, resolve, reject})),
    el: () => ({}), prefs: {get: (key, fallback) => fallback, set() {}},
    setRoute() {}, storeParams: () => ({}),
    toasts: [], toast: text => context.toasts.push(text),
    state: {tab: 'store'},
  };
  vm.runInNewContext([between('// ---------- Connect IQ store ----------', '// ---------- Garmin Connect ----------'), 'Object.assign(this, {loadStore, storeConnectionChanged});'].join('\n'), context);
  const settled = () => new Promise(setImmediate);
  const answer = async (index, names, more) => {
    requests[index].resolve({types: [], sorts: [], total: -1, more, apps: names.map(name => ({id: name, name}))});
    await settled();
  };
  const search = text => { context.state.store.q = text; context.loadStore(); };
  return {...context, element, requests, answer, settled, search, more: element('#store-more'), shown: () => Array.from(context.state.store.apps, app => app.name)};
}

test('the last search wins, whatever order the answers come in', async () => {
  const page = storePage();
  page.search('wea');
  page.search('weather');
  assert.deepEqual(page.requests.map(request => request.query.get('q')), ['wea', 'weather']);
  await page.answer(1, ['Weather face'], false);
  await page.answer(0, ['Weak app'], true);
  assert.deepEqual(page.shown(), ['Weather face']);
  assert.equal(page.more.hidden, true);
});

test('show more asks for the next page once and keeps the list', async () => {
  const page = storePage();
  page.search('sun');
  assert.equal(page.more.disabled, true);
  await page.answer(0, ['A'], true);
  assert.equal(page.more.hidden, false);
  assert.equal(page.more.disabled, false);

  page.more.onclick();
  assert.equal(page.more.disabled, true);
  await page.answer(1, ['B'], true);
  page.more.onclick();
  await page.answer(2, ['C'], false);

  assert.deepEqual(page.requests.map(request => request.query.get('page')), ['0', '1', '2']);
  assert.deepEqual(page.shown(), ['A', 'B', 'C']);
  assert.equal(page.more.hidden, true);
});

test('a page that failed to load is asked for again and the list stays', async () => {
  const page = storePage();
  page.search('sun');
  await page.answer(0, ['A'], true);
  page.more.onclick();
  page.requests[1].reject(new Error('store is busy'));
  await page.settled();
  assert.deepEqual(page.toasts, ['store is busy']);
  assert.deepEqual(page.shown(), ['A']);
  assert.equal(page.more.disabled, false);

  page.more.onclick();
  assert.equal(page.requests[2].query.get('page'), '1');
});

test('a search that failed has no next page', async () => {
  const page = storePage();
  page.search('sun');
  await page.answer(0, ['A'], true);
  page.search('moon');
  page.requests[1].reject(new Error('store is busy'));
  await page.settled();
  assert.match(page.element('#store-grid').innerHTML, /store is busy/);
  assert.equal(page.more.hidden, true);
});

test('an answer for the previous watch does not fill the list', async () => {
  const page = storePage();
  page.search('sun');
  page.state.tab = 'health';
  page.storeConnectionChanged();
  await page.answer(0, ['A'], true);
  assert.deepEqual(page.shown(), []);
  assert.equal(page.state.store.loaded, false);
});
