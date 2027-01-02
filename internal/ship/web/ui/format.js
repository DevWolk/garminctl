export function esc(s) { return String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])); }
export function fmt(v) { if (v === null || v === undefined) return ''; if (Array.isArray(v)) return v.map((x) => x === null ? '–' : fmt(x)).join(', '); return String(v); }
const acronyms = new Set(['utc', 'hr', 'ble', 'gps', 'id', 'bpm', 'ant', 'lte', 'wifi', 'ohr', 'hrv', 'ftp', 'aod', 'am', 'pm', 'iq', 'dnd', 'db']);
// Enum values whose generated label reads badly; the rest go through humanize.
const enumLabels = { hour12: '12-hour', hour24: '24-hour', hour12WithSeconds: '12-hour with seconds', hour24WithSeconds: '24-hour with seconds' };
export function humanize(s) {
  if (!s) return '';
  const words = String(s).replace(/^unknown(\d+)$/, 'Field $1').replace(/([a-z0-9])([A-Z])/g, '$1 $2').replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2').split(/[\s_-]+/).filter(Boolean)
    .map((w) => (acronyms.has(w.toLowerCase()) ? w.toUpperCase() : w.toLowerCase()));
  if (!words.length) return '';
  words[0] = words[0][0].toUpperCase() + words[0].slice(1);
  return words.join(' ');
}
// A name such as autoBrightness becomes words. What garminctl's notes call a value is written for people already.
export function humanizeEnum(s) { return typeof s === 'string' ? enumLabels[s] || (/^\w+$/.test(s) ? humanize(s) : s) : fmt(s); }
export const plural = (n, one, many = one + 's') => `${n.toLocaleString()} ${n === 1 ? one : many}`;
// What the page says when Garmin Connect is not signed in, or why the sign-in did not count, and any other error as it is.
export function accountError(e) {
  if (e.status !== 401) return e.message;
  const [, reason] = e.message.split(/: (.*)/s);
  return reason ? `Garmin Connect: ${reason}.` : 'Sign in on the Garmin Connect tab first.';
}
export function hex6(n) { return (Number(n) >>> 0 & 0xFFFFFF).toString(16).padStart(6, '0').toUpperCase(); }
export function writtenCount(files) { return (files || []).filter((f) => !f.error && f.path).length; }
// Whether the file that was asked for arrived and nothing failed.
export function delivered(files) { return writtenCount((files || []).filter((f) => !f.waited)) > 0 && files.every((f) => !f.error); }
export function fmtSize(n) { return n >= 1e9 ? (n / 1e9).toFixed(2) + ' GB' : n >= 1e6 ? (n / 1e6).toFixed(1) + ' MB' : n >= 1e3 ? Math.round(n / 1e3) + ' kB' : n + ' B'; }
// A day comes as 2026-12-31 and a time as 2026-12-31T18:00:00, with a zone, with a space for the T, or in milliseconds.
const moment = (v) => new Date(typeof v === 'string' ? v.replace(/^[\d-]{10}$/, '$&T00:00').replace(' ', 'T') : v);
export const fmtDay = (v) => moment(v).toLocaleDateString([], { month: 'short', day: 'numeric' });
export const fmtDate = (v) => moment(v).toLocaleDateString([], { dateStyle: 'medium' });
export const fmtWhen = (v) => moment(v).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
export const fmtTime = (v) => moment(v).toLocaleTimeString([], { timeStyle: 'short' });
export function fmtDur(sec) { sec = Math.round(sec || 0); const h = Math.floor(sec / 3600), m = Math.floor(sec % 3600 / 60), s = sec % 60; return h ? `${h}:${pad2(m)}:${pad2(s)}` : `${m}:${pad2(s)}`; }
export function pad2(n) { return String(n).padStart(2, '0'); }
export function fmtHM(sec) { const min = Math.round(sec / 60), h = Math.floor(min / 60), m = min % 60; return h ? `${h}h ${pad2(m)}m` : `${m}m`; }
export function pace(spd) { return spd ? `${fmtDur(1000 / spd)} /km` : ''; }
export const kindLabel = { activity: 'Activity', glance: 'Glance', app: 'App', watchface: 'Watch face', widget: 'Widget', datafield: 'Data field', music: 'Music provider', audio: 'Audio' };
export const kindName = (type) => kindLabel[type] || humanize(type);
export const kindPlural = { activity: 'Activities', glance: 'Glances', app: 'Apps', watchface: 'Watch faces', widget: 'Widgets', datafield: 'Data fields', music: 'Music', audio: 'Audio' };
export function fmtCount(n) { return n >= 1e6 ? (n / 1e6).toFixed(1) + 'M' : n >= 1e3 ? Math.round(n / 1e3) + 'k' : String(n); }
export function stars(r) { return r ? `★ ${Number(r).toFixed(1)}` : 'no rating'; }
