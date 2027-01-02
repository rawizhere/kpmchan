import { tr } from '../ui.js';

function initToc(root) {
  const links = [...root.querySelectorAll('.kpm-toc a[href^="#"]')];
  const update = (hash) => {
    for (const link of links) {
      const active = link.getAttribute('href') === hash;
      link.classList.toggle('is-active', active);
      if (active) link.setAttribute('aria-current', 'true');
      else link.removeAttribute('aria-current');
    }
  };
  for (const link of links) link.addEventListener('click', () => update(link.getAttribute('href')));
  window.addEventListener('hashchange', () => update(location.hash));
  update(location.hash || links[0]?.getAttribute('href'));
}

function initFilter(root) {
  const form = root.querySelector('.kpm-filters');
  const names = ['q', 'artist', 'idol', 'gen'];
  const rows = [...root.querySelectorAll('[data-artist]')];
  const blocks = [...root.querySelectorAll('[data-nom-article], [data-details-section]')];
  const tails = [...root.querySelectorAll('[data-details-section] details.kpm-tail')];
  const shown = '[data-artist]:not([hidden])';

  form.elements.voter.addEventListener('change', () => form.requestSubmit());
  if ('serverFiltered' in root.dataset) { // the page has only the rows of the last search, so a new one needs the server
    form.addEventListener('change', () => form.requestSubmit());
    return;
  }

  const empty = document.createElement('p');
  empty.className = 'kpm-details-empty';
  empty.textContent = tr('Ничего не найдено по фильтрам.', 'No results match the current filters.', '현재 필터와 일치하는 결과가 없습니다.');
  empty.hidden = true;
  root.append(empty);

  function apply() {
    const want = Object.fromEntries(names.map((name) => [name, form.elements[name].value.trim().toLowerCase()]));
    const filtered = names.some((name) => want[name]);
    const query = new URLSearchParams(names.filter((name) => want[name]).map((name) => [name, want[name]])).toString();
    history.replaceState(history.state, '', `${location.pathname}${query ? `?${query}` : ''}${location.hash}`);
    for (const row of rows) {
      const { artist, idol, gen } = row.dataset;
      row.hidden = !(artist.includes(want.artist) && idol.includes(want.idol) && (!want.gen || gen === want.gen) && `${artist} ${idol}`.includes(want.q));
    }
    for (const block of blocks) block.hidden = filtered && !block.querySelector(shown);
    for (const tail of tails) tail.open = filtered && Boolean(tail.querySelector(shown));
    empty.hidden = !filtered || rows.some((row) => !row.hidden);
  }

  form.addEventListener('input', (ev) => {
    if (ev.target !== form.elements.voter) apply();
  });
  form.querySelector('[data-filter-reset]').addEventListener('click', (ev) => {
    ev.preventDefault();
    form.reset();
    apply();
  });
  if (names.some((name) => form.elements[name].value)) apply(); // the browser restores the fields on the way back
}

const root = document.querySelector('.kpm-details');
if (root) {
  initToc(root);
  initFilter(root);
}
