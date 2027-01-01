import {test} from 'node:test';
import assert from 'node:assert/strict';
import {pollSync} from '../../internal/ship/web/ui/cloud.js';
import {connect, pollStatus} from '../../internal/ship/web/ui/connection.js';
import {api, state} from '../../internal/ship/web/ui/page.js';
import {loadSettings} from '../../internal/ship/web/ui/settings.js';
import {openAnswers, settled} from './page.mjs';

const status = '/api/status', server = '/api/server', gone = 'The garminctl server does not answer. Start it again.';
const discarded = ['Unsaved watch and app settings changes were discarded: the watch disconnected.', 'warn'];
// A server that was started again gives its first connection the number 1 again.
const watch = model => ({connected: true, connection: 1, summary: {model}});

// A page that shows Watch A and holds an unsaved edit. A poll that is answered, refused or
// lost returns the connection line.
async function connectedPage() {
  const page = openAnswers(), line = () => page.element('#conn-text').textContent;
  const poll = how => async (...answer) => {
    pollStatus();
    // Once the server counts as gone, it is asked for itself before the status.
    const first = page.open().at(-1) === 'GET ' + server, reached = how === 'answer' || (how === 'fail' && answer[1] !== 502);
    if (first && reached) await page.answer(server, {});
    await page[how](first && !reached ? server : status, ...answer);
    return line();
  };
  const answered = poll('answer'), refused = poll('fail'), lost = poll('lose');
  await answered(watch('Watch A'));
  state.pending.set('backlight', 1);
  return {...page, line, answered, refused, lost, shown: () => [line(), state.connected, page.element('#devname').textContent, state.pending.size, page.toasts()]};
}

test('a server that does not answer twice in a row is named in the connection line, without a message', async () => {
  const page = await connectedPage();
  assert.deepEqual([await page.lost(), await page.lost(), await page.lost()], ['Connected', gone, gone]);
  assert.deepEqual([state.pending.size, page.toasts()], [1, []]);
  await page.answered(watch('Watch A'));
});

test('Overview says that the watch is connected only as long as the connection line does', async () => {
  const page = await connectedPage(), claim = page.element('#hero-state .big');
  assert.match(page.element('#hero-state').innerHTML, /<span class="big">.*Connected over USB<\/span>/);
  await page.lost();
  assert.equal(claim.removed, undefined);
  await page.lost();
  assert.equal(claim.removed, true);

  const unplugged = await connectedPage();
  await unplugged.answered({connected: false});
  assert.equal(unplugged.element('#hero-state .big').removed, true);
});

test('the desktop window answers 502 for a server that is gone', async () => {
  const page = await connectedPage();
  assert.deepEqual([await page.refused('Bad Gateway', 502), await page.refused('Bad Gateway', 502)], ['Connected', gone]);
  await page.answered(watch('Watch A'));
});

test('one lost request changes nothing, and an error is an answer', async () => {
  const page = await connectedPage();
  const lines = [await page.lost(), await page.answered(watch('Watch A')), await page.lost(), await page.refused('watch is busy', 409), await page.lost(), await page.answered(watch('Watch A'))];
  assert.deepEqual(lines, Array(6).fill('Connected'));
  assert.deepEqual([state.pending.size, page.toasts()], [1, []]);
});

test('requests that would wait together are not sent, so two in a row are two', async () => {
  const page = await connectedPage(), asked = page.asked().length;
  pollStatus();
  pollStatus();
  assert.deepEqual(page.asked().slice(asked), ['GET ' + status]);
  await page.answer(status, watch('Watch A'));
});

test('a server that answers again is believed, not what the page had from before', async () => {
  const afterwards = async answer => {
    const page = await connectedPage();
    await page.lost(); await page.lost();
    await answer(page);
    return page.shown();
  };
  assert.deepEqual(await afterwards(page => page.answered(watch('Watch A'))), ['Connected', true, 'Watch A', 0, [discarded]]);
  assert.deepEqual(await afterwards(page => page.answered(watch('Watch B'))), ['Connected', true, 'Watch B', 0, [discarded]]);
  assert.deepEqual((await afterwards(page => page.answered({connected: false}))).slice(0, 2), ['Not connected', false]);
  assert.deepEqual((await afterwards(page => page.refused('GarminDevice.xml: unexpected EOF', 500))).slice(0, 2), ['Not connected', false]);
});

