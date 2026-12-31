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
    state: {tab: 'store'}, window: {}, updateActionBar() {}, parseRoute: () => context.route,
  };
  vm.runInNewContext([
    between('function showTab(tab, fromRoute)', '// ---------- routes ----------'),
    between('let routeTurn = 0;', "window.addEventListener('popstate'"),
    between('// ---------- Connect IQ store ----------', '// ---------- Garmin Connect ----------'),
    'Object.assign(this, {loadTab, loadStore, storeConnectionChanged, applyRoute});',
  ].join('\n'), context);
  const settled = () => new Promise(setImmediate);
  const answer = async (index, names, more) => {
    requests[index].resolve({types: [], sorts: [], total: -1, more, apps: names.map(name => ({id: name, name}))});
    await settled();
  };
  const search = text => { context.state.store.q = text; context.loadStore(); };
  const visit = q => { context.route = {tab: 'store', item: '', params: new URLSearchParams({q})}; return context.applyRoute(); };
  return {...context, element, requests, answer, settled, search, visit, more: element('#store-more'), shown: () => Array.from(context.state.store.apps, app => app.name)};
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

  page.search('moon');
  assert.equal(page.requests[3].query.get('page'), '0');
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

test('a search that failed leaves nothing of the one before', async () => {
  const page = storePage();
  page.search('sun');
  await page.answer(0, ['A'], true);
  assert.equal(page.element('#store-count').textContent, '1 shown');
  page.search('moon');
  page.requests[1].reject(new Error('store is busy'));
  await page.settled();
  assert.match(page.element('#store-grid').innerHTML, /store is busy/);
  assert.equal(page.element('#store-count').textContent, '');
  assert.equal(page.more.hidden, true);
  assert.equal(page.state.store.loaded, false);
});

test('an empty page before the last one points to the next', async () => {
  const page = storePage();
  page.search('sun');
  await page.answer(0, [], true);
  assert.match(page.element('#store-grid').innerHTML, /select Show more/);
  page.more.onclick();
  await page.answer(1, [], false);
  assert.match(page.element('#store-grid').innerHTML, /No apps found/);
});

test('Back and Forward start one search, and none when it is the same', async () => {
  const page = storePage();
  page.search('sun');
  await page.answer(0, ['A'], false);
  await page.visit('sun');
  assert.equal(page.requests.length, 1);
  await page.visit('moon');
  assert.deepEqual(page.requests.map(request => request.query.get('q')), ['sun', 'moon']);
});

test('a watch that connects or leaves starts one search', () => {
  const page = storePage();
  page.state.connected = true;
  page.storeConnectionChanged();
  page.loadTab('store');
  assert.equal(page.requests.length, 1);

  page.state.connected = false;
  page.storeConnectionChanged();
  assert.equal(page.requests.length, 2);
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
