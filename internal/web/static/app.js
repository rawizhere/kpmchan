import { en, tr, pad, fileLimit, readStorage, writeStorage, openDialog } from './ui.js';
import { showReactions } from './reactions.js';

const pickersReady = new WeakSet();
let pickersMod;
function ensurePickers(form) {
  if (!form?.elements.body || pickersReady.has(form)) return;
  pickersReady.add(form);
  (pickersMod ||= import('./pickers.js')).then(({ setupPickers }) => setupPickers(form));
}

let playersMod;
function loadPlayers(container) {
  if (!document.body.hasAttribute('data-players') || !container.querySelector('.body a[data-media]')) return;
  (playersMod ||= import('./players.js')).then(({ addPlayers }) => addPlayers(container));
}

let viewerMod;
function openViewer(link) {
  (viewerMod ||= import('./viewer.js')).then(({ expand }) => expand(link), () => { location.href = link.href; });
}

const policy = globalThis.trustedTypes?.createPolicy('board', { createHTML: (html) => html });

// Only HTML rendered by our own server goes through here.
function fromServer(html) {
  const template = document.createElement('template');
  template.innerHTML = policy ? policy.createHTML(html) : html;
  return template.content;
}

const thread = document.querySelector('[data-thread]');
// Only the page with the newest replies takes new posts.
const newest = !!thread && 'newest' in thread.dataset;
const chatFeed = !!thread && 'chatFeed' in thread.dataset;
const chatBox = document.querySelector('.in-room .feed');
const scroller = chatBox || document.documentElement;
const title = document.title;
let unread = 0;

const weekdays = en ? ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'] : ['Вс', 'Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб'];
function localTimes(root) {
  for (const time of root.querySelectorAll('time[datetime]')) {
    const d = new Date(time.dateTime);
    const hour = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
    const { koreanDay } = time.dataset;
    if (koreanDay) {
      const day = `${pad(d.getDate())}/${pad(d.getMonth() + 1)}`;
      const sameDay = koreanDay.endsWith(`${pad(d.getMonth() + 1)}-${pad(d.getDate())}`);
      time.textContent = `· ${tr('у вас', 'your time')} ${sameDay ? '' : day + ' '}${hour}`;
      time.hidden = d.getTimezoneOffset() === -540;
      continue;
    }
    time.textContent = `${pad(d.getDate())}/${pad(d.getMonth() + 1)}/${pad(d.getFullYear() % 100)} ${weekdays[d.getDay()]} ${hour}`;
  }
}

