import {test} from 'node:test';
import assert from 'node:assert/strict';
import {showConnectActivity, showSource, start as startConnect} from '../../internal/ship/web/ui/connectactivities.js';
import {start as startGoals} from '../../internal/ship/web/ui/goals.js';
import {renderExtras, start as startHealth} from '../../internal/ship/web/ui/health.js';
import {loadNavigation, start as startNavigation} from '../../internal/ship/web/ui/navigation.js';
import {state} from '../../internal/ship/web/ui/page.js';
import {loadNewFiles} from '../../internal/ship/web/ui/pending.js';
import {start as startSnapshots} from '../../internal/ship/web/ui/snapshots.js';
import {loadSatellite, start as startUpkeep} from '../../internal/ship/web/ui/upkeep.js';
import {openPage, recorded, settled} from './page.mjs';

process.env.TZ = 'UTC';

// The text of some elements, a bar for every tag between two pieces.
const text = (page, ...ids) => ids.map(id => page.element(id).innerHTML).join('<>').replace(/<[^>]*>/g, '|').replace(/[|\s]*\|[|\s]*/g, '|');

const unfold = async (page, start, id) => {
  start();
  const section = page.element(id);
  section.open = true;
  section.dispatch('toggle');
  await settled();
  return text(page, id + '-list');
};

// Each test draws an answer that the server really gave, so a name that only the page uses shows here.
for (const [name, draw, want] of [
  ['verify', page => {
    state.rows = [{mesg: 'deviceSettings', mesgNum: 2, field: 'backlightMode', fieldNum: 12}, {mesg: 'alarm', mesgNum: 222, field: 'enabled', fieldNum: 2, type: 'bool'}];
    return unfold(page, startSnapshots, '#settings-verify');
  }, '|Some changes are still waiting in GARMIN/NewFiles. Unplug the watch to apply them, then check again.|Saved Jan 1, 2027, 12:00 PM|Watch · Backlight mode|Off|Pending|Alarms · 2. Enabled|On|Pending|'],
  ['snapshots', page => unfold(page, startSnapshots, '#settings-snapshots'),
    '|A snapshot keeps the settings files of the watch on this computer, to see later what a sync, an update or the watch itself changed.|Save a snapshot|Compare|Jan 1, 2027, 12:00 PM · 2 files|with|the watch now|Jan 1, 2027, 12:00 PM · 2 files|Compare|'],
  ['storage', page => unfold(page, startUpkeep, '#files-storage'),
    '|Kind|Size|Files|Folders|Logs|7 kB|6|Garmin/Debug|Activities|4 kB|1|Garmin/Activity|Apps|1 kB|1|GARMIN/APPS|3 memory dumps of 6 kB from crashes.|Delete 2 old memory dumps (3 kB)|This connection reports no capacity, so system space is not shown.|'],
  ['crashes', page => unfold(page, startUpkeep, '#files-crashes'),
    '|When|Cause|Software|Times|Nov 25, 2025, 7:46 PM|Assert|12.34|2|Nov 24, 2025, 4:00 PM|RTL Trap|12.34|2|Oct 9, 2025, 8:53 AM|Abnormal Powerdown|12.30|1|6 files in|GARMIN/Debug|.|'],
  ['satellite', async page => { await loadSatellite(); return text(page, '#satellite-list') + page.element('#satellite-note').textContent; },
    '|CPE.BIN|55 kB|An update downloads fresh data from Garmin and writes it over this file; the watch reads it after unplug.'],
  ['navigation', async page => {
    page.element('#nav-as').options = [];
    startNavigation();
    await loadNavigation();
    return text(page, '#nav-courses', '#nav-places', '#nav-waiting');
  }, '|Fixture track|328 B ·|Garmin/Courses/Park_loop.fit|Delete|Fixture home, Fixture trailhead|125 B ·|Garmin/Location/Lctns.fit|Delete|Fixture point|Waiting for unplug|129 B ·|Garmin/NewFiles/Park_loop.fit|Delete|waiting.gpx|378 B ·|Garmin/NewFiles/waiting.gpx|Delete|'],
  ['pending', async page => { await loadNewFiles(); return text(page, '#newfiles'); },
    '|GPX file|2027-01-01 12:00:00Z · 378 B ·|waiting.gpx|Remove|Saved places: Fixture point, from garminctl|2027-01-01 12:00:00Z · 129 B ·|Park_loop.fit|Remove|Settings changes, from garminctl|deviceSettings.backlightMode: autoBrightness → off|alarm[1].enabled: off → on|2027-01-01 12:00:00Z · 141 B ·|00000000-0000-4000-8000-000000000000.FIT|Remove|'],
  ['gear', page => unfold(page, startConnect, '#gear'), '|Fixture Shoes|Shoes · Fixture · since 2000-01-01|123 of 800 km · 17 activities|'],
  ['goals', page => unfold(page, startGoals, '#goals'), '|STEPS|2000-01-01 to 2000-01-31|'],
  ['challenges', page => unfold(page, startGoals, '#challenges'), '|Challenge|Dates|Progress|Points|Fixture Duel|2000-01-01|rank 1 of 2|'],
  ['connect-activities', async page => { showSource('connect'); await settled(); return text(page, '#connect-table tbody'); },
    '|Jan 2, 2000, 12:00 PM|Fixture Strength|Strength training|30:00|110|210|Jan 1, 2000, 8:00 AM|Fixture Run|Running|5.00 km|25:00|150|350|'],
  ['connect-activity', async page => { await showConnectActivity(1001); return text(page, '#act-detail', '#connect-gear'); },
    '|Fixture Strength|Strength training · Jan 2, 2000, 12:00 PM|Edit|Change sets|Garmin Connect ↗|Delete|fixture notes|Time|30:00|Heart rate|110 avg · 150 max|Calories|210|Ascent|12 m|Training effect|2.1 aerobic · 1.4 anaerobic · Base|Training load|36|Effort|7 of 10 · felt strong|Weather|Cloudy · 16.1 °C · wind 9.3 km/h|Heart rate zones|1: 5:00 · 2: 25:00|Set|Exercise|Reps|Weight|Time|1|Barbell bench press|10|40 kg|0:45|2|Rest|1:30|Gear|Fixture Shoes|Remove|Add gear|'],
]) {
  test(`the page draws the whole answer: ${name}`, async () => {
    const page = openPage((method, url) => url === '/api/apps/pending' ? {entries: [], order: []} : recorded(name));
    assert.equal(await draw(page), want);
  });
}

