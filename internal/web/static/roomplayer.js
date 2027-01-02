import { tr, youtubeOrigin } from './ui.js';

const origin = youtubeOrigin();
const drift = 3;
const seekCooldown = 5000;
const maxBufferLead = 15;

export function roomPlayer(screen, { problem, seek }) {
  let room = {};
  let readAt = 0;
  let frame;
  let greeting;
  let item;
  let watching = false;
  let startWhenReady = false;
  let ready = false;
  let resting = false;
  let stoppedHere = false;
  let movedAt = -Infinity;
  let awaited;
  let lastReport;
  let sought = false;
  let settling = false;
  let retries = 0;
  let bufferLead = 0;
  let angle = 0;
  screen.classList.add('waiting');

  const paused = () => 'paused' in room;
  const position = () => Number(room.elapsed) + (paused() ? 0 : (performance.now() - readAt) / 1000);

  function tell(message) {
    frame?.contentWindow?.postMessage(JSON.stringify({ id: 'room', channel: 'widget', ...message }), origin);
  }
  const command = (func, ...args) => tell({ event: 'command', func, args });

  function close() {
    clearInterval(greeting);
    frame?.remove();
    frame = null;
  }

  function turn() {
    screen.classList.toggle('turned', angle % 180 !== 0);
    if (frame) frame.style.rotate = `${angle}deg`;
  }

  function open() {
    ready = startWhenReady = false;
    awaitPosition(position());
    const query = new URLSearchParams({
      autoplay: watching && !paused() ? 1 : 0, enablejsapi: 1, playsinline: 1, rel: 0, origin: location.origin, start: Math.floor(position()),
    });
    frame = document.createElement('iframe');
    frame.src = `${origin}/embed/${room.video}?${query}`;
    frame.title = tr('Плеер YouTube', 'YouTube player', 'YouTube 플레이어');
    frame.allow = 'autoplay; encrypted-media; fullscreen; picture-in-picture';
    frame.referrerPolicy = 'strict-origin-when-cross-origin';
    // The player answers only after its own script is ready.
    greeting = setInterval(() => {
      tell({ event: 'listening' });
      command('addEventListener', 'onError');
    }, 500);
    screen.append(frame);
    turn();
  }

  function awaitPosition(time) {
    movedAt = performance.now();
    awaited = time;
    lastReport = undefined;
    sought = false;
    settling = true;
  }

  function moveTo() {
    awaitPosition(position() + (paused() ? 0 : bufferLead));
    command('seekTo', awaited, true);
  }

  function catchUp(lag) {
    if (performance.now() - movedAt <= seekCooldown * 2 ** retries) return;
    if (settling) {
      bufferLead = Math.max(0, Math.min(maxBufferLead, bufferLead + lag));
      retries = Math.min(retries + 1, 4);
    }
    moveTo();
  }

  function trackTime(time) {
    const now = performance.now();
    const step = lastReport && time - lastReport.time;
    const jump = lastReport && (step < -drift || step > (now - lastReport.at) / 1000 + drift);
    lastReport = { time, at: now };
    if (awaited === undefined) return jump;
    if (Math.abs(time - awaited) <= drift) awaited = undefined;
    return false;
  }

  function follow(clockMoved = false) {
    const next = room.item;
    if (!watching && frame && next === item) return;
    if (!room.video) {
      close();
    } else if (!frame) {
      open();
    } else if (next !== item && !ready) {
      // A player that is still loading ignores commands.
      close();
      open();
    } else if (next !== item) {
      awaitPosition(position());
      command(!watching || stoppedHere || paused() ? 'cueVideoById' : 'loadVideoById', room.video, position());
    } else if (paused() !== resting) {
      if (paused()) command('pauseVideo');
      else if (!stoppedHere) command('playVideo');
      moveTo();
    } else if (clockMoved) {
      moveTo();
    }
    if (next !== item) problem('');
    item = next;
    resting = paused();
  }

  function start() {
    resting = paused();
    if (paused()) {
      command('cueVideoById', room.video, position());
      return;
    }
    moveTo();
    command('playVideo');
  }

  addEventListener('message', (event) => {
    if (!frame || event.origin !== origin || event.source !== frame.contentWindow) return;
    let data;
    try {
      data = JSON.parse(event.data);
    } catch {
      return;
    }
    clearInterval(greeting);
    if (!ready) {
      ready = true;
      if (startWhenReady) start();
    }
    if (data.event === 'onError') {
      problem(tr('YouTube не показывает это видео здесь. Откройте его по ссылке «YouTube» под плеером.', 'YouTube does not play this video here. Use the YouTube link under the player.', '이 영상은 여기에서 재생할 수 없습니다. 플레이어 아래의 YouTube 링크를 열어주세요.'));
      return;
    }
    if (!watching) return;
    const { playerState: state, currentTime: time } = data.info ?? {};
    const left = Number(room.seconds) - position();
    if (state === 1) stoppedHere = false;
    // The player also reports a pause right before the end.
    else if (state === 2 && !paused() && left > 2) {
      stoppedHere = true;
      settling = false;
    }
    if (state !== undefined) frame.dataset.state = state;
    if (time === undefined) return;
    if (trackTime(time)) sought = true;
    if (frame.dataset.state !== '1' || paused() || left < drift) return;
    const lag = position() - time;
    if (Math.abs(lag) <= drift) {
      awaited = undefined;
      sought = settling = false;
      retries = 0;
      return;
    }
    if (!sought || !('host' in room)) {
      catchUp(lag);
      return;
    }
    sought = false;
    room.elapsed = Math.max(0, Math.min(Math.floor(time), Number(room.seconds)));
    readAt = movedAt = performance.now();
    seek(room.elapsed);
  });

  return {
    get watching() { return watching; },
    watch() {
      if (watching) return;
      watching = true;
      screen.classList.remove('waiting');
      if (!frame) follow();
      else if (ready) start();
      else startWhenReady = true;
    },
    leave() {
      watching = stoppedHere = false;
      screen.classList.add('waiting');
      close();
      follow();
    },
    rotate() {
      angle = (angle + 90) % 360;
      turn();
    },
    restartClock(serverState) {
      const before = position();
      room = { ...serverState };
      readAt = performance.now();
      follow(Math.abs(position() - before) > drift);
    },
  };
}
