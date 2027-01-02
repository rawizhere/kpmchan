import { tr } from '../ui.js';
import { exportPosterWebP, renderPoster } from './poster.js';

function readInlineJSON(id) {
  const node = document.getElementById(id);
  if (!node) return null;
  try {
    return JSON.parse(node.textContent || 'null');
  } catch {
    return null;
  }
}

function setStatus(el, state, text) {
  if (!el) return;
  el.dataset.state = state;
  el.textContent = text;
}

function collectState(form) {
  const state = {};
  for (const field of form.elements) {
    if (!field.name || field.disabled || field.type === 'file' || field.type === 'submit' || field.type === 'button') continue;
    if (field.type === 'checkbox') {
      state[field.name] = field.checked ? '1' : '';
    } else if (field.type === 'radio') {
      if (field.checked) state[field.name] = field.value;
    } else {
      state[field.name] = field.value;
    }
  }
  return state;
}

function buildPayload(form, version) {
  const fields = collectState(form);
  return { version, fields };
}

function attachAutocomplete(input) {
  const kind = input.dataset.acKind;
  if (!kind) return;
  const wrap = input.parentElement;
  if (!wrap) return;

  const list = document.createElement('ul');
  list.className = 'kpm-ac-list';
  list.setAttribute('role', 'listbox');
  list.hidden = true;
  wrap.append(list);

  let timer = 0;
  let activeIndex = -1;
  let items = [];
  let controller = null;

  function closeList() {
    list.hidden = true;
    list.replaceChildren();
    activeIndex = -1;
    items = [];
  }

  function applySelection(idx) {
    const item = items[idx];
    if (!item) return;
    input.value = item.name || item.label || item.value || '';
    if (input.dataset.acArtistTarget && item.artist) {
      const target = input.form?.elements[input.dataset.acArtistTarget];
      if (target) target.value = item.artist;
    }
    input.dispatchEvent(new Event('input', { bubbles: true }));
    closeList();
  }

  function renderItems(results) {
    items = Array.isArray(results) ? results : [];
    activeIndex = -1;
    list.replaceChildren();
    if (items.length === 0) {
      list.hidden = true;
      return;
    }
    items.forEach((item, idx) => {
      const li = document.createElement('li');
      li.className = 'kpm-ac-item';
      li.setAttribute('role', 'option');
      li.setAttribute('aria-selected', 'false');
      const main = document.createElement('span');
      main.textContent = item.name || item.label || item.value || '';
      li.append(main);
      if (item.sub || item.artist || item.group) {
        const sub = document.createElement('span');
        sub.className = 'kpm-ac-sub';
        sub.textContent = item.sub || item.artist || item.group;
        li.append(sub);
      }
      li.addEventListener('mousedown', (ev) => {
        ev.preventDefault();
        applySelection(idx);
      });
      list.append(li);
    });
    list.hidden = false;
  }

  function highlight(idx) {
    const nodes = [...list.children];
    nodes.forEach((node, i) => node.setAttribute('aria-selected', i === idx ? 'true' : 'false'));
  }

  input.addEventListener('input', () => {
    clearTimeout(timer);
    const q = input.value.trim();
    if (q.length < 2) {
      closeList();
      return;
    }
    timer = setTimeout(async () => {
      controller?.abort();
      controller = new AbortController();
      try {
        const url = `/kpopmaxxing/api/search?kind=${encodeURIComponent(kind)}&q=${encodeURIComponent(q)}`;
        const res = await fetch(url, { signal: controller.signal });
        if (!res.ok) return;
        const data = await res.json();
        renderItems(Array.isArray(data) ? data : data.items || []);
      } catch (err) {
        if (err?.name !== 'AbortError') closeList();
      }
    }, 180);
  });

  input.addEventListener('keydown', (ev) => {
    if (list.hidden || items.length === 0) return;
    if (ev.key === 'ArrowDown') {
      ev.preventDefault();
      activeIndex = (activeIndex + 1) % items.length;
      highlight(activeIndex);
    } else if (ev.key === 'ArrowUp') {
      ev.preventDefault();
      activeIndex = (activeIndex - 1 + items.length) % items.length;
      highlight(activeIndex);
    } else if (ev.key === 'Enter' && activeIndex >= 0) {
      ev.preventDefault();
      applySelection(activeIndex);
    } else if (ev.key === 'Escape') {
      closeList();
    }
  });

  input.addEventListener('blur', () => setTimeout(closeList, 120));
}

