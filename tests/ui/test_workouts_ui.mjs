import {test} from 'node:test';
import assert from 'node:assert/strict';
import {loadWorkouts, previewWorkout} from '../../internal/ship/web/ui/workouts.js';
import {openPage} from './page.mjs';

test('the preview of a workout says how each step ends', async () => {
  const steps = [
    {type: 'warmup', duration: '10:00', target: 'hr zone 2'},
    {repeat: 3, steps: [{type: 'interval', reps: 8, exercise: 'SQUAT/GOBLET_SQUAT'}, {repeat: 2, steps: [{type: 'rest', sendOff: '2:00'}]}]},
    {type: 'interval', distance: '400m'},
    {type: 'interval', calories: 20},
    {type: 'cooldown', lap: true},
  ];
  const page = openPage(() => ({name: 'x', sport: 'running', steps, estimatedSec: 905}));
  page.element('#wk-spec').value = '{"name": "x"}';
  await previewWorkout();
  assert.deepEqual(page.requests, [{method: 'POST', url: '/api/workouts/preview', body: {spec: {name: 'x'}}}]);
  assert.deepEqual(page.element('#wk-preview').textContent.split('\n'), [
    'warmup: 10:00 @ hr zone 2',
    '3×',
    '  interval: 8 reps · SQUAT/GOBLET_SQUAT',
    '  2×',
    '    rest: send-off 2:00',
    'interval: 400m',
    'interval: 20 kcal',
    'cooldown: lap button',
    '≈ 15:05 total',
  ]);
});

test('the list of workouts says what each one is', async () => {
  const workouts = [{id: 42, name: 'Fixture <b>', sport: 'strength', estimatedSec: 905, updated: '2000-01-02'}, {id: 43, name: '', sport: 'open_water', estimatedSec: 0}];
  const page = openPage(() => workouts);
  await loadWorkouts();
  assert.deepEqual(page.asked(), ['GET /api/workouts']);
  assert.deepEqual(page.element('#wk-list').children.map(({html}) => html.match(/<div class="what">(.*?)<\/div><div class="meta">(.*?)<\/div>/).slice(1)), [
    ['Fixture &lt;b&gt;', 'Strength · 15:05 · Jan 2, 2000'],
    ['', 'Open water · 0:00'],
  ]);
});

test('without an account the list of workouts says where to sign in', async () => {
  const page = openPage(() => { throw Object.assign(new Error('not signed in to Garmin Connect'), {status: 401}); });
  await loadWorkouts();
  assert.equal(page.element('#wk-list').innerHTML, '<li class="muted">Sign in on the Garmin Connect tab first.</li>');
});
