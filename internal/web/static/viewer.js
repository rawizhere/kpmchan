import { tr, openDialog } from './ui.js';

function mediaFor(link) {
  const video = link.dataset.expand === 'video';
  const media = document.createElement(video ? 'video' : 'img');
  if (video) Object.assign(media, { controls: true, autoplay: true, loop: true, playsInline: true });
  else media.alt = link.closest('figure').querySelector('figcaption a').textContent;
  media.src = link.href;
  return media;
}

export function expand(link) {
  // A second click can come while this module is still loading.
  if (document.querySelector('dialog.viewer')) return;
  const links = [...document.querySelectorAll('main a[data-expand]')];
  let index = links.indexOf(link);
  let media;
  const source = document.createElement('a');
  source.target = '_blank';
  source.textContent = tr('Оригинал ↗', 'Original ↗');
  const viewer = openDialog(tr('Просмотр файла', 'File viewer'), source);
  if ('closedBy' in viewer) viewer.closedBy = 'any';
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
