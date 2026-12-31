'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const context = {window: {}};
vm.runInNewContext(readFileSync(path.join(__dirname, '../../internal/ship/web/ui/face.js'), 'utf8'), context);
const {render} = context.window.EasyFace;

// The palette value -11 stands for the first colour typed into the settings.
const background = typed => render({bg_color: -11, cust_color1: typed}, {}).match(/<circle [^>]*fill="([^"]*)"/)[1];

test('a typed colour is used only when it is one', () => {
  assert.equal(background('12Ab9F'), '#12Ab9F');
  for (const typed of [undefined, '', 'red', '12AB9', '12AB9F0', '#12AB9', '000000"/><image href="x" onerror="alert(1)']) {
    assert.equal(background(typed), '#FF0000', `typed ${typed}`);
  }
});
