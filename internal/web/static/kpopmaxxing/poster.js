
const PALETTE = {
  bg: '#14171b',
  card: '#1e242d',
  fg: '#f1f4f8',
  muted: '#98a2ae',
  acc: '#f094b6',
  shade: 'rgba(12, 15, 20, 0.72)',
  white: '#ffffff',
};

const FONT_STACK = '"Google Sans", system-ui, sans-serif';

function roundRectPath(ctx, x, y, w, h, rad) {
  const [tl = 0, tr = 0, br = 0, bl = 0] = Array.isArray(rad) ? rad : [0, 0, 0, 0];
  const m = Math.min(w, h) / 2;
  const r1 = Math.max(0, Math.min(tl, m));
  const r2 = Math.max(0, Math.min(tr, m));
  const r3 = Math.max(0, Math.min(br, m));
  const r4 = Math.max(0, Math.min(bl, m));
  ctx.beginPath();
  ctx.moveTo(x + r1, y);
  ctx.lineTo(x + w - r2, y);
  ctx.quadraticCurveTo(x + w, y, x + w, y + r2);
  ctx.lineTo(x + w, y + h - r3);
  ctx.quadraticCurveTo(x + w, y + h, x + w - r3, y + h);
  ctx.lineTo(x + r4, y + h);
  ctx.quadraticCurveTo(x, y + h, x, y + h - r4);
  ctx.lineTo(x, y + r1);
  ctx.quadraticCurveTo(x, y, x + r1, y);
  ctx.closePath();
}

function resolvePalette(plan, state) {
  const themes = plan?.themes;
  const key = state?.theme;
  if (!themes || !key) return PALETTE;
  const theme = Array.isArray(themes)
    ? themes.find((t) => t && (t.slug === key || t.id === key))
    : themes[key];
  if (!theme || typeof theme !== 'object') return PALETTE;
  return { ...PALETTE, ...theme };
}

function resolveColor(name, palette = PALETTE) {
  return palette[name] || PALETTE[name] || name || palette.fg || PALETTE.fg;
}

function fontString(el) {
  const size = Math.max(8, el.s || 24);
  const weight = el.f === 'title' || el.f === 'head' || el.f === 'label' ? 700 : el.f === 'cap' ? 600 : 400;
  return `${weight} ${size}px ${FONT_STACK}`;
}

function narrowFitRect(rect, imgW, imgH) {
  const [x, y, w, h] = rect;
  if (imgW <= 0 || imgH <= 0 || w <= 0 || h <= 0) return rect;
  const clamped = Math.min(16 / 9, Math.max(9 / 16, imgW / imgH));
  const frameA = w / h;
  if (Math.abs(Math.log(clamped / frameA)) < 0.15) return rect;
  const fitW = clamped < frameA ? h * clamped : w;
  const fitH = clamped < frameA ? h : w / clamped;
  return [x + (w - fitW) / 2, y + (h - fitH) / 2, fitW, fitH];
}

export function loadImage(url) {
  return new Promise((resolve) => {
    const img = new Image();
    img.crossOrigin = 'anonymous';
    img.onload = () => resolve(img);
    img.onerror = () => resolve(null);
    img.src = url;
  });
}

// A crop has the picture size, the zoom and the offset in poster units. It is stale when the picture has another shape.
function cropRect(crop, [x, y, w, h], iw, ih) {
  if (!crop?.iw || !crop.ih || Math.abs((crop.iw * ih) / (crop.ih * iw) - 1) > 0.02) return null;
  const scale = Math.max(w / crop.iw, h / crop.ih) * (crop.z || 1);
  return [x + (crop.ox || 0), y + (crop.oy || 0), crop.iw * scale, crop.ih * scale];
}

function drawCoverImage(ctx, img, rect, rad, narrow, crop) {
  const box = narrow ? narrowFitRect(rect, img.naturalWidth || img.width, img.naturalHeight || img.height) : rect;
  const [x, y, w, h] = box;
  const iw = img.naturalWidth || img.width;
  const ih = img.naturalHeight || img.height;
  if (!iw || !ih) return;
  const scale = Math.max(w / iw, h / ih);
  const sw = w / scale;
  const sh = h / scale;
  const sx = (iw - sw) / 2;
  const sy = (ih - sh) / 2;
  ctx.save();
  roundRectPath(ctx, x, y, w, h, rad);
  ctx.clip();
  const placed = cropRect(crop, box, iw, ih);
  if (placed) ctx.drawImage(img, ...placed);
  else ctx.drawImage(img, sx, sy, sw, sh, x, y, w, h);
  ctx.restore();
}

function hasText(state, id) {
  const val = state?.[id];
  return typeof val === 'string' ? val.trim() !== '' : Boolean(val);
}

function wrapLines(ctx, text, maxW) {
  const words = String(text).split(/\s+/);
  const lines = [];
  let line = '';
  for (const word of words) {
    const next = line ? `${line} ${word}` : word;
    if (ctx.measureText(next).width <= maxW || !line) {
      line = next;
    } else {
      lines.push(line);
      line = word;
    }
  }
  if (line) lines.push(line);
  return lines;
}