test('the Connect button can find the server before the next poll does', async () => {
  const page = await connectedPage();
  await page.lost(); await page.lost();
  connect();
  await page.answer('/api/connect', watch('Watch B'));
  assert.deepEqual(page.shown(), ['Connected', true, 'Watch B', 0, [discarded]]);
  state.pending.set('backlight', 1);
  assert.deepEqual([await page.answered(watch('Watch B')), state.pending.size, page.toasts().length], ['Connected', 1, 1]);
});

test('a server that is back says so while its watch is busy, and can have another account', async () => {
  const page = await connectedPage();
  state.health.daily = [{date: '2026-12-31', steps: 1}];
  await page.lost(); await page.lost();
  pollStatus();
  await page.answer(server, {});
  assert.deepEqual([page.line(), page.open().at(-1)], ['Connecting…', 'GET ' + status]);
  await page.lose(status);
  assert.equal(page.line(), gone);
  assert.deepEqual([state.health.daily.length, await page.answered(watch('Watch A')), state.health.daily], [1, 'Connected', null]);

  state.health.daily = [{date: '2026-12-31', steps: 1}];
  await page.lost(); await page.lost();
  assert.deepEqual([await page.answered({connected: false}), state.health.daily], ['Not connected', null]);
});

test('a request that hangs does not hide that the server is back, and a busy watch has no limit', async t => {
  const page = await connectedPage(), answering = globalThis.fetch, limit = new AbortController();
  const limits = t.mock.method(AbortSignal, 'timeout', () => limit.signal).mock;
  await page.lost(); await page.lost();
  globalThis.fetch = (url, {signal}) => new Promise((_, reject) => signal?.addEventListener('abort', () => reject(signal.reason)));
  pollStatus();
  limit.abort();
  await settled();
  globalThis.fetch = answering;
  assert.deepEqual([page.line(), await page.answered(watch('Watch B'))], [gone, 'Connected']);
  await page.answered(watch('Watch B'));
  // Only for the two questions to a server that was gone; the next one is due after 7 s.
  assert.deepEqual(limits.calls.map(call => call.arguments), [[5000], [5000]]);
});

test('a page that had lost its watch before says so again and keeps nothing of it', async () => {
  const page = await connectedPage();
  connect();
  await page.lose('/api/connect');
  assert.deepEqual([page.line(), state.pending.size], ['Not connected', 1]);
  assert.deepEqual([await page.lost(), await page.lost(), await page.answered({connected: false}), state.pending.size], ['Not connected', gone, 'Not connected', 0]);
});

test('once the server is back, the page trusts the number of the connection again', async () => {
  const page = await connectedPage();
  await page.lost(); await page.lost();
  await page.answered(watch('Watch A'));
  state.pending.set('backlight', 1);
  assert.deepEqual([await page.answered(watch('Watch A')), state.pending.size, page.toasts()], ['Connected', 1, [discarded]]);
  assert.equal(await page.answered({connected: false}), 'Unplugged');
});

test('an answer that breaks off is no answer, but an error needs no JSON', async () => {
  const page = await connectedPage();
  const brokenOff = {status: 200, ok: true, json: async () => { throw new TypeError('network error'); }};
  globalThis.fetch = async () => brokenOff;
  await loadSettings();
  assert.deepEqual([page.element('#settings-groups').innerHTML, state.rows], ['<p class="muted">network error</p>', []]);
  await pollStatus();
  assert.deepEqual(page.shown(), ['Connected', true, 'Watch A', 1, []]);

  const text = {status: 502, ok: false, statusText: 'Bad Gateway', json: async () => { throw new SyntaxError('not JSON'); }};
  globalThis.fetch = async () => text;
  await assert.rejects(api('GET', '/api/settings'), {message: 'Bad Gateway', status: 502});
});

test('a running sync is asked for until an answer says that it has ended', async t => {
  t.mock.timers.enable({apis: ['setTimeout']});
  const page = openAnswers(), sync = '/api/cloud/sync';
  const shown = () => [page.element('#btn-sync').disabled, page.element('#sync-status').textContent];
  pollSync();
  await page.answer(sync, {running: true, log: ['1.fit: uploaded']});
  t.mock.timers.tick(1000);
  await page.lose(sync);
  t.mock.timers.tick(1000);
  await page.lose(sync);
  assert.deepEqual([shown(), page.open()], [[true, 'Syncing… 1 files so far'], []]);

  t.mock.timers.tick(1000);
  await page.answer(sync, {endedAt: '2026-12-01T11:00:00Z', error: 'watch disconnected'});
  t.mock.timers.tick(1000);
  assert.deepEqual([shown(), page.open()], [[false, 'Failed: watch disconnected'], []]);
});
