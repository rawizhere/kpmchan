import { tr } from '../../../ui.js';

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = String(text);
  return node;
}

function reveal(node, delayMS) {
  node.animate?.(
    [
      { opacity: 0, transform: 'translateY(12px)' },
      { opacity: 1, transform: 'translateY(0)' },
    ],
    { duration: 320, delay: Math.max(0, delayMS), easing: 'cubic-bezier(0.22, 1, 0.36, 1)', fill: 'both' },
  );
  return node;
}

// cueDelay splits the entries into groups: the first shows at once, and each sub-cue of the cue sheet reveals the next one.
function cueDelay(ctx, idx, count) {
  const cues = ctx?.subCues || [];
  const groups = cues.length + 1;
  const group = Math.floor((idx * groups) / count);
  return (group > 0 ? cues[group - 1] : 0) + (idx - Math.ceil((group * count) / groups)) * 90;
}

function itemsOf(payload) {
  if (Array.isArray(payload?.top)) return payload.top;
  if (Array.isArray(payload?.items)) return payload.items;
  return [];
}

function imgNode(src, className, alt) {
  const img = el('img', className);
  img.src = src;
  img.alt = alt || '';
  img.loading = 'eager';
  return img;
}

function labelFor(item) {
  if (!item) return '';
  return item.artist ? `${item.artist} — ${item.name || ''}` : item.name || item.label || '';
}

function pointsText(item) {
  const pts = item?.points ?? item?.score ?? item?.votes ?? 0;
  return item?.caption || item?.idol || String(pts || '');
}

function barRow(ctx, item, idx, count, maxVal) {
  const row = el('div', 'kpm-p-row');
  const pic = item.img || item.photo;
  if (pic) row.append(imgNode(pic, 'kpm-p-thumb', item.name));
  const wrap = el('div', 'kpm-p-bar-wrap');
  wrap.append(el('div', 'kpm-p-name', labelFor(item)));
  if (item.sub) wrap.append(el('div', 'kpm-p-label', item.sub));
  const track = el('div', 'kpm-p-bar-track');
  const fill = el('div', 'kpm-p-bar-fill');
  const pct = maxVal > 0 ? Math.max(4, Math.round(((item.points ?? item.score ?? item.votes ?? 0) / maxVal) * 100)) : 0;
  fill.style.setProperty('--bar', `${pct}%`);
  track.append(fill);
  wrap.append(track);
  row.append(wrap, el('div', 'kpm-p-sub', pointsText(item)));
  return reveal(row, cueDelay(ctx, idx, count));
}

function renderGrid6(ctx, payload) {
  const grid = el('div', 'kpm-p-grid6');
  itemsOf(payload).slice(0, 6).forEach((item, idx, all) => {
    const tile = el('div', 'kpm-p-tile');
    const pic = item.img || item.photo;
    if (pic) tile.append(imgNode(pic, 'kpm-p-img', item.name));
    tile.append(el('div', 'kpm-p-name', labelFor(item)));
    tile.append(el('div', 'kpm-p-sub', pointsText(item)));
    grid.append(reveal(tile, cueDelay(ctx, idx, all.length)));
  });
  ctx.root.append(grid);
}

function renderVinyl(ctx, payload) {
  const [first, ...rest] = itemsOf(payload);
  const wrap = el('div', 'kpm-p-vinyl');
  if (first) {
    const pic = first.img || first.photo;
    if (pic) {
      const disc = imgNode(pic, 'kpm-p-disc', first.name);
      disc.animate?.([{ transform: 'rotate(0deg)' }, { transform: 'rotate(360deg)' }], { duration: 18000, iterations: Infinity });
      wrap.append(disc);
    }
    wrap.append(reveal(el('div', 'kpm-p-name', labelFor(first)), 0));
    wrap.append(reveal(el('div', 'kpm-p-sub', pointsText(first)), 80));
  }
  rest.slice(0, 2).forEach((item, idx, all) => wrap.append(barRow(ctx, item, idx + 1, all.length + 1, first?.points || 1)));
  ctx.root.append(wrap);
}

