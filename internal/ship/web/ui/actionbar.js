import { $, state } from './page.js';

export function updateActionBar() {
  const bar = $('#actionbar');
  const n = state.tab === 'apps' ? state.appPending.size : state.tab === 'settings' ? state.pending.size : state.tab === 'cloud' ? state.cloudPending.size : 0;
  bar.hidden = n === 0;
  if (!n) return;
  const what = state.tab === 'apps' ? (state.app ? state.app.name : 'app') : state.tab === 'cloud' ? 'Garmin Connect' : 'watch';
  $('#actionbar-text').textContent = `${n} unsaved change${n > 1 ? 's' : ''} · ${what}`;
}
