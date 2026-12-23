import { tr, pad } from './ui.js';

function mediaLink(link) {
  if (!link.dataset.media) return;
  const [kind, id] = link.dataset.media.split('/');
  if (kind === 'x' || kind === 'imgur') return { kind, id, provider: kind === 'x' ? 'X' : 'Imgur' };
  if (kind !== 'youtube') {
    return { kind, id, provider: 'Spotify', src: 'https://open.spotify.com/embed/' + kind + '/' + id };
  }
  const url = new URL(link.href);
  const time = url.searchParams.get('t') || url.searchParams.get('start') || new URLSearchParams(url.hash.slice(1)).get('t') || '';
  const match = time.match(/^(?:(\d{1,3})h)?(?:(\d{1,4})m)?(?:(\d{1,6})s?)?$/);
  const start = match ? Number(match[1] || 0) * 3600 + Number(match[2] || 0) * 60 + Number(match[3] || 0) : 0;
  return { kind: 'youtube', id, provider: 'YouTube', start, src: 'https://www.youtube-nocookie.com/embed/' + id + (start ? '?start=' + start : '') };
}

async function loadCover(card) {
  try {
    const res = await fetch('/posts/player/' + card.dataset.key);
    if (!res.ok) return;
    const { title, cover, author, video, duration } = await res.json();
    if (card.classList.contains('x') || card.classList.contains('imgur')) {
      const by = card.querySelector('small');
      by.textContent = (card.classList.contains('imgur') ? 'Imgur' : 'X · ' + author);
      if (duration) by.textContent += ' · ' + Math.floor(duration / 60) + ':' + pad(duration % 60);
      if (video) {
        card.dataset.video = video;
        card.querySelector('button').title = tr('Открыть видео', 'Open video');
      }
    }
    if (title) card.querySelector('strong').textContent = title;
    if (!cover) return;
    const image = new Image();
    image.alt = '';
    image.onload = image.onerror = () => URL.revokeObjectURL(image.src);
    image.src = URL.createObjectURL(new Blob([Uint8Array.from(atob(cover), c => c.charCodeAt(0))], { type: 'image/jpeg' }));
    card.querySelector('.art').append(image);
  } catch {
    // The original link stays available if the provider is offline.
  } finally {
    if ((card.classList.contains('x') || card.classList.contains('imgur')) && !card.dataset.video && !card.querySelector('.art img') && ['X', 'Imgur'].includes(card.querySelector('small').textContent)) {
      const link = card.querySelector('a');
      link.textContent = link.href;
      link.removeAttribute('aria-label');
      card.replaceWith(link);
    }
  }
}

const covers = new IntersectionObserver((entries, observer) => {
  for (const entry of entries) {
    if (!entry.isIntersecting) continue;
    observer.unobserve(entry.target);
    loadCover(entry.target);
  }
}, { rootMargin: '300px' });

export function addPlayers(container) {
  if (!document.body.hasAttribute('data-players')) return;
  for (const link of container.querySelectorAll('.body a[target="_blank"]')) {
    if (link.closest('.spoiler, .player')) continue;
    const media = mediaLink(link);
    if (!media) continue;
    const card = document.createElement('span');
    card.className = 'player ' + media.kind;
    card.dataset.key = media.kind + '/' + media.id;
    const toggle = document.createElement('button');
    toggle.type = 'button';
    toggle.setAttribute('aria-expanded', 'false');
    toggle.title = tr('Открыть плеер', 'Open player');
    const art = document.createElement('span');
    art.className = 'art';
    const label = document.createElement('span');
    const name = document.createElement('strong');
    name.textContent = {
      x: tr('Пост в X', 'Post on X'),
      imgur: 'Imgur',
      youtube: tr('Видео', 'Video'),
      track: tr('Трек', 'Track'),
      playlist: tr('Плейлист', 'Playlist'),
      album: tr('Альбом', 'Album'),
    }[media.kind];
    const by = document.createElement('small');
    by.textContent = media.provider;
    if (media.kind === 'x') toggle.title = tr('Открыть пост в X', 'Open post on X');
    if (media.kind === 'imgur') toggle.title = tr('Открыть Imgur', 'Open Imgur');
    if (media.start) by.textContent += tr(' · с ', ' · from ') + Math.floor(media.start / 60) + ':' + pad(media.start % 60);
    label.append(name, by);
    toggle.append(art, label);
    link.title = link.href;
    link.setAttribute('aria-label', tr('Открыть в ', 'Open on ') + media.provider);
    link.textContent = '↗';
    link.replaceWith(card);
    card.append(toggle, link);
    covers.observe(card);
    toggle.onclick = () => {
      if ((media.kind === 'x' || media.kind === 'imgur') && !card.dataset.video) {
        link.click();
        return;
      }
      const current = card.querySelector('iframe, video');
      toggle.setAttribute('aria-expanded', String(!current));
      toggle.title = current ? tr('Открыть плеер', 'Open player') : tr('Закрыть плеер', 'Close player');
      if (current) {
        current.remove();
        return;
      }
      if (media.kind === 'x' || media.kind === 'imgur') {
        const video = document.createElement('video');
        video.controls = video.autoplay = video.playsInline = true;
        if (media.kind === 'imgur') video.loop = true;
        video.src = card.dataset.video;
        card.append(video);
        return;
      }
      const frame = document.createElement('iframe');
      frame.title = media.provider + ' · ' + name.textContent;
      frame.allow = 'encrypted-media; fullscreen; picture-in-picture; autoplay';
      frame.referrerPolicy = 'strict-origin-when-cross-origin';
      frame.src = media.src;
      card.append(frame);
    };
  }
}
