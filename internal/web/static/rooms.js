import { roomPlayer } from './roomplayer.js';
import { formatDuration, fromServer, readStorage, tr, writeStorage } from './ui.js';

const refreshSpread = 400;

export function setupYouTubeSearch() {
  const looksLikeLink = (text) => /^(?:https?:\/\/|www\.|youtube(?:-nocookie)?\.com\/|youtu\.be\/)/i.test(text);
  for (const form of document.querySelectorAll('form[data-yt-search]')) {
    const mode = form.dataset.ytSearch;
    const input = form.elements.link;
    const searchBtn = form.querySelector('[data-yt-search-btn]');
    const list = form.querySelector('[data-yt-results]');
    const err = form.querySelector('.error');
    if (!input || !searchBtn || (mode !== 'quick' && !list)) continue;
    const label = tr('Ссылка или поиск на YouTube', 'YouTube link or search', 'YouTube 링크 또는 검색');
    input.placeholder = matchMedia('(width < 36rem)').matches ? tr('Ссылка / поиск', 'Link / search', '링크 / 검색') : label;
    if (input.hasAttribute('aria-label')) input.setAttribute('aria-label', label);
    input.removeAttribute('inputmode');
    searchBtn.hidden = false;

    const showError = (text) => {
      if (!err) return;
      err.textContent = text;
      err.hidden = !text;
    };
    const clear = () => {
      if (!list) return;
      list.replaceChildren();
      list.hidden = true;
    };
    async function runSearch() {
      const text = input.value.trim();
      if (!text) return;
      if (mode === 'quick') {
        const room = form.closest('.room');
        const dialog = room?.querySelector('dialog.queue-dialog');
        const target = room?.querySelector('.queue-panel form[data-yt-search="add"]');
        if (dialog && target) {
          if (!dialog.open) dialog.showModal();
          target.elements.link.value = text;
          input.value = '';
          showError('');
          target.querySelector('[data-yt-search-btn]')?.click();
          target.elements.link.focus({ preventScroll: true });
        }
        return;
      }
      showError('');
      clear();
      searchBtn.disabled = true;
      try {
        const res = await fetch(`/rooms/search?q=${encodeURIComponent(text)}`, { headers: { Accept: 'application/json' } });
        const data = await res.json();
        if (!res.ok || data.error) {
          showError(data.error || tr('Не удалось выполнить поиск.', 'Search failed.', '검색에 실패했습니다.'));
          return;
        }
        if (!data.items?.length) {
          showError(tr('Ничего не найдено.', 'Nothing found.', '검색 결과가 없습니다.'));
          return;
        }
        for (const item of data.items) {
          const li = document.createElement('li');
          const choice = document.createElement('button');
          choice.type = 'button';
          const img = document.createElement('img');
          img.src = item.cover;
          img.alt = '';
          img.width = 120;
          img.height = 68;
          img.loading = 'lazy';
          const meta = document.createElement('span');
          meta.className = 'yt-meta';
          const title = document.createElement('b');
          title.textContent = item.title;
          meta.append(title);
          const parts = [formatDuration(item.seconds), item.channel].filter(Boolean);
          if (parts.length) {
            const sub = document.createElement('small');
            sub.textContent = parts.join(' · ');
            meta.append(sub);
          }
          choice.append(img, meta);
          if (mode === 'add') {
            const plus = document.createElement('span');
            plus.className = 'yt-add';
            plus.textContent = '+';
            plus.setAttribute('aria-hidden', 'true');
            choice.append(plus);
          }
          choice.addEventListener('click', () => {
            input.value = `https://www.youtube.com/watch?v=${item.id}`;
            clear();
            showError('');
            if (mode === 'add') form.requestSubmit();
          });
          li.append(choice);
          list.append(li);
        }
        list.hidden = false;
      } catch {
        showError(tr('Сервер не ответил.', 'The server did not respond.', '서버 응답이 없습니다.'));
      } finally {
        searchBtn.disabled = false;
      }
    }

    input.addEventListener('input', () => {
      if (!input.value.trim()) clear();
    });
    // Search on button click or Enter for plain text so required captcha/title fields do not block lookup.
    searchBtn.addEventListener('click', runSearch);
    input.addEventListener('keydown', (event) => {
      if (event.key !== 'Enter') return;
      const text = input.value.trim();
      if (!text || looksLikeLink(text)) return;
      event.preventDefault();
      runSearch();
    });
    form.addEventListener('submit', (event) => {
      const text = input.value.trim();
      if (!text || looksLikeLink(text)) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      runSearch();
    }, true);
  }
}