function renderSideHero(ctx, payload) {
  const [first, ...rest] = itemsOf(payload);
  const wrap = el('div', 'kpm-p-hero');
  if (first) {
    const row = el('div', 'kpm-p-row');
    const pic = first.img || first.photo;
    if (pic) row.append(imgNode(pic, 'kpm-p-thumb', first.name));
    const info = el('div', 'kpm-p-bar-wrap');
    info.append(el('div', 'kpm-p-name', labelFor(first)));
    info.append(el('div', 'kpm-p-sub', pointsText(first)));
    row.append(info);
    wrap.append(reveal(row, 0));
  }
  const maxVal = first?.points || first?.score || 1;
  rest.slice(0, 5).forEach((item, idx, all) => wrap.append(barRow(ctx, item, idx + 1, all.length + 1, maxVal)));
  ctx.root.append(wrap);
}

function renderHeroBars(ctx, payload) {
  const [first, ...rest] = itemsOf(payload);
  const wrap = el('div', 'kpm-p-hero');
  if (first) {
    const pic = first.img || first.photo;
    if (pic) wrap.append(reveal(imgNode(pic, 'kpm-p-hero-img', first.name), 0));
    wrap.append(reveal(el('div', 'kpm-p-name', labelFor(first)), 60));
  }
  const maxVal = first?.points || first?.score || 1;
  rest.slice(0, 4).forEach((item, idx, all) => wrap.append(barRow(ctx, item, idx + 1, all.length + 1, maxVal)));
  ctx.root.append(wrap);
}

function renderPodium(ctx, payload) {
  const items = itemsOf(payload);
  const order = [1, 0, 2];
  const podium = el('div', 'kpm-p-podium');
  order.forEach((slotIdx) => {
    const item = items[slotIdx];
    if (!item) return;
    const step = el('div', 'kpm-p-step');
    step.dataset.rank = String(slotIdx + 1);
    const pic = item.img || item.photo;
    if (pic) step.append(imgNode(pic, 'kpm-p-thumb', item.name));
    step.append(el('div', 'kpm-p-label', `#${slotIdx + 1}`));
    step.append(el('div', 'kpm-p-name', labelFor(item)));
    step.append(el('div', 'kpm-p-sub', pointsText(item)));
    podium.append(reveal(step, cueDelay(ctx, 2 - slotIdx, 3)));
  });
  ctx.root.append(podium);
}

function renderBarsList(ctx, payload) {
  const items = itemsOf(payload).slice(0, 6);
  const maxVal = Math.max(1, ...items.map((x) => x.points ?? x.score ?? x.votes ?? 0));
  items.forEach((item, idx) => ctx.root.append(barRow(ctx, item, idx, items.length, maxVal)));
}

// renderRings shows what share of the points each entry got.
function renderRings(ctx, payload) {
  const items = itemsOf(payload).slice(0, 6);
  const total = Math.max(1, items.reduce((acc, x) => acc + (x.points ?? 0), 0));
  const grid = el('div', 'kpm-p-grid6');
  items.forEach((item, idx) => {
    const share = Math.round((100 * (item.points ?? 0)) / total);
    const tile = el('div', 'kpm-p-tile');
    const ring = el('div', 'kpm-p-ring', `${share}%`);
    ring.style.setProperty('--share', `${share}%`);
    tile.append(ring, el('div', 'kpm-p-name', labelFor(item)));
    grid.append(reveal(tile, cueDelay(ctx, idx, items.length)));
  });
  ctx.root.append(grid);
}

function renderHeroIdol(ctx, payload) {
  const winner = payload?.winner || itemsOf(payload)[0];
  if (!winner) return;
  const wrap = el('div', 'kpm-p-hero');
  const pic = winner.img || winner.photo;
  if (pic) wrap.append(reveal(imgNode(pic, 'kpm-p-hero-img', winner.name), 0));
  wrap.append(reveal(el('div', 'kpm-p-big', winner.name || ''), 80));
  if (winner.group) wrap.append(reveal(el('div', 'kpm-p-sub', winner.group), cueDelay(ctx, 1, 3)));
  const facts = [winner.born, winner.height ? `${winner.height} cm` : '', winner.mbti, winner.country].filter(Boolean);
  if (facts.length) wrap.append(reveal(el('div', 'kpm-p-stat', facts.join(' · ')), cueDelay(ctx, 2, 3)));
  ctx.root.append(wrap);
}

function renderAgencies(ctx, payload) {
  const items = itemsOf(payload).slice(0, 6);
  const maxVal = Math.max(1, ...items.map((x) => x.points ?? 0));
  items.forEach((item, idx) => {
    const row = barRow(ctx, item, idx, items.length, maxVal);
    if (item.holding) row.title = item.holding;
    ctx.root.append(row);
  });
}

