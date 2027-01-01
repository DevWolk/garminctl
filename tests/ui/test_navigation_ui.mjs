import {test} from 'node:test';
import assert from 'node:assert/strict';
import {resetWatchData} from '../../internal/ship/web/ui/connection.js';
import {loadNavigation, start} from '../../internal/ship/web/ui/navigation.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {openAnswers, openPage, settled} from './page.mjs';

const place = more => ({path: 'GARMIN/Location/Lctns.fit', size: 20, names: ['Home', 'Hut'], origin: 'watch', ...more});
const library = more => ({gpxInput: 'GARMIN/NewFiles', waiting: [], courses: [], locations: [], ...more});

// The tab over a server that answers as told; refused is what it throws for the other requests.
async function navigationPage(lib, sent) {
  const page = openPage(method => { if (method === 'GET') return lib; if (sent instanceof Error) throw sent; return sent ?? {}; });
  const as = page.element('#nav-as');
  as.options = ['course', 'places', 'gpx'].map(value => ({value}));
  as.value = 'course';
  state.connected = true;
  start();
  await loadNavigation();
  const rows = id => page.element(id).children.map(row => row.html.replace(/<[^>]+>/g, '|').replace(/\|+/g, '|'));
  const choose = async (kind, name) => {
    as.value = kind;
    page.element('#nav-file').files = [{name, arrayBuffer: async () => '{}'}];
    await page.element('#nav-file').dispatch('change');
    await settled();
  };
  return {...page, as, rows, choose, status: () => page.element('#nav-status').textContent};
}

test('the tab offers what the watch takes and says why the rest is not possible', async () => {
  const offered = async lib => { const page = await navigationPage(lib); return [page.as.options.filter(o => !o.disabled).map(o => o.value), page.as.value, page.element('#nav-warning').textContent]; };
  assert.deepEqual(await offered(library()), [['course', 'places', 'gpx'], 'course', '']);
  assert.deepEqual(await offered(library({gpxInput: undefined, warning: 'no <courses>'})), [['places'], 'places', 'no <courses>']);
});

test('each kind has its own route, and the page keeps what became of the file', async () => {
  const send = async (kind, answer) => {
    const page = await navigationPage(library(), answer);
    await page.choose(kind, 'a b.gpx');
    return [page.asked().filter(text => text.startsWith('POST')), page.status()];
  };
  assert.deepEqual(await send('course', {name: 'Loop', distanceM: 5660, leftOut: ['Hut'], note: 'Unplug.'}), [['POST /api/navigation/course?name=a%20b.gpx'], 'Course “Loop”, 5.7 km; too far from the path and left out: Hut. Unplug.']);
  assert.deepEqual(await send('places', {places: ['Home', 'Hut'], shortened: true, note: 'Unplug.'}), [['POST /api/navigation/places?name=a%20b.gpx'], 'Places: Home, Hut. Long names were shortened. Unplug.']);
  assert.deepEqual(await send('gpx', {path: 'GARMIN/NewFiles/a_b.gpx', note: 'Unplug.'}), [['POST /api/navigation/gpx?name=a%20b.gpx'], 'a_b.gpx written. Unplug.']);

  const page = await navigationPage(library(), new Error('not a valid GPX file'));
  await page.choose('places', 'x.gpx');
  assert.deepEqual([page.status(), page.toasts(), page.element('#nav-file').value], ['', [['x.gpx: not a valid GPX file', 'bad']], '']);
});

