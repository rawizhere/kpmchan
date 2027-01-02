import { tr } from '../ui.js';
import { renderPreset } from './slides/presets/index.js';

function collectImageURLs(payload, out = []) {
  if (!payload || typeof payload !== 'object') return out;
  for (const [k, v] of Object.entries(payload)) {
    if ((k === 'img' || k === 'photo' || k === 'image' || k === 'cover') && typeof v === 'string' && v) {
      out.push(v);
    } else if (Array.isArray(v)) {
      for (const item of v) collectImageURLs(item, out);
    } else if (v && typeof v === 'object') {
      collectImageURLs(v, out);
    }
  }
  return out;
}

// keepImages holds the pictures of the shown slide and the next one, and lets go of the rest.
function keepImages(cache, slides) {
  const urls = new Set(slides.flatMap((slide) => collectImageURLs(slide?.payload)));
  for (const url of cache.keys()) {
    if (!urls.has(url)) cache.delete(url);
  }
  for (const url of urls) {
    if (cache.has(url)) continue;
    const img = new Image();
    img.src = url;
    cache.set(url, img);
    img.decode?.().catch(() => {});
  }
}

function isModuleNotFoundError(err) {
  if (!err) return false;
  if (err.code === 'ERR_MODULE_NOT_FOUND') return true;
  if (!(err instanceof TypeError)) return false;
  const msg = String(err.message || '');
  return /failed to fetch dynamically imported module|error loading dynamically imported module|importing a module script failed|cannot find module|404/i.test(msg);
}

async function resolveRenderer(deck, slide) {
  const adapter = typeof slide?.adapter === 'string' ? slide.adapter.trim() : '';
  if (adapter) {
    const modPath = adapter.startsWith('./') ? adapter : `./slides/${adapter.replace(/^\/+/, '')}`;
    try {
      const mod = await import(modPath);
      if (typeof mod?.render === 'function') return mod.render;
      console.error(`[kpopmaxxing] custom adapter ${modPath} does not export render()`);
    } catch (err) {
      if (!isModuleNotFoundError(err)) {
        console.error(`[kpopmaxxing] custom adapter ${modPath} failed to load:`, err);
        return (ctx) => {
          const msg = document.createElement('div');
          msg.className = 'kpm-slide-error';
          msg.textContent = tr('Ошибка загрузки слайда.', 'Failed to load custom slide.', '커스텀 슬라이드를 불러오지 못했습니다.');
          ctx.mount(msg);
        };
      }
    }
  }
  return (ctx, payload) => renderPreset(slide?.preset || 'podium', ctx, payload);
}

function buildProgressBar(container, count) {
  container.replaceChildren();
  const fills = [];
  for (let i = 0; i < count; i += 1) {
    const seg = document.createElement('div');
    seg.className = 'kpm-progress-seg';
    const fill = document.createElement('div');
    fill.className = 'kpm-progress-fill';
    seg.append(fill);
    container.append(seg);
    fills.push(fill);
  }
  return fills;
}

