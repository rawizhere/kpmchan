import { tr, openDialog } from './ui.js';

export function resume(media) {
  const key = 'position:' + media.src;
  try {
    const time = Number(sessionStorage.getItem(key));
    if (time > 0 && time < media.duration) media.currentTime = time;
  } catch {
    return;
  }
  const save = () => {
    try {
      if (media.ended) sessionStorage.removeItem(key);
      else sessionStorage.setItem(key, String(media.currentTime));
    } catch {
      // Playback still works when storage is full.
    }
  };
  media.ontimeupdate = media.onpause = media.onended = save;
}

let closePreview;

export function preview(target) {
  if (!target.matches(':hover') || document.querySelector('dialog.viewer')) return;
  closePreview?.();
  const thumb = target.querySelector('img');
  const video = target.dataset.expand === 'video' ? target.href : target.dataset.preview;
  const media = document.createElement(video ? 'video' : 'img');
  media.className = 'media-preview';
  const fit = (width, height) => {
    const scale = Math.min(1, innerWidth * 0.6 / width, innerHeight * 0.8 / height);
    media.style.width = `${width * scale}px`;
    media.style.height = `${height * scale}px`;
  };
  fit(Number(target.dataset.width) || thumb.naturalWidth || thumb.width, Number(target.dataset.height) || thumb.naturalHeight || thumb.height);
  const silent = document.createElement('p');
  silent.className = 'media-preview-silent';
  silent.textContent = tr('Браузер выключил звук. Нажмите пробел или кликните по странице.', 'The browser muted the sound. Press Space or click the page.', '브라우저가 소리를 음소거했습니다. 스페이스바를 누르거나 페이지를 클릭하세요.');
  const listeners = new AbortController();
  const { signal } = listeners;
  const close = closePreview = () => {
    if (closePreview === close) closePreview = undefined;
    listeners.abort();
    media.pause?.();
    media.remove();
    silent.remove();
  };
  target.addEventListener('pointerleave', close, { signal });
  target.addEventListener('click', close, { signal });
  addEventListener('blur', close, { signal });
  const closeIfTargetRemoved = () => { if (!target.isConnected) close(); };
  document.addEventListener('pointerover', closeIfTargetRemoved, { signal });
  media.onerror = close;
  if (video) {
    Object.assign(media, { poster: thumb.src, volume: 0.5, loop: true, playsInline: true });
    media.onloadedmetadata = () => fit(media.videoWidth || thumb.width, media.videoHeight || thumb.height);
  } else {
    media.onload = () => { if (!target.dataset.width) fit(media.naturalWidth, media.naturalHeight); };
    media.style.backgroundImage = `url("${thumb.src}")`;
  }
  media.src = video || target.href || thumb.src;
  document.body.append(media);
  // Browsers refuse sound until the visitor has clicked somewhere on the page.
  if (video) media.play().catch((error) => {
    if (signal.aborted || error.name !== 'NotAllowedError') return;
    media.muted = true;
    media.play().catch(() => {});
    document.body.append(silent);
    const unmute = (event) => {
      if (navigator.userActivation?.hasBeenActive === false) return;
      if (event.key === ' ') event.preventDefault();
      media.muted = false;
      silent.remove();
    };
    addEventListener('keydown', unmute, { signal });
    addEventListener('pointerdown', unmute, { signal });
  });
}

function mediaFor(link) {
  const video = link.dataset.expand === 'video';
  const media = document.createElement(video ? 'video' : 'img');
  if (video) {
    Object.assign(media, { controls: true, autoplay: true, loop: true, playsInline: true });
    media.onloadedmetadata = () => resume(media);
  } else media.alt = link.closest('figure').querySelector('figcaption a').textContent;
  media.src = link.href;
  return media;
}

export function expand(link) {
  // A second click can come while this module is still loading.
  if (document.querySelector('dialog.viewer')) return;
  const links = [...document.querySelectorAll('main a[data-expand]')].filter(a => !a.closest('[hidden]'));
  if (!links.includes(link)) links.unshift(link);
  let index = links.indexOf(link);
  let media;
  let angle = 0;
  const source = document.createElement('a');
  source.target = '_blank';
  source.textContent = tr('Оригинал ↗', 'Original ↗', '원본 ↗');
  const viewer = openDialog(tr('Просмотр файла', 'File viewer', '파일 뷰어'), source);
  if ('closedBy' in viewer) viewer.closedBy = 'any';
  viewer.className = 'viewer';
  viewer.tabIndex = -1;
  const closeBtn = viewer.querySelector('.dismiss');
  closeBtn.textContent = '×';
  closeBtn.title = tr('Закрыть', 'Close', '닫기');
  closeBtn.setAttribute('aria-label', tr('Закрыть', 'Close', '닫기'));
  const pos = document.createElement('span');
  pos.className = 'viewer-count';
  pos.hidden = links.length < 2;
  source.after(pos);
  const observer = new ResizeObserver(fit);
  function show(next) {
    if (!links[next]) return;
    index = next;
    observer.disconnect();
    media?.pause?.();
    media?.remove();
    media = mediaFor(links[index]);
    angle = 0;
    observer.observe(media);
    source.href = links[index].href;
    pos.textContent = `${index + 1} / ${links.length}`;
    viewer.append(media);
    back.disabled = !index;
    forward.disabled = index === links.length - 1;
    // A disabled button keeps the focus and swallows the arrow keys.
    if (document.activeElement?.disabled) viewer.focus();
  }
  function fit() {
    const turned = angle % 180 !== 0;
    media.classList.toggle('turned', turned);
    media.style.rotate = `${angle}deg`;
    // Rotation leaves the layout box as it was, so the margins swap its sides.
    const { width, height } = getComputedStyle(media);
    const gap = turned ? (parseFloat(width) - parseFloat(height)) / 2 : 0;
    media.style.margin = `${gap}px ${-gap}px`;
  }
  function addButton(glyph, label, action) {
    const button = document.createElement('button');
    button.textContent = glyph;
    button.title = label;
    button.setAttribute('aria-label', label);
    button.onclick = action;
    closeBtn.before(button);
    return button;
  }
  const back = addButton('‹', tr('Назад', 'Previous', '이전'), () => show(index - 1));
  const forward = addButton('›', tr('Дальше', 'Next', '다음'), () => show(index + 1));
  addButton('↻', tr('Повернуть', 'Rotate', '회전'), () => {
    angle = (angle + 90) % 360;
    fit();
  });
  back.hidden = forward.hidden = links.length < 2;
  viewer.addEventListener('click', (event) => {
    if (!event.target.closest('button, a, video, audio')) viewer.close();
  });
  viewer.addEventListener('close', () => {
    observer.disconnect();
    media.pause?.();
  });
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
