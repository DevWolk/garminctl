'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = readFileSync(path.join(__dirname, '../../internal/ship/web/ui/app.js'), 'utf8');
const between = (from, to) => source.slice(source.indexOf(from), source.indexOf(to));

test('the preview of a workout says how each step ends', async () => {
  const steps = [
    {type: 'warmup', duration: '10:00', target: 'hr zone 2'},
    {repeat: 3, steps: [{type: 'interval', reps: 8, exercise: 'SQUAT/GOBLET_SQUAT'}, {repeat: 2, steps: [{type: 'rest', sendOff: '2:00'}]}]},
    {type: 'interval', distance: '400m'},
    {type: 'interval', calories: 20},
    {type: 'cooldown', lap: true},
  ];
  const elements = {'#wk-spec': {value: '{"name": "x"}'}, '#wk-preview': {}};
  const sent = [];
  const context = {$: id => elements[id], api: async (...request) => { sent.push(request); return {name: 'x', sport: 'running', steps, estimatedSec: 905}; }};
  vm.runInNewContext([between('function fmtDur(sec)', 'function fmtHM('), between('async function previewWorkout()', 'async function createWorkout('), 'this.previewWorkout = previewWorkout;'].join('\n'), context);
  await context.previewWorkout();
  assert.equal(JSON.stringify(sent), '[["POST","/api/workouts/preview",{"spec":{"name":"x"}}]]');
  assert.deepEqual(elements['#wk-preview'].textContent.split('\n'), [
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
  const rows = [], list = {appendChild: row => rows.push(row)};
  const workouts = [{id: 42, name: 'Fixture <b>', sport: 'strength', estimatedSec: 905, updated: '2000-01-02'}, {id: 43, name: '', sport: 'open_water', estimatedSec: 0}];
  const context = {
    $: () => list, api: async (...request) => { assert.deepEqual(request, ['GET', '/api/workouts']); return workouts; },
    esc: text => text.replaceAll('<', '&lt;'), el: html => ({html, querySelectorAll: () => [{}, {}]}), previewWorkout: () => {},
  };
  vm.runInNewContext([between('const acronyms', '// Enum values whose'), between('function humanize(', 'function humanizeEnum('), between('function fmtDur(sec)', 'function fmtHM('), between('async function loadWorkouts()', 'function wkSpec()'), 'this.loadWorkouts = loadWorkouts;'].join('\n'), context);
  await context.loadWorkouts();
  assert.deepEqual(rows.map(({html}) => html.match(/<div class="what">(.*?)<\/div><div class="meta">(.*?)<\/div>/).slice(1)), [
    ['Fixture &lt;b>', 'Strength · 15:05 · 2000-01-02'],
    ['', 'Open water · 0:00'],
  ]);
});
