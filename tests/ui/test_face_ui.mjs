import {mock, test} from 'node:test';
import assert from 'node:assert/strict';
import {EasyFace} from '../../internal/ship/web/ui/face.js';
import {loadHeroFace} from '../../internal/ship/web/ui/overview.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {openPage} from './page.mjs';

// The palette value -11 stands for the first colour typed into the settings.
const background = typed => EasyFace.render({bg_color: -11, cust_color1: typed}, {}).match(/<circle [^>]*fill="([^"]*)"/)[1];

test('a typed colour is used only when it is one', () => {
  assert.equal(background('12Ab9F'), '#12Ab9F');
  for (const typed of [undefined, '', 'red', '12AB9', '12AB9F0', '#12AB9', '000000"/><image href="x" onerror="alert(1)']) {
    assert.equal(background(typed), '#FF0000', `typed ${typed}`);
  }
});

test('the face on the overview shows the settings of the watch', async () => {
  mock.timers.enable({apis: ['Date'], now: new Date(2026, 11, 1, 15, 4)}); // the face shows the time
  const items = [{key: 'hours24', value: 0}, {key: 'bg_color', value: -11}, {key: 'cust_color1', value: '12AB9F'}];
  const page = openPage((method, url) => (url === '/api/apps' ? [{id: 'other', fileName: 'OTHER'}, {id: '7c993e2b-70b3-459a-bbe0-db48a89af5a8', fileName: 'FACE'}] : {items}));
  const shown = async timeMode => {
    state.rows = [{field: 'timeMode', value: timeMode}];
    await loadHeroFace();
    const face = page.element('#hero-face').innerHTML;
    return [face.match(/<circle [^>]*fill="([^"]*)"/)[1], ...Array.from(face.matchAll(/class="face-hit">(\d+)</g), ([, digits]) => digits)];
  };
  assert.deepEqual(await shown('hour24'), ['#12AB9F', '15', '04']);
  assert.deepEqual(await shown('hour12'), ['#12AB9F', '3', '04']);
  assert.equal(page.asked().at(-1), 'GET /api/apps/FACE/settings');
  mock.timers.reset();
});