async function initWrapped() {
  const root = document.querySelector('.kpm-wrapped');
  if (!root) return;

  const stage = root.querySelector('.kpm-stage');
  if (!stage) return;

  const res = await fetch(root.dataset.deckUrl);
  const deck = res.ok ? await res.json() : null;
  if (!Array.isArray(deck?.slides) || deck.slides.length === 0) return;

  const slides = deck.slides;
  const durations = slides.map((s) => s.duration_ms);
  const totalMS = durations.reduce((acc, d) => acc + d, 0) + Math.max(0, Number(deck.tail_sec) || 0) * 1000;

  stage.replaceChildren();
  const progressBar = document.createElement('div');
  progressBar.className = 'kpm-progress';
  stage.append(progressBar);
  const progressFills = buildProgressBar(progressBar, slides.length);

  const host = document.createElement('div');
  host.className = 'kpm-slide-host';
  stage.append(host);

  let audio = null;
  if (deck.music?.audio_url) {
    audio = document.createElement('audio');
    audio.src = deck.music.audio_url;
    audio.preload = 'auto';
    root.append(audio);
  }

  const prevBtn = root.querySelector('[data-kpm-prev]');
  const playBtn = root.querySelector('[data-kpm-toggle]');
  const nextBtn = root.querySelector('[data-kpm-next]');

  const imgCache = new Map();
  let currentIndex = -1;
  let elapsedMS = 0;
  let playing = true;
  let manualCapture = false;
  let rafId = 0;
  let lastFrameTS = 0;
  let renderToken = 0;

  function slideOffset(ms) {
    let acc = 0;
    for (let i = 0; i < slides.length; i += 1) {
      if (ms < acc + durations[i] || i === slides.length - 1) {
        return { index: i, localMS: Math.max(0, ms - acc), durationMS: durations[i] };
      }
      acc += durations[i];
    }
    return { index: 0, localMS: 0, durationMS: durations[0] };
  }

  function updateProgress(index, localMS, durationMS) {
    progressFills.forEach((fill, i) => {
      const ratio = i < index ? 1 : i === index ? Math.min(1, localMS / durationMS) : 0;
      fill.style.setProperty('--progress', String(ratio));
    });
    syncAnimations();
  }

  function updatePlayLabel() {
    playBtn.textContent = playing ? tr('Пауза', 'Pause', '일시정지') : tr('Играть', 'Play', '재생');
  }

  async function mountSlide(index) {
    const token = ++renderToken;
    const slide = slides[index];
    currentIndex = index;
    stage.dataset.mood = slide.mood || 'hype';
    keepImages(imgCache, [slide, slides[index + 1]]);

    const card = document.createElement('section');
    card.className = 'kpm-slide';
    card.dataset.slideId = slide.id;
    card.dataset.preset = slide.preset;

    if (slide.kicker) {
      const kicker = document.createElement('div');
      kicker.className = 'kpm-slide-kicker';
      kicker.textContent = slide.kicker;
      card.append(kicker);
    }

    const title = document.createElement('h2');
    title.className = 'kpm-slide-title';
    title.textContent = slide.title || '';
    card.append(title);

    const body = document.createElement('div');
    body.className = 'kpm-slide-body';
    card.append(body);

    const renderer = await resolveRenderer(deck, slide);
    if (token !== renderToken) return;

    const ctx = {
      root: body,
      slide,
      deck,
      subCues: slide.sub_cues_ms || [],
      mount: (node) => {
        body.replaceChildren(node);
      },
    };
    try {
      renderer(ctx, slide.payload || {});
    } catch (err) {
      console.error(`[kpopmaxxing] slide ${slide.id} render error:`, err);
      const msg = document.createElement('div');
      msg.className = 'kpm-slide-error';
      msg.textContent = tr('Ошибка отображения слайда.', 'Failed to render slide.', '슬라이드를 표시하지 못했습니다.');
      ctx.mount(msg);
    }
    host.replaceChildren(card);
    card.animate?.(
      [
        { opacity: 0, transform: 'translateY(14px) scale(0.98)' },
        { opacity: 1, transform: 'translateY(0) scale(1)' },
      ],
      { duration: 360, easing: 'cubic-bezier(0.22, 1, 0.36, 1)', fill: 'forwards' },
    );
    syncAnimations();
  }

  // The reveals follow the time of the player, so that they pause with it and do not run ahead of the sound. A slide opened on pause shows everything at once.
  function syncAnimations() {
    const { localMS, durationMS } = slideOffset(elapsedMS);
    const at = playing || manualCapture ? localMS : durationMS;
    for (const animation of host.getAnimations?.({ subtree: true }) || []) {
      if (animation.playState !== 'paused') animation.pause();
      animation.currentTime = at;
    }
  }

  function syncAudioPlayback() {
    if (!audio) return;
    const at = elapsedMS / 1000;
    if (!playing || manualCapture || at >= audio.duration) {
      audio.pause();
      return;
    }
    audio.currentTime = at;
    audio.play().catch((err) => {
      if (err.name !== 'NotAllowedError') return; // a broken file must not stop the slides
      playing = false; // the browser wants a click before it plays sound
      syncAnimations();
      updatePlayLabel();
    });
  }

  function seek(ms) {
    elapsedMS = Math.max(0, Math.min(totalMS, ms));
    const { index, localMS, durationMS } = slideOffset(elapsedMS);
    if (index !== currentIndex) mountSlide(index);
    updateProgress(index, localMS, durationMS);
  }

  function jumpToSlide(idx) {
    const clamped = Math.max(0, Math.min(slides.length - 1, idx));
    let target = 0;
    for (let i = 0; i < clamped; i += 1) target += durations[i];
    seek(target);
    syncAudioPlayback();
  }

  function step(deltaMS) {
    if (!manualCapture) {
      manualCapture = true;
      playing = false;
      if (rafId) {
        cancelAnimationFrame(rafId);
        rafId = 0;
      }
      audio?.pause();
      updatePlayLabel();
    }
    seek(elapsedMS + Math.max(0, deltaMS));
    return state();
  }

  function state() {
    const info = slideOffset(elapsedMS);
    return { index: info.index, slideId: slides[info.index]?.id || '', elapsedMS, totalMS, playing };
  }

  function tick(ts) {
    if (manualCapture) {
      rafId = 0;
      return;
    }
    if (!lastFrameTS) lastFrameTS = ts;
    const dt = ts - lastFrameTS;
    lastFrameTS = ts;
    if (playing) {
      const sound = audio && !audio.paused && !audio.ended && !audio.error;
      elapsedMS = Math.min(totalMS, sound ? audio.currentTime * 1000 : elapsedMS + dt); // slides wait for the sound to load
      const { index, localMS, durationMS } = slideOffset(elapsedMS);
      if (index !== currentIndex) mountSlide(index);
      updateProgress(index, localMS, durationMS);
      if (elapsedMS >= totalMS) {
        playing = false;
        audio?.pause();
        updatePlayLabel();
      }
    }
    rafId = requestAnimationFrame(tick);
  }

  function togglePlay() {
    playing = !playing;
    if (playing) {
      manualCapture = false;
      if (elapsedMS >= totalMS) seek(0);
      lastFrameTS = 0;
      if (!rafId) rafId = requestAnimationFrame(tick);
    }
    syncAudioPlayback();
    updatePlayLabel();
  }

  prevBtn.addEventListener('click', () => jumpToSlide(currentIndex - 1));
  nextBtn.addEventListener('click', () => jumpToSlide(currentIndex + 1));
  playBtn.addEventListener('click', togglePlay);

  stage.addEventListener('click', (ev) => {
    const rect = stage.getBoundingClientRect();
    const x = ev.clientX - rect.left;
    if (x < rect.width * 0.32) jumpToSlide(currentIndex - 1);
    else if (x > rect.width * 0.68) jumpToSlide(currentIndex + 1);
    else togglePlay();
  });

  window.addEventListener('keydown', (ev) => {
    if (ev.altKey || ev.ctrlKey || ev.metaKey || ev.target.closest?.('input, textarea, select, [contenteditable]')) return;
    if (ev.key === 'ArrowLeft') jumpToSlide(currentIndex - 1);
    else if (ev.key === 'ArrowRight') jumpToSlide(currentIndex + 1);
    else if (ev.key === ' ' && !ev.target.closest?.('a, button, summary')) {
      ev.preventDefault();
      togglePlay();
    }
  });

  window.__kpmWrapped = { step, seek, state };
  window.__step = (ms) => step(ms);

  updatePlayLabel();
  seek(0);
  syncAudioPlayback();
  rafId = requestAnimationFrame(tick);
  window.addEventListener('pagehide', () => {
    cancelAnimationFrame(rafId);
    rafId = 0;
    audio?.pause();
  });
  window.addEventListener('pageshow', (ev) => {
    if (!ev.persisted || !playing) return;
    lastFrameTS = 0;
    rafId = requestAnimationFrame(tick);
    syncAudioPlayback();
  });
}

initWrapped();
