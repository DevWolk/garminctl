import { $, api, el, state, toast } from './page.js';
import { accountError, delivered, esc, fmtDate, fmtDur, humanize } from './format.js';
import { loadNewFiles } from './pending.js';
import { connect } from './connection.js';
import { confirmDialog } from './dialog.js';

export async function loadWorkouts() {
  previewWorkout();
  const ul = $('#wk-list');
  try {
    const list = await api('GET', '/api/workouts');
    ul.innerHTML = list.length ? '' : '<li class="muted">No workouts in Garmin Connect yet.</li>';
    for (const w of list) {
      const li = el(`<li><div><div class="what">${esc(w.name)}</div><div class="meta">${esc(humanize(w.sport))} · ${fmtDur(w.estimatedSec)}${w.updated ? ' · ' + esc(fmtDate(w.updated)) : ''}</div></div><div class="side-btns"><button class="btn small">Send to watch</button><button class="btn small danger">Delete</button></div></li>`);
      const [send, del] = li.querySelectorAll('button');
      send.onclick = async () => { send.disabled = true; try { const r = await api('POST', `/api/workouts/${w.id}/send?name=${encodeURIComponent(w.name)}`); toast(r.note, delivered(r.pulled) ? '' : 'warn'); loadNewFiles(); } catch (e) { toast(e.message, 'bad'); } finally { send.disabled = false; } };
      del.onclick = async () => { if (!await confirmDialog({ title: `Delete “${w.name}” from Garmin Connect?`, body: '<p>The workout stays on the watch if it was sent already.</p>', ok: 'Delete' })) return; try { await api('DELETE', '/api/workouts/' + w.id); loadWorkouts(); } catch (e) { toast(e.message, 'bad'); } };
      ul.appendChild(li);
    }
  } catch (e) { ul.innerHTML = `<li class="muted">${esc(accountError(e))}</li>`; }
}
function wkSpec() { try { return JSON.parse($('#wk-spec').value); } catch (e) { toast('Check the workout JSON: ' + e.message, 'bad'); return null; } }
let wkTimer = null;
export async function previewWorkout() {
  let spec; try { spec = JSON.parse($('#wk-spec').value); } catch (e) { $('#wk-preview').textContent = 'Complete the JSON to preview the workout.'; return; }
  try { const r = await api('POST', '/api/workouts/preview', { spec }); $('#wk-preview').textContent = describeSteps(r.steps, 0) + `\n≈ ${fmtDur(r.estimatedSec)} total`; }
  catch (e) { $('#wk-preview').textContent = e.message; }
}
function describeSteps(steps, depth) {
  return steps.map((s) => s.repeat ? `${'  '.repeat(depth)}${s.repeat}×\n${describeSteps(s.steps, depth + 1)}` : `${'  '.repeat(depth)}${s.type || 'interval'}: ${s.duration || s.distance || (s.calories ? `${s.calories} kcal` : s.reps ? `${s.reps} reps` : s.sendOff ? `send-off ${s.sendOff}` : 'lap button')}${s.target ? ' @ ' + s.target : ''}${s.exercise ? ' · ' + s.exercise : ''}`).join('\n');
}
export async function createWorkout(local) {
  const spec = wkSpec(); if (!spec) return;
  const buttons = [$('#wk-create'), $('#wk-local')];
  for (const b of buttons) b.disabled = true; // a second click would save a second workout
  $('#wk-status').textContent = local ? 'Writing to the watch…' : 'Saving in Garmin Connect…';
  try {
    if (!local && !state.connected) await connect(); // a watch may be plugged in that nobody opened
    const send = !local && state.connected;
    const r = await api('POST', '/api/workouts', { spec, send, local });
    $('#wk-status').textContent = '';
    if (send || local) toast(r.note, local || delivered(r.pulled) ? '' : 'warn');
    else toast(r.note + ' Connect the watch and use “Send to watch” to put it there.', 'warn');
    loadWorkouts(); loadNewFiles();
  } catch (e) { $('#wk-status').textContent = ''; toast(e.message, 'bad'); }
  finally { for (const b of buttons) b.disabled = false; }
}

export function start() {
  $('#wk-spec').addEventListener('input', () => { clearTimeout(wkTimer); wkTimer = setTimeout(previewWorkout, 500); });
  $('#wk-create').onclick = () => createWorkout(false);
  $('#wk-local').onclick = () => createWorkout(true);
}