test('deleting names what is lost and sends the size that the list showed', async () => {
  const course = {path: 'GARMIN/Courses/loop.fit', size: 90, name: '<Loop>', origin: 'connect'};
  const page = await navigationPage(library({courses: [course], locations: [place(), place({path: 'GARMIN/NewFiles/new.fit', waiting: true})]}));
  assert.deepEqual(page.rows('#nav-courses'), ['|&lt;Loop&gt;|from Garmin Connect · 90 B · |GARMIN/Courses/loop.fit|Delete|']);
  assert.match(page.rows('#nav-places')[1], /Waiting for unplug/);
  assert.match(page.element('#nav-places').children[0].html, /<a class="mono" href="\/api\/file\?path=GARMIN%2FLocation%2FLctns\.fit">/);
  const remove = async (id, at, answer) => {
    page.dialog.decide = () => answer;
    await page.element(id).children[at].querySelector('button').onclick();
    return [page.dialog.title.textContent, page.element('#dlg-body').innerHTML, page.asked().filter(text => text.startsWith('DELETE'))];
  };
  assert.deepEqual(await remove('#nav-courses', 0, 'cancel'), ['Delete course “<Loop>”?', '<p>GARMIN/Courses/loop.fit will be removed permanently.</p>', []]);
  assert.deepEqual(await remove('#nav-places', 0, 'cancel'), ['Delete the saved places of the watch?', '<p>The watch loses the 2 places of GARMIN/Location/Lctns.fit, kept nowhere else.</p>', []]);
  assert.deepEqual(await remove('#nav-places', 1, 'ok'), ['Delete the places that wait for the unplug?', '<p>The watch will not add them. Its saved places stay.</p>', ['DELETE /api/navigation?path=GARMIN%2FNewFiles%2Fnew.fit&size=20']]);
});

test('without the watch the tab says so, before and after it was there', async () => {
  const page = openPage(() => library()), none = '<li class="muted">Connect the watch to see its courses and places.</li>';
  start();
  assert.equal(page.element('#nav-courses').innerHTML, none);
  state.connected = true;
  await loadNavigation();
  assert.match(page.element('#nav-courses').innerHTML, /No courses on the watch/);
  resetWatchData();
  assert.equal(page.element('#nav-courses').innerHTML, none);
});

test('what the watch does not take has no panel, and two files of one name have different buttons', async () => {
  const panel = async lib => { const page = await navigationPage(lib); return page.element('#nav-waiting').closest('.panel').hidden; };
  assert.deepEqual([await panel(library()), await panel(library({gpxInput: undefined}))], [false, true]);
  const loop = folder => ({path: `GARMIN/${folder}/loop.fit`, size: 90, origin: 'watch'});
  const page = await navigationPage(library({courses: [loop('Courses'), loop('Courses/Old')]}));
  assert.deepEqual(page.element('#nav-courses').children.map(row => row.html.match(/aria-label="(.*?)"/)[1]), ['Delete GARMIN/Courses/loop.fit', 'Delete GARMIN/Courses/Old/loop.fit']);
});

test('after a file is sent or deleted the lists and what waits for the unplug are read again', async () => {
  const page = await navigationPage(library({courses: [{path: 'GARMIN/Courses/loop.fit', size: 90}]}), {path: 'a.gpx', note: ''});
  page.dialog.decide = () => 'ok';
  const reads = async act => { const before = page.asked().length; await act(); await settled(); return page.asked().slice(before).filter(text => text.startsWith('GET')); };
  const both = ['GET /api/navigation', 'GET /api/files/pending', 'GET /api/apps/pending'];
  assert.deepEqual(await reads(() => page.choose('gpx', 'a.gpx')), both);
  assert.deepEqual(await reads(() => page.element('#nav-courses').children[0].querySelector('button').onclick()), both);
});

test('nothing of a watch that left is shown, neither its lists nor what was sent to it', async () => {
  const page = openAnswers(), none = '<li class="muted">Connect the watch to see its courses and places.</li>';
  page.element('#nav-as').options = [];
  start();
  state.connected = true;
  loadNavigation();
  Object.assign(page.element('#nav-status'), {textContent: 'a.gpx written.'});
  resetWatchData();
  await page.answer('/api/navigation', library({courses: [{path: 'GARMIN/Courses/loop.fit', size: 90}]}));
  assert.deepEqual([page.element('#nav-courses').innerHTML, page.element('#nav-status').textContent], [none, '']);
});
