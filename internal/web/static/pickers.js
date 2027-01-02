import { tr, fileLimit } from './ui.js';

function addEmojiPicker(form) {
  const text = form.elements.body;
  const hint = form.querySelector('.hint');
  const tools = document.createElement('div');
  tools.className = 'text-tools';
  hint.before(tools);
  const markupBar = document.createElement('div');
  markupBar.className = 'markup-tools';
  for (const [label, title, before, after] of [
    ['B', tr('Жирный', 'Bold', '굵게'), '**', '**'],
    ['I', tr('Курсив', 'Italic', '기울임'), '*', '*'],
    ['S', tr('Зачёркнутый', 'Strikethrough', '취소선'), '~~', '~~'],
    ['||', tr('Спойлер', 'Spoiler', '스포일러'), '||', '||'],
    ['>', tr('Цитата', 'Quote', '인용'), '>', ''],
    ['`', tr('Код', 'Code', '코드'), '`', '`'],
  ]) {
    const button = document.createElement('button');
    button.type = 'button';
    button.textContent = label;
    button.title = title;
    button.setAttribute('aria-label', title);
    button.onclick = () => {
      const start = text.selectionStart, end = text.selectionEnd;
      const selected = text.value.slice(start, end);
      text.setRangeText(before + selected + after, start, end, 'select');
      text.setSelectionRange(start + before.length, start + before.length + selected.length);
      text.focus();
    };
    markupBar.append(button);
  }
  const picker = document.createElement('details');
  const summary = document.createElement('summary');
  summary.textContent = tr('Эмодзи', 'Emoji', '이모지');
  const choices = document.createElement('div');
  choices.className = 'emoji';
  picker.append(summary, choices);
  tools.append(markupBar, picker, hint);
  for (const emoji of '😂 🤣 😭 🥹 🥲 😍 🥰 😘 🤭 🫠 🙃 😏 🤔 🧐 😳 🫣 😱 🤯 🙄 😤 🤡 💀 👀 🤌 👍 👎 👏 🙏 🫶 🤝 💅 🫡 ❤️ 🩷 💜 💔 🔥 ✨ ⭐ 🎉 🎶 🎤 💃 🕺 🐱 🐰 🐻 🍿'.split(' ')) {
    const button = document.createElement('button');
    button.type = 'button';
    button.textContent = emoji;
    button.onclick = () => {
      const { selectionStart: start, selectionEnd: end } = text;
      if (text.value.length - (end - start) + emoji.length > text.maxLength) return;
      text.setRangeText(emoji, start, end, 'end');
      text.dispatchEvent(new Event('input', { bubbles: true }));
      picker.open = false;
      text.focus();
    };
    choices.append(button);
  }
  picker.onkeydown = (event) => {
    if (event.key !== 'Escape' || !picker.open) return;
    event.preventDefault();
    event.stopPropagation();
    picker.open = false;
    summary.focus();
  };
  form.addEventListener('reset', () => { picker.open = false; });
}

let stickerCache;
function loadStickers() {
  if (!stickerCache) {
    stickerCache = fetch('/stickers.json').then((r) => (r.ok ? r.json() : [])).catch(() => {
      stickerCache = null;
      return [];
    });
  }
  return stickerCache;
}

function addStickerPicker(form) {
  const input = form.elements.sticker;
  const tools = form.querySelector('.text-tools');
  if (!input || !tools) return;
  const picker = document.createElement('details');
  const summary = document.createElement('summary');
  summary.textContent = tr('Стикеры', 'Stickers', '스티커');
  const grid = document.createElement('div');
  grid.className = 'sticker-grid';
  picker.append(summary, grid);
  tools.querySelector('.hint')?.before(picker);

  const picked = document.createElement('div');
  picked.className = 'sticker-picked';
  const pickedImg = document.createElement('img');
  pickedImg.alt = '';
  const clear = document.createElement('button');
  clear.type = 'button';
  clear.className = 'link';
  clear.textContent = tr('Убрать стикер', 'Remove sticker', '스티커 제거');
  clear.onclick = () => { input.value = ''; sync(); };
  picked.append(pickedImg, clear);
  tools.after(picked);

  const sync = () => {
    picked.hidden = !input.value;
    if (input.value) pickedImg.src = `/sticker/${input.value}.webp`;
    for (const btn of grid.querySelectorAll('button')) btn.setAttribute('aria-pressed', String(btn.dataset.id === input.value));
  };

  let built = false;
  picker.addEventListener('toggle', async () => {
    if (!picker.open || built) return;
    const list = await loadStickers();
    if (!list.length) {
      grid.textContent = tr('Стикеры ещё загружаются…', 'Stickers are still loading…', '스티커 불러오는 중…');
      return;
    }
    built = true;
    grid.replaceChildren();
    for (const st of list) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.dataset.id = st.id;
      btn.title = st.emoji || '';
      const img = document.createElement('img');
      img.src = `/sticker/${st.id}.webp`;
      img.alt = st.emoji || '';
      img.loading = 'lazy';
      btn.append(img);
      btn.onclick = () => {
        input.value = input.value === st.id ? '' : st.id;
        picker.open = false;
        sync();
      };
      grid.append(btn);
    }
    sync();
  });
  picker.onkeydown = (event) => {
    if (event.key !== 'Escape' || !picker.open) return;
    event.preventDefault();
    event.stopPropagation();
    picker.open = false;
    summary.focus();
  };
  form.addEventListener('reset', () => {
    input.value = '';
    picker.open = false;
    sync();
  });
  sync();
}