function setupSplitter(layout) {
  const handle = layout.querySelector('.room-splitter');
  const chat = layout.querySelector('.feed');
  const key = 'room-chat-width';
  const saved = Number(readStorage(key));
  const resize = (width) => layout.style.setProperty('--chat-width', `${width}px`);
  const save = () => writeStorage(key, String(chat.offsetWidth));
  function reset() {
    layout.style.removeProperty('--chat-width');
    writeStorage(key, '');
  }
  if (Number.isFinite(saved) && saved > 0) resize(saved);
  handle.hidden = false;
  new ResizeObserver(() => {
    if (!handle.offsetWidth) return;
    handle.setAttribute('aria-valuenow', Math.round(100 * chat.offsetWidth / layout.clientWidth));
  }).observe(chat, { box: 'border-box' });

  let start;
  handle.onpointerdown = (event) => {
    if (!event.isPrimary || event.button !== 0) return;
    handle.setPointerCapture(event.pointerId);
    start = chat.offsetWidth + event.clientX;
  };
  handle.onpointermove = (event) => {
    if (handle.hasPointerCapture(event.pointerId)) resize(start - event.clientX);
  };
  handle.onlostpointercapture = () => {
    if (handle.offsetWidth) save();
  };
  handle.ondblclick = reset;
  handle.onkeydown = (event) => {
    if (event.key === 'Enter') return reset();
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    event.preventDefault();
    resize(chat.offsetWidth + (event.key === 'ArrowLeft' ? 24 : -24));
    save();
  };
}