const theme = document.querySelector('.theme input');
const root = document.documentElement;
function setThemeCookie(value) {
  if (value !== 'light' && value !== 'dark') return;
  const secure = location.protocol === 'https:' ? '; Secure' : '';
  document.cookie = `theme=${value}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
}
if (root.dataset.theme === 'light' || root.dataset.theme === 'dark') {
  theme.checked = root.dataset.theme === 'light';
} else {
  const saved = readStorage('theme');
  if (saved === 'light' || saved === 'dark') {
    root.dataset.theme = saved;
    theme.checked = saved === 'light';
    setThemeCookie(saved);
  }
}
theme.onchange = () => {
  const next = theme.checked ? 'light' : 'dark';
  root.dataset.theme = next;
  setThemeCookie(next);
  writeStorage('theme', next);
};

const reply = document.querySelector('#reply');
function movable(dialog) {
  const grip = dialog.querySelector('header');
  function place(x, y) {
    dialog.style.right = 'auto';
    dialog.style.left = Math.max(0, Math.min(x, innerWidth - dialog.offsetWidth)) + 'px';
    dialog.style.top = Math.max(0, Math.min(y, innerHeight - dialog.offsetHeight - 64)) + 'px';
  }
  grip.onpointerdown = (event) => {
    if (event.button || event.target !== grip) return;
    grip.setPointerCapture(event.pointerId);
    const dx = event.clientX - dialog.offsetLeft, dy = event.clientY - dialog.offsetTop;
    grip.onpointermove = (move) => place(move.clientX - dx, move.clientY - dy);
    grip.onlostpointercapture = () => { grip.onpointermove = null; };
  };
  const reset = () => { dialog.style.left = dialog.style.top = dialog.style.right = ''; };
  addEventListener('resize', reset);
  dialog.addEventListener('close', () => removeEventListener('resize', reset));
}

function atEnd() {
  return scroller.scrollHeight - scroller.scrollTop - (chatBox?.clientHeight ?? innerHeight) < 32;
}

function latest() {
  scroller.scrollTo({ top: scroller.scrollHeight, behavior: 'instant' });
}

function setupFeed() {
  const down = document.querySelector('.jump [href="#bottom"]');
  if (down) down.onclick = (event) => {
    event.preventDefault();
    latest();
  };

  // Lazy thumbnails can grow after the initial scroll or a live update.
  let following = false;
  document.addEventListener('scroll', () => { following = atEnd(); }, { capture: true, passive: true });
  new ResizeObserver(() => {
    if (following && !document.hidden && !unread) latest();
  }).observe(thread);

  // Respect links to specific posts and the browser's back/forward scroll restoration.
  if (newest && !location.hash && !location.search && performance.getEntriesByType('navigation')[0]?.type !== 'back_forward') {
    following = true;
    latest();
  }
}

function placeNear(dialog, anchor) {
  if (!anchor) return;
  const r = anchor.getBoundingClientRect();
  const w = dialog.offsetWidth, h = dialog.offsetHeight;
  const gap = 8;
  const bottomLimit = innerHeight - 64;
  // Open to the bottom-right of the trigger; flip above or clamp when near viewport edges.
  let top = r.bottom + gap;
  if (top + h > bottomLimit) top = r.top - h - gap;
  dialog.style.right = 'auto';
  dialog.style.left = Math.max(8, Math.min(r.right + gap, innerWidth - w - 8)) + 'px';
  dialog.style.top = Math.max(8, Math.min(top, bottomLimit - h)) + 'px';
}

function compose(anchor) {
  const form = reply?.querySelector('form');
  if (!form) {
    document.querySelector('.composer textarea')?.focus();
    return;
  }
  if (chatBox) {
    form.elements.body.focus();
    return;
  }
  const compact = matchMedia('(width < 46rem)').matches;
  const heading = tr('Ответ в тред', 'Reply to thread');
  const dialog = openDialog(heading, heading, compact);
  dialog.className = 'composer';
  dialog.append(form);
  ensurePickers(form);
  if (!compact) {
    movable(dialog);
    placeNear(dialog, anchor);
  }
  dialog.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') dialog.close();
  });
  dialog.onclose = () => {
    if (reply.isConnected && !reply.textContent.trim()) reply.append(form);
    if (!compact && anchor?.isConnected) anchor.focus({ preventScroll: true });
  };
  form.elements.body.focus();
}

document.querySelector('.respond')?.addEventListener('click', (event) => {
  event.preventDefault();
  compose(event.currentTarget);
});

// Shared thread HTML and live events must be identical for every reader.
const ownPosts = new Set();

function markPersonal(post) {
  const mine = ownPosts.has(post.id.slice(1));
  post.classList.toggle('mine', mine);
  let addressed = false;
  for (const link of post.querySelectorAll('.body a[data-ref]')) {
    const own = ownPosts.has(link.dataset.ref);
    link.classList.toggle('mine-ref', own);
    if (own) addressed = true;
  }
  post.classList.toggle('to-me', addressed && !mine);
}

async function loadPersonal() {
  if (!document.querySelector('.post')) return;
  try {
    const response = await fetch('/posts/mine');
    if (!response.ok) return;
    for (const id of await response.json()) ownPosts.add(id);
    document.querySelectorAll('.post[id]').forEach(markPersonal);
  } catch {
    // The thread remains usable if personal markers are unavailable.
  }
}

async function postMenu(link) {
  if (link.dataset.loading) return;
  link.dataset.loading = '1';
  let forms;
  try {
    const res = await fetch(link.href + '?menu', { redirect: 'error' });
    if (!res.ok) throw new Error();
    forms = fromServer(await res.text());
  } catch {
    forms = null;
  } finally {
    delete link.dataset.loading;
  }
  const menu = document.createElement('div');
  menu.className = 'post-menu';
  menu.popover = 'auto';
  menu.setAttribute('role', 'dialog');
  menu.setAttribute('aria-label', link.getAttribute('aria-label'));
  if (forms) {
    for (const form of forms.querySelectorAll('form')) {
      const title = form.querySelector('h2');
      if (!title) continue;
      const item = document.createElement('details');
      item.name = 'post-action';
      const summary = document.createElement('summary');
      summary.textContent = title.textContent;
      title.remove();
      form.replaceWith(item);
      item.append(summary, form);
    }
    menu.replaceChildren(forms);
    menu.onsubmit = submitAction;
  } else {
    const fallback = document.createElement('a');
    fallback.href = link.href;
    fallback.textContent = tr('Открыть действия на отдельной странице', 'Open actions on a separate page');
    menu.replaceChildren(fallback);
  }
  document.body.append(menu);
  const position = () => {
    const rect = link.getBoundingClientRect();
    if (!link.isConnected || rect.bottom < 0 || rect.top > innerHeight) {
      menu.hidePopover();
      return;
    }
    const x = Math.max(8, Math.min(rect.left, innerWidth - menu.offsetWidth - 8));
    const below = rect.bottom + 4;
    const y = below + menu.offsetHeight < innerHeight ? below : rect.top - menu.offsetHeight - 4;
    menu.style.left = x + 'px';
    menu.style.top = Math.max(8, y) + 'px';
  };
  const observer = new ResizeObserver(position);
  menu.ontoggle = () => {
    if (menu.matches(':popover-open')) return;
    const returnFocus = menu.contains(document.activeElement) || document.activeElement === document.body;
    observer.disconnect();
    removeEventListener('resize', position);
    removeEventListener('scroll', position, { passive: true });
    menu.remove();
    if (returnFocus && link.isConnected) link.focus({ preventScroll: true });
  };
  menu.showPopover();
  position();
  observer.observe(menu);
  addEventListener('resize', position);
  addEventListener('scroll', position, { passive: true });
  menu.querySelector('summary')?.focus({ preventScroll: true });
}

async function submitAction(event) {
  event.preventDefault();
  const menu = event.currentTarget;
  const form = event.target;
  const button = form.querySelector('button');
  if (button.disabled) return;
  button.disabled = true;
  const status = document.createElement('p');
  status.setAttribute('role', 'status');
  form.querySelector('[role=status]')?.remove();
  form.append(status);
  try {
    const response = await fetch(form.action, {
      method: 'POST', body: new URLSearchParams(new FormData(form)), headers: { Accept: 'application/json' },
    });
    const data = await response.json();
    if (data.error) {
      status.textContent = data.error;
    } else if (data.message) {
      status.textContent = data.message;
      menu.replaceChildren(status);
    } else if (data.deleted && thread && String(data.deleted) !== thread.dataset.thread) {
      if (document.getElementById('p' + data.deleted)) removePost(String(data.deleted));
      if (menu.matches(':popover-open')) menu.hidePopover();
    } else if (data.url && data.url.endsWith('/')) {
      location.assign(data.url);
    } else {
      location.reload();
    }
  } catch {
    status.textContent = tr('Не удалось получить ответ сервера.', 'No response from server.');
  } finally {
    button.disabled = false;
  }
}

function quote(id, anchor) {
  const text = document.querySelector('[data-form] textarea');
  if (!text) return false;
  const selected = getSelection().toString().trim();
  const quoted = selected ? selected.split('\n').map((line) => `>${line}\n`).join('') : '';
  const before = text.value && !text.value.endsWith('\n') ? '\n' : '';
  text.setRangeText(`${before}>>${id}\n${quoted}`, text.selectionStart, text.selectionEnd, 'end');
  compose(anchor);
  return true;
}

document.addEventListener('click', (event) => {
  if (event.button || event.ctrlKey || event.metaKey || event.shiftKey) return;
  const link = event.target.closest('a');
  if (!link) return;
  if (link.matches('.actions') && 'showPopover' in HTMLElement.prototype && !event.altKey) {
    event.preventDefault();
    postMenu(link);
  } else if (link.dataset.expand) {
    event.preventDefault();
    openViewer(link);
  } else if (link.dataset.quote && thread && quote(link.dataset.quote, link)) {
    event.preventDefault();
  } else if ('earlier' in link.dataset) {
    event.preventDefault();
    showEarlier(link);
  } else if (link.dataset.ref && thread?.querySelector(`#p${link.dataset.ref}`)) {
    event.preventDefault();
    location.hash = `p${link.dataset.ref}`;
  }
});

