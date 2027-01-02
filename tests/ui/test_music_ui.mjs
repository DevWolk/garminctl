import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadMusic, start} from '../../internal/ship/web/ui/music.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {openPage, settled} from './page.mjs';

const text = html => html.replace(/<[^>]+>/g, '|').replace(/[|\s]*\|[|\s]*/g, '|');
const track = more => ({path: 'Music/a.mp3', title: 'Waves', folder: 'Music', size: 7600000, ...more});

async function musicTab(lib, answer = () => ({})) {
  const page = openPage((method, url) => (url === '/api/music' && method === 'GET' ? {bytes: 7600000, tracks: [], playlists: [], providers: [], ...lib} : answer(method, url)));
  state.connected = true;
  start();
  await loadMusic();
  return {...page, rows: id => page.element(id).children.map(row => text(row.html))};
}

test('a track is named by its title, then by what is known of its artist and album', async () => {
  const page = await musicTab({
    tracks: [track({artist: 'The <Fixtures>', album: 'First'}), track({artist: 'The <Fixtures>'}), track({folder: 'Podcasts'})],
    playlists: [{name: 'Running', path: 'Music/Running.m3u8', tracks: ['a', 'b']}, {name: 'One', path: 'Music/One.m3u8', tracks: ['a']}],
  });
  assert.deepEqual(page.rows('#music-table tbody'), ['|Waves|The &lt;Fixtures&gt; · First|7.6 MB|', '|Waves|The &lt;Fixtures&gt;|7.6 MB|', '|Waves|Podcasts|7.6 MB|']);
  assert.deepEqual(page.rows('#music-playlists'), ['|Running|2 tracks ·|Music/Running.m3u8|Delete|', '|One|1 track ·|Music/One.m3u8|Delete|']);
  assert.equal(page.element('#music-status').textContent, '3 tracks · 7.6 MB');
});

test('music that could not be read does not ask for the watch that is there', async () => {
  const page = openPage(() => { throw new Error('<watch> is busy'); });
  state.connected = true;
  await loadMusic();
  assert.deepEqual(['#music-table tbody', '#music-playlists'].map(id => text(page.element(id).innerHTML)), ['|&lt;watch&gt; is busy|', '|Could not be read.|']);
});

test('what was copied and what will be deleted is counted', async () => {
  const page = await musicTab({tracks: [track(), track({path: 'Music/b.mp3'})]}), field = page.element('#music-files'), file = name => ({name, arrayBuffer: async () => '{}'});
  const copy = async names => { field.files = names.map(file); await field.dispatch('change'); await settled(); return page.toasts().at(-1); };
  assert.deepEqual([await copy(['a.mp3']), await copy(['a.mp3', 'b.mp3'])], [['1 file copied to the watch', ''], ['2 files copied to the watch', '']]);
  page.dialog.decide = () => 'cancel';
  const choose = async row => { page.element('#music-table tbody').children[row].querySelector('input').onchange({target: {checked: true}}); await page.element('#music-delete').onclick(); return page.dialog.asked.at(-1); };
  assert.deepEqual([await choose(0), await choose(1)], ['Delete 1 file from the watch?', 'Delete 2 files from the watch?']);
});
