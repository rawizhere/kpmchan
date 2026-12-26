import { tr, readStorage, writeStorage } from './ui.js';

export function setupLive(thread, { onPost, onReactions, onRemoved, onRoom, onViewers }) {
  let stream;
  let liveWanted = !!onRoom || readStorage('live') === '1';
  let liveTimer;
  let reconnectTimer;
  let liveCountdown = 10;
  let timerEl;

  function listen() {
    if (!liveWanted || stream) return;
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
    const last = thread.querySelector('.post:last-of-type')?.id.slice(1) ?? '0';
    stream = new EventSource(`/events/${thread.dataset.thread}?after=${last}`);
    stream.addEventListener('post', (event) => onPost(event.lastEventId, JSON.parse(event.data)));
    stream.addEventListener('reactions', (event) => {
      const { id, counts } = JSON.parse(event.data);
      onReactions(id, counts);
    });
    stream.addEventListener('removed', (event) => onRemoved(event.data));
    if (onRoom) {
      stream.addEventListener('open', onRoom);
      stream.addEventListener('room', onRoom);
      stream.addEventListener('viewers', (event) => onViewers(event.data));
    }
    stream.onerror = () => {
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
  });
  // Closing EventSource on pagehide keeps the thread page eligible for bfcache.
  addEventListener('pagehide', pauseLive);
  addEventListener('pageshow', (event) => {
    if (!event.persisted || !liveWanted) return;
    listen();
    startTimer();
  });

  const jump = document.querySelector('.jump');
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

  return stopLive;
}
