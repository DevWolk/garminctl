import {test} from 'node:test';
import assert from 'node:assert/strict';
import {resetWatchData} from '../../internal/ship/web/ui/connection.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {installUpdate, loadUpdates} from '../../internal/ship/web/ui/updates.js';
import {openPage, settled} from './page.mjs';

// The tab of the updates. answers holds what the server says about each address; an
// Error is a refusal.
function updatesPage(answers) {
  const page = openPage((method, url) => { const answer = answers[url] ?? []; if (answer instanceof Error) throw answer; return answer; });
  Object.assign(state, {connected: true, tab: 'updates'});
  page.dialog.decide = () => 'ok';
  return {
    ...page,
    status: () => page.element('#updates-status').textContent.replace(/^Checked .*? · /, ''),
    offers: () => page.element('#sw-list').children.map(row => [row.html.match(/class="tag[^>]*>(.*?)</)[1], ...row.querySelector('.side-btns').children.map(button => button.html.replace(/<.*?>/g, ''))]),
  };
}

const offer = (partNumber, more) => ({partNumber, productName: partNumber, version: '1', sizeBytes: 1, installPath: 'GARMIN', fileName: 'x', ...more});
const app = more => ({app: {name: 'Face', typeName: 'watchFace', fileName: 'A'}, installedVersion: 1, latestVersion: 1, ...more});
const answers = more => ({'/api/updates/software': [], '/api/updates/apps': [app()], '/api/software': [], '/api/upkeep/satellite': {files: [], updatable: [], note: ''}, '/api/updates/software/install': {note: 'written'}, ...more});

test('an update that is written waits for the unplug until the server says otherwise', async () => {
  const garmin = answers({'/api/updates/software': [offer('new'), offer('installed', {isProductInstalled: true}), offer('kept', {onWatch: true})]});
  const page = updatesPage(garmin);
  await loadUpdates();
  const waits = 'On the watch · unplug to install';
  assert.deepEqual([page.status(), page.offers()], ['1 update available', [['Update', 'Install'], ['Installed', 'Reinstall'], [waits, 'Write again', 'Remove file']]]);

  await installUpdate(state.updates.software[0]);
  assert.deepEqual([page.offers()[0], page.element('#badge-updates').hidden], [[waits, 'Write again', 'Remove file'], true]);

  await loadUpdates();
  assert.deepEqual([page.status(), page.offers()[0]], ['1 update available', ['Update', 'Install']]);
});

test('the status says when a part of the check failed', async () => {
  const down = new Error('store answered 503');
  const status = async more => { const page = updatesPage(answers(more)); await loadUpdates(); return page.status(); };
  assert.equal(await status({}), 'no updates found');
  assert.equal(await status({'/api/updates/software': down}), 'some checks failed');
  assert.equal(await status({'/api/updates/apps': down}), 'some checks failed');
  assert.equal(await status({'/api/updates/apps': [app({error: 'store answered 503'})]}), 'some checks failed');
  assert.equal(await status({'/api/software': down}), 'some checks failed');
  assert.equal(await status({'/api/software': down, '/api/updates/software': [offer('a'), offer('b')]}), '2 updates available · some checks failed');

  const page = updatesPage(answers({'/api/updates/software': down, '/api/software': new Error('watch disconnected')}));
  await loadUpdates();
  assert.equal(page.element('#sw-list').innerHTML, '<li class="muted">store answered 503</li>');
  assert.match(page.element('#sw-inventory').innerHTML, /watch disconnected/);
});

test('an app that could not be checked says why, and not that it is up to date', async () => {
  const page = updatesPage(answers({'/api/updates/apps': [app({app: {name: 'Face', typeName: 'watchface', fileName: 'A'}, error: 'store <answered> 503'}), app()]}));
  await loadUpdates();
  const rows = page.element('#app-updates').children.map(row => [/Up to date/.test(row.html), row.html.match(/class="meta">(.*?)</)[1]]);
  assert.deepEqual(rows, [[false, 'Watch face · store &lt;answered&gt; 503'], [true, 'Watch face']]);
});

// The watch is read again, or gone, while Garmin sends the file or answers the check.
test('nothing of a connection that is gone is shown', async () => {
  const garmin = answers({'/api/updates/software': [offer('new')]});
  const page = updatesPage(garmin);
  await loadUpdates();
  state.connected = false;
  const install = installUpdate(state.updates.software[0]);
  resetWatchData();
  await install;
  assert.deepEqual(page.toasts(), [['Downloading new…', ''], ['written', '']]);
  assert.deepEqual([page.element('#updates-status').textContent, page.element('#badge-updates').hidden, page.offers()], ['', true, []]);
  assert.match(page.element('#sw-list').innerHTML, /Connect the watch to check for updates\./);
});

test('a check that a new connection overtakes is made again', async () => {
  const garmin = answers({'/api/updates/software': [offer('old')]});
  const page = updatesPage(garmin);
  const check = loadUpdates();
  resetWatchData();
  garmin['/api/updates/software'] = [offer('new', {isProductInstalled: true})];
  loadUpdates(); // refused: the first one is at work
  await check;
  await settled();
  assert.deepEqual([state.updates.software.map(u => u.partNumber), page.offers()], [['new'], [['Installed', 'Reinstall']]]);
});

test('an update file that stayed on the watch is removed after a yes, and is an update again', async () => {
  const page = updatesPage(answers({'/api/updates/software': [offer('a/b', {onWatch: true, fileName: 'GUPDATE.GCD'})], '/api/updates/software?part=a%2Fb': {path: 'GARMIN/RemoteSW/GUPDATE.GCD'}}));
  await loadUpdates();
  const deletes = () => page.asked().filter(text => text.startsWith('DELETE'));
  const remove = () => page.element('#sw-list').children[0].querySelector('.side-btns').children[1].onclick();
  page.dialog.decide = () => 'cancel';
  await remove();
  assert.deepEqual(deletes(), []);
  page.dialog.decide = () => 'ok';
  await remove();
  assert.deepEqual([deletes(), page.toasts(), page.offers()], [['DELETE /api/updates/software?part=a%2Fb'], [['Removed GARMIN/RemoteSW/GUPDATE.GCD', '']], [['Update', 'Install']]]);
});
