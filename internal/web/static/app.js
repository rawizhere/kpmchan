import { lang, tr, pad, fileLimit, fromServer, readStorage, writeStorage, openDialog } from './ui.js';
import { setupNavigation } from './navigation.js';
import { showPoll, showReactions } from './reactions.js';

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

if (matchMedia('(hover: hover) and (pointer: fine)').matches) {
  document.addEventListener('pointerover', (event) => {
    const target = event.target.closest('main a[data-expand], main [data-preview][aria-expanded="false"]');
    if (!target || target.contains(event.relatedTarget) || !target.querySelector('img')) return;
    const timer = setTimeout(() => {
      (viewerMod ||= import('./viewer.js')).then(({ preview }) => preview(target));
    }, 100);
    target.addEventListener('pointerleave', () => clearTimeout(timer), { once: true });
  });
}
document.addEventListener('loadedmetadata', (event) => {
  const media = event.target;
  if (media.matches?.('.files audio')) {
    (viewerMod ||= import('./viewer.js')).then(({ resume }) => resume(media));
  }
}, true);

let thread;
// Only the page with the newest replies takes new posts.
let newest = false;
let chatFeed = false;
let chatBox;
let scroller = document.documentElement;
let gallery;
let reply;
let counter;
let title = document.title;
let unread = 0;
let replies = 0;
let pageAbort;
let closePreviews;

const weekdays = lang === 'ru' ? ['Вс', 'Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб'] : lang === 'ko' ? ['일', '월', '화', '수', '목', '금', '토'] : ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
function localTimes(root) {
  for (const time of root.querySelectorAll('time[datetime]')) {
    const d = new Date(time.dateTime);
    const hour = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
    const { koreanDay } = time.dataset;
    if (koreanDay) {
      const day = `${pad(d.getDate())}/${pad(d.getMonth() + 1)}`;
      const sameDay = koreanDay.endsWith(`${pad(d.getMonth() + 1)}-${pad(d.getDate())}`);
      time.textContent = `· ${tr('у вас', 'your time', '내 시간')} ${sameDay ? '' : day + ' '}${hour}`;
      time.hidden = d.getTimezoneOffset() === -540;
      continue;
    }
    time.textContent = `${pad(d.getDate())}/${pad(d.getMonth() + 1)}/${pad(d.getFullYear() % 100)} ${weekdays[d.getDay()]} ${hour}`;
  }
}

const root = document.documentElement;
const work = document.querySelector('.work-mode');
function setWorkMode(on) {
  root.classList.toggle('work', on);
  work.ariaPressed = String(on);
  if (gallery) {
    gallery.hidden = on;
    if (on) {
      thread?.classList.remove('gallery');
      gallery.ariaPressed = 'false';
    }
  }
}
setWorkMode(readStorage('work') === '1');
work.hidden = false;
work.onclick = () => {
  const on = !root.classList.contains('work');
  setWorkMode(on);
  writeStorage('work', on ? '1' : '');
};

const topBar = document.querySelector('.top');
const narrow = matchMedia('(width < 46rem)');
let lastScroll = scrollY;
let scrollFrame = 0;
addEventListener('scroll', () => {
  if (!narrow.matches || scrollFrame) return;
  scrollFrame = requestAnimationFrame(() => {
    scrollFrame = 0;
    const y = scrollY;
    const end = atEnd();
    const barHeight = topBar.offsetHeight;
    root.classList.toggle('at-end', end);
    if (y > 0 && Math.abs(y - lastScroll) < 6) return;
    topBar.classList.toggle('away', y > barHeight && y > lastScroll);
    lastScroll = y;
  });
}, { passive: true });

const roomsLink = document.querySelector('.rooms-link');
function roomsMenu(event) {
  const hovering = event.type !== 'click';
  if (hovering === (event.pointerType === 'touch') || !('popover' in root)) return;
  if (!hovering) {
    if (!roomsLink.matches('.playing-now')) return;
    event.preventDefault();
  }
  import('./roomwindow.js').then(({ showRooms }) => showRooms(roomsLink, hovering));
}
roomsLink?.addEventListener('pointerenter', roomsMenu);
roomsLink?.addEventListener('click', roomsMenu);

const theme = document.querySelector('.theme input');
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

