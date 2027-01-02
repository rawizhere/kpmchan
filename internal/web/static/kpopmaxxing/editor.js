import { tr } from '../ui.js';
import { exportPoster, loadImage, renderPoster } from './poster.js';

function setStatus(el, state, text) {
  if (!el) return;
  el.dataset.state = state;
  el.textContent = text;
}

// collectState reads the whole ballot for the poster. A save leaves out the fields that are closed for editing.
function collectState(form, editable = false) {
  const state = {};
  for (const field of form.elements) {
    if (!field.name || (editable && field.disabled) || field.type === 'file' || field.type === 'submit' || field.type === 'button') continue;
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
  return { version, fields: collectState(form, true) };
}

function slotKeyFromInput(input) {
  if (input.dataset.acSlot) return input.dataset.acSlot;
  return (input.name || '').replace(/-(cap|name|artist|group)$/, '');
}

function slotCompletion(container) {
  let done = 0;
  let total = 0;
  for (const row of container.querySelectorAll('[data-slot-group]')) {
    const inputs = [...row.querySelectorAll('[data-required]')];
    if (inputs.length === 0) continue;
    total += 1;
    if (inputs.every((el) => el.value.trim() !== '')) done += 1;
  }
  return { done, total };
}

function attachAutocomplete(input, onPhoto) {
  const kind = input.dataset.acKind;
  if (!kind) return;
  const group = kind === 'idol' ? input.form?.elements[input.name.replace(/-cap$/, '-group')] : null;
  if (group?.value) group.dataset.auto = '1';
  group?.addEventListener('input', () => { delete group.dataset.auto; });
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
    input.value = item.name || item.label || item.value || '';
    const artist = item.artist || item.sub || '';
    if (input.dataset.acArtistTarget && artist) {
      const target = input.form?.elements[input.dataset.acArtistTarget];
      if (target) target.value = artist;
    }
    if (kind === 'idol' && group && group !== input) {
      group.value = item.sub && item.sub !== item.name ? item.sub : '';
      group.dataset.auto = '1';
    }
    if (item.photo && onPhoto) {
      onPhoto(slotKeyFromInput(input), item.photo);
    }
    input.dispatchEvent(new Event('input', { bubbles: true }));
    cancelPending(); // the event above starts a search for the picked name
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

  input.addEventListener('input', (ev) => {
    if (ev.isTrusted && kind === 'idol' && group && group !== input && group.dataset.auto) {
      group.value = '';
      delete group.dataset.auto;
    }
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
  let conflicted = false;
  let saveTimer = 0;
  let redrawTimer = 0;
  let lastRedraw = 0;
  let plan = null;
  const crops = JSON.parse(form.dataset.crops || '{}') || {};
  const assets = {};
  const uploadedSlots = new Set();

  const layoutUrl = form.dataset.layoutUrl || root.querySelector?.('[data-layout-url]')?.dataset.layoutUrl;
  if (layoutUrl) {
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

  let inflight = Promise.resolve();
  let writes = 0;
  let sendingGen = -1;
  function enqueue(job) { // writes go one at a time, each with the version that the last one returned
    writes += 1;
    inflight = inflight.then(job).finally(() => { writes -= 1; });
    return inflight;
  }

  function setConflict() {
    conflicted = true;
    setStatus(
      statusEl,
      'conflict',
      tr('Бюллетень изменён в другой вкладке. Обновите страницу.', 'This ballot was updated elsewhere. Reload the page.', '다른 탭에서 투표가 수정되었습니다. 페이지를 새로고침하세요.'),
    );
  }

  function adoptVersion(data) {
    version = data.version;
    form.dataset.version = String(version);
    for (const input of document.querySelectorAll('input[name="version"]')) input.value = String(version);
  }

  function hidePreviewImage(slot) {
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
  }

  async function clearPreviewImage(slot, customUrl) {
    if (!slot || conflicted) return;
    hidePreviewImage(slot);
    const deleteUrl = customUrl || `${baseUrl}/file/${encodeURIComponent(slot)}`;
    try {
      const res = await fetch(`${deleteUrl}?version=${version}`, { method: 'DELETE' });
      if (res.status === 409) {
        setConflict();
        return;
      }
      if (!res.ok) {
        setStatus(statusEl, 'error', tr('Не удалось удалить изображение.', 'Failed to clear image.', '이미지를 제거하지 못했습니다.'));
        return;
      }
      adoptVersion(await res.json());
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
    renderPoster(target, plan, collectState(form), assets, crops);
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
    const nick = form.elements['avatar-cap'];
    if (nick) {
      totalAll += 1;
      if (nick.value.trim() !== '') totalDone += 1;
    }
    const pct = totalAll > 0 ? Math.round((100 * totalDone) / totalAll) : 0;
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
      if (active) tab.setAttribute('aria-current', 'true');
      else tab.removeAttribute('aria-current');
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
    const initial = tabs.find((t) => t.getAttribute('aria-current') === 'true')?.dataset.catTab || tabs[0].dataset.catTab;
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
      if (!('auto' in imgEl.dataset)) uploadedSlots.add(slot);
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
    if (!file || !slot || conflicted) return;
    const uploadUrl = customUrl || `${baseUrl}/file/${encodeURIComponent(slot)}`;
    const body = new FormData();
    body.append('file', file);
    body.append('version', String(version));
    setStatus(statusEl, 'saving', tr('Загрузка изображения...', 'Uploading image...', '이미지 업로드 중...'));
    try {
      const res = await fetch(uploadUrl, { method: 'POST', body });
      if (res.status === 409) {
        setConflict();
        return;
      }
      if (!res.ok) {
        setStatus(statusEl, 'error', tr('Не удалось загрузить файл.', 'Image upload failed.', '이미지 업로드에 실패했습니다.'));
        return;
      }
      const data = await res.json();
      adoptVersion(data);
      const img = await loadImage(data.url);
      if (img) {
        assets[slot] = img;
        assets[`${slot}-img`] = img;
      }
      setPreviewImage(slot, data.url, true);
      redrawPoster();
      setStatus(statusEl, 'saved', tr('Изображение загружено.', 'Image uploaded.', '이미지가 업로드되었습니다.'));
    } catch {
      setStatus(statusEl, 'error', tr('Ошибка сети при загрузке файла.', 'Network error during upload.', '업로드 중 네트워크 오류가 발생했습니다.'));
    }
  }

  const saveNow = () => enqueue(save);

  async function save() {
    if (!dirty || conflicted || !saveUrl) return;
    const sentGen = editGen;
    sendingGen = sentGen;
    const sending = buildPayload(form, version);
    setStatus(statusEl, 'saving', tr('Сохранение...', 'Saving...', '저장 중...'));
    try {
      const res = await fetch(saveUrl, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(sending),
      });
      if (res.status === 409) {
        setConflict();
        return;
      }
      if (!res.ok) {
        setStatus(statusEl, 'error', tr('Ошибка сохранения. Попробуйте снова.', 'Save failed. Please try again.', '저장에 실패했습니다. 다시 시도하세요.'));
        return;
      }
      adoptVersion(await res.json());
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
      sendingGen = -1;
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

  root.addEventListener('input', (ev) => {
    const slot = ev.target.closest?.('[data-slot-group]')?.dataset.slotGroup;
    if (ev.isTrusted && slot && !uploadedSlots.has(slot) && !ev.target.name?.endsWith('-note')) hidePreviewImage(slot); // the catalog's picture of the old answer
    scheduleSave();
  });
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

  for (const other of document.querySelectorAll('form.kpm-bookmark')) {
    other.addEventListener('submit', async (ev) => { // it posts the version that the last save returns
      ev.preventDefault();
      clearTimeout(saveTimer);
      await saveNow();
      if (!dirty && !conflicted) other.submit();
    });
  }

  window.addEventListener('beforeunload', (ev) => {
    if (dirty && !conflicted && writes > 0 && sendingGen !== editGen) ev.preventDefault(); // the beacon below would have the version from before that write
  });

  window.addEventListener('pagehide', () => {
    if (!dirty || conflicted || !saveUrl || !navigator.sendBeacon) return;
    const blob = new Blob([JSON.stringify(buildPayload(form, version))], { type: 'application/json' });
    navigator.sendBeacon(saveUrl, blob);
  });

  for (const input of root.querySelectorAll('input[type="file"][data-slot]')) {
    input.addEventListener('change', () => {
      const file = input.files?.[0];
      if (file) enqueue(() => uploadSlotFile(input.dataset.slot, file, input.dataset.uploadUrl));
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
      if (file) enqueue(() => uploadSlotFile(slot, file, fileInput?.dataset.uploadUrl));
    });
  }

  for (const btn of root.querySelectorAll('[data-clear-slot]')) {
    btn.addEventListener('click', (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      enqueue(() => clearPreviewImage(btn.dataset.clearSlot, btn.dataset.clearUrl));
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
    if (!plan || conflicted) return;
    clearTimeout(saveTimer);
    await save();
    if (dirty || conflicted) return;
    const exportVersion = version;
    const exportGen = editGen;
    setStatus(statusEl, 'saving', tr('Экспорт постера...', 'Exporting poster...', '포스터 내보내는 중...'));
    try {
      const blob = await exportPoster(plan, collectState(form), assets, crops);
      const posterUrl = btn.dataset.posterUrl || `${baseUrl}/poster`;
      const body = new FormData();
      body.append('poster', blob, 'poster');
      if (exportGen !== editGen || conflicted) return;
      body.append('version', String(exportVersion));
      const res = await fetch(posterUrl, { method: 'POST', body });
      if (res.status === 409) {
        setConflict();
        return;
      }
      if (!res.ok) {
        setStatus(statusEl, 'error', tr('Не удалось сохранить постер.', 'Failed to upload poster.', '포스터 업로드에 실패했습니다.'));
        return;
      }
      downloadBlob(blob, `kpopmaxxing-poster.${blob.type === 'image/webp' ? 'webp' : 'jpg'}`);
      if (exportGen !== editGen || conflicted) return;
      setStatus(statusEl, 'saved', tr('Постер сохранён.', 'Poster saved.', '포스터가 저장되었습니다.'));
    } catch {
      setStatus(statusEl, 'error', tr('Ошибка при создании постера.', 'Poster export failed.', '포스터 생성에 실패했습니다.'));
    }
  }

  for (const btn of exportBtns) {
    btn.addEventListener('click', (ev) => {
      ev.preventDefault();
      enqueue(() => handleExport(btn));
    });
  }

  await preloadInitialAssets();
  updateProgress();
}

initEditor();
