import { tr } from '../ui.js';
import { renderPoster } from './poster.js';

// Thin progressive enhancement for the staff schema builder and layout preview.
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

  let schema = parseSchema(textarea) || { categories: [] };
  let previewTimer = 0;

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
      if (!res.ok) {
        if (statusEl) {
          statusEl.dataset.state = 'error';
          statusEl.textContent = tr('Не удалось обновить превью схемы.', 'Failed to refresh layout preview.', '레이아웃 미리보기를 갱신하지 못했습니다.');
        }
        return;
      }
      const plan = await res.json();
      renderPoster(canvas, plan, {}, {});
      if (statusEl) {
        statusEl.dataset.state = 'saved';
        statusEl.textContent = tr('Превью обновлено.', 'Preview updated.', '미리보기가 갱신되었습니다.');
      }
    } catch {
      if (statusEl) {
        statusEl.dataset.state = 'error';
        statusEl.textContent = tr('Ошибка сети при загрузке превью.', 'Network error loading preview.', '미리보기 로드 중 네트워크 오류가 발생했습니다.');
      }
    }
  }

  function renderNomination(cat, nom, idx) {
    const row = el('div', 'kpm-nom-row');
    const slugInput = el('input');
    slugInput.type = 'text';
    slugInput.placeholder = tr('код', 'slug', '슬러그');
    slugInput.value = nom.slug || nom.id || '';
    slugInput.addEventListener('input', () => {
      nom.slug = slugInput.value.trim();
      syncText();
    });

    const titleInput = el('input');
    titleInput.type = 'text';
    titleInput.placeholder = tr('название', 'title', '제목');
    titleInput.value = typeof nom.title === 'string' ? nom.title : nom.title?.en || '';
    titleInput.addEventListener('input', () => {
      if (nom.title && typeof nom.title === 'object') nom.title.en = titleInput.value;
      else nom.title = { en: titleInput.value };
      syncText();
    });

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

    row.append(slugInput, titleInput, up, down, del);
    return row;
  }

  function render() {
    listWrap.replaceChildren();
    schema.categories.forEach((cat, cIdx) => {
      if (!Array.isArray(cat.nominations)) cat.nominations = [];
      const card = el('div', 'kpm-cat-card');
      const head = el('div', 'kpm-cat-head');

      const nameInput = el('input');
      nameInput.type = 'text';
      nameInput.placeholder = tr('категория', 'category', '카테고리');
      nameInput.value = typeof cat.name === 'string' ? cat.name : cat.name?.en || '';
      nameInput.addEventListener('input', () => {
        if (cat.name && typeof cat.name === 'object') cat.name.en = nameInput.value;
        else cat.name = { en: nameInput.value };
        syncText();
      });

      const addNom = makeButton(tr('+ Номинация', '+ Nomination', '+ 부문 추가'), () => {
        cat.nominations.push({ slug: `nom-${cat.nominations.length + 1}`, title: { en: '' }, enabled: true, slots: 1 });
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
      const del = makeButton(tr('Удалить', 'Remove', '삭제'), () => {
        schema.categories.splice(cIdx, 1);
        render();
        syncText();
      });

      head.append(nameInput, addNom, up, down, del);
      card.append(head);

      cat.nominations.forEach((nom, nIdx) => {
        card.append(renderNomination(cat, nom, nIdx));
      });
      listWrap.append(card);
    });
  }

  addCatBtn?.addEventListener('click', () => {
    schema.categories.push({ key: `cat-${schema.categories.length + 1}`, name: { en: '' }, nominations: [] });
    render();
    syncText();
  });

  previewBtn?.addEventListener('click', refreshPreview);

  textarea.addEventListener('change', () => {
    const parsed = parseSchema(textarea);
    if (!parsed) {
      if (statusEl) {
        statusEl.dataset.state = 'error';
        statusEl.textContent = tr('Неверный JSON схемы.', 'Invalid schema JSON.', '잘못된 스키마 JSON입니다.');
      }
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
