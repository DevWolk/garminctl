// The page without a browser. An element is made when the page asks for it and
// remembers what was put into it; the test stands for the server and the user.
import {readFileSync} from 'node:fs';
import {start as startDialogs} from '../../internal/ship/web/ui/dialog.js';
import {state} from '../../internal/ship/web/ui/page.js';

const fresh = structuredClone(state);
const index = readFileSync(new URL('../../internal/ship/web/ui/index.html', import.meta.url), 'utf8');

// The page's own timers, such as the one that takes a message away, must not keep
// the test process waiting.
for (const name of ['setTimeout', 'setInterval']) {
  const begin = globalThis[name];
  globalThis[name] = (...timer) => begin(...timer).unref();
}

Object.assign(globalThis, {window: globalThis, PopStateEvent: Event});

export class Element {
  // Of its own tag it knows the type and the value of an <input> and what data-… holds.
  constructor(html = '') {
    this.html = html;
    const tag = html.match(/^<[^>]*>/)?.[0] || '';
    this.type = tag.match(/^<input type="(\w+)"/)?.[1];
    if (tag.startsWith('<input')) this.value = this.defaultValue = tag.match(/ value="([^"]*)"/)?.[1] || '';
    for (const [, name, value] of tag.matchAll(/ data-(\w+)="([^"]*)"/g)) this.dataset[name] = value;
  }
  textContent = ''; value = ''; hidden = false; checked = false; disabled = false; classes = new Set();
  children = []; parts = new Map(); listeners = {}; attributes = []; style = {}; dataset = {}; validity = {valid: true};
  classList = {
    add: name => this.classes.add(name), remove: name => this.classes.delete(name),
    toggle: (name, on = !this.classes.has(name)) => (on ? this.classes.add(name) : this.classes.delete(name)),
  };
  #written = '';
  get innerHTML() { return this.#written + this.children.map(child => child.html).join(''); }
  set innerHTML(html) { this.#written = html; this.children = []; }
  get content() { return {firstElementChild: new Element(this.innerHTML)}; } // of a <template>
  // A control that is asked for by an attribute, such as [data-key] or [name=reps], is made of its tag.
  querySelector(selector) {
    if (!this.parts.has(selector)) {
      const [, attribute, value] = selector.match(/^\[([\w-]+)(?:=(\w+))?\]$/) || [];
      const tag = attribute && this.html.match(new RegExp(`<[^<>]* ${attribute}=${value ? `"${value}"` : ''}[^<>]*>`));
      this.parts.set(selector, new Element(tag ? tag[0] : ''));
    }
    return this.parts.get(selector);
  }
  // As many as the element was made with; only for the name of a tag.
  querySelectorAll(tag) {
    const found = /^\w+$/.test(tag) ? this.html.match(new RegExp(`<${tag}[ >]`, 'g')) || [] : [];
    return found.map((_, i) => this.querySelector(`${tag} ${i}`));
  }
  append(...nodes) { this.children.push(...nodes); }
  appendChild(node) { this.children.push(node); }
  replaceChildren(...nodes) { this.innerHTML = ''; this.children = nodes; }
  addEventListener(name, listener) { this.listeners[name] = listener; }
  dispatch(name, event) { return this.listeners[name]({target: this, ...event}); }
  setAttribute(name, value) { this.attributes.push(`${name}=${value}`); }
  removeAttribute(name) { this.attributes.push(`no ${name}`); }
  contains() { return false; }
  select() { this.selected = true; }
  focus(options) { Element.focused = this; Element.focusOptions = options; }
  scrollIntoView(options) { Element.scrolled = this; Element.scrollOptions = options; }
  setCustomValidity(text) { this.problem = text; this.validity = {valid: !text}; }
  reportValidity() { Element.reported = this; return this.validity.valid; }
  closest() { return this.parent ??= new Element(); }
  prepend(...nodes) { this.children.unshift(...nodes); }
  replaceWith(node) { this.replaced = node; }
  options = [];
  remove() { this.removed = true; }
}

// A <dialog>. The event of its closing comes later, as in a browser, so the page can
// open it again before. decide answers a question at once; without it the question
// stays open.
class Dialog extends Element {
  open = false; returnValue = ''; asked = [];
  constructor(title) { super(); this.title = title; }
  showModal() {
    if (this.open) throw new Error('InvalidStateError: already open');
    this.open = true;
    this.asked.push(this.title.textContent);
    if (this.decide) this.close(this.decide());
  }
  close(value) {
    if (!this.open) return;
    if (value !== undefined) this.returnValue = value;
    this.open = false;
    setImmediate(() => this.dispatch('close'));
  }
}

// What the server really answers; tests/contracts compares these files with it.
export const recorded = name => JSON.parse(readFileSync(new URL(`answers/${name}.json`, import.meta.url), 'utf8'));

// clickLink is a click on a link of the page, inside list when the link is in one. It returns
// whether the page leaves the click to the browser.
export function clickLink(href, {list = null, ...keys} = {}) {
  let left = true;
  const {pathname, search} = new URL(href, 'http://page'), link = {pathname, search, closest: () => list};
  const event = Object.assign(new Event('click'), {...keys, preventDefault() { left = false; }});
  window.dispatchEvent(Object.defineProperty(event, 'target', {value: {closest: () => link}}));
  return left;
}

// settled waits until the page has done what it can do without another answer.
export async function settled() { for (let i = 0; i < 3; i++) await new Promise(setImmediate); }

// openPage shows an empty page. answer(method, url, body) returns what the server
// sends; an error it throws is a refusal, with its status or 500. A TypeError is what
// fetch throws when nothing answers.
export function openPage(answer = () => ({})) {
  for (const key of Object.keys(state)) delete state[key];
  Object.assign(state, structuredClone(fresh));

  const root = new Element(), events = new EventTarget(), requests = [];
  const element = selector => root.querySelector(selector);
  const dialog = new Dialog(element('#dlg-title'));
  root.parts.set('#dlg', dialog);
  const tabs = Array.from(index.matchAll(/data-tab="([a-z]+)"/g), ([, tab]) => Object.assign(new Element(), {dataset: {tab}}));
  // The elements of index.html that have an attribute such as data-source.
  const marks = new Map(), marked = selector => {
    const name = selector.match(/\[data-(\w+)\]$/)?.[1];
    if (!marks.has(selector)) marks.set(selector, name ? Array.from(index.matchAll(new RegExp(`data-${name}="([^"]+)"`, 'g')), ([, value]) => Object.assign(new Element(), {dataset: {[name]: value}})) : []);
    return marks.get(selector);
  };
  const goTo = address => { const {origin, pathname, search} = new URL(address, 'http://page'); globalThis.location = {origin, pathname, search}; };
  goTo('/');
  for (const name of ['addEventListener', 'dispatchEvent']) globalThis[name] = events[name].bind(events);
  globalThis.history = {pushState: (data, title, address) => goTo(address), replaceState: (data, title, address) => goTo(address)};
  // In a narrow window a detail is below its list instead of beside it.
  Element.narrow = false;
  globalThis.getComputedStyle = () => ({position: Element.narrow ? 'static' : 'sticky'});
  globalThis.document = {
    querySelector: element, getElementById: id => element('#' + id), createElement: () => new Element(),
    querySelectorAll: selector => selector === '.nav-item[data-tab]' ? tabs : marked(selector),
  };
  globalThis.fetch = async (url, {method, body}) => {
    const request = {method, url, body: body && JSON.parse(body)};
    requests.push(request);
    try {
      const value = await answer(method, url, request.body);
      return {ok: true, status: 200, json: async () => structuredClone(value)};
    } catch (error) {
      if (error instanceof TypeError) throw error;
      return {ok: false, status: error.status ?? 500, json: async () => ({error: error.message})};
    }
  };
  startDialogs();
  return {
    element, dialog, goTo, requests,
    asked: () => requests.map(({method, url}) => `${method} ${url}`),
    // Every message as [text, kind].
    toasts: () => element('#toasts').children.map(({html}) => html.match(/^<div class="toast (.*?)" role="status">(.*)<\/div>$/).slice(1).reverse()),
  };
}

// openAnswers leaves every request open until the test answers it, in any order.
export function openAnswers() {
  const waiting = [];
  const page = openPage((method, url, body) => new Promise((resolve, reject) => waiting.push({method, url, body, resolve, reject})));
  const settle = how => async (url, value) => {
    const at = waiting.findIndex(request => request.url === url);
    if (at < 0) throw new Error(`${url} is not among ${waiting.map(request => request.url)}`);
    waiting.splice(at, 1)[0][how](value);
    await settled();
  };
  return {...page, waiting, open: () => waiting.map(({method, url}) => `${method} ${url}`), answer: settle('resolve'), fail: (url, text, status) => settle('reject')(url, Object.assign(new Error(text), {status})), lose: url => settle('reject')(url, new TypeError('Failed to fetch'))};
}
