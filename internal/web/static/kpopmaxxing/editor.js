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
  return { version, fields: collectState(form) };
}

function slotKeyFromInput(input) {
  if (input.dataset.acSlot) return input.dataset.acSlot;
  return (input.name || '').replace(/-(cap|name|artist)$/, '');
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

function roundHalfToEven(x) {
  const f = Math.floor(x);
  const diff = x - f;
  if (diff < 0.5) return f;
  if (diff > 0.5) return f + 1;
  return f % 2 === 0 ? f : f + 1;
}

function slotCompletion(container) {
  const groups = [...container.querySelectorAll('[data-slot-group], .kpm-slot-row')];
  if (groups.length > 0) {
    let done = 0;
    let total = 0;
    for (const group of groups) {
      const inputs = [...group.querySelectorAll('input:not([type="file"]):not([type="hidden"]), textarea')].filter((el) => !el.name.endsWith('-note'));
      if (inputs.length === 0) continue;
      total += 1;
      if (inputs.every((el) => el.value.trim() !== '')) done += 1;
    }
    return { done, total };
  }
  const byKey = new Map();
  for (const el of container.querySelectorAll('input:not([type="file"]):not([type="hidden"]), textarea')) {
    if (!el.name || el.name === 'avatar-cap' || el.name === 'theme' || el.name.endsWith('-note')) continue;
    const key = el.name.replace(/-(cap|name|artist)$/, '');
    const filled = el.value.trim() !== '';
    byKey.set(key, byKey.has(key) ? byKey.get(key) && filled : filled);
  }
  let done = 0;
  for (const filled of byKey.values()) {
    if (filled) done += 1;
  }
  return { done, total: byKey.size };
}

function attachAutocomplete(input, onPhoto) {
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

  function cancelPending() {
    clearTimeout(timer);
    timer = 0;
    controller?.abort();
    controller = null;
  }

  function closeList() {
    list.hidden = true;
    list.replaceChildren();
    activeIndex = -1;
    items = [];
  }

  function applySelection(idx) {
    const item = items[idx];
    if (!item) return;
    cancelPending();
    input.value = item.name || item.label || item.value || '';
    const artist = item.artist || item.sub || '';
    if (input.dataset.acArtistTarget && artist) {
      const target = input.form?.elements[input.dataset.acArtistTarget];
      if (target) target.value = artist;
    }
    if (item.photo && onPhoto) {
      onPhoto(slotKeyFromInput(input), item.photo);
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
    [...list.children].forEach((node, i) => node.setAttribute('aria-selected', i === idx ? 'true' : 'false'));
  }

  input.addEventListener('input', () => {
    clearTimeout(timer);
    timer = 0;
    const q = input.value.trim();
    if (q.length < 2) {
      cancelPending();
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

  input.addEventListener('blur', () => {
    cancelPending();
    setTimeout(closeList, 120);
  });
}

async function initEditor() {
  const form = document.querySelector('form[data-kpm-editor], .kpm-editor form');
  if (!form) return;

  const root = form.closest('.kpm-editor') || document;
  const statusEl = root.querySelector('.kpm-status');
  const canvas = root.querySelector('.kpm-poster-canvas');
  const dialog = document.getElementById('kpm-poster-dialog');
  const dialogCanvas = dialog?.querySelector('canvas');
  const openPreviewBtn = root.querySelector('[data-kpm-open-preview]');
  const exportBtns = [...root.querySelectorAll('[data-kpm-export-poster]')];
  const fillPctEl = root.querySelector('[data-kpm-fill-pct]');
  const fillCountEl = root.querySelector('[data-kpm-fill-count]');
  const progressBar = root.querySelector('.kpm-progress-bar');
  const tabs = [...root.querySelectorAll('[data-cat-tab]')];
  const panels = [...root.querySelectorAll('[data-cat-panel]')];
  const saveUrl = form.action;
  const baseUrl = saveUrl.replace(/\/$/, '');
  let version = Number(form.dataset.version || '0') || 0;
  let editGen = 0;
  let dirty = false;
  let saving = false;
  let conflicted = false;
  let saveTimer = 0;
  let redrawTimer = 0;
  let lastRedraw = 0;
  let plan = readInlineJSON('kpm-layout-data');
  const assets = {};
  const uploadedSlots = new Set();

  const layoutUrl = form.dataset.layoutUrl || root.querySelector?.('[data-layout-url]')?.dataset.layoutUrl;
  if (!plan && layoutUrl) {
    try {
      const res = await fetch(layoutUrl);
      if (res.ok) plan = await res.json();
    } catch {
    }
  }

  function setPreviewImage(slot, url, isUpload) {
    const frame = root.querySelector(`[data-drop-slot="${CSS.escape(slot)}"]`);
    let imgEl = root.querySelector(`[data-slot-preview="${CSS.escape(slot)}"]`);
    if (!imgEl && frame) {
      imgEl = document.createElement('img');
      imgEl.dataset.slotPreview = slot;
      imgEl.alt = slot;
      frame.prepend(imgEl);
    }
    if (imgEl) {
      imgEl.src = url;
      imgEl.hidden = false;
    }
    if (frame) frame.classList.add('has-image');
    if (isUpload) uploadedSlots.add(slot);
  }

  async function clearPreviewImage(slot, customUrl) {
    if (!slot) return;
    delete assets[slot];
    delete assets[`${slot}-img`];
    uploadedSlots.delete(slot);
    const imgEl = root.querySelector(`[data-slot-preview="${CSS.escape(slot)}"]`);
    if (imgEl) {
      imgEl.removeAttribute('src');
      imgEl.hidden = true;
    }
    const frame = root.querySelector(`[data-drop-slot="${CSS.escape(slot)}"]`);
    if (frame) frame.classList.remove('has-image');
    const fileInput = root.querySelector(`input[type="file"][data-slot="${CSS.escape(slot)}"]`);
    if (fileInput) fileInput.value = '';
    redrawPoster();
    const deleteUrl = customUrl || `${baseUrl}/file/${encodeURIComponent(slot)}`;
    try {
      const res = await fetch(deleteUrl, { method: 'DELETE' });
      if (!res.ok) {
        setStatus(statusEl, 'error', tr('Не удалось удалить изображение.', 'Failed to clear image.', '이미지를 제거하지 못했습니다.'));
        return;
      }
      setStatus(statusEl, 'saved', tr('Изображение убрано.', 'Image cleared.', '이미지가 제거되었습니다.'));
    } catch {
      setStatus(statusEl, 'error', tr('Ошибка сети при удалении изображения.', 'Network error clearing image.', '이미지 제거 중 네트워크 오류가 발생했습니다.'));
    }
  }

  function renderPosterNow() {
    if (!plan || !dialog?.open) return;
    const target = dialogCanvas || canvas;
    if (!target) return;
    lastRedraw = Date.now();
    renderPoster(target, plan, collectState(form), assets);
  }

  function redrawPoster(immediate) {
    if (!plan || !dialog?.open) return;
    if (immediate) {
      clearTimeout(redrawTimer);
      redrawTimer = 0;
      renderPosterNow();
      return;
    }
    const wait = 250 - (Date.now() - lastRedraw);
    if (wait <= 0) {
      clearTimeout(redrawTimer);
      redrawTimer = 0;
      renderPosterNow();
      return;
    }
    if (!redrawTimer) {
      redrawTimer = setTimeout(() => {
        redrawTimer = 0;
        renderPosterNow();
      }, wait);
    }
  }

  function updateProgress() {
    let totalDone = 0;
    let totalAll = 0;
    if (panels.length > 0) {
      for (const panel of panels) {
        const id = panel.dataset.catPanel;
        const { done, total } = slotCompletion(panel);
        totalDone += done;
        totalAll += total;
        const tab = tabs.find((t) => t.dataset.catTab === id);
        const countEl = tab?.querySelector('[data-cat-count]');
        if (countEl) {
          countEl.textContent = `${done}/${total}`;
          countEl.classList.toggle('is-full', total > 0 && done >= total);
        }
      }
    } else {
      const { done, total } = slotCompletion(root);
      totalDone = done;
      totalAll = total;
    }
    const fillItems = Array.isArray(plan?.fillItems) ? plan.fillItems : (Array.isArray(plan?.fill_items) ? plan.fill_items : null);
    if (fillItems && fillItems.length > 0) {
      const state = collectState(form);
      totalAll = fillItems.length;
      totalDone = 0;
      for (const group of fillItems) {
        if (Array.isArray(group) && group.every((field) => (state[field] || '').trim() !== '')) {
          totalDone += 1;
        }
      }
    } else {
      const nickInput = form.elements['avatar-cap'];
      if (nickInput && typeof nickInput.value === 'string') {
        totalAll += 1;
        if (nickInput.value.trim() !== '') totalDone += 1;
      }
    }
    const pct = totalAll > 0 ? roundHalfToEven((100 * totalDone) / totalAll) : 0;
    if (fillPctEl) fillPctEl.textContent = `${pct}%`;
    if (fillCountEl) fillCountEl.textContent = `${totalDone}/${totalAll}`;
    if (progressBar) {
      progressBar.max = 100;
      progressBar.value = pct;
    }
  }

  function selectCategory(id, shouldScroll) {
    if (panels.length === 0 || !id) return;
    for (const tab of tabs) {
      const active = tab.dataset.catTab === id;
      tab.setAttribute('aria-pressed', active ? 'true' : 'false');
      tab.classList.toggle('is-active', active);
    }
    let activePanel = null;
    for (const panel of panels) {
      const active = panel.dataset.catPanel === id;
      panel.hidden = !active;
      if (active) activePanel = panel;
    }
    if (shouldScroll && activePanel) {
      activePanel.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  }

  if (tabs.length > 0 && panels.length > 0) {
    for (const tab of tabs) {
      tab.addEventListener('click', (ev) => {
        ev.preventDefault();
        selectCategory(tab.dataset.catTab, true);
      });
    }
    const initial = tabs.find((t) => t.getAttribute('aria-pressed') === 'true')?.dataset.catTab || tabs[0].dataset.catTab;
    selectCategory(initial, false);
  }

  async function applyAutoPhoto(slot, photoUrl) {
    if (!slot || !photoUrl || uploadedSlots.has(slot)) return;
    const existing = root.querySelector(`[data-slot-preview="${CSS.escape(slot)}"]`);
    if (existing?.getAttribute('src') && uploadedSlots.has(slot)) return;
    const img = await loadImage(photoUrl);
    if (!img || uploadedSlots.has(slot)) return;
    assets[slot] = img;
    assets[`${slot}-img`] = img;
    setPreviewImage(slot, photoUrl, false);
    redrawPoster();
  }

  for (const input of root.querySelectorAll('[data-ac-kind]')) {
    attachAutocomplete(input, applyAutoPhoto);
  }

  async function preloadInitialAssets() {
    const slots = root.querySelectorAll('[data-slot-preview]');
    const jobs = [];
    for (const imgEl of slots) {
      const slot = imgEl.dataset.slotPreview;
      if (!slot || !imgEl.getAttribute('src')) continue;
      uploadedSlots.add(slot);
      const frame = root.querySelector(`[data-drop-slot="${CSS.escape(slot)}"]`);
      if (frame) frame.classList.add('has-image');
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

  async function uploadSlotFile(slot, file, customUrl) {
    if (!file || !slot) return;
    const uploadUrl = customUrl || `${baseUrl}/file/${encodeURIComponent(slot)}`;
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
      if (img) {
        assets[slot] = img;
        assets[`${slot}-img`] = img;
      }
      setPreviewImage(slot, previewUrl, true);
      redrawPoster();
      setStatus(statusEl, 'saved', tr('Изображение загружено.', 'Image uploaded.', '이미지가 업로드되었습니다.'));
    } catch {
      setStatus(statusEl, 'error', tr('Ошибка сети при загрузке файла.', 'Network error during upload.', '업로드 중 네트워크 오류가 발생했습니다.'));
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
    updateProgress();
    if (conflicted) return;
    editGen += 1;
    dirty = true;
    setStatus(statusEl, 'dirty', tr('Есть несохранённые изменения.', 'Unsaved changes.', '저장되지 않은 변경사항이 있습니다.'));
    clearTimeout(saveTimer);
    saveTimer = setTimeout(saveNow, 1500);
    redrawPoster();
  }

  root.addEventListener('input', scheduleSave);
  root.addEventListener('change', (ev) => {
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

  for (const input of root.querySelectorAll('input[type="file"][data-slot]')) {
    input.addEventListener('change', () => {
      const file = input.files?.[0];
      if (file) uploadSlotFile(input.dataset.slot, file, input.dataset.uploadUrl);
    });
  }

  for (const frame of root.querySelectorAll('[data-drop-slot]')) {
    const slot = frame.dataset.dropSlot;
    if (!slot) continue;
    frame.addEventListener('dragenter', (ev) => {
      ev.preventDefault();
      frame.classList.add('is-dragover');
    });
    frame.addEventListener('dragover', (ev) => {
      ev.preventDefault();
      frame.classList.add('is-dragover');
    });
    frame.addEventListener('dragleave', (ev) => {
      if (!frame.contains(ev.relatedTarget)) frame.classList.remove('is-dragover');
    });
    frame.addEventListener('drop', (ev) => {
      ev.preventDefault();
      frame.classList.remove('is-dragover');
      const file = [...(ev.dataTransfer?.files || [])].find((f) => f.type.startsWith('image/'));
      const fileInput = frame.querySelector('input[type="file"][data-slot]');
      if (file) uploadSlotFile(slot, file, fileInput?.dataset.uploadUrl);
    });
  }

  for (const btn of root.querySelectorAll('[data-clear-slot]')) {
    btn.addEventListener('click', (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      clearPreviewImage(btn.dataset.clearSlot, btn.dataset.clearUrl);
    });
  }

  if (openPreviewBtn && dialog) {
    openPreviewBtn.addEventListener('click', (ev) => {
      ev.preventDefault();
      if (!dialog.open && dialog.showModal) dialog.showModal();
      else dialog.open = true;
      redrawPoster(true);
    });
    dialog.addEventListener('click', (ev) => {
      if (ev.target === dialog || ev.target.closest('[data-kpm-close-preview]')) dialog.close();
    });
  }

  function downloadBlob(blob, filename) {
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  async function handleExport(btn) {
    if (!plan) return;
    setStatus(statusEl, 'saving', tr('Экспорт постера...', 'Exporting poster...', '포스터 내보내는 중...'));
    try {
      const blob = await exportPosterWebP(plan, collectState(form), assets, 4096);
      const posterUrl = btn.dataset.posterUrl || `${baseUrl}/poster`;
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
      downloadBlob(blob, 'kpopmaxxing-poster.webp');
      setStatus(statusEl, 'saved', tr('Постер сохранён.', 'Poster saved.', '포스터가 저장되었습니다.'));
    } catch {
      setStatus(statusEl, 'error', tr('Ошибка при создании постера.', 'Poster export failed.', '포스터 생성에 실패했습니다.'));
    }
  }

  for (const btn of exportBtns) {
    btn.addEventListener('click', (ev) => {
      ev.preventDefault();
      handleExport(btn);
    });
  }

  await preloadInitialAssets();
  updateProgress();
}

initEditor();
