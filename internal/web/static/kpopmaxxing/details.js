import { tr } from '../ui.js';

function initDetails() {
  const root = document.querySelector('.kpm-details');
  if (!root) return;

  const filters = root.querySelector('.kpm-details-bar, .kpm-filters');
  const tocLinks = [...root.querySelectorAll('.kpm-toc a[href^="#"]')];

  function updateToc(hash) {
    const activeHash = hash || location.hash;
    for (const link of tocLinks) {
      const active = link.getAttribute('href') === activeHash;
      link.classList.toggle('is-active', active);
      if (active) link.setAttribute('aria-current', 'true');
      else link.removeAttribute('aria-current');
    }
  }

  for (const link of tocLinks) {
    link.addEventListener('click', () => updateToc(link.getAttribute('href')));
  }
  window.addEventListener('hashchange', () => updateToc(location.hash));
  if (tocLinks.length > 0) updateToc(location.hash || tocLinks[0].getAttribute('href'));

  if (!filters) return;

  const clientFields = ['q', 'gen', 'artist', 'idol'];
  const allFields = ['voter', ...clientFields];
  const controls = {};
  for (const name of allFields) {
    controls[name] = filters.querySelector(`[name="${name}"]`);
  }

  const rows = [...root.querySelectorAll('[data-filter-row], .kpm-rank-row')];
  const articles = [...root.querySelectorAll('[data-nom-article], .kpm-nom-results')];
  const tails = [...root.querySelectorAll('details.kpm-tail')];
  const sections = [...root.querySelectorAll('[data-details-section]')].filter((sec) => sec.querySelector('[data-nom-article], .kpm-nom-results'));
  const isServerFiltered = root.dataset.serverFiltered === '1';
  let emptyEl = root.querySelector('.kpm-details-empty');

  const params = new URLSearchParams(location.search);
  for (const name of allFields) {
    if (controls[name] && params.has(name)) {
      controls[name].value = params.get(name) || '';
    }
  }

  function apply() {
    const nextParams = new URLSearchParams();
    const active = {};
    for (const name of allFields) {
      const val = (controls[name]?.value || '').trim();
      active[name] = val.toLowerCase();
      if (val) nextParams.set(name, val);
    }

    const query = nextParams.toString();
    history.replaceState(null, '', `${location.pathname}${query ? `?${query}` : ''}${location.hash}`);

    const anyFilter = Boolean(active.q || active.gen || active.artist || active.idol);
    let shown = 0;
    for (const row of rows) {
      const matchArtist = !active.artist || (row.dataset.artist || row.textContent || '').toLowerCase().includes(active.artist);
      const matchIdol = !active.idol || (row.dataset.idol || row.textContent || '').toLowerCase().includes(active.idol);
      const matchGen = !active.gen || (row.dataset.gen || '') === active.gen;
      const matchQ = !active.q || (row.textContent || '').toLowerCase().includes(active.q);
      const visible = matchArtist && matchIdol && matchGen && matchQ;
      row.hidden = !visible;
      if (visible) shown += 1;
    }

    for (const tail of tails) {
      tail.open = anyFilter && Boolean(tail.querySelector('.kpm-rank-row:not([hidden]), [data-filter-row]:not([hidden])'));
    }

    for (const art of articles) {
      art.hidden = !art.querySelector('.kpm-rank-row:not([hidden]), [data-filter-row]:not([hidden])');
    }

    for (const sec of sections) {
      sec.hidden = !sec.querySelector('.kpm-rank-row:not([hidden]), [data-filter-row]:not([hidden])');
    }

    if (shown === 0 && rows.length > 0) {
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

  if (controls.voter?.tagName === 'SELECT') {
    controls.voter.addEventListener('change', () => {
      if (filters.requestSubmit) filters.requestSubmit();
      else filters.submit();
    });
  } else if (controls.voter) {
    controls.voter.addEventListener('input', apply);
  }

  for (const name of clientFields) {
    const el = controls[name];
    if (!el) continue;
    el.addEventListener(el.tagName === 'SELECT' ? 'change' : 'input', () => {
      if (isServerFiltered && params.get(name) && !el.value.trim()) {
        location.href = location.pathname;
        return;
      }
      apply();
    });
  }

  const resetBtn = filters.querySelector('[data-filter-reset]');
  if (resetBtn) {
    resetBtn.addEventListener('click', (ev) => {
      ev.preventDefault();
      const hadVoterParam = params.has('voter') && Boolean(params.get('voter'));
      for (const name of allFields) {
        if (controls[name]) controls[name].value = '';
      }
      if (isServerFiltered || (hadVoterParam && controls.voter?.tagName === 'SELECT')) {
        location.href = location.pathname;
        return;
      }
      apply();
    });
  }

  apply();
}

initDetails();