// Pages can overlap with what is already shown, so known posts are skipped.
async function showEarlier(link) {
  if (link.ariaBusy) return;
  link.ariaBusy = 'true';
  let page;
  try {
    const response = await fetch(link.href);
    if (!response.ok) throw new Error(response.statusText);
    page = fromServer(await response.text());
  } catch {
    location.href = link.href;
    return;
  }
  link.ariaBusy = null;
  const first = link.parentElement.nextElementSibling;
  const posts = [...page.querySelectorAll('[data-thread] .post')].filter((post) => !document.getElementById(post.id));
  const next = page.querySelector('[data-earlier]');
  const top = first.getBoundingClientRect().top;
  scroller.style.overflowAnchor = 'none';
  first.before(...posts);
  for (const post of posts) {
    enhancePost(post);
    // An estimated height would move the page when the real one replaces it.
    post.style.contentVisibility = 'visible';
  }
  if (next) {
    link.href = next.href;
    link.textContent = next.textContent;
  } else {
    link.parentElement.remove();
  }
  scroller.scrollBy({ top: first.getBoundingClientRect().top - top, behavior: 'instant' });
  requestAnimationFrame(() => {
    scroller.style.overflowAnchor = '';
  });
}

// Previews are extra: the link itself always works.
function enhancePost(el, { players = true } = {}) {
  markPersonal(el);
  localTimes(el);
  if (players) loadPlayers(el);
}

