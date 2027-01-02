import { tr } from '../ui.js';

// Progressive client-side filter over server-rendered details sections.
function initDetails() {
  const root = document.querySelector('.kpm-details');
  if (!root) return;

  const filters = root.querySelector('.kpm-filters');
  if (!filters) return;

  const fields = ['voter', 'artist', 'idol', 'gen', 'q'];
  const controls = {};
  for (const name of fields) {
    controls[name] = filters.querySelector(`[name="${name}"]`);
  }

  const rows = [...root.querySelectorAll('[data-filter-row], .kpm-rank-row')];
  const sections = [...root.querySelectorAll('[data-details-section]')];
  let emptyEl = root.querySelector('.kpm-details-empty');

  const params = new URLSearchParams(location.search);
  for (const name of fields) {
    if (controls[name] && params.has(name)) {
      controls[name].value = params.get(name) || '';
    }
  }

  function apply() {
    const nextParams = new URLSearchParams();
    const active = {};
    for (const name of fields) {
      const val = (controls[name]?.value || '').trim();
      active[name] = val.toLowerCase();
      if (val) nextParams.set(name, val);
    }

    const query = nextParams.toString();
    const nextURL = `${location.pathname}${query ? `?${query}` : ''}${location.hash}`;
    history.replaceState(null, '', nextURL);

    let shown = 0;
    for (const row of rows) {
      const matchVoter = !active.voter || (row.dataset.voters || row.textContent || '').toLowerCase().includes(active.voter);
      const matchArtist = !active.artist || (row.dataset.artist || row.textContent || '').toLowerCase().includes(active.artist);
      const matchIdol = !active.idol || (row.dataset.idol || row.textContent || '').toLowerCase().includes(active.idol);
      const matchGen = !active.gen || (row.dataset.gen || '') === active.gen;
      const matchQ = !active.q || (row.textContent || '').toLowerCase().includes(active.q);
      const visible = matchVoter && matchArtist && matchIdol && matchGen && matchQ;
      row.hidden = !visible;
      if (visible) shown += 1;
    }

    for (const sec of sections) {
      const anyVisible = sec.querySelector('.kpm-rank-row:not([hidden]), [data-filter-row]:not([hidden])');
      sec.hidden = !anyVisible;
    }

    if (shown === 0) {
      if (!emptyEl) {
        emptyEl = document.createElement('p');
        emptyEl.className = 'kpm-details-empty';
        emptyEl.textContent = tr('Ничего не найдено по фильтрам.', 'No results match the current filters.', '현재 필터와 일치하는 결과가 없습니다.');
        root.append(emptyEl);
      }
      emptyEl.hidden = false;
    } else if (emptyEl) {
      emptyEl.hidden = true;
    }
  }

  for (const name of fields) {
    const el = controls[name];
    if (!el) continue;
    const evt = el.tagName === 'SELECT' ? 'change' : 'input';
    el.addEventListener(evt, apply);
  }

  const resetBtn = filters.querySelector('[data-filter-reset]');
  if (resetBtn) {
    resetBtn.addEventListener('click', (ev) => {
      ev.preventDefault();
      for (const name of fields) {
        if (controls[name]) controls[name].value = '';
      }
      apply();
    });
  }

  apply();
}

initDetails();