function loadImage(url) {
  return new Promise((resolve) => {
    const img = new Image();
    img.crossOrigin = 'anonymous';
    img.onload = () => resolve(img);
    img.onerror = () => resolve(null);
    img.src = url;
  });
}

async function initEditor() {
  const form = document.querySelector('form[data-kpm-editor], .kpm-editor form');
  if (!form) return;

  const statusEl = document.querySelector('.kpm-status');
  const canvas = document.querySelector('.kpm-poster-canvas');
  const exportBtn = document.querySelector('[data-kpm-export-poster]');
  const saveUrl = form.action;
  const baseUrl = saveUrl.replace(/\/$/, '');
  let version = Number(form.dataset.version || '0') || 0;
  let editGen = 0;
  let dirty = false;
  let saving = false;
  let conflicted = false;
  let saveTimer = 0;
  let plan = readInlineJSON('kpm-layout-data');
  const assets = {};

  const layoutUrl = form.dataset.layoutUrl || document.querySelector('[data-layout-url]')?.dataset.layoutUrl;
  if (!plan && layoutUrl) {
    try {
      const res = await fetch(layoutUrl);
      if (res.ok) plan = await res.json();
    } catch {
    }
  }

  for (const input of form.querySelectorAll('[data-ac-kind]')) {
    attachAutocomplete(input);
  }

  async function preloadInitialAssets() {
    const slots = form.querySelectorAll('[data-slot-preview]');
    const jobs = [];
    for (const imgEl of slots) {
      const slot = imgEl.dataset.slotPreview;
      if (!slot || !imgEl.getAttribute('src')) continue;
      jobs.push(
        loadImage(imgEl.src).then((img) => {
          if (img) {
            assets[slot] = img;
            assets[`${slot}-img`] = img;
          }
        }),
      );
    }
    await Promise.all(jobs);
  }

  function redrawPoster() {
    if (canvas && plan) {
      renderPoster(canvas, plan, collectState(form), assets);
    }
  }

  async function saveNow() {
    if (!dirty || saving || conflicted || !saveUrl) return;
    saving = true;
    const sentGen = editGen;
    const sending = buildPayload(form, version);
    setStatus(statusEl, 'saving', tr('Сохранение...', 'Saving...', '저장 중...'));
    try {
      const res = await fetch(saveUrl, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(sending),
      });
      if (res.status === 409) {
        conflicted = true;
        setStatus(
          statusEl,
          'conflict',
          tr('Бюллетень изменён в другой вкладке. Обновите страницу.', 'This ballot was updated elsewhere. Reload the page.', '다른 탭에서 투표가 수정되었습니다. 페이지를 새로고침하세요.'),
        );
        return;
      }
      if (!res.ok) {
        setStatus(statusEl, 'error', tr('Ошибка сохранения. Попробуйте снова.', 'Save failed. Please try again.', '저장에 실패했습니다. 다시 시도하세요.'));
        return;
      }
      const data = await res.json().catch(() => ({}));
      if (typeof data.version === 'number') {
        version = data.version;
        form.dataset.version = String(version);
      } else {
        version += 1;
      }
      if (sentGen === editGen) {
        dirty = false;
        setStatus(statusEl, 'saved', tr('Сохранено.', 'Saved.', '저장되었습니다.'));
      } else {
        dirty = true;
        clearTimeout(saveTimer);
        saveTimer = setTimeout(saveNow, 1500);
      }
    } catch {
      setStatus(statusEl, 'error', tr('Нет соединения. Изменения не сохранены.', 'Network error. Changes were not saved.', '네트워크 오류로 저장되지 않았습니다.'));
    } finally {
      saving = false;
    }
  }

  function scheduleSave() {
    if (conflicted) return;
    editGen += 1;
    dirty = true;
    setStatus(statusEl, 'dirty', tr('Есть несохранённые изменения.', 'Unsaved changes.', '저장되지 않은 변경사항이 있습니다.'));
    clearTimeout(saveTimer);
    saveTimer = setTimeout(saveNow, 1500);
    redrawPoster();
  }

  form.addEventListener('input', scheduleSave);
  form.addEventListener('change', (ev) => {
    if (ev.target?.type === 'file') return;
    scheduleSave();
  });

  form.addEventListener('submit', async (ev) => {
    if (!saveUrl) return;
    ev.preventDefault();
    clearTimeout(saveTimer);
    dirty = true;
    await saveNow();
  });

  window.addEventListener('pagehide', () => {
    if (!dirty || conflicted || !saveUrl || !navigator.sendBeacon) return;
    const blob = new Blob([JSON.stringify(buildPayload(form, version))], { type: 'application/json' });
    navigator.sendBeacon(saveUrl, blob);
  });

  for (const input of form.querySelectorAll('input[type="file"][data-slot]')) {
    input.addEventListener('change', async () => {
      const file = input.files?.[0];
      const slot = input.dataset.slot;
      if (!file || !slot) return;
      const uploadUrl = input.dataset.uploadUrl || `${baseUrl}/file/${encodeURIComponent(slot)}`;
      const body = new FormData();
      body.append('file', file);
      setStatus(statusEl, 'saving', tr('Загрузка изображения...', 'Uploading image...', '이미지 업로드 중...'));
      try {
        const res = await fetch(uploadUrl, { method: 'POST', body });
        if (!res.ok) {
          setStatus(statusEl, 'error', tr('Не удалось загрузить файл.', 'Image upload failed.', '이미지 업로드에 실패했습니다.'));
          return;
        }
        const data = await res.json().catch(() => ({}));
        const previewUrl = data.url || URL.createObjectURL(file);
        const img = await loadImage(previewUrl);
        if (img) assets[`${slot}-img`] = img;
        if (img) assets[slot] = img;
        redrawPoster();
        setStatus(statusEl, 'saved', tr('Изображение загружено.', 'Image uploaded.', '이미지가 업로드되었습니다.'));
      } catch {
        setStatus(statusEl, 'error', tr('Ошибка сети при загрузке файла.', 'Network error during upload.', '업로드 중 네트워크 오류가 발생했습니다.'));
      }
    });
  }

  if (exportBtn) {
    exportBtn.addEventListener('click', async (ev) => {
      ev.preventDefault();
      if (!plan) return;
      setStatus(statusEl, 'saving', tr('Экспорт постера...', 'Exporting poster...', '포스터 내보내는 중...'));
      try {
        const blob = await exportPosterWebP(plan, collectState(form), assets, 4096);
        const posterUrl = exportBtn.dataset.posterUrl || `${baseUrl}/poster`;
        const body = new FormData();
        body.append('poster', blob, 'poster.webp');
        const res = await fetch(posterUrl, { method: 'POST', body });
        if (res.status === 409) {
          conflicted = true;
          setStatus(
            statusEl,
            'conflict',
            tr('Бюллетень изменён в другой вкладке. Обновите страницу.', 'This ballot was updated elsewhere. Reload the page.', '다른 탭에서 투표가 수정되었습니다. 페이지를 새로고침하세요.'),
          );
          return;
        }
        if (!res.ok) {
          setStatus(statusEl, 'error', tr('Не удалось сохранить постер.', 'Failed to upload poster.', '포스터 업로드에 실패했습니다.'));
          return;
        }
        setStatus(statusEl, 'saved', tr('Постер сохранён.', 'Poster saved.', '포스터가 저장되었습니다.'));
      } catch {
        setStatus(statusEl, 'error', tr('Ошибка при создании постера.', 'Poster export failed.', '포스터 생성에 실패했습니다.'));
      }
    });
  }

  await preloadInitialAssets();
  redrawPoster();
}

initEditor();
