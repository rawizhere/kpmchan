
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

function resolveColor(name, palette) {
  return palette[name] || PALETTE[name] || name;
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
        ctx.fillStyle = palette.acc;
        ctx.fillText(last, leftX + headW, startY);
        return;
      }
    }
    ctx.fillText(line, anchorX, startY + idx * lineH, Math.max(8, w));
  });
  ctx.restore();
}

// renderPoster draws at the size of the canvas that it leaves, because phones refuse a canvas of the whole 6000 by 3000 plan.
export function renderPoster(canvas, plan, state = {}, assets = {}, crops = {}, maxSide = 2048) {
  const ctx = canvas.getContext('2d');
  const palette = { ...PALETTE, ...plan.themes?.find((theme) => theme.slug === state.theme) };
  const { width, height } = plan.canvas;
  const scale = Math.min(1, maxSide / Math.max(width, height));
  canvas.width = Math.round(width * scale);
  canvas.height = Math.round(height * scale);
  ctx.scale(scale, scale);
  ctx.imageSmoothingQuality = 'high';
  ctx.fillStyle = palette.bg;
  ctx.fillRect(0, 0, width, height);

  for (const el of plan.elements) {
    if (el.if && !el.if.some((id) => state[id]?.trim())) continue;
    const [x, y, w, h] = el.r;
    if (el.k === 'text') {
      drawTextElement(ctx, el, state, palette);
      continue;
    }
    ctx.fillStyle = resolveColor(el.c || 'card', palette);
    if (el.k === 'line') {
      ctx.fillRect(x, y, w, Math.max(1, h));
      continue;
    }
    roundRectPath(ctx, x, y, w, h, el.rad);
    ctx.fill();
    if (el.k === 'img' && assets[el.id]) drawCoverImage(ctx, assets[el.id], el.r, el.rad, Boolean(el.narrow), crops[el.id]);
  }
}

export function exportPoster(plan, state, assets, crops) {
  const canvas = document.createElement('canvas');
  renderPoster(canvas, plan, state, assets, crops, 4096);
  const encode = (type) => new Promise((resolve) => { canvas.toBlob(resolve, type, 0.9); });
  return encode('image/webp').then(async (webp) => {
    const blob = webp?.type === 'image/webp' ? webp : await encode('image/jpeg'); // Safari cannot write WebP and gives a huge PNG instead
    if (!blob) throw new Error('Poster export failed');
    return blob;
  });
}

// postForm waits and repeats, because the server takes about one write a second from one visitor.
export async function postForm(url, body) {
  for (let attempt = 0; ; attempt += 1) {
    const res = await fetch(url, { method: 'POST', headers: { Accept: 'application/json' }, body });
    if (res.status !== 429 || attempt === 5) return res;
    await new Promise((resolve) => { setTimeout(resolve, 2000); });
  }
}