function renderGenerations(ctx, payload) {
  const items = itemsOf(payload);
  const maxVal = Math.max(1, ...items.map((x) => x.points ?? 0));
  items.forEach((item, idx) => {
    const labeled = { ...item, name: item.gen ? `${item.gen}G` : item.name || '' };
    ctx.root.append(barRow(ctx, labeled, idx, items.length, maxVal));
  });
}

function renderVersus(ctx, payload) {
  const [a, b] = itemsOf(payload);
  const grid = el('div', 'kpm-p-grid6');
  [a, b].filter(Boolean).forEach((item, idx, all) => {
    const card = el('div', 'kpm-p-tile');
    const pic = item.img || item.photo;
    if (pic) card.append(imgNode(pic, 'kpm-p-img', item.name));
    card.append(el('div', 'kpm-p-name', labelFor(item)));
    card.append(el('div', 'kpm-p-big', pointsText(item)));
    grid.append(reveal(card, cueDelay(ctx, idx, all.length)));
  });
  ctx.root.append(grid);
}

function renderNumbers(ctx, payload) {
  const grid = el('div', 'kpm-p-num-grid');
  const stats = [
    [payload?.forms ?? 0, tr('Анкет', 'Ballots', '투표 수')],
    [payload?.artists ?? 0, tr('Артистов', 'Artists', '아티스트')],
    [payload?.songs ?? 0, tr('Песен', 'Songs', '곡')],
  ];
  stats.forEach(([val, lbl], idx) => {
    const box = el('div', 'kpm-p-tile');
    box.append(el('div', 'kpm-p-big', String(val)));
    box.append(el('div', 'kpm-p-label', lbl));
    grid.append(reveal(box, cueDelay(ctx, idx, stats.length)));
  });
  ctx.root.append(grid);
}

function renderMatches(ctx, payload) {
  itemsOf(payload).slice(0, 6).forEach((item, idx, all) => {
    const pair = Array.isArray(item.pair) ? `${item.pair[0]} × ${item.pair[1]}` : labelFor(item);
    const row = el('div', 'kpm-p-row');
    const wrap = el('div', 'kpm-p-bar-wrap');
    wrap.append(el('div', 'kpm-p-name', pair));
    wrap.append(el('div', 'kpm-p-sub', tr('Совпадений', 'Shared', '공통 픽') + `: ${item.shared ?? 0}`));
    row.append(wrap, el('div', 'kpm-p-big', String(item.score ?? 0)));
    ctx.root.append(reveal(row, cueDelay(ctx, idx, all.length)));
  });
}

function renderSummary(ctx, payload) {
  const wrap = el('div', 'kpm-p-hero');
  if (payload?.artist_winner) {
    const card = el('div', 'kpm-p-stat');
    const info = el('div', 'kpm-p-bar-wrap');
    info.append(el('div', 'kpm-p-label', tr('Артист года', 'Artist of the Year', '올해의 아티스트')));
    info.append(el('div', 'kpm-p-big', payload.artist_winner.name || ''));
    card.append(info);
    wrap.append(reveal(card, cueDelay(ctx, 1, 3)));
  }
  if (payload?.song_winner) {
    const card = el('div', 'kpm-p-stat');
    const info = el('div', 'kpm-p-bar-wrap');
    info.append(el('div', 'kpm-p-label', tr('Песня года', 'Song of the Year', '올해의 노래')));
    info.append(el('div', 'kpm-p-name', labelFor(payload.song_winner)));
    card.append(info);
    wrap.append(reveal(card, cueDelay(ctx, 2, 3)));
  }
  ctx.root.append(wrap);
}

const PRESETS = {
  grid6: renderGrid6,
  vinyl: renderVinyl,
  sideHero: renderSideHero,
  heroBars: renderHeroBars,
  podium: renderPodium,
  rings: renderRings,
  board: renderBarsList,
  bias: renderBarsList,
  heroIdol: renderHeroIdol,
  agencies: renderAgencies,
  generations: renderGenerations,
  versus: renderVersus,
  numbers: renderNumbers,
  fans: renderBarsList,
  carry: renderBarsList,
  mainstream: renderBarsList,
  taste: renderBarsList,
  matches: renderMatches,
  summary: renderSummary,
};

export function renderPreset(name, ctx, payload) {
  const key = Object.hasOwn(PRESETS, name) ? name : 'podium';
  ctx?.root?.classList?.add(`kpm-preset-${key}`);
  PRESETS[key](ctx, payload || {});
}

export { PRESETS };