function atEnd() {
  return scroller.scrollHeight - scroller.scrollTop - (chatBox?.clientHeight ?? innerHeight) < 32;
}

function latest() {
  scroller.scrollTo({ top: scroller.scrollHeight, behavior: 'instant' });
}

function setupFeed(signal, isInitial, backForward) {
  const down = document.querySelector('.jump [href="#bottom"]');
  if (down) down.onclick = (event) => {
    event.preventDefault();
    latest();
  };

  let following = false;
  const feed = chatBox || document;
  feed.addEventListener('scroll', () => { following = atEnd(); }, { passive: true, signal });
  const observer = new ResizeObserver(() => {
    if (following && !document.hidden && !unread) latest();
  });
  observer.observe(thread);
  signal.addEventListener('abort', () => observer.disconnect(), { once: true });

  // Respect links to specific posts and the browser's back/forward scroll restoration.
  const restored = backForward || (isInitial && performance.getEntriesByType('navigation')[0]?.type === 'back_forward');
  if (newest && !location.hash && !location.search && !restored) {
    following = true;
    latest();
  }
}

let composerMod;
const loadComposer = () => composerMod ||= import('./composer.js');

function compose(anchor) {
  const form = reply?.querySelector('form');
  if (!form) {
    document.querySelector('.composer textarea')?.focus();
    return;
  }
  ensurePickers(form);
  if (reply.classList.contains('dock')) {
    form.elements.body.focus();
    return;
  }
  loadComposer().then(({ openComposer }) => openComposer(form, reply, anchor));
}

function placeReply(form, signal) {
  const dock = () => loadComposer().then(({ setupDock }) => {
    if (!signal.aborted) setupDock(form, reply, signal);
  });
  const place = () => {
    reply.classList.toggle('dock', narrow.matches);
    reply.hidden = !narrow.matches;
    if (!narrow.matches) return;
    ensurePickers(form);
    dock();
  };
  if (chatBox) {
    dock();
    return;
  }
  place();
  narrow.addEventListener('change', place, { signal });
}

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

async function loadPersonal(signal) {
  if (!document.querySelector('.post')) return;
  try {
    const response = await fetch('/posts/mine', { signal });
    if (!response.ok || signal.aborted) return;
    const ids = await response.json();
    if (signal.aborted) return;
    for (const id of ids) ownPosts.add(id);
    document.querySelectorAll('.post[id]').forEach(markPersonal);
  } catch {
    // The thread remains usable if personal markers are unavailable.
  }
}

function hidePost(post) {
  writeStorage('hidden:' + post.id, '1');
  return collapsePost(post);
}

function collapsePost(post) {
  const show = document.createElement('button');
  show.className = 'link show-post';
  show.textContent = tr('Показать пост №', 'Show post #', '글 보기 #') + post.id.slice(1);
  post.querySelector('.post-content').hidden = true;
  post.querySelectorAll('audio, video').forEach(media => media.pause());
  post.prepend(show);
  show.onclick = () => {
    writeStorage('hidden:' + post.id, '');
    post.querySelector('.post-content').hidden = false;
    show.remove();
    post.querySelector('.actions')?.focus({ preventScroll: true });
  };
  return show;
}

