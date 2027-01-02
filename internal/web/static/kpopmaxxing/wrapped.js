import { tr } from '../ui.js';
import { renderPreset } from './slides/presets/index.js';

function readInlineDeck() {
  const node = document.getElementById('kpm-wrapped-data');
  if (!node) return null;
  try {
    return JSON.parse(node.textContent || 'null');
  } catch {
    return null;
  }
}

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

function preloadSlideImages(slide, cache) {
  if (!slide) return;
  for (const url of collectImageURLs(slide.payload)) {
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

  let deck = readInlineDeck();
  const deckUrl = root.dataset.deckUrl || stage.dataset.deckUrl;
  if (!deck && deckUrl) {
    const res = await fetch(deckUrl);
    if (res.ok) deck = await res.json();
  }
  if (!deck || !Array.isArray(deck.slides) || deck.slides.length === 0) return;

  const slides = deck.slides;
  const durations = slides.map((s) => Math.max(1000, Number(s.duration_ms) || 6500));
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

  const controls = root.querySelector('.kpm-controls');
  const prevBtn = controls?.querySelector('[data-prev]') || null;
  const playBtn = controls?.querySelector('[data-play]') || null;
  const nextBtn = controls?.querySelector('[data-next]') || null;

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
  }

  function updatePlayLabel() {
    if (!playBtn) return;
    playBtn.textContent = playing ? tr('Пауза', 'Pause', '일시정지') : tr('Играть', 'Play', '재생');
  }

  async function mountSlide(index) {
    const token = ++renderToken;
    const slide = slides[index];
    currentIndex = index;
    stage.dataset.mood = slide.mood || 'hype';
    preloadSlideImages(slide, imgCache);
    preloadSlideImages(slides[index + 1], imgCache);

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

    // Keep slide chrome and progress bar intact when custom slides call ctx.mount(node).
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
  }

  function syncAudioPlayback() {
    if (!audio) return;
    if (playing && !manualCapture) {
      audio.play?.().catch(() => {});
    } else {
      audio.pause();
    }
  }

  function seek(ms) {
    elapsedMS = Math.max(0, Math.min(totalMS, ms));
    const { index, localMS, durationMS } = slideOffset(elapsedMS);
    if (index !== currentIndex) mountSlide(index);
    updateProgress(index, localMS, durationMS);
    if (audio && Number.isFinite(audio.duration)) {
      audio.currentTime = Math.min(audio.duration, elapsedMS / 1000);
    }
  }

  function jumpToSlide(idx) {
    const clamped = Math.max(0, Math.min(slides.length - 1, idx));
    let target = 0;
    for (let i = 0; i < clamped; i += 1) target += durations[i];
    seek(target);
    syncAudioPlayback();
  }

  function step(deltaMS) {
    // Stop live rAF once manual capture takes over so frame timing never drifts.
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
      elapsedMS = Math.min(totalMS, elapsedMS + dt);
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

  prevBtn?.addEventListener('click', () => jumpToSlide(currentIndex - 1));
  nextBtn?.addEventListener('click', () => jumpToSlide(currentIndex + 1));
  playBtn?.addEventListener('click', togglePlay);

  stage.addEventListener('click', (ev) => {
    const rect = stage.getBoundingClientRect();
    const x = ev.clientX - rect.left;
    if (x < rect.width * 0.32) jumpToSlide(currentIndex - 1);
    else if (x > rect.width * 0.68) jumpToSlide(currentIndex + 1);
    else togglePlay();
  });

  window.addEventListener('keydown', (ev) => {
    if (ev.key === 'ArrowLeft') jumpToSlide(currentIndex - 1);
    else if (ev.key === 'ArrowRight') jumpToSlide(currentIndex + 1);
    else if (ev.key === ' ') {
      ev.preventDefault();
      togglePlay();
    }
  });

  // Deterministic hooks for headless 30 fps frame capture.
  window.__kpmWrapped = { step, seek, state };
  window.__step = (ms) => step(ms);

  updatePlayLabel();
  seek(0);
  rafId = requestAnimationFrame(tick);
  window.addEventListener('pagehide', () => {
    cancelAnimationFrame(rafId);
    audio?.pause();
  });
}

initWrapped();
