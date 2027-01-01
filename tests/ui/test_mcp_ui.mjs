import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadMCP, mcpSetup, start} from '../../internal/ship/web/ui/mcp.js';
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

test('a call is named by its tool, and a failed one is marked', async () => {
  const time = new Date(2026, 11, 31, 18, 5).toISOString(), call = more => ({client: 'claude-code', startedAt: time, durationMs: 1051, ...more});
  const clients = [{name: 'claude-code', version: '3.4', connectedAt: time, lastSeen: time, sessionActive: true}, {name: 'codex', version: '', lastSeen: time}];
  const page = openPage(() => ({endpoint, status: {clients, activity: [call({tool: 'watch_info'}), call({tool: 'watch_<apps>', failed: true}), call({tool: 'cloud_sync', running: true})]}}));
  await loadMCP();
  const rows = id => page.element(id).innerHTML.split('</tr>').slice(0, -1).map(row => row.replace(/<[^>]+>/g, '|').replace(/\|+/g, '|'));
  assert.deepEqual(rows('#mcp-activity'), [
    '|watch_info|Success|1,051 ms|claude-code|Dec 31, 2026, 6:05 PM|', '|watch_&lt;apps&gt;|Error|1,051 ms|claude-code|Dec 31, 2026, 6:05 PM|', '|cloud_sync|Running|–|claude-code|Dec 31, 2026, 6:05 PM|',
  ]);
  assert.deepEqual([rows('#mcp-clients'), page.element('#mcp-status').textContent], [['|claude-code|3.4|Dec 31, 2026, 6:05 PM|Dec 31, 2026, 6:05 PM|'], 'MCP available · 1 open session']);
});

test('the selector lists every client once and an unknown choice falls back to the first', () => {
  const page = openPage();
  start();
  assert.deepEqual([...page.element('#mcp-client').innerHTML.matchAll(/value="(\w+)"/g)].map(([, id]) => id), ['claude', 'codex', 'gemini', 'antigravity']);
  assert.deepEqual(setup('unknown'), setup('claude'));
});
