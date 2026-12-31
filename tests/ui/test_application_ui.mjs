import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
import {showServerVersion, showVersion} from '../../internal/ship/web/ui/application.js';
import {openPage} from './page.mjs';

test('the Application tab names a server that does not answer, then its version and that of the window', async () => {
  let server = () => { throw new Error('Failed to fetch'); };
  const page = openPage(() => server());
  const shown = () => [page.element('#application-versions').children.map(node => node.textContent), page.element('#application-error').textContent];
  await showServerVersion();
  assert.deepEqual(shown(), [[], 'Could not read the version of the server: Failed to fetch']);

  server = () => ({version: 'v1.2.0'});
  await showServerVersion();
  assert.deepEqual(shown(), [['Server', 'v1.2.0'], '']);

  showVersion('Desktop app', 'v1.3.0');
  server = () => ({version: 'v1.2.1'});
  await showServerVersion();
  assert.deepEqual(shown(), [['Server', 'v1.2.1', 'Desktop app', 'v1.3.0'], '']);
  assert.deepEqual(page.asked(), Array(3).fill('GET /api/server'));
});

// The bridge of the desktop window with what it imports from the page.
async function desktopBridge() {
  const seen = {calls: [], versions: [], routes: [], questions: [], reloads: 0, answer: false};
  const prefix = 'github.com/DevWolk/garminctl/internal/ship/desktop.App.';
  const context = {
    window: {},
    document: {addEventListener() {}},
    Call: {ByName: async (name, ...args) => {
      assert.ok(name.startsWith(prefix), name);
      seen.calls.push([name.slice(prefix.length), ...args]);
      return name.endsWith('.Version') ? 'v1.3.0' : undefined;
    }},
    Clipboard: {SetText() {}},
    Events: {On: (name, handler) => { assert.equal(name, 'desktop:action'); seen.action = handler; }},
    showVersion: (...version) => seen.versions.push(version),
    navigate: (...route) => seen.routes.push(route),
    state: {pending: new Map(), appPending: new Map(), cloudPending: new Map()},
    confirmDialog: async question => { seen.questions.push(question.title); return seen.answer; },
    location: {reload() { seen.reloads++; }},
  };
  const source = readFileSync(new URL('../../internal/ship/desktop/desktop.js', import.meta.url), 'utf8');
  vm.runInNewContext(source.replace(/^import .*;\n/gm, ''), context);
  await new Promise(setImmediate);
  return {seen, pending: context.state.pending};
}

test('the window tells the page its version and opens the tab from the Help menu', async () => {
  const {seen} = await desktopBridge();
  assert.deepEqual(seen.calls, [['Version'], ['Ready']]);
  assert.deepEqual(seen.versions, [['Desktop app', 'v1.3.0']]);

  await seen.action({data: 'application'});
  assert.deepEqual(seen.routes, [['application', '']]);
});

test('closing or reloading the window asks about unsaved changes', async () => {
  const {seen, pending} = await desktopBridge();
  pending.set('setting', 1);
  await seen.action({data: 'reload'});
  await seen.action({data: 'close'});
  assert.deepEqual(seen.questions, ['Discard unsaved changes?', 'Discard unsaved changes?']);
  assert.deepEqual([seen.reloads, pending.size, seen.calls.length], [0, 1, 2]);

  seen.answer = true;
  await seen.action({data: 'close'});
  assert.deepEqual(seen.calls.at(-1), ['FinishClose']);
  await seen.action({data: 'reload'});
  assert.deepEqual([seen.reloads, pending.size], [1, 0]);
});
