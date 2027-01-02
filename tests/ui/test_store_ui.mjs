import {test} from 'node:test';
import assert from 'node:assert/strict';
import {state} from '../../internal/ship/web/ui/page.js';
import {loadStore, showStoreApp, start, storeConnectionChanged} from '../../internal/ship/web/ui/store.js';
import {applyRoute, showTab} from '../../internal/ship/web/ui/tabs.js';
import {Element, openAnswers} from './page.mjs';

// The tab of the store. The searches are answered by their number, in any order.
function storePage() {
  const page = openAnswers();
  state.tab = 'store';
  start();
  const url = number => page.requests[number].url;
  return {
    element: page.element, toasts: page.toasts, answer: page.answer, url, more: page.element('#store-more'),
    asked: name => page.requests.map(request => new URL(request.url, 'http://page').searchParams.get(name)),
    found: (number, names, more) => page.answer(url(number), {types: [], sorts: [], total: -1, more, apps: names.map(name => ({id: name, name}))}),
    fail: number => page.fail(url(number), 'store is busy'),
    requests: () => page.requests, search: text => { state.store.q = text; loadStore(); },
    visit: q => { page.goTo('/store?q=' + q); return applyRoute(); },
  };
}
const shown = () => state.store.apps.map(app => app.name);
test('the last search wins, whatever order the answers come in', async () => {
  const page = storePage();
  page.search('wea');
  page.search('weather');
  assert.deepEqual(page.asked('q'), ['wea', 'weather']);
  await page.found(1, ['Weather face'], false);
  await page.found(0, ['Weak app'], true);
  assert.deepEqual(shown(), ['Weather face']);
  assert.equal(page.more.hidden, true);
});

test('show more asks for the next page once and keeps the list', async () => {
  const page = storePage();
  page.search('sun');
  assert.equal(page.more.disabled, true);
  await page.found(0, ['A'], true);
  assert.equal(page.more.hidden, false);
  assert.equal(page.more.disabled, false);

  page.more.onclick();
  assert.equal(page.more.disabled, true);
  await page.found(1, ['B'], true);
  page.more.onclick();
  await page.found(2, ['C'], false);

  assert.deepEqual(page.asked('page'), ['0', '1', '2']);
  assert.deepEqual(shown(), ['A', 'B', 'C']);
  assert.equal(page.more.hidden, true);

  page.search('moon');
  assert.equal(page.asked('page')[3], '0');
});

test('a page that failed to load is asked for again and the list stays', async () => {
  const page = storePage();
  page.search('sun');
  await page.found(0, ['A'], true);
  page.more.onclick();
  await page.fail(1);
  assert.deepEqual(page.toasts(), [['store is busy', 'bad']]);
  assert.deepEqual(shown(), ['A']);
  assert.equal(page.more.disabled, false);

  page.more.onclick();
  assert.equal(page.asked('page')[2], '1');
});

test('a search that failed leaves nothing of the one before', async () => {
  const page = storePage();
  page.search('sun');
  await page.found(0, ['A'], true);
  assert.equal(page.element('#store-count').textContent, '1 shown');
  page.search('moon');
  await page.fail(1);
  assert.match(page.element('#store-grid').innerHTML, /store is busy/);
  assert.equal(page.element('#store-count').textContent, '');
  assert.equal(page.more.hidden, true);
  assert.equal(state.store.loaded, false);
});

test('an empty page before the last one points to the next', async () => {
  const page = storePage();
  page.search('sun');
  await page.found(0, [], true);
  assert.match(page.element('#store-grid').innerHTML, /select Show more/);
  page.more.onclick();
  await page.found(1, [], false);
  assert.match(page.element('#store-grid').innerHTML, /No apps found/);
});

test('Back and Forward start one search, and none when it is the same', async () => {
  const page = storePage();
  page.search('sun');
  await page.found(0, ['A'], false);
  await page.visit('sun');
  assert.equal(page.asked('q').length, 1);
  await page.visit('moon');
  assert.deepEqual(page.asked('q'), ['sun', 'moon']);
});

test('a watch that connects or leaves starts one search', () => {
  const page = storePage();
  state.connected = true;
  storeConnectionChanged();
  showTab('store', true);
  assert.equal(page.asked('q').length, 1);

  state.connected = false;
  storeConnectionChanged();
  assert.equal(page.asked('q').length, 2);
});

