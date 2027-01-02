import { state } from './page.js';
import { fmtDay } from './format.js';

// A row has no field for what Garmin Connect has no value of.
export const lacks = (row, key) => row[key] === undefined;
const noData = '<p class="muted">No data.</p>';
// The marks are drawn in a field of 1000 by 100 that is stretched to its place. The ends of its scale and
// the names of its times are text around it, which stretching would spoil.
function plot(marks, [min, max], times) {
  return `<div class="plot"><div class="scale"><span>${max.toLocaleString()}</span><span>${min.toLocaleString()}</span></div><svg viewBox="0 0 1000 100" preserveAspectRatio="none"><path class="base" d="M0 100H1000"/>${marks}</svg><div class="times">${times.map(([x, text]) => `<span style="left:${(x / 10).toFixed(1)}%">${text}</span>`).join('')}</div></div>`;
}
// Values that are all the same need a scale too: it reaches from zero to them.
function scaleOf(values, { max, zero } = {}) {
  const top = max || Math.max(...values), low = zero ? 0 : Math.min(...values);
  return low === top ? [Math.min(0, top), Math.max(1, top)] : [low, top];
}
const heightOn = ([min, max]) => (v) => 100 - (v - min) / (max - min) * 100;
const path = (points, kind) => `<polyline class="line${kind}" points="${points.map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`).join(' ')}"/>`;

// One place per day, which answers the pointer in all of its height: a bar may be low or missing.
const middle = (rows, i) => (i + .5) / rows.length * 1000;
function dayChart(rows, scale, textOf, { line = '', barOf = () => '', goal = '' }) {
  const wide = 1000 / rows.length, every = Math.ceil(rows.length / 5);
  const days = rows.map((r, i) => `<g class="day${state.health.selDay === r.date ? ' sel' : ''}" data-date="${r.date}"><title>${fmtDay(r.date)}: ${textOf(r)}</title><rect class="place" x="${(i * wide).toFixed(1)}" width="${wide.toFixed(1)}" height="100"/>${barOf(r, middle(rows, i) - wide * .35, wide * .7)}</g>`);
  return plot(days.join('') + line + goal, scale, rows.flatMap((r, i) => (i % every ? [] : [[middle(rows, i), fmtDay(r.date)]])));
}
// Bars from zero, or from what the field low has of the same day.
export function barChart(rows, key, { max = 0, goal = 0, low, unit = '' } = {}) {
  const scale = [0, Math.max(max, goal, ...rows.map((r) => r[key] || 0)) || 1], y = heightOn(scale);
  const known = (r) => !lacks(r, key) && !(low && lacks(r, low));
  return dayChart(rows, scale,
    (r) => (known(r) ? `${low ? r[low] + '–' : ''}${r[key].toLocaleString()}${unit}` : 'no data'),
    {
      barOf: (r, x, width) => (known(r) ? `<rect class="bar" x="${x.toFixed(1)}" y="${y(r[key]).toFixed(1)}" width="${width.toFixed(1)}" height="${(y(low ? r[low] : 0) - y(r[key])).toFixed(1)}"/>` : ''),
      goal: goal ? `<path class="goal" d="M0 ${y(goal).toFixed(1)}H1000"/>` : '',
    });
}
export function lineChart(rows, key, { unit = '' } = {}) {
  const known = rows.flatMap((r, i) => (lacks(r, key) ? [] : [[middle(rows, i), r[key]]]));
  if (!known.length) return noData;
  const scale = scaleOf(known.map(([, v]) => v)), y = heightOn(scale), points = known.map(([x, v]) => [x, y(v)]);
  if (points.length === 1) points.push(points[0]); // a line of one point is not drawn, a line of no length is a dot
  return dayChart(rows, scale, (r) => (lacks(r, key) ? 'no data' : r[key] + unit), { line: path(points, '') });
}
// A line of values over time, from a first moment to a last one.
function timeChart(series, first, last, opts, times) {
  const scale = scaleOf(series.map(([, v]) => v), opts), y = heightOn(scale), x = (t) => (t - first) / (last - first || 1) * 1000;
  const points = series.map(([t, v]) => [x(t), y(v)]);
  const area = opts.area ? `<polygon class="area" points="${points[0][0].toFixed(1)},100 ${points.map(([px, py]) => `${px.toFixed(1)},${py.toFixed(1)}`).join(' ')} ${points.at(-1)[0].toFixed(1)},100"/>` : '';
  return plot(area + path(points, opts.teal ? ' teal' : ''), scale, times.map(([t, text]) => [x(t), text]));
}
// The samples of one day.
export function seriesChart(series, opts) {
  if (!series?.length) return noData;
  const first = series[0][0], last = series.at(-1)[0];
  const hours = [0, 6, 12, 18, 24].map((h) => [new Date(first).setHours(h, 0, 0, 0), `${h}:00`]);
  return timeChart(series, first, last, opts, hours.filter(([t]) => t >= first && t <= last));
}
// The samples of an activity, by the time since its start.
export function seriesChartT(series, area) {
  const last = series.at(-1)[0], minutes = last / 60000, every = Math.max(5, Math.ceil(minutes / 30) * 5);
  return timeChart(series, 0, last, { area, teal: area }, Array.from({ length: Math.floor(minutes / every) + 1 }, (_, i) => [i * every * 60000, `${i * every} min`]));
}