function attachments(form) {
  const input = form.elements.files;
  if (!input || !window.DataTransfer) return;
  const maxFiles = Number(input.dataset.maxFiles) || 0;
  const maxFileMB = Number(input.dataset.maxFileMb) || 0;
  const maxBytes = maxFileMB * 1024 * 1024;
  const error = form.querySelector('.error');
  let fileError;
  const showError = (msg) => {
    fileError = msg;
    if (!error) return;
    error.textContent = msg;
    error.hidden = !msg;
  };
  const list = document.createElement('div');
  list.className = 'uploads';
  input.parentElement.after(list);
  const picker = document.createElement('span');
  picker.className = 'file-picker';
  picker.textContent = tr('Добавить файлы', 'Add files', '파일 추가');
  input.before(picker);
  picker.append(input);
  let files = [];
  function update(next, message = '') {
    files = next;
    const transfer = new DataTransfer();
    list.replaceChildren();
    list.hidden = !files.length;
    files.forEach((file, index) => {
      transfer.items.add(file);
      const row = document.createElement('div');
      if (file.type.startsWith('image/')) {
        const img = document.createElement('img');
        img.alt = '';
        img.src = URL.createObjectURL(file);
        img.onload = img.onerror = () => URL.revokeObjectURL(img.src);
        row.append(img);
      }
      const label = document.createElement('span');
      label.textContent = file.name;
      const remove = document.createElement('button');
      remove.type = 'button';
      remove.textContent = tr('Убрать', 'Remove', '제거');
      remove.setAttribute('aria-label', remove.textContent + ' ' + file.name);
      remove.onclick = () => {
        update(files.filter((_, i) => i !== index));
        (list.children[index]?.querySelector('button') || input).focus();
      };
      row.append(label, remove);
      list.append(row);
    });
    input.files = transfer.files;
    if (message || (fileError && error?.textContent === fileError)) showError(message);
  }
  function add(incoming) {
    const next = [...files];
    let message = '';
    for (const file of incoming) {
      if (maxBytes && file.size > maxBytes) {
        message = tr(`Файл «${file.name}» больше ${maxFileMB} МБ.`, `${file.name} is larger than ${maxFileMB} MB.`, `${file.name} 파일 크기가 ${maxFileMB} MB를 초과합니다.`);
        continue;
      }
      if (maxFiles && next.length >= maxFiles) {
        message = fileLimit(maxFiles);
        break;
      }
      next.push(file);
    }
    update(next, message);
  }
  update([...input.files]);
  input.onchange = () => add([...input.files]);
  form.addEventListener('reset', () => update([]));
  form.addEventListener('paste', (event) => {
    if (!event.clipboardData.files.length) return;
    event.preventDefault();
    add([...event.clipboardData.files]);
  });
  form.addEventListener('dragover', (event) => {
    if (!event.dataTransfer?.types.includes('Files')) return;
    event.preventDefault();
    picker.classList.add('drag');
  });
  form.addEventListener('dragleave', (event) => {
    if (!form.contains(event.relatedTarget)) picker.classList.remove('drag');
  });
  form.addEventListener('drop', (event) => {
    picker.classList.remove('drag');
    if (!event.dataTransfer?.files.length) return;
    event.preventDefault();
    add([...event.dataTransfer.files]);
  });
}

function iconPicker(form) {
  const select = form.elements.icon;
  if (!(select instanceof HTMLSelectElement) || select.options.length < 2) return;
  const wrap = document.createElement('div');
  wrap.className = 'icon-picker';
  const previewImg = document.createElement('img');
  previewImg.alt = '';
  previewImg.hidden = true;
  select.before(wrap);
  wrap.append(previewImg, select);

  const grid = document.createElement('div');
  grid.className = 'icon-grid';
  grid.hidden = true;
  const toggle = document.createElement('button');
  toggle.type = 'button';
  toggle.className = 'link';
  toggle.textContent = tr('Сетка', 'Grid', '격자');
  toggle.setAttribute('aria-expanded', 'false');
  toggle.onclick = () => {
    grid.hidden = !grid.hidden;
    toggle.setAttribute('aria-expanded', String(!grid.hidden));
  };
  wrap.append(toggle);
  wrap.after(grid);

  const sync = () => {
    const slug = select.value;
    previewImg.hidden = !slug;
    if (slug) previewImg.src = `/static/icons/${slug}.png`;
    for (const btn of grid.querySelectorAll('button')) btn.setAttribute('aria-pressed', String(btn.dataset.slug === slug));
  };
  for (const opt of select.options) {
    if (!opt.value) continue;
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.dataset.slug = opt.value;
    btn.title = opt.textContent;
    btn.setAttribute('aria-label', opt.textContent);
    const img = document.createElement('img');
    img.src = `/static/icons/${opt.value}.png`;
    img.alt = '';
    img.loading = 'lazy';
    btn.append(img);
    btn.onclick = () => {
      select.value = select.value === opt.value ? '' : opt.value;
      sync();
    };
    grid.append(btn);
  }
  select.addEventListener('change', sync);
  form.addEventListener('reset', () => queueMicrotask(sync));
  sync();
}

export function setupPickers(form) {
  addEmojiPicker(form);
  addStickerPicker(form);
  attachments(form);
  iconPicker(form);
}