function restorePost(post) {
  const cloned = post.querySelector('.show-post');
  if (cloned) {
    cloned.remove();
    post.querySelector('.post-content').hidden = false;
  }
  if (readStorage('hidden:' + post.id)) collapsePost(post);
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

const { navigate, canSoftNavigate, roomWindowOpen } = setupNavigation(mountPage, unmountPage);

document.addEventListener('click', (event) => {
  if (event.button || event.ctrlKey || event.metaKey || event.shiftKey || event.defaultPrevented) return;
  const link = event.target.closest('a');
  if (!link) return;
  if (link.matches('.react') && 'showPopover' in HTMLElement.prototype) {
    event.preventDefault();
    import('./menu.js').then(({ pickReaction }) => pickReaction(link), () => location.assign(link.href));
  } else if (link.matches('.actions') && 'showPopover' in HTMLElement.prototype && !event.altKey) {
    event.preventDefault();
    import('./menu.js').then(({ postMenu }) => postMenu(link, { thread, removePost, hidePost }),
      () => location.assign(link.href));
  } else if (link.dataset.expand) {
    event.preventDefault();
    openViewer(link);
  } else if (link.matches('.image-search a[href^="https://lens.google.com/"]')) {
    const tab = open('', `lens-${Date.now()}`);
    if (!tab) return;
    event.preventDefault();
    import('./lens.js').then(({ upload }) => upload(link, tab)).catch(() => { tab.location = link.href; });
  } else if (link.dataset.quote && thread && quote(link.dataset.quote, link)) {
    event.preventDefault();
  } else if ('earlier' in link.dataset) {
    event.preventDefault();
    showEarlier(link);
  } else if (link.dataset.ref && thread?.querySelector(`#p${link.dataset.ref}`)) {
    event.preventDefault();
    location.hash = `p${link.dataset.ref}`;
  } else if (!event.altKey && roomWindowOpen() && canSoftNavigate(link.href, link)) {
    event.preventDefault();
    navigate(link.href);
  }
});

// Pages can overlap with what is already shown, so known posts are skipped.
async function showEarlier(link) {
  if (link.ariaBusy) return;
  link.ariaBusy = 'true';
  const signal = pageAbort?.signal;
  let page;
  try {
    const response = await fetch(link.href, { signal });
    if (!response.ok) throw new Error(response.statusText);
    page = fromServer(await response.text());
    if (signal?.aborted) return;
  } catch {
    if (signal?.aborted) return;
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
  restorePost(el);
  markPersonal(el);
  localTimes(el);
  if (players) loadPlayers(el);
}

const fetched = new Map();

function postFor(id) {
  const local = document.getElementById(`p${id}`);
  if (local) return Promise.resolve(local);
  if (fetched.has(id)) return fetched.get(id);
  const request = fetch(`/posts/${id}/embed`, { signal: pageAbort?.signal })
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
  import('./previews.js').then(({ setupPreviews }) => {
    closePreviews = setupPreviews({ postFor, enhancePost });
  });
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

const plurals = new Intl.PluralRules(lang);
function changeCount(by) {
  replies = Math.max(0, replies + by);
  const count = document.querySelector('.links .count');
  if (!count) return;
  if (lang === 'ko') {
    count.textContent = `답글 ${replies}개`;
    return;
  }
  const unit = lang === 'ru' ? { one: 'ответ', few: 'ответа', many: 'ответов' } : { one: 'reply', other: 'replies' };
  count.textContent = replies + ' ' + unit[plurals.select(replies)];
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
  const edge = chatBox?.getBoundingClientRect().bottom ?? document.querySelector('.dock, .jump')?.getBoundingClientRect().top ?? innerHeight;
  if (document.hidden || post.getBoundingClientRect().bottom > edge + 1) {
    if (!unread) counter.href = '#p' + id;
    unread += 1;
    counter.dataset.count = '+' + unread;
    counter.hidden = false;
    const newLabel = lang === 'ru' ? `↓ ${unread}${plurals.select(unread) === 'one' ? ' новое' : ' новых'}` : lang === 'ko' ? `↓ 새 글 ${unread}개` : `↓ ${unread} new`;
    counter.textContent = chatFeed ? newLabel : '+' + unread;
    counter.setAttribute('aria-label', tr('Новых постов: ', 'New posts: ', '새 글: ') + unread);
    document.title = `(${unread}) ${title}`;
  }
}

function removePost(id) {
  fetched.delete(String(id));
  const post = document.getElementById('p' + id);
  if (!post) return;
  playersMod?.then(({ removePlayers }) => removePlayers(post));
  post.remove();
  changeCount(-1);
  for (const link of document.querySelectorAll(`.replies [data-ref="${id}"]`)) link.remove();
  if (id === thread.dataset.thread) {
    thread.classList.add('closed');
    document.querySelector('.respond')?.remove();
    document.querySelector('.composer')?.close();
    reply.hidden = false;
    document.getElementById('reply').textContent = tr('Тред удалён.', 'Thread deleted.', '스레드가 삭제되었습니다.');
  }
}

function markRead() {
  if (!unread || document.hidden || !counter) return;
  if (chatFeed ? !atEnd() : thread.getBoundingClientRect().bottom > innerHeight) return;
  unread = 0;
  counter.hidden = true;
  document.title = title;
}

let captchaMod;
function loadCaptcha() {
  return captchaMod ||= import('./captcha.js').then((captcha) => {
    captcha.setupCaptcha();
    return captcha;
  });
}

function setCaptcha(form, id) {
  const box = form.querySelector('[data-captcha]');
  if (!box) return;
  if (!id) box.hidden = box.disabled = true;
  if (id || captchaMod) loadCaptcha().then((captcha) => captcha.setCaptcha(form, id));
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

// A saved name must stay visible while its field is folded.
function showIdentity(form) {
  const label = form.querySelector('[data-identity]');
  if (label) label.textContent = form.elements.name?.value.split('#')[0].trim() || '';
}

async function send(form) {
  const response = await fetch(form.action, { method: 'POST', body: new FormData(form), headers: { Accept: 'application/json' } });
  return response.json();
}

function unmountPage() {
  pageAbort?.abort();
  pageAbort = null;
  fetched.clear();
  const main = document.querySelector('main');
  if (main) playersMod?.then(({ removePlayers }) => removePlayers(main));
  closePreviews?.();
  for (const dialog of document.querySelectorAll('dialog.composer, dialog.viewer')) {
    if (dialog.open) dialog.close();
  }
  for (const menu of document.querySelectorAll('.post-menu')) {
    if (menu.matches(':popover-open')) menu.hidePopover();
  }
  topBar?.classList.remove('away');
  lastScroll = scrollY;
}

function bindForm(form, signal) {
  const button = form.querySelector(':scope > button');
  recallIdentity(form);
  showIdentity(form);
  form.addEventListener('input', () => showIdentity(form), { signal });
  const disclosure = form.closest('details.new-thread');
  if (disclosure) {
    if (disclosure.open) ensurePickers(form);
    else disclosure.addEventListener('toggle', () => { if (disclosure.open) ensurePickers(form); }, { once: true, signal });
  } else if (chatBox || !form.closest('#reply')) {
    ensurePickers(form);
  }
  const error = form.querySelector('.error');
  const notice = form.querySelector('[data-form-notice]');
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
    if (form.elements.body?.value === '' && !filesInput?.files.length && !form.elements.sticker?.value && !form.elements.video_url?.value.trim()) {
      error.textContent = tr('Напишите текст, выберите стикер или приложите файл.', 'Write a message, pick a sticker or attach a file.', '내용을 입력하거나 스티커 또는 파일을 첨부하세요.');
      error.hidden = false;
      form.elements.body.focus();
      error.scrollIntoView({ block: 'nearest' });
      return;
    }
    button.disabled = true;
    error.hidden = true;
    if (notice) notice.hidden = true;
    try {
      const answer = await send(form);
      if (signal.aborted) return;
      if (answer.error) {
        error.textContent = answer.error;
        error.hidden = false;
        if (answer.captcha !== undefined) setCaptcha(form, answer.captcha);
        if (answer.form_ts && form.elements.form_ts) {
          form.elements.form_ts.value = answer.form_ts;
          form.elements.form_ts.defaultValue = answer.form_ts;
        }
        return;
      }
      rememberIdentity(form);
      if (!newest) {
        if (roomWindowOpen() && canSoftNavigate(answer.url)) {
          await navigate(answer.url);
          return;
        }
        location.href = answer.url;
        return;
      }
      form.reset();
      for (const other of document.querySelectorAll('[data-form]')) setCaptcha(other, null);
      if (notice && answer.notice) { notice.textContent = answer.notice; notice.hidden = false; }
      if (!answer.id) return;
      form.closest('dialog')?.close();
      ownPosts.add(String(answer.id));
      const post = await postFor(String(answer.id));
      if (signal.aborted) return;
      if (post?.isConnected) markPersonal(post);
      if (post && !post.isConnected) insertPost(String(answer.id), post.outerHTML);
      if (chatFeed) latest();
      else document.getElementById(`p${answer.id}`)?.scrollIntoView({ block: 'nearest' });
    } catch {
      if (signal.aborted) return;
      error.textContent = tr('Сервер не ответил. Проверьте, появился ли пост в треде.', 'The server did not respond. Check whether your post appeared in the thread.', '서버 응답이 없습니다. 스레드에 글이 올라왔는지 확인하세요.');
      error.hidden = false;
    } finally {
      button.disabled = false;
      if (!signal.aborted && !error.hidden) error.scrollIntoView({ block: 'nearest' });
    }
  }, { signal });
  form.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) form.requestSubmit();
  }, { signal });
}

