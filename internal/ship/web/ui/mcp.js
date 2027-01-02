import { $, api, prefs, state, toast } from './page.js';
import { esc, fmtWhen, plural } from './format.js';

// Connection text per assistant, for the endpoint this server reports.
const command = 'run once in your terminal';
const clients = [
  {id: 'claude', name: 'Claude Code', where: command, action: 'Copy command',
    text: url => `claude mcp add --transport http --scope user garminctl ${url}`},
  {id: 'codex', name: 'Codex CLI', where: command, action: 'Copy command',
    text: url => `codex mcp add garminctl --url ${url}`},
  {id: 'gemini', name: 'Gemini CLI', where: command, action: 'Copy command',
    text: url => `gemini mcp add --transport http --scope user garminctl ${url}`},
  {id: 'antigravity', name: 'Antigravity', where: 'merge into ~/.gemini/config/mcp_config.json', action: 'Copy configuration',
    text: url => JSON.stringify({mcpServers: {garminctl: {serverUrl: url}}}, null, 2)},
];
export function mcpSetup(id, url) {
  const client = clients.find(candidate => candidate.id === id) || clients[0];
  return {label: `${client.name} — ${client.where}`, action: client.action, text: client.text(url)};
}

let loading = false, endpoint = '';
// The poll calls this every few seconds: an unchanged field keeps the user's selection.
const showSetup = () => {
  if (!endpoint) return;
  const setup = mcpSetup($('#mcp-client').value, endpoint), field = $('#mcp-setup');
  $('#mcp-setup-label').textContent = setup.label;
  $('#mcp-setup-copy').textContent = setup.action;
  if (field.value === setup.text) return;
  field.value = setup.text;
  field.rows = setup.text.split('\n').length;
};
const when = (value) => value ? fmtWhen(value) : '–';
export async function loadMCP() {
  if (loading) return;
  loading = true;
  try {
    const data = await api('GET', '/api/mcp');
    $('#mcp-endpoint').value = data.endpoint;
    endpoint = data.endpoint;
    showSetup();
    const clients = data.status.clients || [], calls = data.status.activity || [];
    const active = clients.filter(client => client.sessionActive);
    $('#mcp-status').textContent = `MCP available · ${plural(active.length, 'open session')}`;
    $('#mcp-clients').innerHTML = active.length ? active.map(client => `<tr><th scope="row" class="line">${esc(client.name)}</th><td>${esc(client.version || '–')}</td><td class="line">${esc(when(client.connectedAt))}</td><td class="line">${esc(when(client.lastSeen))}</td></tr>`).join('') : '<tr><td colspan="4" class="muted">No open sessions. Connect an assistant using the command or URL above.</td></tr>';
    const recent = clients.filter(client => !client.sessionActive);
    $('#mcp-recent').innerHTML = recent.length ? recent.map(client => `<p>${esc(client.name)} ${esc(client.version)} · last seen ${esc(when(client.lastSeen))}</p>`).join('') : '<p>No closed sessions yet.</p>';
    $('#mcp-activity').innerHTML = calls.length ? calls.map(call => `<tr><th scope="row" class="long">${esc(call.tool)}</th><td class="state">${call.running ? 'Running' : call.failed ? '<span class="tag crit">Error</span>' : 'Success'}</td><td class="num">${call.running ? '–' : esc(call.durationMs.toLocaleString() + ' ms')}</td><td class="line">${esc(call.client)}</td><td class="line">${esc(when(call.startedAt))}</td></tr>`).join('') : '<tr><td colspan="5" class="muted">No tool calls yet.</td></tr>';
  } catch (error) {
    $('#mcp-status').textContent = `MCP status unavailable: ${error.message}`;
  } finally { loading = false; }
}

export function start() {
  const client = $('#mcp-client');
  client.innerHTML = clients.map(({id, name}) => `<option value="${esc(id)}">${esc(name)}</option>`).join('');
  client.value = prefs.get('mcpClient', client.value);
  client.onchange = () => { prefs.set('mcpClient', client.value); showSetup(); };
  $('#mcp-refresh').onclick = loadMCP;
  document.querySelectorAll('[data-mcp-copy]').forEach(button => {
    button.onclick = async () => {
      const input = document.getElementById(button.dataset.mcpCopy);
      if (!input.value) return;
      try {
        if (window.runtime?.ClipboardSetText) await window.runtime.ClipboardSetText(input.value);
        else await navigator.clipboard.writeText(input.value);
        toast('Copied');
      } catch {
        input.focus(); input.select(); toast('Copy the selected text');
      }
    };
  });
  setInterval(() => { if (state.tab === 'ai' && !document.hidden) loadMCP(); }, 3000);
}
