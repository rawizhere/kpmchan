import { tr } from '../ui.js';
import { exportPoster, loadImage, postForm, renderPoster } from './poster.js';

function setStatus(el, state, text) {
  if (!el) return;
  el.dataset.state = state;
  el.textContent = text;
}

// collectState reads the whole ballot for the poster. A save leaves out the fields that are closed for editing.
function collectState(form, editable = false) {
  const state = {};
  for (const field of form.elements) {
    if (!field.name || (editable && field.disabled) || ['hidden', 'file', 'submit', 'button'].includes(field.type)) continue;
    state[field.name] = field.value;
  }
  return state;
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
    input.value = item.name;
    if (input.dataset.acArtistTarget && item.sub) {
      const target = input.form?.elements[input.dataset.acArtistTarget];
      if (target) target.value = item.sub;
    }
    if (kind === 'idol' && group && group !== input) {
      group.value = item.sub && item.sub !== item.name ? item.sub : '';
      group.dataset.auto = '1';
    }
    if (!input.name.endsWith('-artist')) onPhoto(input.closest('[data-slot-group]').dataset.slotGroup, item.photo);
    input.dispatchEvent(new Event('input', { bubbles: true }));
    cancelPending(); // the event above starts a search for the picked name
    closeList();
  }

  function renderItems(results) {
    items = results;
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
      main.textContent = item.name;
      li.append(main);
      if (item.sub) {
        const sub = document.createElement('span');
        sub.className = 'kpm-ac-sub';
        sub.textContent = item.sub;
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
        renderItems(await res.json());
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

function initEditor() {
  const form = document.getElementById('kpm-ballot-form');
  if (!form) return;

  const root = form.closest('.kpm-editor');
  const statusEl = root.querySelector('.kpm-status');
  const dialog = document.getElementById('kpm-poster-dialog');
  const canvas = dialog.querySelector('canvas');
  const tabs = [...root.querySelectorAll('[data-cat-tab]')];
  const panels = [...root.querySelectorAll('[data-cat-panel]')];
  const crops = JSON.parse(form.dataset.crops) || {};
  const assets = {}; // pictures by the id of their place on the poster
  const uploaded = new Set();
  let plan = null;
  let editGen = 0;
  let sendingGen = -1;
  let dirty = false;
  let conflicted = false;
  let saveTimer = 0;
  let redrawTimer = 0;
  let pictures = Promise.resolve(); // every picture that the poster needs
  let pictureWrites = 0;

  const bySlot = (attribute, slot) => root.querySelector(`[${attribute}="${CSS.escape(slot)}"]`);

  function setConflict() {
    conflicted = true;
    setStatus(
      statusEl,
      'conflict',
      tr('Бюллетень изменён в другой вкладке. Обновите страницу.', 'This ballot was updated elsewhere. Reload the page.', '다른 탭에서 투표가 수정되었습니다. 페이지를 새로고침하세요.'),
    );
  }

  let inflight = Promise.resolve();
  let writes = 0;
  function enqueue(job) { // writes go one at a time, each with the version that the last one returned
    writes += 1;
    inflight = inflight.then(job).finally(() => { writes -= 1; });
    return inflight;
  }

  // enqueuePicture also warns whoever leaves before the picture is sent, because the beacon cannot send it.
  function enqueuePicture(job) {
    pictureWrites += 1;
    return enqueue(job).finally(() => { pictureWrites -= 1; });
  }

  // withVersion adds what tells the server which ballot and which nominations the page shows.
  function withVersion(body) {
    for (const name of ['version', 'shape']) body.append(name, form.elements[name].value);
    return body;
  }

  // sendEdit posts a part of the ballot and returns the answer, or null when the page is outdated.
  async function sendEdit(body) {
    const res = await postForm(form.action, withVersion(body));
    if (res.status === 409) {
      setConflict();
      return null;
    }
    if (!res.ok) throw new Error(`${form.action}: ${res.status}`);
    const data = await res.json();
    for (const input of document.querySelectorAll('input[name="version"]')) input.value = data.version;
    return data;
  }

  function redrawPoster() {
    if (!plan || !dialog.open || redrawTimer) return;
    redrawTimer = setTimeout(() => {
      redrawTimer = 0;
      renderPoster(canvas, plan, collectState(form), assets, crops);
    }, 150);
  }

  // showPicture puts a picture into a slot, or empties the slot without one. Only an uploaded picture can be cleared.
  function showPicture(slot, url, isUpload = false) {
    const frame = bySlot('data-drop-slot', slot);
    let img = bySlot('data-slot-preview', slot);
    if (!img) {
      img = document.createElement('img');
      img.dataset.slotPreview = slot;
      img.alt = '';
      frame.prepend(img);
    }
    if (url) img.src = url;
    else img.removeAttribute('src');
    img.hidden = !url;
    frame.classList.toggle('has-image', Boolean(url));
    bySlot('data-clear-slot', slot).hidden = !isUpload;
    if (isUpload) uploaded.add(slot);
    else uploaded.delete(slot);
    delete assets[`${slot}-img`];
    const load = async () => {
      const loaded = url && await loadImage(url);
      if (loaded && img.getAttribute('src') === url) assets[`${slot}-img`] = loaded;
      redrawPoster();
    };
    pictures = Promise.all([pictures, load()]);
  }

  // showPictures puts the answer of a write on the page. While newer text waits for its save, the catalog's pictures in it are of the old one.
  function showPictures(data) {
    for (const frame of root.querySelectorAll('[data-drop-slot]')) {
      const slot = frame.dataset.dropSlot;
      const url = data.pictures[slot] ?? '';
      const isUpload = Boolean(url) && !data.auto[slot];
      if (dirty && !isUpload && !uploaded.has(slot)) continue;
      const shown = bySlot('data-slot-preview', slot)?.getAttribute('src') ?? '';
      if (url === shown && isUpload === uploaded.has(slot)) continue;
      if (isUpload || uploaded.has(slot)) delete crops[`${slot}-img`]; // it is of the old picture
      showPicture(slot, url, isUpload);
    }
  }

  function updateProgress() {
    const nick = form.elements['avatar-cap'].value.trim() !== '';
    let filled = nick ? 1 : 0;
    let all = 1;
    for (const panel of panels) {
      const { done, total } = slotCompletion(panel);
      filled += done;
      all += total;
      const count = root.querySelector(`[data-cat-count="${CSS.escape(panel.dataset.catPanel)}"]`);
      count.textContent = `${done}/${total}`;
      count.classList.toggle('is-full', total > 0 && done >= total);
    }
    const pct = Math.round((100 * filled) / all);
    root.querySelector('[data-kpm-fill-pct]').textContent = `${pct}%`;
    root.querySelector('[data-kpm-fill-count]').textContent = `${filled}/${all}`;
    root.querySelector('.kpm-progress-bar').value = pct;
  }

  function selectCategory(id, scroll) {
    for (const tab of tabs) {
      const active = tab.dataset.catTab === id;
      if (active) tab.setAttribute('aria-current', 'true');
      else tab.removeAttribute('aria-current');
      tab.classList.toggle('is-active', active);
    }
    for (const panel of panels) {
      panel.hidden = panel.dataset.catPanel !== id;
      if (scroll && !panel.hidden) panel.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  }

  const saveNow = () => enqueue(save);

  async function save() {
    if (!dirty || conflicted) return;
    sendingGen = editGen;
    setStatus(statusEl, 'saving', tr('Сохранение...', 'Saving...', '저장 중...'));
    try {
      const data = await sendEdit(new URLSearchParams(collectState(form, true)));
      if (!data) return;
      dirty = sendingGen !== editGen;
      showPictures(data);
      if (dirty) {
        clearTimeout(saveTimer);
        saveTimer = setTimeout(saveNow, 1500);
      } else {
        setStatus(statusEl, 'saved', tr('Сохранено.', 'Saved.', '저장되었습니다.'));
      }
    } catch {
      setStatus(statusEl, 'error', tr('Изменения не сохранены. Попробуйте снова.', 'Changes were not saved. Please try again.', '저장되지 않았습니다. 다시 시도하세요.'));
    } finally {
      sendingGen = -1;
    }
  }

  async function uploadPicture(slot, file) {
    if (conflicted) return;
    setStatus(statusEl, 'saving', tr('Загрузка изображения...', 'Uploading image...', '이미지 업로드 중...'));
    const body = new FormData();
    body.append(`file-${slot}`, file);
    try {
      const data = await sendEdit(body);
      if (!data) return;
      showPictures(data);
      if (!dirty) setStatus(statusEl, 'saved', tr('Изображение загружено.', 'Image uploaded.', '이미지가 업로드되었습니다.'));
    } catch {
      setStatus(statusEl, 'error', tr('Не удалось загрузить файл.', 'Image upload failed.', '이미지 업로드에 실패했습니다.'));
    }
  }

  async function clearPicture(slot) {
    if (conflicted) return;
    try {
      const data = await sendEdit(new URLSearchParams({ clear: slot }));
      if (!data) return;
      showPictures(data);
      if (!dirty) setStatus(statusEl, 'saved', tr('Изображение убрано.', 'Image cleared.', '이미지가 제거되었습니다.'));
    } catch {
      setStatus(statusEl, 'error', tr('Не удалось удалить изображение.', 'Failed to clear image.', '이미지를 제거하지 못했습니다.'));
    }
  }

  async function savePoster() {
    clearTimeout(saveTimer);
    await save();
    await ready;
    await pictures;
    if (dirty || conflicted) return;
    const drawnGen = editGen;
    setStatus(statusEl, 'saving', tr('Экспорт постера...', 'Exporting poster...', '포스터 내보내는 중...'));
    try {
      if (!plan) throw new Error('no layout');
      const shown = [...root.querySelectorAll('[data-slot-preview][src]')];
      if (shown.some((img) => !assets[`${img.dataset.slotPreview}-img`])) throw new Error('a picture did not load');
      const blob = await exportPoster(plan, collectState(form), assets, crops);
      if (drawnGen !== editGen) return; // the save that follows would drop this poster
      const body = new FormData();
      body.append('poster', blob, 'poster');
      if (!await sendEdit(body)) return;
      const link = document.createElement('a');
      link.href = URL.createObjectURL(blob);
      link.download = `kpopmaxxing-poster.${blob.type === 'image/webp' ? 'webp' : 'jpg'}`;
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
      if (drawnGen === editGen) setStatus(statusEl, 'saved', tr('Постер сохранён.', 'Poster saved.', '포스터가 저장되었습니다.'));
    } catch {
      setStatus(statusEl, 'error', tr('Ошибка при создании постера.', 'Poster export failed.', '포스터 생성에 실패했습니다.'));
    }
  }

  for (const tab of tabs) {
    tab.addEventListener('click', (ev) => {
      ev.preventDefault();
      selectCategory(tab.dataset.catTab, true);
    });
  }
  if (tabs.length > 0) selectCategory(tabs[0].dataset.catTab, false);

  for (const input of root.querySelectorAll('[data-ac-kind]')) {
    attachAutocomplete(input, (slot, url) => {
      if (!uploaded.has(slot)) showPicture(slot, url);
    });
  }

  root.addEventListener('input', (ev) => {
    if (ev.target.type === 'file') return; // it has its own upload below
    const slot = ev.target.closest('[data-slot-group]')?.dataset.slotGroup;
    if (ev.isTrusted && slot && !uploaded.has(slot) && !ev.target.name.endsWith('-note')) showPicture(slot, ''); // the catalog's picture of the old answer
    updateProgress();
    redrawPoster();
    if (conflicted) return;
    editGen += 1;
    dirty = true;
    setStatus(statusEl, 'dirty', tr('Есть несохранённые изменения.', 'Unsaved changes.', '저장되지 않은 변경사항이 있습니다.'));
    clearTimeout(saveTimer);
    saveTimer = setTimeout(saveNow, 1500);
  });

  form.addEventListener('submit', (ev) => {
    ev.preventDefault();
    clearTimeout(saveTimer);
    dirty = true;
    saveNow();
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
    const stale = dirty && writes > 0 && sendingGen !== editGen; // the beacon below would have the version from before that write
    if (!conflicted && (stale || pictureWrites > 0)) ev.preventDefault();
  });
  window.addEventListener('pagehide', () => {
    if (dirty && !conflicted) navigator.sendBeacon(form.action, withVersion(new URLSearchParams(collectState(form, true))));
  });

  for (const frame of root.querySelectorAll('[data-drop-slot]')) {
    const slot = frame.dataset.dropSlot;
    const input = frame.querySelector('input[type="file"]');
    if (input.disabled) continue;
    input.addEventListener('change', () => {
      const [file] = input.files;
      if (!file) return;
      input.value = ''; // else the same file could not be picked again
      enqueuePicture(() => uploadPicture(slot, file));
    });
    for (const [type, over] of [['dragenter', true], ['dragover', true], ['dragleave', false], ['drop', false]]) {
      frame.addEventListener(type, (ev) => {
        ev.preventDefault();
        frame.classList.toggle('is-dragover', over);
      });
    }
    frame.addEventListener('drop', (ev) => {
      const file = [...ev.dataTransfer.files].find((f) => f.type.startsWith('image/'));
      if (file) enqueuePicture(() => uploadPicture(slot, file));
    });
  }
  for (const btn of root.querySelectorAll('[data-clear-slot]')) {
    btn.addEventListener('click', () => enqueuePicture(() => clearPicture(btn.dataset.clearSlot)));
  }

  root.querySelector('[data-kpm-open-preview]').addEventListener('click', () => {
    dialog.showModal();
    redrawPoster();
  });
  dialog.addEventListener('click', (ev) => {
    if (ev.target === dialog) dialog.close();
  });
  for (const btn of root.querySelectorAll('[data-kpm-export-poster]')) btn.addEventListener('click', () => enqueue(savePoster));

  const ready = Promise.all([
    fetch(form.dataset.layoutUrl).then(async (res) => { plan = res.ok ? await res.json() : null; }).catch(() => {}),
    ...[...root.querySelectorAll('[data-slot-preview]')].map((img) => showPicture(img.dataset.slotPreview, img.getAttribute('src'), !('auto' in img.dataset))),
  ]).then(redrawPoster);
  updateProgress();
}

initEditor();
