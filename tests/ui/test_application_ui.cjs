'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const read = name => readFileSync(path.join(__dirname, '../../internal/ship', name), 'utf8');

// The Application tab on elements that only remember what was put into them.
function applicationPage(answer) {
  const element = () => ({children: [], textContent: '', append(...nodes) { this.children.push(...nodes); }});
  const elements = {'application-versions': element(), 'application-error': element()};
  const context = {window: {}, document: {getElementById: id => elements[id], createElement: element}, api: async (method, url) => {
    assert.deepEqual([method, url], ['GET', '/api/server']);
    return answer();
  }};
  vm.runInNewContext(read('web/ui/application.js'), context);
  return {
    page: context.window.applicationPage,
    versions: () => elements['application-versions'].children.map(node => node.textContent),
    error: () => elements['application-error'].textContent,
  };
}

test('the Application tab shows the version of the server, and of the window that uses it', async () => {
  let server = 'v1.2.0';
  const ui = applicationPage(() => ({version: server}));
  await ui.page.activate();
  assert.deepEqual(ui.versions(), ['Server', 'v1.2.0']);

  ui.page.desktop('v1.3.0');
  server = 'v1.2.1';
  await ui.page.activate();
  assert.deepEqual(ui.versions(), ['Server', 'v1.2.1', 'Desktop app', 'v1.3.0']);
});

test('a server that does not answer is named until it does', async () => {
  let answer = () => { throw new Error('Failed to fetch'); };
  const ui = applicationPage(() => answer());
  await ui.page.activate();
  assert.deepEqual(ui.versions(), []);
  assert.equal(ui.error(), 'Could not read the version of the server: Failed to fetch');

  answer = () => ({version: 'v1.2.0'});
  await ui.page.activate();
  assert.deepEqual(ui.versions(), ['Server', 'v1.2.0']);
  assert.equal(ui.error(), '');
});

// The bridge of the desktop window over the Application tab and the other functions
// of the page it uses.
async function desktopBridge() {
  const tab = applicationPage();
  const seen = {calls: [], versions: tab.versions, routes: [], questions: [], reloads: 0, answer: false};
  const prefix = 'github.com/DevWolk/garminctl/internal/ship/desktop.App.';
  const context = {
    window: {applicationPage: tab.page},
    document: {addEventListener() {}},
    Call: {ByName: async (name, ...args) => {
      assert.ok(name.startsWith(prefix), name);
      seen.calls.push([name.slice(prefix.length), ...args]);
      return name.endsWith('.Version') ? 'v1.3.0' : undefined;
    }},
    Clipboard: {SetText() {}},
    Events: {On: (name, handler) => { assert.equal(name, 'desktop:action'); seen.action = handler; }},
    navigate: (...route) => seen.routes.push(route),
    state: {pending: new Map(), appPending: new Map(), cloudPending: new Map()},
    confirmDialog: async question => { seen.questions.push(question.title); return seen.answer; },
    location: {reload() { seen.reloads++; }},
  };
  vm.runInNewContext(read('desktop/desktop.js').replace(/^import .*;\n/, ''), context);
  await new Promise(setImmediate);
  return {seen, pending: context.state.pending};
}

test('the window tells the page its version and opens the tab from the Help menu', async () => {
  const {seen} = await desktopBridge();
  assert.deepEqual(seen.calls, [['Version'], ['Ready']]);
  assert.deepEqual(seen.versions(), ['Desktop app', 'v1.3.0']);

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