test('an answer for the previous watch does not fill the list', async () => {
  const page = storePage();
  page.search('sun');
  state.tab = 'health';
  storeConnectionChanged();
  await page.found(0, ['A'], true);
  assert.deepEqual(shown(), []);
  assert.equal(state.store.loaded, false);
});

test('the address names the app chosen in the store, and the list after Back', async () => {
  const page = storePage();
  page.search('sun');
  await page.found(0, ['A'], false);
  page.element('#store-grid').children[0].onclick();
  assert.deepEqual([location.pathname + location.search, state.store.selected], ['/store/A?q=sun', 'A']);

  await page.visit('sun');
  assert.deepEqual([state.store.selected, page.element('#store-detail').hidden], [null, true]);
});

test('a chosen app is brought into view at once and when it is drawn, where it is below the cards', async () => {
  const page = storePage(), box = page.element('#store-detail');
  const scrolled = () => { const at = Element.scrolled; Element.scrolled = null; return at === box; };
  for (const narrow of [true, false]) {
    Element.narrow = narrow; Element.scrolled = null;
    showStoreApp('A');
    const first = scrolled();
    await page.answer('/api/store/apps/A', {id: 'A', name: 'Sun', storeUrl: 'https://apps.garmin.com/apps/A'});
    assert.deepEqual([first, scrolled()], [narrow, narrow]);
  }
});

test('a card says whether its app is installed, has an update or does not fit the watch', async () => {
  const page = storePage();
  const tags = async connected => {
    state.connected = connected;
    page.search('sun' + connected);
    await page.answer(page.url(page.requests().length - 1), {types: [], sorts: [], total: 4, more: false, apps: [{name: 'a', installed: true, updateAvailable: true, compatible: true}, {name: 'b', installed: true, compatible: true}, {name: 'c', compatible: true}, {name: 'd'}]});
    return page.element('#store-grid').children.map(({html}) => html.match(/<span class="tag[^>]*>(.*?)</)?.[1]);
  };
  assert.deepEqual(await tags(true), ['Update', 'Installed', undefined, 'Not for this watch']);
  assert.deepEqual(await tags(false), ['Update', 'Installed', undefined, undefined]);
});

test('an app of the store says what it costs, when it was updated and what it may use', async () => {
  const page = storePage(), app = {id: 'A', name: '<Sun>', developer: 'Dev', type: 'Watch face', rating: 4.5, reviewCount: 1200, downloads: 56000, version: '2.1', storeUrl: 'https://apps.garmin.com/apps/A'};
  const text = html => html.replace(/<[^>]+>/g, '|').replace(/[|\s]*\|[|\s]*/g, '|');
  const shown = async more => { showStoreApp('A'); await page.answer('/api/store/apps/A', {...app, ...more}); return text(page.element('#store-detail').innerHTML); };
  const head = '|&lt;Sun&gt;|Dev · Watch face|Connect a watch to check compatibility|Rating|★ 4.5 from 1,200 reviews|Downloads|56k|Version|2.1', rest = '|Open in store ↗|Queue the install or update in the Connect IQ phone app, then sync on the Garmin Connect tab.|';
  assert.equal(await shown({}), `${head}|Price|Free${rest}`);
  assert.equal(await shown({updated: '2026-12-02', price: '$1.50', trialMode: 1, sizeBytes: 34824, permissions: ['UserProfile', 'Sensor']}),
    `${head} · Dec 2, 2026|Price|$1.50 (trial available)|Size|35 kB|Permissions|User profile, Sensor${rest}`);

  page.search('sun');
  await page.answer(page.url(2), {types: [], sorts: [], total: 2, more: false, apps: [{...app, price: '$1.50'}, app]});
  assert.deepEqual(page.element('#store-grid').children.map(({html}) => text(html)), ['|?|&lt;Sun&gt;|Dev|★ 4.5|(1,200)|56k downloads · $1.50|', '|?|&lt;Sun&gt;|Dev|★ 4.5|(1,200)|56k downloads · Free|']);
  assert.equal(page.element('#store-count').textContent, '2 of 2 results');
});
