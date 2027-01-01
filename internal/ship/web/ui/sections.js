import { $, api, state } from './page.js';
import { accountError, esc } from './format.js';

// A section is a <details id="X"> with a <div id="X-list">. It is read when it is opened, because that
// takes a while, and once: a failed read is tried again the next time. url() names what to ask for and
// show(answer, list) fills the list. The returned function reads it again.
const ofWatch = []; // the sections whose content goes with the watch
export function readWhenOpened(id, reading, url, show, { account = false } = {}) {
  const box = $(id), list = $(id + '-list');
  let read = false, turn = 0;
  const load = async () => {
    const epoch = state.epoch, mine = ++turn, gone = () => mine !== turn || (!account && epoch !== state.epoch);
    list.innerHTML = `<p class="muted">${reading}</p>`;
    read = false;
    try { const answer = await api('GET', url()); if (gone()) return; list.replaceChildren(); show(answer, list); read = true; }
    catch (e) { if (!gone()) list.innerHTML = `<p class="muted">${esc(accountError(e))}</p>`; }
  };
  box.addEventListener('toggle', () => { if (box.open && !read) load(); });
  if (!account) ofWatch.push(() => { read = false; box.open = false; list.replaceChildren(); });
  return load;
}
export const forgetWatchSections = () => ofWatch.forEach((forget) => forget());
