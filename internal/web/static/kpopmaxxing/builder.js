import { renderPoster } from './poster.js';

const ANSWER_TYPES = ['artist', 'idol', 'release', 'agency', 'text'];
const LAYOUT_KINDS = ['covers', 'tracks', 'hero', 'wide', 'group', 'card'];
const SCORE_ROLES = [
  { value: '', label: '(no chart)' }, { value: 'album_chart', label: 'album chart' }, { value: 'title_chart', label: 'title track chart' },
  { value: 'mv_chart', label: 'MV chart' }, { value: 'track_chart', label: 'track chart' },
  { value: 'featured_pick', label: 'outfit with a caption' }, { value: 'timeline_pick', label: 'event of the year' },
];

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function makeButton(label, onClick) {
  const btn = el('button', 'kpm-btn', label);
  btn.type = 'button';
  btn.addEventListener('click', onClick);
  return btn;
}

function makeInput(value, placeholder, onInput, type = 'text') {
  const input = el('input');
  input.type = type;
  if (placeholder) {
    input.placeholder = placeholder;
    input.title = placeholder;
  }
  input.value = value ?? '';
  input.addEventListener('input', () => onInput(input.value));
  return input;
}

function makeSelect(options, value, onChange, label) {
  const select = el('select');
  if (label) select.title = label;
  const values = [];
  options.forEach((opt) => {
    const optVal = typeof opt === 'string' ? opt : opt.value;
    const optLabel = typeof opt === 'string' ? opt : opt.label;
    const o = el('option', '', optLabel);
    o.value = optVal;
    select.append(o);
    values.push(optVal);
  });
  select.value = values.includes(value) ? value : values[0];
  select.addEventListener('change', () => onChange(select.value));
  return select;
}

function ensureLocalized(obj) {
  if (typeof obj === 'string') return { en: obj, ru: '', ko: '' };
  return {
    en: obj?.en || '',
    ru: obj?.ru || '',
    ko: obj?.ko || '',
  };
}

function freeSlug(prefix, taken) {
  let n = taken.length + 1;
  while (taken.some((item) => item.slug === `${prefix}-${n}`)) n += 1;
  return `${prefix}-${n}`;
}

function defaultNomination(schema) {
  return {
    slug: freeSlug('nom', schema.categories.flatMap((cat) => cat.nominations || [])),
    title: { en: '', ru: '', ko: '' },
    short_title: { en: '', ru: '', ko: '' },
    answer_type: 'release',
    layout_kind: 'covers',
    slots_count: 1,
    enabled: true,
    weight: 100,
    sentiment: 'positive',
    slide_preset: 'podium',
  };
}

function parseSchema(textarea) {
  try {
    const parsed = JSON.parse(textarea.value || '{}');
    if (!Array.isArray(parsed.categories)) parsed.categories = [];
    return parsed;
  } catch {
    return null;
  }
}

function moveItem(arr, index, delta) {
  const target = index + delta;
  if (target < 0 || target >= arr.length) return;
  const [item] = arr.splice(index, 1);
  arr.splice(target, 0, item);
}

