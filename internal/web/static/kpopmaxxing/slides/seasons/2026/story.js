// The 2026 Wrapped: a story of its own instead of the slides from deck.json. That file gives only the music.
import { tr } from '../../../../ui.js';
import { adapt, shortenNicks, spotlightLayout } from './model.js';
import { h, load, set, svg } from './lib.js';
import { PALETTE, READ, build } from './slides.js';

const stroke = { fill: 'none', stroke: 'currentColor', 'stroke-width': 2.2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' };
const icon = (d, attrs) => () => svg('svg', { viewBox: '0 0 24 24', width: 22, height: 22, 'aria-hidden': 'true', ...stroke }, svg('path', { d, ...attrs }));
const ICON = {
  pause: icon('M8 5.5v13M16 5.5v13', { 'stroke-width': 3.6 }),
  play: icon('M7 4.5l12 7.5-12 7.5z', { fill: 'currentColor' }),
  close: icon('M6 6l12 12M18 6L6 18'),
  prev: icon('M14.5 5.5L8 12l6.5 6.5'),
  next: icon('M9.5 5.5L16 12l-6.5 6.5'),
  sound: icon('M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM15.5 9a4.2 4.2 0 0 1 0 6M18 6.5a7.8 7.8 0 0 1 0 11'),
  muted: icon('M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16 9.5l5 5M21 9.5l-5 5'),
};

function play(app, slides, music, home) {
  const colours = (i) => slides[i].theme || PALETTE[i % PALETTE.length];
  const bars = h('div', 'bars', ...slides.map(() => h('i', '', h('b')))),
    fills = [...bars.querySelectorAll('b')];
  // The controls sit where Spotify Wrapped has them: the logo on the left, pause and close on the right, arrows beside the card on a computer
  const btn = (cls, icon, label, fn) => {
    const b = h('button', cls);
    b.type = 'button';
    b.append(icon());
    b.setAttribute('aria-label', label);
    b.onclick = fn;
    return b;
  };
  const pause = btn('', ICON.pause, tr('Пауза', 'Pause', '일시정지'), () => setStopped(!stopped));
  const mute =
    music &&
    btn('', ICON.sound, tr('Выключить звук', 'Mute', '소리 끄기'), () => {
      const wasAutoplayBlocked = autoplayBlocked;
      autoplayBlocked = false;
      setMuted(!music.muted);
      if (wasAutoplayBlocked && !music.muted) seekTo(i, elapsed, true);
      syncPlayback();
    });
  const close = h('a', '', ICON.close());
  close.href = home;
  close.setAttribute('aria-label', tr('Закрыть итоги', 'Close', '닫기'));
  const prev = btn('nav l', ICON.prev, tr('Предыдущий слайд', 'Previous slide', '이전 슬라이드'), () => go(i - 1)),
    next = btn('nav r', ICON.next, tr('Следующий слайд', 'Next slide', '다음 슬라이드'), () => go(i + 1));
  const els = slides.map((kids, i) => {
    const s = h('section', 'slide', ...kids);
    const [bg, fg] = colours(i);
    s.style.setProperty('--bg', bg);
    s.style.setProperty('--fg', fg);
    s.dataset.slide = kids.id;
    s.hidden = true;
    if (slides[i].intro) s.style.setProperty('--intro', slides[i].intro + 'ms');
    s.setAttribute('aria-label', tr(`Слайд ${i + 1} из ${slides.length}`, `Slide ${i + 1} of ${slides.length}`, `슬라이드 ${i + 1} / ${slides.length}`));
    return s;
  });
  const left = h('div', 'tap l'),
    right = h('div', 'tap r');
  const controls = h('div', 'chrome', h('span', '', 'kpopmaxxing ', h('em', '', '2026')), mute, pause, close);
  const story = h('div', 'story', ...els, left, right, bars, controls);
  story.setAttribute('aria-roledescription', tr('истории', 'stories', '스토리'));
  story.tabIndex = -1;
  story.setAttribute('role', 'region');
  story.setAttribute('aria-label', tr('Итоги года', 'Year in review', '올해의 결산'));
  app.replaceChildren(h('div', 'stage', story, prev, next));
  story.querySelectorAll('.again').forEach((b) => {
    b.onclick = () => go(0);
  });

  let i = 0,
    elapsed = 0,
    held = false,
    holdTimer = 0,
    stopped = false,
    finished = false,
    running = false,
    last = 0,
    down = 0,
    loadSeq = 0;
  let autoplayBlocked = false,
    seekTimer = 0,
    fadeTimer = 0,
    pendingSeek = null;
  const slideDur = (s) => (s.read || READ) + (s.intro || 0) + (s.extra || 0);
  const starts = [0];
  for (const s of slides) starts.push(starts.at(-1) + slideDur(s));
  const musicCoversTimeline = () => music && Number.isFinite(music.duration) && music.duration * 1000 >= starts[slides.length];
  // Keep slide start times fixed and let the last slide play the rest of the track.
  const playDur = () => (i === slides.length - 1 && !autoplayBlocked && musicCoversTimeline() ? music.duration * 1000 - starts[i] : slideDur(slides[i]));
  const syncLoop = () => {
    if (music && Number.isFinite(music.duration) && music.duration > 0) music.loop = !musicCoversTimeline();
  };
  const cancelFade = () => {
    clearInterval(fadeTimer);
    fadeTimer = 0;
  };
  const fadeIn = () => {
    cancelFade();
    if (!music || music.muted) {
      if (music) music.volume = 1;
      return;
    }
    music.volume = 0;
    const t0 = performance.now();
    fadeTimer = setInterval(() => {
      if (!music) return cancelFade();
      const k = Math.min(1, (performance.now() - t0) / 80);
      music.volume = k;
      if (k >= 1) cancelFade();
    }, 16);
  };
  const targetTime = (idx, offsetMs = 0) => {
    const raw = Math.max(0, (starts[idx] + offsetMs) / 1000),
      dur = music.duration;
    return Math.min(raw % dur, Math.max(0, dur - 0.05));
  };
  const applySeek = (idx, offsetMs = 0) => {
    seekTimer = 0;
    if (!music) return;
    if (!Number.isFinite(music.duration) || music.duration <= 0) {
      pendingSeek = { idx, offsetMs };
      return;
    }
    pendingSeek = null;
    music.currentTime = targetTime(idx, offsetMs);
    if (music.paused && !halted()) syncPlayback(); // the track can end while a seek waits
    fadeIn();
  };
  const seekTo = (idx, offsetMs = 0, immediate = false) => {
    if (!music) return;
    clearTimeout(seekTimer);
    if (immediate) return applySeek(idx, offsetMs);
    seekTimer = setTimeout(applySeek, 80, idx, offsetMs);
  };
  const idle = () => stopped || finished || document.hidden;
  const halted = () => held || idle();
  const setMuted = (v) => {
    music.muted = v;
    mute.replaceChildren(v ? ICON.muted() : ICON.sound());
    mute.setAttribute('aria-label', v ? tr('Включить звук', 'Unmute', '소리 켜기') : tr('Выключить звук', 'Mute', '소리 끄기'));
  };
  // The screen stays on while the slides play. Safari may refuse the lock until a tap, so every sync asks again, even while an earlier request waits.
  let wake = null;
  const syncWake = async () => {
    if (idle()) {
      wake?.release();
      wake = null;
      return;
    }
    const locked = () => wake && !wake.released;
    if (!navigator.wakeLock || locked()) return;
    try {
      const lock = await navigator.wakeLock.request('screen');
      if (idle() || locked()) lock.release();
      else wake = lock;
    } catch {}
  };
  const syncPlayback = () => {
    syncWake();
    if (!music) return;
    if (halted()) return music.pause();
    music.play().catch((e) => {
      if (e.name === 'NotAllowedError' && !autoplayBlocked) {
        autoplayBlocked = true;
        setMuted(true);
      }
    });
  };
  if (music) {
    music.onloadedmetadata = () => {
      syncLoop();
      if (pendingSeek) {
        const { idx, offsetMs } = pendingSeek;
        applySeek(idx, offsetMs);
      }
    };
    music.onended = () => {
      if (!musicCoversTimeline() || halted() || seekTimer || pendingSeek || i < slides.length - 1) return;
      elapsed = playDur();
      running = false;
      finished = true;
      fills[i].style.transform = 'scaleX(1)';
      syncPlayback();
    };
    for (const type of ['pointerup', 'touchend', 'keydown'])
      addEventListener(type, (e) => {
        if (autoplayBlocked && !mute.contains(e.target)) {
          autoplayBlocked = false;
          setMuted(false);
          seekTo(i, elapsed, true);
          syncPlayback();
        }
      });
    // Unplugged headphones or a media key pause the track, and the slides stop with it
    music.onpause = () => {
      if (music?.paused && !music.ended && !autoplayBlocked && !halted()) setStopped(true);
    };
    music.onerror = () => {
      clearTimeout(seekTimer);
      seekTimer = 0;
      pendingSeek = null;
      cancelFade();
      music = null;
      autoplayBlocked = false;
      mute.remove();
    };
  }
  document.addEventListener('visibilitychange', syncPlayback);
  addEventListener('click', syncWake);
  const preloadCount = 3;
  const loadSlide = (idx) =>
    els[idx]?.querySelectorAll('img[data-src]').forEach((m) => {
      const decode = m.hasAttribute('data-decode');
      load(m);
      if (decode) m.decode?.().catch(() => {});
    });
  // Give each slide a head start, but start both neighbors by halfway through the opening slide.
  const waitForImages = (s) =>
    new Promise((resolve) => {
      const pending = [...s.querySelectorAll('img:not([data-src])')].filter((m) => !m.complete);
      let remaining = pending.length;
      if (!remaining) return resolve();
      const events = new AbortController();
      const finish = () => {
        clearTimeout(timer);
        events.abort();
        resolve();
      };
      const timer = setTimeout(finish, READ / 4);
      const done = () => {
        if (!--remaining) finish();
      };
      for (const m of pending) {
        m.addEventListener('load', done, { signal: events.signal });
        m.addEventListener('error', done, { signal: events.signal });
      }
    });
  if (!CSS.supports('animation-delay: calc(sibling-index() * 0.1s)'))
    story.querySelectorAll('.rows, .gen-col, .card').forEach((p) => [...p.children].forEach((c, k) => c.style.setProperty('--sibling-index', k + 1)));
  // Numbers count up from zero as their block rises. A newer run or leaving the slide ends the old run on the final text.
  const still = matchMedia('(prefers-reduced-motion: reduce)');
  const count = (s) =>
    !still.matches &&
    s.querySelectorAll('.stats b, .huge, .tug-num:not(.score) b, .score-line b, .row > .n:last-child, .row.own > .n').forEach((el) => {
      if (el.children.length) return; // rewriting the text would drop the drawn arrow of a .move
      const to = (el.dataset.n ??= el.textContent),
        cs = getComputedStyle(el); // the final width stays while it counts, so the text beside it does not jump
      if (!el.style.minWidth && el.textContent === to && document.fonts?.check('900 20px Unbounded'))
        el.style.minWidth = el.offsetWidth / parseFloat(cs.fontSize) + 'em'; // offsetWidth, not the rect: the rise animation scales it
      const start = 200 + (parseFloat(cs.getPropertyValue('--intro')) || 0) + 120 * (parseFloat(cs.getPropertyValue('--d')) || 0);
      const step = () => {
        if (el.step !== step) return;
        const k = Math.min(1, Math.max(0, (elapsed - start) / 900)); // the slide's clock, so a pause stops the count too
        const v = k < 1 && s.classList.contains('on') ? to.replace(/\d+/g, (n) => Math.round(n * (1 - (1 - k) ** 3))) : to;
        if (el.textContent !== v) el.textContent = v; // the same text written again is a layout every frame, all through an intro
        if (v !== to) requestAnimationFrame(step);
      };
      el.step = step;
      requestAnimationFrame(step);
    });
  // Log animation errors so playback can continue.
  const onTime = (...a) => {
    try {
      slides[i].onTime?.(...a);
    } catch (e) {
      console.error(e);
    }
  };
  const resume = () => {
    if (!running) {
      running = true;
      last = performance.now();
      requestAnimationFrame(tick);
    }
  };
  const go = (n, { seekMusic = true } = {}) => {
    i = Math.max(0, Math.min(slides.length - 1, n));
    elapsed = 0;
    finished = false;
    if (seekMusic && music) seekTo(i, 0, i === 0);
    const fg = colours(i)[1];
    bars.style.setProperty('--cfg', fg);
    controls.style.setProperty('--cfg', fg);
    for (let k = i; k < i + preloadCount; k++) prepare(k);
    onTime(0, still.matches);
    const seq = ++loadSeq;
    (async () => {
      const end = Math.min(i + preloadCount, els.length);
      for (let k = i; k < end; k++) {
        if (seq !== loadSeq) return;
        loadSlide(k);
        if (k + 1 < end) await waitForImages(els[k]);
      }
    })();
    els.forEach((s, j) => s.classList.toggle('on', j === i));
    count(els[i]);
    requestAnimationFrame(() => requestAnimationFrame(prepareNeighbors));
    fills.forEach((f, j) => {
      f.style.transform = `scaleX(${j < i ? 1 : 0})`;
    });
    if (stopped) setStopped(false);
    else {
      resume();
      syncPlayback();
    } // moving on plays again, like Instagram
  };
  const setHeld = (v) => {
    held = v;
    story.classList.toggle('held', v);
    syncPlayback();
  }; // the class stops the CSS animations as well
  const QUICK_TAP = 80;
  const hold = (v) => {
    clearTimeout(holdTimer);
    if (v && music) holdTimer = setTimeout(setHeld, QUICK_TAP, true);
    else setHeld(v);
  };
  const setStopped = (v) => {
    stopped = v;
    story.classList.toggle('paused', v);
    pause.replaceChildren(v ? ICON.play() : ICON.pause());
    pause.setAttribute('aria-label', v ? tr('Играть', 'Play', '재생') : tr('Пауза', 'Pause', '일시정지'));
    if (!v) resume();
    syncPlayback();
  };
  const tick = (now) => {
    if (stopped) {
      running = false;
      return;
    }
    const dur = playDur();
    const useAudio = music && !autoplayBlocked && !halted() && !music.paused && !music.seeking && !seekTimer && !pendingSeek && musicCoversTimeline();
    if (useAudio) {
      elapsed = Math.max(0, music.currentTime * 1000 - starts[i]);
    } else if (!held && !document.hidden) {
      elapsed += Math.max(0, Math.min(now - last, 100));
    }
    last = now;
    fills[i].style.transform = `scaleX(${Math.min(1, elapsed / dur)})`;
    onTime(elapsed, still.matches, i < slides.length - 1);
    if (elapsed >= dur && i < slides.length - 1) {
      const overshoot = elapsed - dur;
      go(i + 1, { seekMusic: false });
      if (!useAudio) elapsed = Math.min(overshoot, slideDur(slides[i]));
    } else if (i === slides.length - 1 && elapsed >= dur) {
      running = false;
      finished = true;
      syncPlayback();
      return;
    }
    requestAnimationFrame(tick);
  };
  // A quick tap moves on, holding the finger pauses, like Instagram and Spotify stories.
  for (const [zone, dir] of [
    [left, -1],
    [right, 1],
  ]) {
    zone.onpointerdown = () => {
      hold(true);
      down = performance.now();
    };
    zone.onpointerup = () => {
      hold(false);
      if (performance.now() - down < 300) go(i + dir);
    };
    zone.onpointerleave = zone.onpointercancel = () => hold(false);
  }
  addEventListener('keydown', (e) => {
    if (e.key === 'ArrowRight') go(i + 1);
    else if (e.key === 'ArrowLeft') go(i - 1);
    else if (e.key === ' ' && !e.target.closest('a, button')) {
      e.preventDefault();
      setStopped(!stopped);
    }
  });
  // The board is laid out by script, because the best split into rows depends on both the titles and the screen
  const fitBoard = (board) => {
    const cards = [...board.children],
      W = board.clientWidth,
      H = board.clientHeight;
    if (!W || !H) return;
    const boxes = spotlightLayout(
      cards.map((c) => c.querySelectorAll('.half').length),
      W,
      H,
      7
    );
    cards.forEach((c, i) => {
      c.hidden = !boxes[i];
      if (!boxes[i]) return;
      const [x, y, w, height] = boxes[i];
      set(c, { left: x + 'px', top: y + 'px', width: w + 'px', height: height + 'px', '--w': height / 1.25 + 'px' });
      for (const line of c.querySelectorAll('b, .title')) {
        // a long line gets smaller, and a long name also takes two lines, so it does not cover the other idol of a tie
        line.style.fontSize = line.style.whiteSpace = '';
        const px = parseFloat(getComputedStyle(line).fontSize),
          fits = () => line.clientWidth / line.scrollWidth;
        if (fits() < 0.8 && line.matches('b') && line.textContent.includes(' ')) line.style.whiteSpace = 'normal';
        if (fits() < 1) line.style.fontSize = Math.max(7, px * fits() * 0.98) + 'px';
      }
    });
  };
  const fit0 = (s) => {
    if (s.hidden) return;
    s.querySelectorAll('.board').forEach(fitBoard);
    s.querySelectorAll('.rows, .gen-col').forEach((ol) => {
      const li = [...ol.children];
      li.forEach((x) => {
        x.hidden = false;
      });
      for (let j = li.length - 1; j > 0 && ol.scrollHeight > ol.clientHeight; j--) li[j].hidden = true;
    });
    const x = s.querySelector('.wall-in');
    if (!x) return;
    const wall = x.parentNode,
      over = () => x.offsetHeight > wall.clientHeight;
    wall.classList.remove('scrolls');
    for (let k = 20; k >= 12; k--) {
      x.style.setProperty('--s', k / 20);
      if (!over()) break;
    }
    wall.classList.toggle('scrolls', over());
    const sd = parseFloat(x.style.getPropertyValue('--sd')) || 0;
    const sl = Math.min(Math.max(0, x.offsetHeight - wall.clientHeight) * 25, Math.max(0, 4000 - sd));
    x.style.setProperty('--sl', sl + 'ms');
  };
  // Measured on the page, because WebKit's canvas may still use a fallback font.
  const fitWords = (n) => {
    n.style.fontSize = '';
    const w = n.clientWidth,
      px = parseFloat(getComputedStyle(n).fontSize);
    if (!w) return;
    const r = document.createRange(),
      texts = document.createTreeWalker(n, NodeFilter.SHOW_TEXT);
    let word = 0;
    while (texts.nextNode()) {
      const t = texts.currentNode;
      for (const m of t.data.matchAll(/\S+/g)) {
        r.setStart(t, m.index);
        r.setEnd(t, m.index + m[0].length);
        word = Math.max(
          word,
          [...r.getClientRects()].reduce((s, x) => s + x.width, 0)
        );
      }
    }
    word /= n.getBoundingClientRect().width / n.offsetWidth || 1; // the rise animation scales the rects
    if (word > w) n.style.fontSize = Math.max(px * 0.6, ((px * w) / word) * 0.97) + 'px';
    if (word * 0.6 > w)
      for (const t = document.createTreeWalker(n, NodeFilter.SHOW_TEXT); t.nextNode();)
        t.currentNode.data = t.currentNode.data.replace(/([._-])(?=[^\s\u200b])/g, '$1\u200b');
  }; // too long even at 60%: it breaks after its dots and underscores, not inside a part
  const fit = () => {
    const zoom = Math.max(1, story.clientWidth / 420);
    story.style.setProperty('--k', zoom);
    // Measure in slide coordinates so the stage scales with the desktop player.
    story.style.setProperty('--mid', story.clientHeight / (2 * zoom) + 'px');
    requestAnimationFrame(() => els.forEach(fit0));
  };
  new ResizeObserver(fit).observe(story);
  document.fonts?.ready.then(fit);
  document.fonts?.addEventListener('loadingdone', fit); // a font can start loading after ready, when its first slide opens
  // Each line refits on its own resize: a counting number next to it changes its width.
  const wordSelector = '.who, .big, .hero figcaption b, .vinyl b, .side-hero b, .gen-col .nm strong, .flop-lead strong, .obituary b';
  const wordsRO = new ResizeObserver((es) =>
    requestAnimationFrame(() => {
      for (const e of es) if (!e.target.closest('.slide').hidden) fitWords(e.target);
    })
  );
  const prepare = (k) => {
    const s = els[k];
    if (!s?.hidden) return;
    s.hidden = false;
    const words = s.querySelectorAll(wordSelector);
    words.forEach((n) => wordsRO.observe(n));
    requestAnimationFrame(() => {
      if (s.hidden) return;
      words.forEach(fitWords);
      fit0(s);
    });
  };
  const prepareNeighbors = () => {
    prepare(i - 1);
    prepare(i + preloadCount);
    els.forEach((s, j) => {
      if (s.hidden || (j >= i - 1 && j <= i + preloadCount)) return;
      s.hidden = true;
      s.querySelectorAll(wordSelector).forEach((n) => wordsRO.unobserve(n));
    });
  };
  document.fonts?.load('800 20px Unbounded').then(() => {
    for (const s of els) if (!s.hidden) s.querySelectorAll(wordSelector).forEach(fitWords);
  });
  const asked = Number(new URLSearchParams(location.search).get('slide')), // a link can open one slide
    first = Number.isInteger(asked) ? asked : 0;
  go(first, { seekMusic: first > 0 });
  story.focus();
}

const app = document.getElementById('app');
const note = (...kids) => app.replaceChildren(h('div', 'closed', ...kids));
const json = async (url) => {
  const r = await fetch(url);
  if (!r.ok) throw new Error(`${r.status} ${url}`);
  return r.json();
};

async function start() {
  const { season, details, playlist, wrapped, deck } = app.dataset;
  // Without its deck the story still plays, only silent.
  const [raw, { music } = {}] = await Promise.all([json(wrapped), json(deck).catch(() => ({}))]);
  const w = shortenNicks(adapt(raw));
  w.links = { season, details, playlist };
  const slides = w.forms ? build(w) : [];
  if (!slides.length) {
    const back = h('a', '', tr('К сезону', 'Back to season', '시즌으로'));
    back.href = season;
    return note(
      h('p', '', tr('Пока нет анкет, которые подходят для итогов.', 'No ballots count toward the results yet.', '아직 결산에 포함할 설문이 없습니다.')),
      back
    );
  }
  const track = music?.audio_url ? new Audio(music.audio_url) : null;
  if (track) track.loop = true;
  play(app, slides, track, season);
}

start().catch((e) => {
  console.error(e);
  note(
    h(
      'p',
      '',
      tr(
        'Не удалось загрузить итоги, обновите страницу.',
        'Could not load the results. Refresh the page.',
        '결과를 불러오지 못했습니다. 페이지를 새로고침해 주세요.'
      )
    )
  );
});
