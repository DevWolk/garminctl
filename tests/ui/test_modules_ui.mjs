import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync, readdirSync} from 'node:fs';

const ui = new URL('../../internal/ship/web/ui/', import.meta.url);
const read = url => readFileSync(url, 'utf8');
// The modules of the page; app.js starts it.
const modules = readdirSync(ui).filter(name => name.endsWith('.js') && name !== 'app.js');
const sources = new Map([...['app.js', ...modules].map(name => [name, read(new URL(name, ui))]), ['desktop.js', read(new URL('../../internal/ship/desktop/desktop.js', import.meta.url))]]);
const importLine = /^import (.*) from '(.*)';$/gm;

test('importing a module of the page does nothing', async () => {
  // There is no document here, so a module that touches the page cannot be imported.
  // An import of a name that the other module does not have cannot either.
  const calls = [], kept = {};
  for (const name of ['fetch', 'setTimeout', 'setInterval']) { kept[name] = globalThis[name]; globalThis[name] = () => calls.push(name); }
  try { for (const name of modules) await import(new URL(name, ui)); } finally { Object.assign(globalThis, kept); }
  assert.deepEqual(calls, []);
});

test('every import is one line in the form these tests read', () => {
  for (const [name, source] of sources) assert.doesNotMatch(source.replace(importLine, ''), /\.js['"`]/, name);
});

test('a module imports what it uses of another one', async () => {
  // No build looks for a missing name, and the page fails only at the click that needs it.
  const names = new Set();
  for (const name of modules) for (const exported of Object.keys(await import(new URL(name, ui)))) names.add(exported);
  names.delete('start'); // every part has its own
  for (const [module, source] of sources) {
    const imported = new Set(Array.from(source.matchAll(importLine), ([, list]) => list.match(/[\w$]+/g)).flat());
    const code = source.replace(importLine, '').replace(/^\s*\/\/.*$/gm, '');
    const missing = [...names].filter(name => {
      const word = name.replaceAll('$', '\\$');
      const used = new RegExp(`(?<![\\w$.'/-])${word}(?=[([.,;)\\]])`), own = new RegExp(`(function|const|let|class) ${word}(?![\\w$])`);
      return !imported.has(name) && used.test(code) && !own.test(code);
    });
    assert.deepEqual(missing, [], `${module} uses these names of other modules without an import, or has a local one with the same name`);
  }
});

test('the modules do not import each other in a circle', () => {
  const imports = name => Array.from(sources.get(name).matchAll(importLine), ([, , from]) => from.replace('./', ''));
  const done = new Set();
  const visit = (name, path) => {
    assert.ok(!path.includes(name), [...path, name].join(' → '));
    if (done.has(name)) return;
    for (const next of imports(name)) visit(next, [...path, name]);
    done.add(name);
  };
  visit('app.js', []);
  assert.deepEqual(modules.filter(name => !done.has(name)), [], 'nothing imports these');
});

test('app.js starts every part that has something to start', async () => {
  const parts = [];
  for (const name of modules) if ((await import(new URL(name, ui))).start) parts.push(name.replace('.js', ''));
  const started = sources.get('app.js').match(/for \(const part of \[(.*)\]\) part\.start\(\);/)[1].split(', ');
  assert.deepEqual(started.toSorted(), parts.toSorted());
});

test('the desktop window imports what the page has', async () => {
  const imports = Array.from(sources.get('desktop.js').matchAll(/^import \{ (.*) \} from '\/(\w+\.js)';$/gm));
  assert.ok(imports.length > 0);
  for (const [, names, from] of imports) {
    const module = await import(new URL(from, ui));
    assert.deepEqual(names.split(', ').filter(name => !(name in module)), [], from);
  }
});
