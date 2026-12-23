import { en, tr, pad, readStorage, writeStorage } from './ui.js';
import { addPlayers } from './players.js';
import { setupPickers, fileLimit } from './pickers.js';
import { showReactions } from './reactions.js';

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
const title = document.title;
let unread = 0;

const weekdays = en ? ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'] : ['Вс', 'Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб'];
function localTimes(root) {
  for (const time of root.querySelectorAll('time[datetime]')) {
    const d = new Date(time.dateTime);
    time.textContent = `${pad(d.getDate())}/${pad(d.getMonth() + 1)}/${pad(d.getFullYear() % 100)} ${weekdays[d.getDay()]} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }
}

const theme = document.querySelector('.theme input');
const root = document.documentElement;
root.dataset.theme = readStorage('theme');
theme.checked = root.dataset.theme === 'light';
theme.onchange = () => {
  root.dataset.theme = theme.checked ? 'light' : 'dark';
  writeStorage('theme', root.dataset.theme);
};

function openDialog(label, heading, modal = true) {
  const dialog = document.createElement('dialog');
  dialog.setAttribute('aria-label', label);
  const header = document.createElement('header');
  const close = document.createElement('button');
  close.className = 'dismiss';
  close.textContent = tr('Закрыть', 'Close');
  close.onclick = () => dialog.close();
  header.append(heading, close);
  dialog.append(header);
  document.body.append(dialog);
  dialog.addEventListener('close', () => dialog.remove());
  if (modal) dialog.showModal();
  else dialog.show();
  return dialog;
}

function mediaFor(link) {
  const video = link.dataset.expand === 'video';
  const media = document.createElement(video ? 'video' : 'img');
  if (video) Object.assign(media, { controls: true, autoplay: true, loop: true, playsInline: true });
  else media.alt = link.closest('figure').querySelector('figcaption a').textContent;
  media.src = link.href;
  return media;
}

function expand(link) {
  const links = [...document.querySelectorAll('main a[data-expand]')];
  let index = links.indexOf(link);
  let media;
  const source = document.createElement('a');
  source.target = '_blank';
  source.textContent = tr('Оригинал ↗', 'Original ↗');
  const viewer = openDialog(tr('Просмотр файла', 'File viewer'), source);
  viewer.className = 'viewer';
  viewer.tabIndex = -1;
  const closeBtn = viewer.querySelector('.dismiss');
  closeBtn.textContent = '×';
  closeBtn.title = tr('Закрыть', 'Close');
  closeBtn.setAttribute('aria-label', tr('Закрыть', 'Close'));
  const pos = document.createElement('span');
  pos.className = 'viewer-count';
  pos.hidden = links.length < 2;
  source.after(pos);
  function show(next) {
    if (!links[next]) return;
    index = next;
    media?.pause?.();
    media?.remove();
    media = mediaFor(links[index]);
    source.href = links[index].href;
    pos.textContent = `${index + 1} / ${links.length}`;
    viewer.append(media);
    back.disabled = !index;
    forward.disabled = index === links.length - 1;
    // A disabled button keeps the focus and swallows the arrow keys.
    if (document.activeElement?.disabled) viewer.focus();
  }
  function step(glyph, label, by) {
    const button = document.createElement('button');
    button.textContent = glyph;
    button.title = label;
    button.setAttribute('aria-label', label);
    button.onclick = () => show(index + by);
    closeBtn.before(button);
    return button;
  }
  const back = step('‹', tr('Назад', 'Previous'), -1);
  const forward = step('›', tr('Дальше', 'Next'), 1);
  back.hidden = forward.hidden = links.length < 2;
  viewer.addEventListener('click', (event) => {
    if (!event.target.closest('button, a, video, audio')) viewer.close();
  });
  viewer.addEventListener('close', () => media.pause?.());
  let touchX = 0;
  viewer.addEventListener('touchstart', (e) => { touchX = e.touches[0]?.clientX ?? 0; }, { passive: true });
  viewer.addEventListener('touchend', (e) => {
    const dx = (e.changedTouches[0]?.clientX ?? 0) - touchX;
    if (Math.abs(dx) > 50) show(index + (dx < 0 ? 1 : -1));
  }, { passive: true });
  viewer.addEventListener('keydown', (event) => {
    // Arrows on a focused video seek.
    if (event.target.matches('video')) return;
    if (event.key === 'ArrowLeft') show(index - 1);
    if (event.key === 'ArrowRight') show(index + 1);
  });
  show(index);
}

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
  return document.documentElement.scrollHeight - scrollY - innerHeight < 32;
}

function latest() {
  scrollTo({ top: document.documentElement.scrollHeight, behavior: 'instant' });
}

function setupFeed() {
  const down = document.querySelector('.jump [href="#bottom"]');
  if (down) down.onclick = (event) => {
    event.preventDefault();
    latest();
  };

  // Lazy thumbnails can grow after the initial scroll or a live update.
  let following = false;
  document.addEventListener('scroll', () => { following = atEnd(); }, { passive: true });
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
  const compact = matchMedia('(width < 46rem)').matches;
  const heading = tr('Ответ в тред', 'Reply to thread');
  const dialog = openDialog(heading, heading, compact);
  dialog.className = 'composer';
  dialog.append(form);
  if (!compact) {
    movable(dialog);
    placeNear(dialog, anchor);
  }
  dialog.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') dialog.close();
  });
  dialog.onclose = () => {
    if (reply.isConnected && !reply.textContent.trim()) reply.append(form);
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
  let forms;
  try {
    const res = await fetch(link.href + '?menu', { redirect: 'error' });
    if (!res.ok) throw new Error();
    forms = fromServer(await res.text());
  } catch {
    forms = null;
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
    observer.disconnect();
    removeEventListener('resize', position);
    removeEventListener('scroll', position);
    menu.remove();
  };
  menu.showPopover();
  position();
  observer.observe(menu);
  addEventListener('resize', position);
  addEventListener('scroll', position);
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
    expand(link);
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
  root.style.overflowAnchor = 'none';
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
  scrollBy({ top: first.getBoundingClientRect().top - top, behavior: 'instant' });
  requestAnimationFrame(() => {
    root.style.overflowAnchor = '';
  });
}

// Previews are extra: the link itself always works.
function enhancePost(el, { players = true } = {}) {
  markPersonal(el);
  localTimes(el);
  if (players) addPlayers(el);
}

const previews = [];
const fetched = new Map();
let wanted;
let highlighted;

function clearHighlight() {
  highlighted?.classList.remove('hl');
  highlighted = null;
}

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

function previewIndex(target) {
  return previews.findIndex((item) => item.el.contains(target));
}

function cancelClose(upTo) {
  for (let i = 0; i <= upTo && i < previews.length; i++) {
    clearTimeout(previews[i].timer);
    previews[i].timer = null;
  }
}

function closeFrom(index) {
  if (index <= 0) {
    wanted = null;
    clearHighlight();
  }
  for (const item of previews.splice(index)) {
    clearTimeout(item.timer);
    if (item.el.hidePopover && item.el.matches(':popover-open')) item.el.hidePopover();
    item.el.remove();
  }
}

function scheduleClose(index) {
  const item = previews[index];
  if (!item || item.timer) return;
  item.timer = setTimeout(() => closeFrom(index), 180);
}

async function showPreview(link) {
  const parent = previewIndex(link);
  cancelClose(parent);
  if (previews[parent + 1]?.link === link) return;
  if (parent === -1) clearHighlight();
  closeFrom(parent + 1);
  wanted = link;
  const local = document.getElementById(`p${link.dataset.ref}`);
  if (parent === -1 && local) {
    local.classList.add('hl');
    highlighted = local;
    const rect = local.getBoundingClientRect();
    if (rect.top >= 0 && rect.bottom <= innerHeight) return;
  }
  const el = document.createElement('div');
  if (!el.showPopover) return;
  const post = local || await postFor(link.dataset.ref);
  if (wanted !== link || !post) return;
  el.className = 'preview';
  el.setAttribute('aria-hidden', 'true');
  el.popover = 'manual';
  const copy = post.cloneNode(true);
  enhancePost(copy, { players: false });
  copy.removeAttribute('id');
  copy.classList.remove('hl');
  for (const frame of copy.querySelectorAll('iframe, .player video')) frame.remove();
  el.replaceChildren(copy);
  document.body.append(el);
  el.showPopover();
  const at = link.getBoundingClientRect();
  const box = el.getBoundingClientRect();
  const below = at.bottom + box.height + 8 < innerHeight;
  el.style.left = `${Math.max(4, Math.min(at.left, innerWidth - box.width - 4))}px`;
  el.style.top = `${below ? at.bottom + 4 : Math.max(4, at.top - box.height - 4)}px`;
  previews.push({ el, link, timer: null });
}

for (const [on, off] of [['pointerover', 'pointerout'], ['focusin', 'focusout']]) {
  document.addEventListener(on, (event) => {
    if (event.pointerType === 'touch') return;
    const link = event.target.closest?.('a[data-ref]');
    if (link) {
      showPreview(link);
      return;
    }
    const idx = previewIndex(event.target);
    if (idx >= 0) cancelClose(idx);
  });
  document.addEventListener(off, (event) => {
    if (event.pointerType === 'touch') return;
    const link = event.target.closest?.('a[data-ref]');
    if (link) {
      const idx = previews.findIndex((item) => item.link === link);
      if (idx >= 0) scheduleClose(idx);
      else if (!link.contains(event.relatedTarget) && wanted === link) {
        wanted = null;
        clearHighlight();
      }
      return;
    }
    const idx = previewIndex(event.target);
    if (idx >= 0 && !previews[idx].el.contains(event.relatedTarget)) scheduleClose(idx);
  });
}
document.addEventListener('scroll', (event) => {
  if (event.target === document) closeFrom(0);
}, { passive: true });
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && previews.length) closeFrom(previews.length - 1);
});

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
  document.querySelector('.links .count').textContent = replies + ' ' + unit[plurals.select(replies)];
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
  const edge = document.querySelector('.jump')?.getBoundingClientRect().top ?? innerHeight;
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

function removePost(id) {
  fetched.delete(String(id));
  const post = document.getElementById('p' + id);
  if (!post) return;
  post.remove();
  changeCount(-1);
  for (const link of document.querySelectorAll(`.replies [data-ref="${id}"]`)) link.remove();
  if (id === thread.dataset.thread) {
    stream.close();
    thread.classList.add('closed');
    document.querySelector('.respond')?.remove();
    document.querySelector('.composer')?.close();
    reply.hidden = false;
    document.getElementById('reply').textContent = tr('Тред удалён.', 'Thread deleted.');
  }
}

let stream;
let liveWanted = false;
let liveTimer;
let liveCountdown = 10;

function listen() {
  if (!liveWanted || stream) return;
  const last = thread.querySelector('.post:last-of-type')?.id.slice(1) ?? '0';
  stream = new EventSource(`/events/${thread.dataset.thread}?after=${last}`);
  stream.addEventListener('post', (event) => insertPost(event.lastEventId, JSON.parse(event.data)));
  stream.addEventListener('reactions', (event) => {
    const { id, counts } = JSON.parse(event.data);
    showReactions(document.getElementById('p' + id), counts);
  });
  stream.addEventListener('removed', (event) => removePost(event.data));
  stream.onerror = () => {
    if (stream?.readyState === EventSource.CLOSED) {
      stream = null;
      if (liveWanted) setTimeout(listen, 10_000 + Math.random() * 10_000);
    }
  };
}

function stopLive() {
  liveWanted = false;
  clearInterval(liveTimer);
  liveTimer = null;
  stream?.close();
  stream = null;
}

function setupLive() {
  const jump = document.querySelector('.jump');
  const saved = readStorage('live');
  liveWanted = saved === '1';
  let timerEl;
  const startTimer = () => {
    clearInterval(liveTimer);
    liveCountdown = 10;
    if (timerEl) timerEl.textContent = String(liveCountdown);
    liveTimer = setInterval(() => {
      if (!liveWanted) return;
      liveCountdown -= 1;
      if (liveCountdown <= 0) {
        liveCountdown = 10;
        if (!stream) listen();
      }
      if (timerEl) timerEl.textContent = String(liveCountdown);
    }, 1000);
  };
  if (jump) {
    const update = document.createElement('a');
    update.href = '#';
    update.className = 'live-update';
    update.textContent = tr('Обновить', 'Update');
    update.setAttribute('aria-label', update.textContent);
    update.onclick = (event) => {
      event.preventDefault();
      if (!stream) {
        const wasWanted = liveWanted;
        liveWanted = true;
        listen();
        if (!wasWanted) setTimeout(() => { if (!box.checked) stopLive(); }, 3000);
      }
      if (liveWanted) startTimer();
    };

    const label = document.createElement('label');
    label.className = 'check live-toggle';
    const box = document.createElement('input');
    box.type = 'checkbox';
    box.checked = liveWanted;
    const text = document.createElement('span');
    text.textContent = tr('Авто', 'Auto');
    timerEl = document.createElement('span');
    timerEl.className = 'live-timer';
    timerEl.hidden = !liveWanted;
    box.onchange = () => {
      writeStorage('live', box.checked ? '1' : '0');
      timerEl.hidden = !box.checked;
      if (box.checked) {
        liveWanted = true;
        listen();
        startTimer();
      } else {
        stopLive();
      }
    };
    label.append(box, text, timerEl);
    const anchor = jump.querySelector('.respond');
    if (anchor) anchor.before(update, label);
    else jump.append(update, label);
  }
  if (liveWanted) {
    listen();
    startTimer();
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
document.addEventListener('scroll', markRead, { passive: true });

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
  setupPickers(form);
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
    if (!form.elements.body.value && !filesInput?.files.length && !form.elements.sticker?.value) {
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
        showCaptcha(form, answer.captcha);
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
addPlayers(document);
if (reply?.querySelector('form')) reply.hidden = true;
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
if (thread && 'live' in thread.dataset) setupLive();
const catalogFilter = document.querySelector('[data-catalog-filter]');
if (catalogFilter) {
  catalogFilter.hidden = false;
  catalogFilter.addEventListener('input', () => {
    const q = catalogFilter.value.trim().toLowerCase();
    for (const card of document.querySelectorAll('.cards > li')) {
      card.hidden = Boolean(q) && !card.textContent.toLowerCase().includes(q);
    }
  });
}