function drawTextElement(ctx, el, state, palette) {
  const raw = el.ro ? el.t || '' : state?.[el.id] ?? el.t ?? '';
  const text = el.max && String(raw).length > el.max ? String(raw).slice(0, el.max) : String(raw);
  if (!text.trim()) return;
  const [x, y, w, h] = el.r;
  ctx.save();
  ctx.font = fontString(el);
  ctx.fillStyle = resolveColor(el.c, palette);
  ctx.textAlign = el.ha === 'center' ? 'center' : el.ha === 'right' ? 'right' : 'left';
  ctx.textBaseline = 'middle';
  const anchorX = el.ha === 'center' ? x + w / 2 : el.ha === 'right' ? x + w : x;
  const lines = el.wrap ? wrapLines(ctx, text, Math.max(8, w)) : [text];
  const lineH = (el.s || 24) * 1.18;
  const blockH = lines.length * lineH;
  const startY = el.va === 'top' ? y + lineH / 2 : el.va === 'bottom' ? y + h - blockH + lineH / 2 : y + (h - blockH) / 2 + lineH / 2;
  lines.forEach((line, idx) => {
    if (el.accLast && idx === 0 && lines.length === 1) {
      const parts = line.split(' ');
      if (parts.length > 1) {
        const last = parts.pop();
        const head = `${parts.join(' ')} `;
        const fullW = ctx.measureText(line).width;
        const headW = ctx.measureText(head).width;
        const leftX = el.ha === 'center' ? anchorX - fullW / 2 : el.ha === 'right' ? anchorX - fullW : anchorX;
        ctx.textAlign = 'left';
        ctx.fillStyle = resolveColor(el.c, palette);
        ctx.fillText(head, leftX, startY);
        ctx.fillStyle = palette.acc || PALETTE.acc;
        ctx.fillText(last, leftX + headW, startY);
        return;
      }
    }
    ctx.fillText(line, anchorX, startY + idx * lineH, Math.max(8, w));
  });
  ctx.restore();
}

export function renderPoster(canvas, plan, state = {}, assets = {}, crops = {}) {
  if (!canvas || !plan?.canvas) return;
  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  const palette = resolvePalette(plan, state);
  const cw = Math.max(1, Math.round(plan.canvas.width));
  const ch = Math.max(1, Math.round(plan.canvas.height));
  if (canvas.width !== cw) canvas.width = cw;
  if (canvas.height !== ch) canvas.height = ch;

  ctx.clearRect(0, 0, cw, ch);
  ctx.fillStyle = palette.bg || PALETTE.bg;
  ctx.fillRect(0, 0, cw, ch);

  const elements = Array.isArray(plan.elements) ? plan.elements : [];
  for (const el of elements) {
    if (!el?.r) continue;
    if (Array.isArray(el.if) && el.if.length > 0 && !el.if.some((dep) => hasText(state, dep))) continue;
    const [x, y, w, h] = el.r;
    if (el.k === 'box' || el.k === 'rect' || el.k === 'header' || el.k === 'footer') {
      ctx.save();
      ctx.fillStyle = resolveColor(el.c || 'card', palette);
      roundRectPath(ctx, x, y, w, h, el.rad);
      ctx.fill();
      ctx.restore();
    } else if (el.k === 'line') {
      ctx.save();
      ctx.fillStyle = resolveColor(el.c || 'muted', palette);
      ctx.fillRect(x, y, w, Math.max(1, h));
      ctx.restore();
    } else if (el.k === 'img' || el.k === 'slot' || el.k === 'avatar') {
      const img = assets[el.id] || assets[state?.[el.id]];
      ctx.save();
      ctx.fillStyle = palette.card || PALETTE.card;
      roundRectPath(ctx, x, y, w, h, el.rad);
      ctx.fill();
      ctx.restore();
      if (img && img.complete !== false) {
        drawCoverImage(ctx, img, el.r, el.rad, Boolean(el.narrow), crops?.[el.id]);
      }
    } else if (el.k === 'text') {
      drawTextElement(ctx, el, state, palette);
    }
  }
}

export function exportPoster(plan, state = {}, assets = {}, crops = {}, maxSide = 4096) {
  return new Promise((resolve, reject) => {
    if (!plan?.canvas) {
      reject(new Error('Missing layout plan'));
      return;
    }
    const rawW = Math.max(1, plan.canvas.width);
    const rawH = Math.max(1, plan.canvas.height);
    const scale = Math.min(1, maxSide / Math.max(rawW, rawH));
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.round(rawW * scale));
    canvas.height = Math.max(1, Math.round(rawH * scale));
    const ctx = canvas.getContext('2d');
    if (!ctx) {
      reject(new Error('Canvas unavailable'));
      return;
    }
    const work = document.createElement('canvas');
    renderPoster(work, plan, state, assets, crops);
    ctx.drawImage(work, 0, 0, canvas.width, canvas.height);
    const done = (blob) => {
      if (blob) resolve(blob);
      else reject(new Error('Poster export failed'));
    };
    canvas.toBlob((blob) => {
      if (blob?.type === 'image/webp') done(blob);
      else canvas.toBlob(done, 'image/jpeg', 0.9); // Safari cannot write WebP and gives a huge PNG instead
    }, 'image/webp', 0.9);
  });
}
