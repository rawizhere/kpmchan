import { tr, readStorage, writeStorage } from './ui.js';

function showActiveRooms(n) {
  const a = document.querySelector('.rooms-link');
  if (!a) return;
  a.classList.toggle('playing-now', n > 0);
  a.querySelector('path')?.setAttribute('d', `M3 5h18v12H3zM8 21h8M${n > 0 ? '9 6v10l8-5z' : '10 8.5v5l4-2.5z'}`);
  if (n > 0) {
    const b = a.querySelector('b') || a.appendChild(document.createElement('b'));
    b.title = tr('Зрителей сейчас', 'Viewers now', '현재 시청자');
    b.textContent = n;
  } else {
    a.querySelector('b')?.remove();
  }
}

export function setupLive(thread, { onPost, onReactions, onPoll, onRemoved, onRoom, onViewers, signal }) {
  let stream;
  let liveWanted = !!onRoom || readStorage('live') === '1';
  let liveTimer;
  let reconnectTimer;
  let liveCountdown = 10;
  let timerEl;

  let needsRefresh = !liveWanted;
  let repair;
  let edited;

  async function reconcile() {
    repair?.abort();
    const controller = repair = new AbortController();
    const ids = [...thread.querySelectorAll(':scope > .post[id]')].map(post => post.id.slice(1));
    const changed = edited = { reactions: new Set(), polls: new Set() };
    const options = { signal: controller.signal };
    try {
      while (ids.length) {
        const batch = ids.splice(0, 200);
        const response = await fetch('/events/' + thread.dataset.thread + '/state?ids=' + batch.join(','), options);
        if (!response.ok) return;
        const state = await response.json();
        if (controller.signal.aborted) return;
        for (const id of batch) {
          const post = state[id];
          if (!post) {
            remove(id);
            if (controller.signal.aborted) return;
            continue;
          }
          if (!changed.reactions.has(id)) onReactions(id, post.counts);
          if (post.poll && !changed.polls.has(id)) onPoll?.(id, post.poll);
        }
      }
    } catch (error) {
      if (!controller.signal.aborted) console.warn('Could not refresh the thread', error);
    } finally {
      if (repair === controller) edited = null;
    }
  }

  function remove(id) {
    if (id === thread.dataset.thread) stopLive();
    onRemoved(id);
  }

  function listen() {
    if (signal.aborted || !liveWanted || stream) return;
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
    const last = thread.querySelector('.post:last-of-type')?.id.slice(1) ?? '0';
    stream = new EventSource(`/events/${thread.dataset.thread}?after=${last}`);
    stream.addEventListener('open', () => {
      if (needsRefresh) reconcile();
      needsRefresh = true;
    });
    stream.addEventListener('post', (event) => onPost(event.lastEventId, JSON.parse(event.data)));
    stream.addEventListener('reactions', (event) => {
      const { id, counts } = JSON.parse(event.data);
      edited?.reactions.add(String(id));
      onReactions(id, counts);
    });
    stream.addEventListener('poll', (event) => {
      const { id, poll } = JSON.parse(event.data);
      edited?.polls.add(String(id));
      onPoll?.(id, poll);
    });
    stream.addEventListener('removed', event => remove(event.data));
    stream.addEventListener('active-rooms', (event) => showActiveRooms(Number(event.data)));
    if (onRoom) {
      stream.addEventListener('open', onRoom);
      stream.addEventListener('room', onRoom);
      stream.addEventListener('viewers', (event) => onViewers(event.data));
    }
    stream.onerror = () => {
      needsRefresh = true;
      repair?.abort();
      if (stream?.readyState === EventSource.CLOSED) {
        stream = null;
        if (liveWanted) {
          clearTimeout(reconnectTimer);
          reconnectTimer = setTimeout(listen, 10_000 + Math.random() * 10_000);
        }
      }
    };
  }

  function pauseLive() {
    repair?.abort();
    clearInterval(liveTimer);
    liveTimer = null;
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
    stream?.close();
    stream = null;
  }

  function stopLive() {
    liveWanted = false;
    pauseLive();
  }

  function startTimer() {
    clearInterval(liveTimer);
    liveTimer = null;
    liveCountdown = 10;
    if (timerEl) timerEl.textContent = String(liveCountdown);
    if (document.hidden) return;
    liveTimer = setInterval(() => {
      if (!liveWanted) return;
      liveCountdown -= 1;
      if (liveCountdown <= 0) {
        liveCountdown = 10;
        if (!stream) listen();
      }
      if (timerEl) timerEl.textContent = String(liveCountdown);
    }, 1000);
  }

  document.addEventListener('visibilitychange', () => {
    if (!liveWanted) return;
    if (document.hidden) {
      clearInterval(liveTimer);
      liveTimer = null;
    } else if (!liveTimer) {
      startTimer();
    }
  }, { signal });
  // Closing EventSource on pagehide keeps the thread page eligible for bfcache.
  addEventListener('pagehide', pauseLive, { signal });
  addEventListener('pageshow', (event) => {
    if (!event.persisted || !liveWanted) return;
    listen();
    startTimer();
  }, { signal });

  const jump = document.querySelector('.jump');
  if (jump) {
    const update = document.createElement('a');
    update.href = '#';
    update.className = 'live-update';
    update.textContent = tr('Обновить', 'Update', '새로고침');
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
    text.textContent = tr('Авто', 'Auto', '자동');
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

  signal.addEventListener('abort', stopLive, { once: true });
}
