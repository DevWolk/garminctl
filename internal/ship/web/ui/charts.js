import { state } from './page.js';

function svgChart(w, h, inner) { return `<svg viewBox="0 0 ${w} ${h}" preserveAspectRatio="none">${inner}</svg>`; }
// A row has no field for what Garmin Connect has no value of.
export const lacks = (row, key) => row[key] === undefined;
export function barChart(rows, key, opts) {
  const W = 400, H = 120, pad = 18, n = rows.length, bw = (W - pad) / n;
  const max = Math.max(opts.max || 0, ...rows.map((r) => r[key] || 0)) || 1;
  let g = '';
  rows.forEach((r, i) => {
    const v = r[key] || 0, bh = v / max * (H - pad - 4);
    if (!lacks(r, key)) g += `<rect class="bar${state.health.selDay === r.date ? ' sel' : ''}" data-date="${r.date}" x="${(pad + i * bw + 1).toFixed(1)}" y="${(H - pad - bh).toFixed(1)}" width="${Math.max(1, bw - 2).toFixed(1)}" height="${bh.toFixed(1)}"><title>${r.date}: ${v}${opts.unit || ''}</title></rect>`;
    if (i % Math.ceil(n / 7) === 0) g += `<text class="lbl" x="${(pad + i * bw + bw / 2).toFixed(1)}" y="${H - 5}" text-anchor="middle">${r.date.slice(5)}</text>`;
  });
  if (opts.goal) { const y = H - pad - opts.goal / max * (H - pad - 4); g += `<line class="goal" x1="${pad}" x2="${W}" y1="${y.toFixed(1)}" y2="${y.toFixed(1)}"/>`; }
  g += `<text class="lbl" x="2" y="10">${max}${opts.unit || ''}</text>`;
  return svgChart(W, H, g);
}
export function lineChart(rows, keys, opts) {
  const W = 400, H = 120, pad = 18, n = rows.length;
  const vals = rows.flatMap((r) => keys.filter((k) => !lacks(r, k)).map((k) => r[k]));
  if (!vals.length) return '<p class="muted">No data.</p>';
  const max = Math.max(...vals, 1), min = opts.zero ? 0 : Math.min(...vals);
  const x = (i) => pad + i * (W - pad) / Math.max(1, n - 1), y = (v) => H - pad - (v - min) / Math.max(1, max - min) * (H - pad - 8);
  let g = '';
  keys.forEach((k, ki) => {
    const pts = rows.map((r, i) => lacks(r, k) ? null : `${x(i).toFixed(1)},${y(r[k]).toFixed(1)}`).filter(Boolean);
    if (pts.length === 1) pts.push(pts[0]); // a line of one point is not drawn, a line of no length is a dot
    g += `<polyline class="line${ki ? ' teal' : ''}" points="${pts.join(' ')}"/>`;
  });
  rows.forEach((r, i) => { if (i % Math.ceil(n / 7) === 0) g += `<text class="lbl" x="${x(i).toFixed(1)}" y="${H - 5}" text-anchor="middle">${r.date.slice(5)}</text>`; });
  g += `<text class="lbl" x="2" y="10">${max}${opts.unit || ''}</text><text class="lbl" x="2" y="${H - pad}">${min}</text>`;
  return svgChart(W, H, g);
}
export function seriesChart(series, opts) {
  if (!series || !series.length) return '<p class="muted">No data.</p>';
  const W = 800, H = 120, pad = 18;
  const t0 = series[0][0], t1 = series[series.length - 1][0] || t0 + 1;
  const vals = series.map((p) => p[1]);
  const max = opts.max || Math.max(...vals, 1), min = opts.zero ? 0 : Math.min(...vals);
  const x = (t) => pad + (t - t0) / Math.max(1, t1 - t0) * (W - pad), y = (v) => H - pad - (v - min) / Math.max(1, max - min) * (H - pad - 8);
  const pts = series.map((p) => `${x(p[0]).toFixed(1)},${y(p[1]).toFixed(1)}`);
  let g = opts.area ? `<polygon class="area" points="${x(series[0][0]).toFixed(1)},${H - pad} ${pts.join(' ')} ${x(series[series.length - 1][0]).toFixed(1)},${H - pad}"/>` : '';
  g += `<polyline class="line${opts.teal ? ' teal' : ''}" points="${pts.join(' ')}"/>`;
  for (let h = 0; h <= 24; h += 6) { const t = new Date(t0); t.setHours(h, 0, 0, 0); if (t >= t0 && t <= t1) g += `<text class="lbl" x="${x(t.getTime()).toFixed(1)}" y="${H - 5}" text-anchor="middle">${h}:00</text>`; }
  g += `<text class="lbl" x="2" y="10">${max}</text><text class="lbl" x="2" y="${H - pad}">${min}</text>`;
  return svgChart(W, H, g);
}
export function seriesChartT(series, area) {
  const W = 800, H = 110, pad = 18, t1 = series[series.length - 1][0] || 1;
  const vals = series.map((p) => p[1]), max = Math.max(...vals), min = Math.min(...vals);
  const x = (t) => pad + t / t1 * (W - pad), y = (v) => H - pad - (v - min) / Math.max(1, max - min) * (H - pad - 8);
  const pts = series.map((p) => `${x(p[0]).toFixed(1)},${y(p[1]).toFixed(1)}`);
  let g = area ? `<polygon class="area" points="${x(0).toFixed(1)},${H - pad} ${pts.join(' ')} ${x(t1).toFixed(1)},${H - pad}"/>` : '';
  g += `<polyline class="line${area ? ' teal' : ''}" points="${pts.join(' ')}"/>`;
  for (let m = 0; m * 60000 <= t1; m += Math.max(5, Math.ceil(t1 / 60000 / 6 / 5) * 5)) g += `<text class="lbl" x="${x(m * 60000).toFixed(1)}" y="${H - 5}" text-anchor="middle">${m}'</text>`;
  g += `<text class="lbl" x="2" y="10">${max}</text><text class="lbl" x="2" y="${H - pad}">${min}</text>`;
  return svgChart(W, H, g);
}
