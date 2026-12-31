'use strict';
// The versions of the running programs; they differ when the window uses a server
// that was started separately.
window.applicationPage = (() => {
  const versions = document.getElementById('application-versions');
  const error = document.getElementById('application-error');
  const shown = new Map();
  function show(program, version) {
    if (!shown.has(program)) {
      const name = document.createElement('dt');
      name.textContent = program;
      shown.set(program, document.createElement('dd'));
      versions.append(name, shown.get(program));
    }
    shown.get(program).textContent = version;
  }
  return {
    async activate() {
      try {
        show('Server', (await api('GET', '/api/server')).version);
        error.textContent = '';
      } catch (failure) { error.textContent = 'Could not read the version of the server: ' + failure.message; }
    },
    desktop(version) { show('Desktop app', version); },
  };
})();
