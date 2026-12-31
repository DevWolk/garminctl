'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

// The page's own list of updates. answers holds what the server says about each
// address; an Error is a refusal.
function updatesPage(answers) {
  const elements = new Map();
  const element = id => {
    if (!elements.has(id)) {
      const e = {rows: [], textContent: '', hidden: false, innerHTML: '', replaceChildren() { e.rows = []; e.innerHTML = ''; }, appendChild: row => e.rows.push(row), querySelector: () => ({})};
      elements.set(id, e);
    }
    return elements.get(id);
  };
  const context = {
    $: element, esc: String, humanize: String, kindLabel: {}, document: {querySelectorAll: () => []}, toast() {}, loadNewFiles() {}, confirmDialog: async () => true,
    el: html => ({html, buttons: [], querySelector() { return {appendChild: button => this.buttons.push(button)}; }}),
    api: async (method, url) => { const a = answers[url]; if (a instanceof Error) throw a; return structuredClone(a); },
    state: {connected: true}, structuredClone,
  };
  vm.runInNewContext([between('state.updates = { software', "$('#btn-check-updates').onclick"), 'Object.assign(this, {loadUpdates, installUpdate});'].join('\n'), context);
  return {
    ...context, element,
    status: () => element('#updates-status').textContent.replace(/^Checked .*? · /, ''),
    offers: () => element('#sw-list').rows.map(row => [row.html.match(/class="tag[^>]*>(.*?)</)[1], ...row.buttons.map(b => b.html.replace(/<.*?>/g, ''))]),
  };
}

const offer = (partNumber, more) => ({partNumber, productName: partNumber, version: '1', sizeBytes: 1, installPath: 'GARMIN', fileName: 'x', ...more});
const app = more => ({app: {name: 'Face', typeName: 'watchFace', fileName: 'A'}, installedVersion: 1, latestVersion: 1, ...more});
const answers = more => ({'/api/updates/software': [], '/api/updates/apps': [app()], '/api/software': [], '/api/updates/software/install': {note: 'written'}, ...more});

test('an update that is written waits for the unplug until the server says otherwise', async () => {
  const garmin = answers({'/api/updates/software': [offer('new'), offer('installed', {isProductInstalled: true}), offer('kept', {onWatch: true})]});
  const page = updatesPage(garmin);
  await page.loadUpdates();
  const waits = 'On the watch · unplug to install';
  assert.deepEqual([page.status(), page.offers()], ['1 update available', [['Update', 'Install'], ['Installed', 'Reinstall'], [waits, 'Write again']]]);

  await page.installUpdate(page.state.updates.software[0]);
  assert.deepEqual([page.offers()[0], page.element('#badge-updates').hidden], [[waits, 'Write again'], true]);

  await page.loadUpdates();
  assert.deepEqual([page.status(), page.offers()[0]], ['1 update available', ['Update', 'Install']]);
});

test('the status says when a part of the check failed', async () => {
  const down = new Error('store answered 503');
  const status = async more => { const page = updatesPage(answers(more)); await page.loadUpdates(); return page.status(); };
  assert.equal(await status({}), 'no updates found');
  assert.equal(await status({'/api/updates/software': down}), 'some checks failed');
  assert.equal(await status({'/api/updates/apps': down}), 'some checks failed');
  assert.equal(await status({'/api/updates/apps': [app({error: 'store answered 503'})]}), 'some checks failed');
  assert.equal(await status({'/api/software': down}), 'some checks failed');
  assert.equal(await status({'/api/software': down, '/api/updates/software': [offer('a'), offer('b')]}), '2 updates available · some checks failed');

  const page = updatesPage(answers({'/api/updates/software': down, '/api/software': new Error('watch disconnected')}));
  await page.loadUpdates();
  assert.equal(page.element('#sw-list').innerHTML, '<li class="muted">store answered 503</li>');
  assert.match(page.element('#sw-inventory').innerHTML, /watch disconnected/);
});