const fetched = new Map();

function postFor(id) {
  const local = document.getElementById(`p${id}`);
  if (local) return Promise.resolve(local);
  if (fetched.has(id)) return fetched.get(id);
  const request = fetch(`/posts/${id}/embed`)
    .then(async (r) => r.ok ? fromServer(await r.text()).firstElementChild : null)
    .catch(() => null)
    .then((post) => {
      if (!post && fetched.get(id) === request) fetched.delete(id);
      return post;
    });
  if (fetched.size >= 64) fetched.delete(fetched.keys().next().value);
  fetched.set(id, request);
  return request;
}

let previewsLoaded = false;
function bootPreviews(event) {
  if (previewsLoaded || event.pointerType === 'touch') return;
  if (!event.target.closest?.('a[data-ref]')) return;
  previewsLoaded = true;
  document.removeEventListener('pointerover', bootPreviews);
  document.removeEventListener('focusin', bootPreviews);
  import('./previews.js').then(({ setupPreviews }) => setupPreviews({ postFor, enhancePost }));
}
document.addEventListener('pointerover', bootPreviews);
document.addEventListener('focusin', bootPreviews);

function addReplyLinks(post, id) {
  for (const ref of new Set([...post.querySelectorAll('.body a[data-ref]')].map((a) => a.dataset.ref))) {
    const replies = document.querySelector(`#p${ref} .replies`);
    if (!replies || replies.querySelector(`[data-ref="${id}"]`)) continue;
    const link = document.createElement('a');
    link.className = 'ref';
    link.dataset.ref = id;
    link.href = `#p${id}`;
    link.textContent = `>>${id}`;
    replies.append(link);
  }
}

const plurals = new Intl.PluralRules(en ? 'en' : 'ru');
let replies = Number(thread?.dataset.replies);
function changeCount(by) {
  replies = Math.max(0, replies + by);
  const unit = en ? { one: 'reply', other: 'replies' } : { one: 'ответ', few: 'ответа', many: 'ответов' };
  const count = document.querySelector('.links .count');
  if (count) count.textContent = replies + ' ' + unit[plurals.select(replies)];
}