function initBuilder() {
  const root = document.querySelector('.kpm-builder');
  if (!root) return;

  const textarea = root.querySelector('textarea[data-schema-json], textarea[name="schema"]');
  const listWrap = root.querySelector('[data-builder-categories]');
  const canvas = root.querySelector('.kpm-poster-canvas');
  const statusEl = root.querySelector('.kpm-status');
  const addCatBtn = root.querySelector('[data-add-category]');
  const previewBtn = root.querySelector('[data-preview-layout]');
  const previewUrl = root.dataset.previewUrl || '/staff/kpopmaxxing/builder/preview-layout';

  if (!textarea || !listWrap) return;

  const slidePresets = (root.dataset.slidePresets || '').split(' ').filter(Boolean);
  const slidePresetOptions = [{ value: '', label: '(no slide)' }, ...slidePresets];

  let schema = parseSchema(textarea) || { categories: [] };
  let previewTimer = 0;

  function setStatus(state, text) {
    if (!statusEl) return;
    statusEl.dataset.state = state;
    statusEl.textContent = text;
  }

  function syncText() {
    textarea.value = JSON.stringify(schema, null, 2);
    clearTimeout(previewTimer);
    previewTimer = setTimeout(refreshPreview, 350);
  }

  async function refreshPreview() {
    if (!canvas) return;
    try {
      const res = await fetch(previewUrl, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(schema),
      });
      const plan = await res.json();
      if (!res.ok) {
        setStatus('error', plan.error);
        return;
      }
      renderPoster(canvas, plan);
      setStatus('saved', 'Preview updated.');
    } catch {
      setStatus('error', 'Network error loading preview.');
    }
  }

  function renderNomination(cat, nom, idx) {
    nom.slug = nom.slug || nom.id || `nom-${idx + 1}`;
    delete nom.id;
    nom.title = ensureLocalized(nom.title);
    nom.short_title = ensureLocalized(nom.short_title);
    nom.answer_type = ANSWER_TYPES.includes(nom.answer_type) ? nom.answer_type : 'release';
    nom.layout_kind = LAYOUT_KINDS.includes(nom.layout_kind) ? nom.layout_kind : 'covers';
    nom.slots_count = Math.max(1, Math.min(40, Number(nom.slots_count ?? nom.slots ?? 1) || 1));
    delete nom.slots;
    nom.enabled = nom.enabled !== false;
    nom.weight = Math.max(0, Math.min(1000, Number(nom.weight ?? 1) || 0));
    nom.sentiment = nom.sentiment || 'positive';
    nom.slide_preset ||= '';
    const options = nom.slide_preset && !slidePresets.includes(nom.slide_preset)
      ? [...slidePresetOptions, nom.slide_preset] : slidePresetOptions;

    const row = el('div', 'kpm-nom-row');
    const slugInput = makeInput(nom.slug, 'slug', (v) => {
      nom.slug = v.trim();
      syncText();
    });
    const titleEn = makeInput(nom.title.en, 'Title (EN)', (v) => {
      nom.title.en = v;
      syncText();
    });
    const titleRu = makeInput(nom.title.ru, 'Title (RU)', (v) => {
      nom.title.ru = v;
      syncText();
    });
    const titleKo = makeInput(nom.title.ko, 'Title (KO)', (v) => {
      nom.title.ko = v;
      syncText();
    });
    const shortEn = makeInput(nom.short_title.en, 'Short (EN)', (v) => {
      nom.short_title.en = v;
      syncText();
    });
    const shortRu = makeInput(nom.short_title.ru, 'Short (RU)', (v) => {
      nom.short_title.ru = v;
      syncText();
    });
    const shortKo = makeInput(nom.short_title.ko, 'Short (KO)', (v) => {
      nom.short_title.ko = v;
      syncText();
    });
    const answerSel = makeSelect(ANSWER_TYPES, nom.answer_type, (v) => {
      nom.answer_type = v;
      if (v !== 'release' && nom.is_chart) { // only releases have charts
        nom.score_role = '';
        nom.is_chart = false;
        render();
      }
      syncText();
    }, 'Answer type');
    const layoutSel = makeSelect(LAYOUT_KINDS, nom.layout_kind, (v) => {
      nom.layout_kind = v;
      syncText();
    }, 'Layout kind');
    const slotsInput = makeInput(String(nom.slots_count), 'slots', (v) => {
      nom.slots_count = Math.max(1, Math.min(40, parseInt(v, 10) || 1));
      syncText();
    }, 'number');
    slotsInput.min = '1';
    slotsInput.max = '40';
    slotsInput.title = 'Slots count';
    const weightInput = makeInput(String(nom.weight), 'weight', (v) => {
      const parsed = parseInt(v, 10);
      nom.weight = Number.isNaN(parsed) ? 0 : Math.max(0, Math.min(1000, parsed));
      syncText();
    }, 'number');
    weightInput.min = '0';
    weightInput.max = '1000';
    weightInput.title = 'Weight';
    const roleSel = makeSelect(SCORE_ROLES, nom.score_role || '', (v) => {
      nom.score_role = v;
      nom.is_chart = v.endsWith('_chart');
      syncText();
    }, 'Chart');
    const presetSel = makeSelect(options, nom.slide_preset, (v) => {
      nom.slide_preset = v;
      syncText();
    }, 'Slide preset');

    const up = makeButton('↑', () => {
      moveItem(cat.nominations, idx, -1);
      render();
      syncText();
    });
    const down = makeButton('↓', () => {
      moveItem(cat.nominations, idx, 1);
      render();
      syncText();
    });
    const del = makeButton('×', () => {
      cat.nominations.splice(idx, 1);
      render();
      syncText();
    });

    row.append(
      slugInput, titleEn, titleRu, titleKo, shortEn, shortRu, shortKo,
      answerSel, layoutSel, slotsInput, weightInput, roleSel, presetSel, up, down, del,
    );
    return row;
  }

  function render() {
    listWrap.replaceChildren();
    schema.categories.forEach((cat, cIdx) => {
      if (!Array.isArray(cat.nominations)) cat.nominations = [];
      cat.slug = cat.slug || cat.key || `cat-${cIdx + 1}`;
      delete cat.key;
      cat.name = ensureLocalized(cat.name);
      cat.layout_kind = LAYOUT_KINDS.includes(cat.layout_kind) ? cat.layout_kind : 'covers';

      const card = el('div', 'kpm-cat-card');
      const head = el('div', 'kpm-cat-head');

      const slugInput = makeInput(cat.slug, 'category-slug', (v) => {
        cat.slug = v.trim();
        syncText();
      });
      const nameEn = makeInput(cat.name.en, 'Category (EN)', (v) => {
        cat.name.en = v;
        syncText();
      });
      const nameRu = makeInput(cat.name.ru, 'Category (RU)', (v) => {
        cat.name.ru = v;
        syncText();
      });
      const nameKo = makeInput(cat.name.ko, 'Category (KO)', (v) => {
        cat.name.ko = v;
        syncText();
      });
      const layoutSel = makeSelect(LAYOUT_KINDS, cat.layout_kind, (v) => {
        cat.layout_kind = v;
        syncText();
      }, 'Category layout kind');

      const addNom = makeButton('+ Nomination', () => {
        cat.nominations.push(defaultNomination(schema));
        render();
        syncText();
      });
      const up = makeButton('↑', () => {
        moveItem(schema.categories, cIdx, -1);
        render();
        syncText();
      });
      const down = makeButton('↓', () => {
        moveItem(schema.categories, cIdx, 1);
        render();
        syncText();
      });
      const del = makeButton('Remove', () => {
        schema.categories.splice(cIdx, 1);
        render();
        syncText();
      });

      head.append(slugInput, nameEn, nameRu, nameKo, layoutSel, addNom, up, down, del);
      card.append(head);

      cat.nominations.forEach((nom, nIdx) => {
        card.append(renderNomination(cat, nom, nIdx));
      });
      listWrap.append(card);
    });
  }

  addCatBtn?.addEventListener('click', () => {
    schema.categories.push({
      slug: freeSlug('cat', schema.categories),
      name: { en: '', ru: '', ko: '' },
      layout_kind: 'covers',
      nominations: [defaultNomination(schema)],
    });
    render();
    syncText();
  });

  previewBtn?.addEventListener('click', refreshPreview);

  textarea.addEventListener('change', () => {
    const parsed = parseSchema(textarea);
    if (!parsed) {
      setStatus('error', 'Invalid schema JSON.');
      return;
    }
    schema = parsed;
    render();
    refreshPreview();
  });

  render();
  refreshPreview();
}

initBuilder();
