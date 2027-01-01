import { $, api, state } from './page.js';
import { accountError, esc } from './format.js';

// A section is a <details id="X"> with a <div id="X-list">. It is read when it is opened, because that
// takes a while, and once: a failed read is tried again the next time. url() names what to ask for and
// show(answer, list) fills the list.
const sections = new Map();
export function readWhenOpened(id, reading, url, show, { account = false } = {}) {
  const box = $(id), list = $(id + '-list'), say = (text) => { list.innerHTML = `<p class="muted">${esc(text)}</p>`; };
  let answer = null, turn = 0; // an answer counts when nothing newer was asked or dropped
  const forget = () => { answer = null; turn++; };
  const draw = () => { list.replaceChildren(); show(answer, list); };
  const read = async () => {
    forget();
    if (!account && !state.connected) { say('Connect the watch to see this.'); return; }
    const mine = turn;
    say(reading);
    try { const got = await api('GET', url()); if (mine === turn) { answer = got; draw(); } }
    catch (e) { if (mine === turn) say(accountError(e)); }
  };
  box.addEventListener('toggle', () => { if (box.open && !answer) read(); });
  const section = {
    account,
    // What it shows is old. A closed one is read when it is opened.
    async again() { if (box.open) await read(); else forget(); },
    redraw() { if (answer) draw(); },
    close() { forget(); box.open = false; list.replaceChildren(); },
    // One that was opened without the watch waits for it.
    async connected() { if (box.open && !answer) await read(); },
  };
  sections.set(id, section);
  return section;
}
const each = (account, act) => sections.forEach((s) => { if (s.account === account) act(s); });
export const readAgain = (id) => sections.get(id)?.again();
export const forgetWatchSections = () => each(false, (s) => s.close());
export const readOpenWatchSections = () => each(false, (s) => s.connected());
export const readAccountSectionsAgain = () => each(true, (s) => s.again());
