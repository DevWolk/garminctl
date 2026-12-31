import { $, api } from './page.js';

// The versions of the running programs; they differ when the window uses a server
// that was started separately.
const shown = new Map();
export function showVersion(program, version) {
  if (!shown.has(program)) {
    const name = document.createElement('dt');
    name.textContent = program;
    shown.set(program, document.createElement('dd'));
    $('#application-versions').append(name, shown.get(program));
  }
  shown.get(program).textContent = version;
}
export async function showServerVersion() {
  try {
    showVersion('Server', (await api('GET', '/api/server')).version);
    $('#application-error').textContent = '';
  } catch (failure) { $('#application-error').textContent = 'Could not read the version of the server: ' + failure.message; }
}