function insertPost(id, html) {
  if (document.getElementById(`p${id}`)) return;
  const follow = chatFeed && !document.hidden && atEnd();
  const post = fromServer(html).firstElementChild;
  enhancePost(post);
  // Live replies normally arrive in order. Only walk back for late events.
  let later = null;
  for (let el = thread.lastElementChild; el; el = el.previousElementSibling) {
    if (!el.matches('.post')) continue;
    if (Number(el.id.slice(1)) < Number(id)) break;
    later = el;
  }
  thread.insertBefore(post, later);
  addReplyLinks(post, id);
  changeCount(1);
  if (follow) latest();
  const edge = chatBox?.getBoundingClientRect().bottom ?? document.querySelector('.jump')?.getBoundingClientRect().top ?? innerHeight;
  if (document.hidden || post.getBoundingClientRect().bottom > edge + 1) {
    if (!unread) counter.href = '#p' + id;
    unread += 1;
    counter.dataset.count = '+' + unread;
    counter.hidden = false;
    counter.textContent = chatFeed ? '↓ ' + unread + (en ? ' new' : (plurals.select(unread) === 'one' ? ' новое' : ' новых')) : '+' + unread;
    counter.setAttribute('aria-label', tr('Новых постов: ', 'New posts: ') + unread);
    document.title = `(${unread}) ${title}`;
  }
}

let stopLive = () => {};

function removePost(id) {
  fetched.delete(String(id));
  const post = document.getElementById('p' + id);
  if (!post) return;
  post.remove();
  changeCount(-1);
  for (const link of document.querySelectorAll(`.replies [data-ref="${id}"]`)) link.remove();
  if (id === thread.dataset.thread) {
    stopLive();
    thread.classList.add('closed');
    document.querySelector('.respond')?.remove();
    document.querySelector('.composer')?.close();
    reply.hidden = false;
    document.getElementById('reply').textContent = tr('Тред удалён.', 'Thread deleted.');
  }
}

const counter = document.querySelector('.unread');
function markRead() {
  if (!unread || document.hidden) return;
  if (chatFeed ? !atEnd() : thread.getBoundingClientRect().bottom > innerHeight) return;
  unread = 0;
  counter.hidden = true;
  document.title = title;
}
document.addEventListener('visibilitychange', markRead);
document.addEventListener('scroll', markRead, { capture: true, passive: true });

function showCaptcha(form, id) {
  const box = form.querySelector('[data-captcha]');
  if (!box) return;
  box.hidden = box.disabled = !id;
  if (!id) return;
  box.querySelector('img').src = `/captcha/${id}.png`;
  box.querySelector('a').href = `/captcha/${id}.wav`;
  form.elements.captcha_id.value = id;
  form.elements.captcha.value = '';
}

// Keep name and icon across form.reset() and page reloads.
function rememberIdentity(form) {
  const input = form.elements.name;
  if (input instanceof HTMLInputElement) {
    writeStorage('name', input.value);
    input.defaultValue = input.value;
  }
  const icon = form.elements.icon;
  if (icon instanceof HTMLSelectElement) {
    writeStorage('icon', icon.value);
    for (const opt of icon.options) opt.defaultSelected = opt.value === icon.value;
  }
}

function recallIdentity(form) {
  const input = form.elements.name;
  if (input instanceof HTMLInputElement && !input.value) input.defaultValue = readStorage('name');
  const icon = form.elements.icon;
  if (icon instanceof HTMLSelectElement && !icon.value) {
    const saved = readStorage('icon');
    for (const opt of icon.options) opt.defaultSelected = opt.value === saved;
    icon.value = saved;
  }
}

async function send(form) {
  const response = await fetch(form.action, { method: 'POST', body: new FormData(form), headers: { Accept: 'application/json' } });
  return response.json();
}

