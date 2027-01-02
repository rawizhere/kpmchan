import { tr, pad, formatDuration, youtubeOrigin } from './ui.js';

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
  return { kind: 'youtube', id, provider: 'YouTube', start, src: youtubeOrigin() + '/embed/' + id + (start ? '?start=' + start : '') };
}

export function removePlayers(post) {
  for (const card of post.querySelectorAll('.player')) {
    covers.unobserve(card);
    const image = card.querySelector('.art img');
    if (image) URL.revokeObjectURL(image.src);
  }
}

function decodeBase64(b64) {
  if (typeof Uint8Array.fromBase64 === 'function') return Uint8Array.fromBase64(b64);
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return bytes;
}

async function loadCover(card) {
  try {
    const res = await fetch('/posts/player/' + card.dataset.key);
    if (!res.ok) return;
    const { title, cover, author, video, duration } = await res.json();
    if (card.classList.contains('x') || card.classList.contains('imgur')) {
      card.querySelector('button').dataset.preview = video || '';
      const by = card.querySelector('small');
      by.textContent = (card.classList.contains('imgur') ? 'Imgur' : 'X · ' + author);
      if (duration) by.textContent += ' · ' + formatDuration(duration);
      if (video) {
        card.dataset.video = video;
        card.querySelector('button').title = tr('Открыть видео', 'Open video', '영상 열기');
      }
    }
    if (title) card.querySelector('strong').textContent = title;
    if (!cover || !card.isConnected) return;
    const image = new Image();
    image.alt = '';
    const blobURL = URL.createObjectURL(new Blob([decodeBase64(cover)], { type: 'image/jpeg' }));
    image.src = blobURL;
    const reusedByPreview = 'preview' in card.querySelector('button').dataset;
    if (!reusedByPreview) image.onload = image.onerror = () => URL.revokeObjectURL(blobURL);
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
    toggle.title = tr('Открыть плеер', 'Open player', '플레이어 열기');
    const art = document.createElement('span');
    art.className = 'art';
    const label = document.createElement('span');
    const name = document.createElement('strong');
    name.textContent = {
      x: tr('Пост в X', 'Post on X', 'X 게시물'),
      imgur: 'Imgur',
      youtube: tr('Видео', 'Video', '영상'),
      track: tr('Трек', 'Track', '트랙'),
      playlist: tr('Плейлист', 'Playlist', '재생목록'),
      album: tr('Альбом', 'Album', '앨범'),
    }[media.kind];
    const by = document.createElement('small');
    by.textContent = media.provider;
    if (media.kind === 'x') toggle.title = tr('Открыть пост в X', 'Open post on X', 'X 게시물 열기');
    if (media.kind === 'imgur') toggle.title = tr('Открыть Imgur', 'Open Imgur', 'Imgur 열기');
    if (media.start) by.textContent += tr(' · с ', ' · from ', ' · 시작 ') + Math.floor(media.start / 60) + ':' + pad(media.start % 60);
    label.append(name, by);
    toggle.append(art, label);
    link.title = link.href;
    link.setAttribute('aria-label', tr('Открыть в ', 'Open on ', '다음에서 열기: ') + media.provider);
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
      toggle.title = current ? tr('Открыть плеер', 'Open player', '플레이어 열기') : tr('Закрыть плеер', 'Close player', '플레이어 닫기');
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