test('the page draws the whole answer: diff', async () => {
  const page = openPage((method, url) => recorded(url.includes('/diff') ? 'diff' : 'snapshots'));
  await unfold(page, startSnapshots, '#settings-snapshots');
  await page.element('#diff-run').onclick();
  assert.equal(text(page, '#diff'), '|GARMIN/Sports/Walk.fit|27 → 27 B|Setting|Before|After|File|Sport · Sport|Running|Cycling|Walk.fit|');
});

// After a request that changes something the page reads its lists again; here they are empty.
const changed = (name, lists) => openPage(method => method === 'POST' ? recorded(name) : lists);

for (const [as, want] of [['course', /^Course “Fixture track”, 3\.1 km\. Unplug the watch/], ['places', /^Places: Fixture point\. The file asks the watch/]]) {
  test(`the page says what became of a file sent as ${as}`, async () => {
    const page = changed('sent-' + as, {courses: [], locations: [], waiting: []});
    Object.assign(page.element('#nav-as'), {options: [], value: as});
    startNavigation();
    page.element('#nav-file').files = [{name: 'a.gpx', arrayBuffer: async () => '{}'}];
    await page.element('#nav-file').dispatch('change');
    assert.match(page.element('#nav-status').textContent, want);
  });
}

test('the page says how much water the day has', async () => {
  const page = changed('hydration', {});
  startHealth();
  await page.element('#water-form').dispatch('submit', {preventDefault() {}});
  assert.equal(page.element('#water-status').textContent, '750 of 2,000 ml today');
});

test('the page opens the activity that an import made', async () => {
  const page = changed('import', {activities: []});
  page.dialog.decide = () => 'ok';
  startConnect();
  page.element('#connect-file').files = [{name: 'ride.tcx', size: 9, arrayBuffer: async () => '{}'}];
  await page.element('#connect-file').dispatch('change');
  assert.deepEqual([page.toasts().at(-1), location.pathname], [['Imported ride.tcx', ''], '/health/connect:1002']);
});

test('the page names the weigh-ins of a day before one is deleted', async () => {
  const page = openPage(() => recorded('weigh-ins'));
  state.health.extras = {weight: [{date: '2000-01-02', kg: 71.25}]};
  renderExtras();
  page.dialog.decide = () => 'cancel';
  await page.element('#weight-list').children[0].querySelector('button').onclick();
  assert.equal(text(page, '#dlg-body'), '|Weigh-in|71.3 kg · 12:00 · Manual|');
});
