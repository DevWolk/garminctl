import {test} from 'node:test';
import assert from 'node:assert/strict';
import {mcpSetup, start} from '../../internal/ship/web/ui/mcp.js';
import {openPage} from './page.mjs';

const endpoint = 'http://127.0.0.1:8787/mcp';
const setup = client => mcpSetup(client, endpoint);

test('each terminal client gets its own one-line command for the shown endpoint', () => {
  assert.equal(setup('claude').text, `claude mcp add --transport http --scope user garminctl ${endpoint}`);
  assert.equal(setup('codex').text, `codex mcp add garminctl --url ${endpoint}`);
  assert.equal(setup('gemini').text, `gemini mcp add --transport http --scope user garminctl ${endpoint}`);

  for (const client of ['claude', 'codex', 'gemini']) {
    assert.match(setup(client).label, /run once in your terminal$/);
    assert.equal(setup(client).action, 'Copy command');
  }
});

test('Antigravity gets a configuration block with its own URL key and file', () => {
  const {label, action, text} = setup('antigravity');
  assert.deepEqual(JSON.parse(text), {mcpServers: {garminctl: {serverUrl: endpoint}}});
  assert.match(label, /~\/\.gemini\/config\/mcp_config\.json$/);
  assert.equal(action, 'Copy configuration');
});

test('the selector lists every client once and an unknown choice falls back to the first', () => {
  const page = openPage();
  start();
  assert.deepEqual([...page.element('#mcp-client').innerHTML.matchAll(/value="(\w+)"/g)].map(([, id]) => id), ['claude', 'codex', 'gemini', 'antigravity']);
  assert.deepEqual(setup('unknown'), setup('claude'));
});
