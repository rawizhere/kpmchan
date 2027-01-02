import { tr } from '../../../../ui.js';
import { pctOf } from './model.js';

const h = (tag, cls, ...kids) => {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  n.append(...kids.flat().filter((k) => k != null && k !== false && k !== ''));
  return n;
};
const plural = (n, one, few, many) => (n % 10 === 1 && n % 100 !== 11 ? one : n % 10 >= 2 && n % 10 <= 4 && (n % 100 < 10 || n % 100 >= 20) ? few : many);
const ordinal = (g) => g + ({ 1: 'st', 2: 'nd', 3: 'rd' }[g] || 'th');
const GENS = (g) => tr(`${ordinal(g)} gen`, `${ordinal(g)} gen`, `${g}세대`);
const IMG_TIMEOUT_MS = 15000;
const retryImg = (img, gaveUp) => {
  const original = img.dataset.src;
  let tries = 0,
    timer,
    url;
  img.startTimeout = () => {
    clearTimeout(timer);
    timer = setTimeout(img.onerror, IMG_TIMEOUT_MS);
  };
  img.addEventListener('load', () => clearTimeout(timer));
  img.onerror = () => {
    clearTimeout(timer);
    url ??= original; // a picture without a JPEG thumbnail falls back to the original
    const thumb = img.src.includes('/thumb/');
    img.removeAttribute('src'); // drops the request that hangs
    if (thumb) {
      img.src = url;
      img.startTimeout();
      return;
    }
    if (++tries > 2) return gaveUp();
    setTimeout(() => {
      img.src = url + (url.includes('?') ? '&' : '?') + 'retry=' + tries;
      img.startTimeout();
    }, 1500 * tries);
  };
  return img;
};
const SVG = 'http://www.w3.org/2000/svg';
const svg = (tag, attrs, ...kids) => {
  const n = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v);
  n.append(...kids);
  return n;
};
const pic = (src, name) => {
  if (!src) return h('div', 'ph', name && h('span', '', name));
  const i = h('img');
  i.dataset.src = src;
  i.alt = '';
  i.decoding = 'async';
  return retryImg(i, () => {
    const p = h('div', 'ph', name && h('span', '', name));
    p.className = (i.className + ' ph').trim();
    i.replaceWith(p);
  });
};
const votes = (n) => tr(`${n} ${plural(n, 'голос', 'голоса', 'голосов')}`, `${n} ${n === 1 ? 'vote' : 'votes'}`, `${n}표`);
const votesEach = (n) => tr(`по ${n} ${plural(n, 'голосу', 'голоса', 'голосов')}`, `${n} ${n === 1 ? 'vote' : 'votes'} each`, `각 ${n}표`);
const rise = (el, d) => {
  el.classList.add('rise');
  el.style.setProperty('--d', d);
  return el;
};
const set = (n, vars) => {
  for (const [k, v] of Object.entries(vars)) n.style.setProperty(k, v);
  return n;
};
const label = (t) => (t.artist ? `${t.artist} · ${t.name}` : t.name);
// Thumbnails are 400 px on the longer side. A 7% upscale does not show.
const THUMB = 428;
// Full-frame photos load the original, the rest a thumbnail when it covers their largest animated size on this screen.
const load = (m) => {
  const src = m.dataset.src;
  m.removeAttribute('data-src');
  m.startTimeout?.();
  const r = m.getBoundingClientRect(),
    zoom = Number(m.dataset.zoom || 1);
  const px = m.hasAttribute('data-px')
    ? Math.max(+m.dataset.px, Math.min(m.offsetWidth, m.offsetHeight) * zoom, Math.min(r.width, r.height) * zoom)
    : Math.max(m.offsetWidth * zoom, m.offsetHeight * zoom, r.width * zoom, r.height * zoom);
  const small = px && px * devicePixelRatio <= THUMB && !m.hasAttribute('data-original');
  m.src = small ? src.replace(/^\/media\/(\w+)\.\w+$/, '/thumb/$1.jpg') : src;
};
// Parts shared by the slides
const head = (kicker, title) => [rise(h('p', 'kicker', kicker), 0), rise(h('h2', 'big', title), 1)];
const th = (src, name, cls = 'th') => {
  const p = pic(src, name);
  p.classList.add(...cls.split(' '));
  return p;
};
// A short screen can hide a ranking row before preload measures its 42px thumbnail.
const rowThumb = (src, round = false) => {
  const image = th(src, '', round ? 'th r' : 'th');
  image.dataset.px = 42;
  return image;
};
// A voter's picture, or a circle with the initial in one of Telegram's nick colours
const NICK_COLOURS = ['#e17076', '#eda86c', '#a695e7', '#7bc862', '#6ec9cb', '#65aadd', '#ee7aae'];
const nickColour = (s) => NICK_COLOURS[[...s].reduce((a, c) => a + c.codePointAt(0), 0) % NICK_COLOURS.length];
const avatar = ({ people }, nick, cls) =>
  people[nick]?.img ? th(people[nick].img, '', cls) : set(h('div', cls + ' initial', [...nick][0].toUpperCase()), { background: nickColour(nick) });
const nm = (main, sub, bar) => h('div', 'nm', h('strong', '', main), sub && h('span', '', sub), bar);
const meter = (v, max) => {
  const b = h('i', 'bar', h('i'));
  b.firstChild.style.width = pctOf(v, max) + '%';
  return b;
};
// The list stretches to the slide bottom, so rows spread out instead of leaving a gap.
const rows = (items, row, d = 3) => rise(h('ol', 'rows', ...items.map(row)), d);
const ring = (p, inner) => {
  const r = h('div', 'ring', inner);
  r.style.setProperty('--p', p);
  return r;
};
// A tie shows both faces, half and half
const faces2 = (l) => (l.length > 1 ? h('div', 'two', ...l.map((t) => pic(t.img, t.name))) : pic(l[0].img, l[0].name));

export { GENS, avatar, faces2, h, head, label, load, meter, nickColour, nm, pic, plural, retryImg, ring, rise, rowThumb, rows, set, svg, th, votes, votesEach };
