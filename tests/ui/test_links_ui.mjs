import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {loadActivities} from '../../internal/ship/web/ui/activities.js';
import {loadFiles, start as startFiles} from '../../internal/ship/web/ui/files.js';
import {showDay, start as startHealth} from '../../internal/ship/web/ui/health.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {settingRow} from '../../internal/ship/web/ui/settings.js';
import {start} from '../../internal/ship/web/ui/tabs.js';
import {openPage, settled} from './page.mjs';

const index = readFileSync(new URL('../../internal/ship/web/ui/index.html', import.meta.url), 'utf8');

test('every control of the page has a name, and a file can be chosen with the keyboard', () => {
  const outside = index.replace(/<label(?![^>]* for=)[^>]*>.*?<\/label>/gs, '');
  const labelled = new Set(Array.from(index.matchAll(/<label for="([^"]+)"/g), ([, id]) => id));
  const nameless = Array.from(outside.matchAll(/<(?:input|select|textarea)[^>]*>/g), ([tag]) => tag)
    .filter(tag => !/aria-label=/.test(tag) && !labelled.has(tag.match(/id="([^"]+)"/)?.[1]));
  assert.deepEqual(nameless, []);
  assert.deepEqual(index.match(/<input type="file"[^>]* hidden/g), null);
});

test('a number, a list and a switch of the watch settings say what they set', () => {
  openPage();
  const row = more => settingRow({mesg: 'deviceSettings', mesgNum: 2, index: 0, field: 'utcOffset', fieldNum: 1, known: true, raw: 1, value: 1, ...more}, true).html;
  for (const html of [row({}), row({options: ['off', 'on'], value: 'on'}), row({type: 'bool'})]) assert.match(html, /<(input|select)[^>]* aria-label="1\. UTC offset"/);
});

// click is a click on a link of the page; the browser does what the page leaves to it.
function click(href, {target = '', ...keys} = {}) {
  let left = true;
  const {pathname, search} = new URL(href, 'http://page'), link = {href: pathname + search, pathname, target};
  const event = Object.assign(new Event('click'), {...keys, preventDefault() { left = false; }});
  window.dispatchEvent(Object.defineProperty(event, 'target', {value: {closest: () => link}}));
  return left;
}

test('a folder, a file and an activity are links that open here', async () => {
  const page = openPage((method, url) => url.startsWith('/api/activities') ? {total: 1, pending: 0, activities: [{file: 'a b.fit', sport: 'running'}]}
    : [{name: 'Activity', dir: true}, {name: 'Device.fit', size: 1}]);
  state.connected = true;
  await loadFiles('GARMIN');
  const [folder, file] = page.element('#files-table tbody').children.map(row => row.innerHTML);
  assert.match(folder, /<a href="\/files\/GARMIN\/Activity">Activity\//);
  assert.match(file, /href="\/files\/GARMIN\/Device\.fit\?view=decode" aria-label="Decode Device\.fit"/);
  assert.match(page.element('#crumbs').innerHTML, /^<a href="\/files">Watch<\/a>.*<a href="\/files\/GARMIN">GARMIN<\/a>$/);
  await loadActivities();
  assert.match(page.element('#acts-table tbody').innerHTML, /<a href="\/health\/a%20b\.fit">a b\.fit<\/a>/);

  start();
  assert.equal(click('/files/GARMIN/Activity'), false);
  assert.deepEqual([state.tab, state.path], ['files', 'GARMIN/Activity']);
  for (const [href, more] of [['/files/Music', {ctrlKey: true}], ['/api/file?path=a', {}], ['/files/Music', {target: '_blank'}]]) assert.equal(click(href, more), true, href);
  assert.equal(state.path, 'GARMIN/Activity');
});

test('the order of a folder is changed with a button and told', async () => {
  const page = openPage(() => [{name: 'a', size: 1}, {name: 'b', size: 2}]);
  await loadFiles('');
  startFiles();
  const heads = document.querySelectorAll('#files-table th[data-sort]'), names = () => page.element('#files-table tbody').children.map(row => row.innerHTML.match(/<td>(.*?)</)[1]);
  assert.deepEqual(names(), ['a', 'b']);
  heads[1].querySelector('button').onclick();
  assert.deepEqual([names(), heads.map(head => head.attributes.at(-1))], [['b', 'a'], ['aria-sort=none', 'aria-sort=descending', 'aria-sort=none']]);
});

test('a day can be chosen without the charts', async () => {
  const page = openPage(() => ({samples: {}}));
  startHealth();
  const day = page.element('#health-day');
  day.value = '2026-12-01';
  day.dispatch('change');
  day.value = '';
  day.dispatch('change'); // emptied
  await settled();
  assert.deepEqual(page.asked(), ['GET /api/health/day?date=2026-12-01']);
  showDay('2026-12-02');
  assert.equal(day.value, '2026-12-02');
});