for (const form of document.querySelectorAll('[data-form]')) {
  const button = form.querySelector(':scope > button');
  recallIdentity(form);
  const disclosure = form.closest('details.new-thread');
  if (disclosure) {
    if (disclosure.open) ensurePickers(form);
    else disclosure.addEventListener('toggle', () => { if (disclosure.open) ensurePickers(form); }, { once: true });
  } else if (chatBox || !form.closest('#reply')) {
    ensurePickers(form);
  }
  const error = form.querySelector('.error');
  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    const filesInput = form.elements.files;
    const maxFiles = Number(filesInput?.dataset.maxFiles) || 0;
    if (maxFiles && filesInput.files.length > maxFiles) {
      error.textContent = fileLimit(maxFiles);
      error.hidden = false;
      error.scrollIntoView({ block: 'nearest' });
      return;
    }
    if (form.elements.body?.value === '' && !filesInput?.files.length && !form.elements.sticker?.value) {
      error.textContent = tr('Напишите текст, выберите стикер или приложите файл.', 'Write a message, pick a sticker or attach a file.');
      error.hidden = false;
      form.elements.body.focus();
      error.scrollIntoView({ block: 'nearest' });
      return;
    }
    button.disabled = true;
    error.hidden = true;
    try {
      const answer = await send(form);
      if (answer.error) {
        error.textContent = answer.error;
        error.hidden = false;
        if (answer.captcha !== undefined) showCaptcha(form, answer.captcha);
        return;
      }
      rememberIdentity(form);
      if (!newest) {
        location.href = answer.url;
        return;
      }
      form.reset();
      form.closest('dialog')?.close();
      showCaptcha(form, null);
      if (!answer.id) return;
      ownPosts.add(String(answer.id));
      const post = await postFor(String(answer.id));
      if (post?.isConnected) markPersonal(post);
      if (post && !post.isConnected) insertPost(String(answer.id), post.outerHTML);
      if (chatFeed) latest();
      else document.getElementById(`p${answer.id}`)?.scrollIntoView({ block: 'nearest' });
    } catch {
      error.textContent = tr('Сервер не ответил. Проверьте, появился ли пост в треде.', 'No response. Check whether your post appeared in the thread.');
      error.hidden = false;
    } finally {
      button.disabled = false;
      if (!error.hidden) error.scrollIntoView({ block: 'nearest' });
    }
  });
  form.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) form.requestSubmit();
  });
}

loadPersonal();
localTimes(document);
loadPlayers(document);
if (reply?.querySelector('form') && !chatBox) reply.hidden = true;
if (chatFeed) setupFeed();
if (thread && new URLSearchParams(location.search).has('reply')) {
  // The fragment can move focus after the module runs.
  addEventListener('load', () => {
    const text = document.querySelector('[data-form] textarea');
    compose(document.querySelector('.respond'));
    text?.setSelectionRange(text.value.length, text.value.length);
  });
}
// Old links to a post lead to the newest replies, and the post may be on another page by now.
if (thread && !location.search && /^#p\d+$/.test(location.hash) && !document.getElementById(location.hash.slice(1))) {
  location.replace(`${location.pathname}?post=${location.hash.slice(2)}${location.hash}`);
}
if (document.querySelector('[data-yt-search]')) {
  import('./rooms.js').then(({ setupYouTubeSearch }) => setupYouTubeSearch());
}
if (thread && 'live' in thread.dataset) {
  const room = document.querySelector('[data-room]');
  Promise.all([import('./live.js'), room && import('./rooms.js')]).then(([{ setupLive }, rooms]) => {
    stopLive = setupLive(thread, {
      ...rooms?.setupRoom(room, fromServer),
      onPost: insertPost,
      onReactions: (id, counts) => showReactions(document.getElementById('p' + id), counts),
      onRemoved: removePost,
    });
  });
}
const catalogFilter = document.querySelector('[data-catalog-filter]');
if (catalogFilter) {
  catalogFilter.hidden = false;
  catalogFilter.addEventListener('input', () => {
    const q = catalogFilter.value.trim().toLowerCase();
    for (const card of document.querySelectorAll('.cards > li, .artists > li')) {
      card.hidden = Boolean(q) && !card.textContent.toLowerCase().includes(q);
    }
  });
}
for (const form of document.querySelectorAll('form[data-auto-submit]')) {
  for (const select of form.querySelectorAll('select')) {
    select.addEventListener('change', () => form.requestSubmit());
  }
}