export function setupRoom(el) {
  setupSplitter(el.closest('.in-room'));
  const screen = el.querySelector('[data-screen]');
  const error = el.querySelector('[data-room-error]');
  const viewers = el.querySelector('[data-viewers]');
  const rotate = el.querySelector('[data-rotate]');
  let panel = el.querySelector('[data-room-panel]');
  const count = el.querySelector('#queue-title [data-queue-count]');
  const close = el.querySelector('[data-close-queue]');
  const queuePanel = el.querySelector('.queue-panel');
  const quickAdd = el.querySelector('.quick-add');
  const dialog = document.createElement('dialog');
  if (dialog.showModal) {
    dialog.className = 'queue-dialog';
    dialog.setAttribute('aria-labelledby', 'queue-title');
    queuePanel.before(dialog);
    dialog.append(queuePanel);
    close.hidden = false;
    if (quickAdd) quickAdd.hidden = false;
    dialog.onclose = () => panel.querySelector('[data-open-queue]').focus({ preventScroll: true });
    close.onclick = () => dialog.close();
    dialog.onclick = (event) => {
      if (event.target === dialog) dialog.close();
    };
  }
  let queue = el.querySelector('[data-room-queue]');
  let queueRows = queue.querySelectorAll('.queue li').length;

  function say(text, target = error) {
    target.textContent = text;
    target.hidden = !text;
  }

  const player = roomPlayer(screen, {
    problem: say,
    seek: (seconds) => {
      fetch(`/rooms/${el.dataset.room}/control`, {
        method: 'POST',
        body: new URLSearchParams({ control: 'seek', seconds }),
        headers: { Accept: 'application/json' },
      }).catch(() => {});
    },
  });

  function showWatchButton() {
    const button = panel.querySelector('[data-watch]');
    if (button) {
      button.hidden = player.watching;
      if (movedAway) button.textContent = `▶ ${tr('Смотреть здесь', 'Watch here', '여기서 보기')}`;
    }
    rotate.hidden = !player.watching;
  }

  const tabs = new BroadcastChannel(`room-${el.dataset.room}`);
  let movedAway = false;
  function watch() {
    tabs.postMessage('watching');
    player.watch();
    showWatchButton();
  }
  tabs.onmessage = () => {
    if (!player.watching) return;
    movedAway = true;
    player.leave();
    showWatchButton();
  };
  rotate.onclick = () => player.rotate();

  let queueObserver;
  function showMore(link) {
    queueRows = Number(link.dataset.moreQueue);
    refresh();
  }
  function loadOnScroll() {
    queueObserver?.disconnect();
    queueObserver = null;
    const more = queue.querySelector('[data-more-queue]');
    if (!more) return;
    queueObserver = new IntersectionObserver(([{ isIntersecting }], observer) => {
      if (observer !== queueObserver || !isIntersecting) return;
      observer.disconnect();
      queueObserver = null;
      showMore(more);
    }, { root: queue, rootMargin: '0px 0px 400px' });
    queueObserver.observe(more);
  }

  let loading = false;
  let stale = false;
  let timer;
  let lastPanelHTML;
  async function refresh() {
    clearTimeout(timer);
    timer = null;
    if (loading) {
      stale = true;
      return;
    }
    loading = true;
    try {
      const response = await fetch(`/rooms/${el.dataset.room}/panel?queue=${queueRows}`);
      if (response.status === 404) location.reload();
      if (!response.ok) return;
      const html = await response.text();
      if (html === lastPanelHTML) return;
      const [nextPanel, nextQueue] = fromServer(html).children;
      const { key } = document.activeElement.dataset;
      panel.replaceWith(nextPanel);
      const scrollTop = queue.scrollTop;
      queue.replaceWith(nextQueue);
      nextQueue.scrollTop = scrollTop;
      count.textContent = nextQueue.dataset.total ?? nextPanel.querySelector('[data-queue-count]').textContent;
      queuePanel.querySelector('[data-queue-total]').textContent = count.textContent;
      queuePanel.querySelector('[data-queue-mine]').textContent = nextQueue.dataset.own ?? nextQueue.querySelectorAll('li[data-mine]').length;
      [panel, queue] = [nextPanel, nextQueue];
      loadOnScroll();
      if (key) el.querySelector(`[data-key="${CSS.escape(key)}"]`)?.focus({ preventScroll: true });
      player.restartClock(panel.dataset);
      showWatchButton();
      lastPanelHTML = html;
    } catch {
    } finally {
      loading = false;
      if (stale) {
        stale = false;
        refresh();
      }
    }
  }

  el.addEventListener('click', (event) => {
    if (event.target.closest('[data-open-queue], [data-up-next]')) {
      if (dialog.showModal && !dialog.open) dialog.showModal();
      return;
    }
    if (event.target.closest('[data-watch]')) watch();
    const more = event.target.closest('[data-more-queue]');
    if (more && !event.ctrlKey && !event.metaKey && !event.shiftKey) {
      event.preventDefault();
      showMore(more);
    }
  });

  el.addEventListener('submit', async (event) => {
    const form = event.target;
    if (!panel.contains(form) && !queue.contains(form)) return;
    event.preventDefault();
    const button = event.submitter ?? form.querySelector('button');
    if (button.getAttribute('aria-disabled')) return;
    // A disabled button would lose the focus.
    button.setAttribute('aria-disabled', 'true');
    const fields = new URLSearchParams(new FormData(form, event.submitter));
    const target = queue.contains(form) ? el.querySelector('[data-queue-error]') : error;
    say('', target);
    try {
      const response = await fetch(form.action, {
        method: 'POST', body: fields, headers: { Accept: 'application/json' },
      });
      const answer = await response.json();
      if (answer.error) say(answer.error, target);
      else await refresh();
    } catch {
      say(tr('Сервер не ответил.', 'The server did not respond.', '서버 응답이 없습니다.'), target);
    } finally {
      button.removeAttribute('aria-disabled');
    }
  });

  const names = document.querySelectorAll('.in-room input[name="name"]');
  for (const input of names) {
    input.addEventListener('change', () => { for (const other of names) other.value = input.value; });
  }

  const chat = document.querySelector('#reply form');
  chat?.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' || event.target !== chat.elements.body || event.isComposing) return;
    if (event.shiftKey || event.ctrlKey || event.metaKey || !matchMedia('(pointer: fine)').matches) return;
    event.preventDefault();
    chat.requestSubmit();
  });

  document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(); });
  if ('framed' in document.body.dataset) {
    watch();
    document.addEventListener('click', (event) => {
      const link = event.target.closest('a[href]');
      if (link && !link.target && link.pathname !== location.pathname) link.target = '_top';
    }, true);
  }
  player.restartClock(panel.dataset);
  loadOnScroll();

  return {
    onRoom: () => { timer ??= setTimeout(refresh, Math.random() * refreshSpread); },
    onViewers: (n) => { viewers.textContent = n; },
  };
}