function mountPage({ isInitial = false, backForward = false } = {}) {
  pageAbort = new AbortController();
  const { signal } = pageAbort;
  thread = document.querySelector('[data-thread]');
  newest = !!thread && 'newest' in thread.dataset;
  chatFeed = !!thread && 'chatFeed' in thread.dataset;
  chatBox = document.querySelector('.in-room .feed');
  scroller = chatBox || document.documentElement;
  gallery = document.querySelector('.gallery-toggle');
  reply = document.querySelector('#reply');
  counter = document.querySelector('.unread');
  title = document.title;
  unread = 0;
  replies = Number(thread?.dataset.replies);

  setWorkMode(root.classList.contains('work'));
  if (gallery) {
    gallery.onclick = () => {
      gallery.ariaPressed = String(thread.classList.toggle('gallery'));
    };
  }
  document.querySelector('.respond')?.addEventListener('click', (event) => {
    event.preventDefault();
    compose(event.currentTarget);
  });
  document.addEventListener('visibilitychange', markRead, { signal });
  document.addEventListener('scroll', markRead, { passive: true, signal });
  chatBox?.addEventListener('scroll', markRead, { passive: true, signal });
  if (document.querySelector('[data-captcha]:enabled')) {
    loadCaptcha().then((captcha) => { if (!signal.aborted) captcha.initCaptchas(); });
  }
  for (const form of document.querySelectorAll('[data-form]')) bindForm(form, signal);

  document.querySelectorAll('.post[id]').forEach(restorePost);
  loadPersonal(signal);
  localTimes(document);
  loadPlayers(document);
  const replyForm = reply?.querySelector('form');
  if (replyForm) placeReply(replyForm, signal);
  if (chatFeed) setupFeed(signal, isInitial, backForward);
  if (thread && new URLSearchParams(location.search).has('reply')) {
    const focusReply = () => {
      const text = document.querySelector('[data-form] textarea');
      compose(document.querySelector('.respond'));
      text?.setSelectionRange(text.value.length, text.value.length);
    };
    // The fragment can move focus after the module runs.
    if (isInitial) addEventListener('load', focusReply, { once: true, signal });
    else focusReply();
  }
  // Old links to a post lead to the newest replies, and the post may be on another page by now.
  if (thread && !location.search && /^#p\d+$/.test(location.hash) && !document.getElementById(location.hash.slice(1))) {
    const next = `${location.pathname}?post=${location.hash.slice(2)}${location.hash}`;
    if (roomWindowOpen()) navigate(next, { mode: 'replace' });
    else location.replace(next);
    return;
  }
  if (document.querySelector('[data-yt-search]')) {
    import('./rooms.js').then(({ setupYouTubeSearch }) => {
      if (!signal.aborted) setupYouTubeSearch();
    });
  }
  if (thread && 'live' in thread.dataset) {
    const room = document.querySelector('[data-room]');
    Promise.all([import('./live.js'), room && import('./rooms.js')]).then(([{ setupLive }, rooms]) => {
      if (signal.aborted) return;
      setupLive(thread, {
        ...rooms?.setupRoom(room),
        onPost: insertPost,
        onReactions: (id, counts) => showReactions(document.getElementById('p' + id), counts),
        onPoll: (id, poll) => showPoll(document.getElementById('p' + id), poll),
        onRemoved: removePost,
        signal,
      });
    });
  }
  const catalogFilter = document.querySelector('[data-catalog-filter]');
  if (catalogFilter) {
    catalogFilter.hidden = false;
    const items = [...document.querySelectorAll('.cards > li, .artists > li')].map((card) => [card, card.textContent.toLowerCase()]);
    catalogFilter.addEventListener('input', () => {
      const q = catalogFilter.value.trim().toLowerCase();
      for (const [card, text] of items) {
        card.hidden = Boolean(q) && !text.includes(q);
      }
    }, { signal });
  }
  for (const form of document.querySelectorAll('form[data-auto-submit]')) {
    for (const select of form.querySelectorAll('select')) {
      select.addEventListener('change', () => form.requestSubmit(), { signal });
    }
  }
}

mountPage({ isInitial: true });
