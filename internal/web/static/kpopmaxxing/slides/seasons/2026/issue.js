import { tr } from '../../../../ui.js';
import { h, pic, plural, votes } from './lib.js';

// An idol named in two answers or more gets a page of her own, and every other look goes to the back page.
// When all the idols differ, the first looks fill the pages instead.
function outfitResults(entries) {
  const limit = 8,
    byIdol = new Map();
  for (const look of entries) {
    for (const name of look.people) {
      const key = name.toLowerCase();
      if (!byIdol.has(key)) byIdol.set(key, { name, looks: [] });
      byIdol.get(key).looks.push(look);
    }
  }
  const repeated = [...byIdol.values()]
    .filter((idol) => idol.looks.length > 1)
    .sort((a, b) => b.looks.length - a.looks.length)
    .slice(0, limit);
  const used = new Set(),
    pages = [];
  for (const { name, looks } of repeated) {
    const free = looks.filter((t) => !used.has(t));
    const look = free.find((t) => t.src && t.people.length === 1) || free.find((t) => t.src) || free[0] || looks[0]; // a photo of several idols can serve two pages
    used.add(look);
    pages.push({
      ...look,
      person: name,
      nicks: [look, ...looks.filter((t) => t !== look)].map((t) => t.nick),
      count: looks.reduce((sum, t) => sum + t.count, 0),
    });
  }
  if (!pages.length) {
    for (const look of entries.slice(0, limit)) {
      used.add(look);
      pages.push({ ...look, person: look.people[0], nicks: [look.nick] });
    }
  }
  const rest = entries.filter((t) => !used.has(t));
  const names = [...new Set([...pages.map((t) => t.person), ...[...byIdol.values()].map((t) => t.name)].filter(Boolean))].slice(0, limit);
  return { looks: pages, rest, names };
}

function fashionIssue(entries) {
  const { looks, rest, names } = outfitResults(entries),
    all = [...looks, ...rest];
  const W = 800,
    H = 1200,
    paper = '#fbfaf6',
    ink = '#161418',
    red = '#b30e2d';
  const face = '"Playfair Display", Georgia, serif',
    sans = 'Manrope, sans-serif';
  const iconsWordmark = new Path2D(`
    M0 3H51V5H37V123H51V125H0V123H14V5H0Z
    M137 2V44H135C132 18 118 2.5 101 2.5C80 2.5 75 28 75 64C75 104 83 125 105 125C123 125 135 109 138 87H141C137 114 123 128 103 128C73 128 50 102 50 65C50 26 75 0 101 0C118 0 122 8 129 8Q134 8 135 2Z
    M196 0C224 0 248 27 248 64S224 128 196 128S144 101 144 64S168 0 196 0Z
    M196 2.5C175 2.5 169 24 169 64S175 125.5 196 125.5S223 104 223 64S217 2.5 196 2.5Z
    M244 3H284L336 90V18Q336 5 321 5V3H353V5Q339 5 339 18V127H335L262 6V110Q262 123 278 123V125H244V123Q259 123 259 110V5H244Z
    M426 2V38H424C420 14 407 2.5 391 2.5C377 2.5 367 11 367 23C367 51 434 43 434 88C434 112 417 128 393 128C375 128 368 120 361 120Q356 120 355 126H353V84H355C360 111 374 125 394 125C410 125 421 116 421 101C421 70 355 79 355 35C355 15 371 0 391 0C408 0 414 8 420 8Q423 8 424 2Z
  `);
  function surface(width, height) {
    const canvas = h('canvas');
    canvas.width = width;
    canvas.height = height;
    return canvas.getContext('2d');
  }
  let density = 1;
  const screen = surface(W * 1.5, H * 1.4);
  screen.translate(W / 2, H / 5);
  const issue = h('div', 'issue', screen.canvas),
    stage = h('div', 'issue-stage', issue);
  const sources = h('div');
  sources.hidden = true;
  stage.append(sources);
  screen.canvas.setAttribute('role', 'img');
  const answers = [...looks, ...rest.map((t) => ({ ...t, nicks: [t.nick] }))].map((t) =>
    [t.caption, t.nicks.map((nick) => '@' + nick).join(', '), votes(t.count)].filter(Boolean).join(' — ')
  );
  screen.canvas.setAttribute('aria-label', ['ICONS', ...answers].join('. '));

  function measurePhoto(img) {
    const sample = surface(24, 36);
    sample.drawImage(img, 0, 0, 24, 36);
    const { data } = sample.getImageData(0, 0, 24, 36);
    function band(start, end) {
      let sum = 0,
        edges = 0,
        prev = 0;
      for (let i = start * 24; i < end * 24; i++) {
        const light = (data[4 * i] + 2 * data[4 * i + 1] + data[4 * i + 2]) / 4;
        if (i % 24) edges += Math.abs(light - prev);
        sum += light;
        prev = light;
      }
      return { light: sum / (24 * (end - start)), detail: edges / (23 * (end - start)) };
    }
    const ratio = img.naturalHeight / img.naturalWidth,
      top = band(0, 9),
      bottom = band(25, 36);
    const coverScore = Math.abs(1.5 - ratio) * 100 + top.detail + bottom.detail + top.light * 0.22 + bottom.light * 0.08;
    return { img, ratio, top, bottom, coverScore };
  }

  function flatplan() {
    const photos = [...new Set(looks.map((t) => t.photo).filter(Boolean))].sort((a, b) => a.coverScore - b.coverScore);
    const cover = photos[0],
      used = new Set();
    let last = 'cover';
    const pages = looks.map((look, k) => {
      const { photo, caption, person } = look;
      const named = person && person.length <= 18 && caption.toLowerCase().startsWith(person.toLowerCase()) && /^(?:\s|$)/.test(caption.slice(person.length));
      const lead = named ? caption.slice(0, person.length) : '';
      const copy = caption.slice(lead.length).trim();
      let layout = caption.length <= 18 || last === 'quote' ? 'type' : 'quote';
      if (photo) {
        const { ratio, top, bottom } = photo;
        const quiet = bottom.detail < 36;
        const fits = ratio >= 1.3 && ratio <= 1.77 && caption.length <= 56;
        if (ratio < 1.12) layout = last === 'wide' || caption.length > 110 ? 'plate' : 'wide';
        else if (used.has(photo)) layout = last === 'noir' ? 'plate' : 'noir';
        else if (fits && quiet && photo !== cover && last !== 'bleed') layout = 'bleed';
        else if (last !== 'folio' && caption.length <= 65 && (top.light > 125 || last === 'bleed') && photo !== cover) layout = 'folio';
        else layout = last === 'plate' ? 'noir' : 'plate';
        used.add(photo);
      }
      last = layout;
      return { ...look, layout, lead, copy, number: String(k + 1).padStart(2, '0') };
    });
    return [{ layout: 'cover', photo: cover, person: cover && looks.find((t) => t.photo === cover)?.person }, ...pages, { layout: 'end' }];
  }

  function printPage(g, page) {
    const { layout, photo, number, nicks, count, caption, lead, copy } = page;
    const rect = (x, y, w, height, color) => {
      g.fillStyle = color;
      g.fillRect(x, y, w, height);
    };
    const type = (size, style, spacing) => {
      g.font = style === 'sans' ? '700 ' + size + 'px ' + sans : (style === 'italic' ? 'italic ' : '') + '500 ' + size + 'px ' + face;
      g.letterSpacing = (spacing ?? (style === 'sans' ? 0 : -size * 0.036)) + 'px';
    };
    function label(text, x, y, size, color, max, style = 'sans', align = 'left', spacing) {
      type(size, style, spacing);
      g.textAlign = align;
      g.fillStyle = color;
      g.fillText(text, x, y, max);
    }
    function fitLine(text, max) {
      if (g.measureText(text).width <= max) return text;
      const chars = Array.from(text).slice(0, 40);
      while (chars.length && g.measureText(chars.join('') + '…').width > max) chars.pop();
      return chars.join('') + '…';
    }
    function masthead(x, y, width, color) {
      g.save();
      g.translate(x, y);
      g.scale(width / 434, width / 415);
      g.fillStyle = color;
      g.fill(iconsWordmark, 'evenodd');
      g.restore();
    }
    function photoBox(p, x, y, w, height, fill = false) {
      const width = (fill ? Math.max : Math.min)(w, height / p.ratio),
        tall = width * p.ratio;
      g.save();
      g.beginPath();
      g.rect(x, y, w, height);
      g.clip();
      g.imageSmoothingQuality = 'high';
      g.drawImage(p.img, x + (w - width) / 2, y + (height - tall) / 2, width, tall);
      g.restore();
    }
    function vignette() {
      const shade = g.createLinearGradient(0, 0, 0, H);
      shade.addColorStop(0, photo.top.light > 155 ? '#070207a8' : '#07020738');
      shade.addColorStop(0.33, '#07020700');
      shade.addColorStop(0.48, '#07020700');
      shade.addColorStop(0.74, photo.bottom.light > 130 ? '#0803088c' : '#08030856');
      shade.addColorStop(1, '#080308c9');
      rect(0, 0, W, H, shade);
    }
    const margin = 44,
      width = W - margin * 2;
    const cover = layout === 'cover',
      bleed = layout === 'bleed';
    const noir = layout === 'noir',
      quote = layout === 'quote';
    const fg = bleed || noir || quote ? paper : ink;
    rect(0, 0, W, H, noir ? ink : quote || cover ? red : paper);
    if (cover || bleed) {
      if (photo && (photo.ratio < 1.13 || photo.ratio > 2.05)) {
        photoBox(photo, 0, 332, W, 535);
      } else if (photo) {
        photoBox(photo, 0, 0, W, H, true);
        vignette();
      }
    }
    if (cover) {
      masthead(26, 28, 748, paper);
      label(tr('ИТОГИ ГОДА', 'YEAR IN REVIEW', '올해의 결산'), 33, 302, 23, paper, 300, 'sans', 'left', 4); // not the brand: the story header above already shows it
      label(tr('ЯНВАРЬ 2027', 'JANUARY 2027', '2027년 1월'), 767, 302, 23, paper, 284, 'sans', 'right', 3);
      const credits = names.filter((name) => name.toLowerCase() !== page.person?.toLowerCase());
      const feature =
        page.person ||
        tr(`${all.length} ${plural(all.length, 'образ', 'образа', 'образов')} года`, `${all.length} looks of the year`, `올해의 룩 ${all.length}`);
      const y = credits.length ? 1030 : 1110;
      if (!photo) label('2026', W / 2, 763, 330, paper, 728, 'serif', 'center');
      label(feature, W / 2, y, page.person ? 168 : 105, paper, 727, 'italic', 'center');
      if (credits.length) {
        type(35, 'sans');
        let list = credits.join('  ·  ');
        for (let n = credits.length - 1; n > 0 && g.measureText(list).width > width; n--)
          list = credits.slice(0, n).join('  ·  ') + tr(' и другие', ' and more', ' 외');
        label(list, W / 2, 1143, 35, paper, width, 'sans', 'center');
      }
      return;
    }
    if (layout === 'end') {
      rect(0, 0, W, H, red);
      const lineup = rest.length ? rest : looks,
        n = lineup.length;
      const columns = n > 12 ? 4 : n > 4 ? 3 : Math.ceil(n / 2),
        lines = Math.ceil(n / columns),
        height = rest.length ? 985 : 828;
      const shortName = (t) => t.people.join(', ') || t.caption.split(/\s*[(/@]\s*|\s+[-–—]\s+/)[0].trim();
      function portrait(look, x, y, w, h) {
        if (look.photo) {
          photoBox(look.photo, x, y, w, h, true);
          g.globalCompositeOperation = 'color';
          rect(x, y, w, h, '#888');
          g.globalCompositeOperation = 'multiply';
          rect(x, y, w, h, '#ed2340');
          g.globalCompositeOperation = 'screen';
          rect(x, y, w, h, '#22000a');
          g.globalCompositeOperation = 'source-over';
        } else rect(x, y, w, h, '#8a091f');
        const shade = g.createLinearGradient(0, y, 0, y + h);
        shade.addColorStop(0.35, '#21000900');
        shade.addColorStop(1, '#31000ef2');
        rect(x, y, w, h, shade);
        const center = x + w / 2,
          name = shortName(look),
          size = columns > 3 ? 31 : 40;
        type(size, 'italic');
        if (name) label(fitLine(name, (w - 14) * 1.15), center, y + h - 39, size, paper, w - 14, 'italic', 'center');
        type(22, 'sans');
        label(fitLine('@' + (look.nicks?.[0] || look.nick), (w - 14) * 1.1), center, y + h - 13, 22, paper, w - 14, 'sans', 'center');
      }
      for (let i = 0; i < lines; i++) {
        const from = Math.round((i * n) / lines),
          row = lineup.slice(from, Math.round(((i + 1) * n) / lines));
        const y = Math.round((i * height) / lines),
          tall = Math.round(((i + 1) * height) / lines) - y;
        row.forEach((look, j) => {
          const x = Math.round((j * W) / row.length);
          portrait(look, x, y, Math.round(((j + 1) * W) / row.length) - x, tall);
        });
      }
      const note = rest.length
        ? tr(`ЕЩЁ ${n} ${plural(n, 'ОБРАЗ', 'ОБРАЗА', 'ОБРАЗОВ')}`, `${n} MORE ${n === 1 ? 'LOOK' : 'LOOKS'}`, `그 외 룩 ${n}개`)
        : tr('ОБРАЗЫ', 'LOOKS', '룩');
      if (rest.length) {
        label(note, 40, 1108, 34, paper, 380, 'sans', 'left', 2);
        masthead(462, 1030, 300, paper);
      } else {
        label(note, 40, 890, 25, paper, 510, 'sans', 'left', 4);
        label('2026', 760, 890, 25, paper, 146, 'sans', 'right', 3);
        masthead(35, 935, 730, paper);
      }
      return;
    }

    function fitCaption(text, initial, maxHeight, style) {
      const words = text
        .trim()
        .replace(/\s+/g, ' ')
        .replace(/(^| )(в|во|с|со|у|к|на|из|за|по|о|от|для|и|а|не) (?=\S)/gi, '$1$2\u00a0')
        .split(' ');
      type(initial, style);
      const longest = Math.max(...words.map((word) => g.measureText(word).width));
      const start = Math.min(initial, Math.max(32, Math.floor((initial * width) / longest)));
      for (let size = start; ; size -= 3) {
        type(size, style);
        const lines = [],
          step = size * 1.09;
        for (let word of words) {
          if (!word) continue;
          const line = lines.at(-1);
          if (line && g.measureText(line + ' ' + word).width <= width) {
            lines[lines.length - 1] += ' ' + word;
            continue;
          }
          if (g.measureText(word).width > width) {
            let part = '';
            for (const ch of word) {
              if (g.measureText(part + ch).width > width) {
                lines.push(part);
                part = '';
              }
              part += ch;
            }
            word = part;
          }
          lines.push(word);
        }
        if (lines.length * step <= maxHeight || size <= 30) {
          const limit = Math.floor(maxHeight / step);
          if (lines.length > limit) {
            lines.length = limit;
            lines[limit - 1] = lines.at(-1).trimEnd() + '…';
          }
          for (let i = lines.length - 1; i > 0; i--) {
            let split;
            while (!/^(?:в|на|из|для)\u00a0/i.test(lines[i]) && (split = lines[i - 1].lastIndexOf(' ')) > 0) {
              const next = lines[i - 1].slice(split + 1) + ' ' + lines[i];
              if (g.measureText(next).width >= g.measureText(lines[i - 1]).width) break;
              lines[i] = next;
              lines[i - 1] = lines[i - 1].slice(0, split);
            }
          }
          return { lines, size, step, height: lines.length * step, style };
        }
      }
    }
    function paragraph(block, y, centered = false) {
      const { lines, step, size, style } = block;
      lines.forEach((line, i) => label(line, centered ? W / 2 : margin, y + (i + 0.8) * step, size, fg, width, style, centered ? 'center' : 'left'));
    }
    const folio = layout === 'folio',
      wide = layout === 'wide';
    const center = layout === 'plate';
    if (folio) {
      label(number, 37, 192, 212, red, 170, 'serif', 'left', -9);
    } else {
      if (!noir) masthead(margin, 43, 125, fg);
      label(number, W - margin, 84, 55, fg === ink ? red : fg, 140, 'italic', 'right');
    }
    if (quote || layout === 'type') {
      const text = fitCaption(caption || '@' + nicks[0], quote ? 110 : 160, 840, quote ? 'italic' : 'serif');
      paragraph(text, (H - text.height) / 2, !quote);
    } else {
      const size = lead ? 50 : bleed ? 76 : 66;
      const text = fitCaption(copy, size, caption.length > 110 ? 540 : 280, lead ? 'serif' : 'italic');
      const nameSize = bleed ? 161 : wide ? 152 : 122;
      const top = 1082 - text.height - (lead && !wide && !noir ? nameSize * 1.08 : 0);
      if (folio) photoBox(photo, 242, 48, 514, top - 75);
      if (center) photoBox(photo, margin, 112, width, top - 144);
      if (noir) {
        photoBox(photo, 0, 0, 590, top - 50);
        if (lead) {
          g.save();
          g.translate(749, top - 55);
          g.rotate(-Math.PI / 2);
          label(lead, 0, 0, 173, paper, top - 190, 'italic');
          g.restore();
        }
      }
      if (wide) {
        if (lead) label(lead, W / 2, 253, nameSize, ink, width, 'italic', 'center');
        const y = lead ? 303 : 119;
        photoBox(photo, 0, y, W, top - y - 28);
      }
      if (lead && !wide && !noir)
        label(
          lead,
          center ? W / 2 : margin,
          top + 0.8 * nameSize,
          nameSize,
          folio ? red : fg,
          width,
          bleed || folio ? 'italic' : 'serif',
          center ? 'center' : 'left'
        );
      paragraph(text, 1082 - text.height, center);
    }
    type(30, 'sans');
    let credit = (nicks.length > 1 ? '' : tr('Выбор ', 'Pick by ', '선택: ')) + nicks.map((nick) => '@' + nick).join(', ');
    if (g.measureText(credit).width > 510)
      credit = '@' + nicks[0] + (nicks.length > 1 ? tr(` и ещё ${nicks.length - 1}`, ` and ${nicks.length - 1} more`, ` 외 ${nicks.length - 1}명`) : '');
    label(fitLine(credit, 510), margin, 1152, 30, fg, 510);
    label(votes(count), W - margin, 1152, 30, fg, 180, 'sans', 'right');
  }

  function paintPaperBack(path, lip, radius) {
    const light = screen.createLinearGradient(lip - 108 - radius * 2.7, 0, lip, 0);
    light.addColorStop(0, '#ccc7c3');
    light.addColorStop(0.28, '#b8b1b0');
    light.addColorStop(0.55, '#d0cbc7');
    light.addColorStop(0.74, '#e5e1dc');
    light.addColorStop(0.84, '#d5d0ca');
    light.addColorStop(0.95, '#a59e9a');
    light.addColorStop(1, '#70696b');
    screen.fillStyle = light;
    screen.fill(path);
  }
  const verso = new Path2D();
  verso.rect(-W, 0, W, H);

  function curl(sheet, t) {
    const g = screen,
      angle = 0.34 * (1 - t),
      cos = Math.cos(angle),
      sin = Math.sin(angle);
    const reach = W * cos + H * sin,
      radius = W * 0.115 * Math.sin(Math.PI * t);
    const mid = reach * (1 - t),
      fold = mid - (Math.PI * radius) / 2,
      lip = fold + radius;
    const shade = g.createLinearGradient(lip * cos, lip * sin, (lip + 2.1 * radius + 8) * cos, (lip + 2.1 * radius + 8) * sin);
    shade.addColorStop(0, '#170c1aac');
    shade.addColorStop(0.32, '#170c1a47');
    shade.addColorStop(1, '#170c1a00');
    g.save();
    g.globalAlpha = Math.min(1, radius / 25);
    g.fillStyle = shade;
    g.fillRect(0, 0, W, H);
    g.restore();

    g.save();
    g.rotate(angle);
    g.save();
    g.beginPath();
    g.rect(0, -W, lip, W + H);
    g.clip();
    function drawFrontStrip(x, end, source, scale) {
      g.save();
      g.beginPath();
      g.rect(x, -W, end - x + 1.5, W + H);
      g.clip();
      g.translate(x, 0);
      g.scale(scale, 1);
      g.translate(-source, 0);
      g.rotate(-angle);
      g.drawImage(sheet, 0, 0, W, H);
      g.restore();
    }
    drawFrontStrip(0, fold, 0, 1);
    const steps = 10,
      arc = Math.PI / (2 * steps);
    for (let i = 0; i < steps; i++) {
      const x = fold + radius * Math.sin(i * arc),
        end = fold + radius * Math.sin((i + 1) * arc);
      drawFrontStrip(x, end, fold + i * arc * radius, (end - x) / (radius * arc));
    }
    g.restore();

    const back = new Path2D(),
      samples = [mid, reach];
    for (const corner of [W * cos, H * sin]) if (corner > mid) samples.push(corner);
    for (let i = 1; i <= steps; i++) samples.push(mid + i * arc * radius);
    const tip = mid + (radius * Math.PI) / 2;
    for (let i = 1; i < 8; i++) samples.push(tip + ((reach - tip) * i) / 8);
    samples.sort((a, b) => a - b);
    function traceBackEdge(across, along) {
      const x = across < tip ? fold + radius * Math.cos((across - mid) / radius) : 2 * mid - across;
      const depth = Math.sin((Math.min(1, (across - mid) / (radius * 2.4)) * Math.PI) / 2) * radius;
      const scale = 1 + depth / 2250;
      back.lineTo(lip + (x - lip) * scale, H / 2 + (along - H / 2) * scale);
    }
    for (const across of samples) traceBackEdge(across, Math.max((-across * sin) / cos, (across * cos - W) / sin));
    for (const across of samples.reverse()) traceBackEdge(across, Math.min((across * cos) / sin, (H - across * sin) / cos));
    back.closePath();
    g.save();
    g.shadowColor = 'rgba(24,12,22,' + 0.36 * Math.min(1, radius / 35) + ')';
    g.shadowBlur = density * radius * 0.55;
    g.shadowOffsetX = -density * radius * 0.07;
    g.shadowOffsetY = density * radius * 0.3;
    paintPaperBack(back, lip, radius);
    g.restore();
    g.strokeStyle = '#655c544d';
    g.lineWidth = Math.min(1.7, radius * 0.12);
    g.stroke(back);
    g.clip(back);
    const gloss = g.createLinearGradient(lip - 2.4 * radius, 0, lip, 0);
    gloss.addColorStop(0, '#43334100');
    gloss.addColorStop(0.24, '#4937472b');
    gloss.addColorStop(0.61, '#fffaf500');
    gloss.addColorStop(0.72, '#fffaf545');
    gloss.addColorStop(0.83, '#fffaf500');
    gloss.addColorStop(1, '#37293238');
    g.fillStyle = gloss;
    g.fillRect(lip - 2.4 * radius, -W, 2.4 * radius, W + H);
    g.restore();
  }

  const coverDelayMs = 180,
    firstLookMs = 2000,
    pageIntervalMs = 1800,
    turnMs = 720;
  const finalHoldMs = pageIntervalMs + (rest.length ? Math.min(6000, 1500 + 180 * rest.length) : 1700);
  const read = firstLookMs + (looks.length - 1) * pageIntervalMs + finalHoldMs;
  let plan,
    current = -1,
    lastTime,
    reduced,
    advance,
    front,
    previous,
    animated;
  const pages = [h('canvas'), h('canvas')]; // the page on top and the one turning: reused, since every new canvas costs memory an old iPhone frees late
  function render(index, busy) {
    const c = pages[0] === busy ? pages[1] : pages[0];
    c.width = W * density;
    c.height = H * density; // also clears it and resets the context
    const g = c.getContext('2d');
    g.scale(density, density);
    printPage(g, plan[index]);
    const edge = g.createLinearGradient(0, 0, W, 0);
    edge.addColorStop(0, '#20101573');
    edge.addColorStop(0.009, '#2b171326');
    edge.addColorStop(0.02, '#ffffff34');
    edge.addColorStop(0.05, '#ffffff00');
    edge.addColorStop(0.975, '#00000000');
    edge.addColorStop(1, '#130a1012');
    g.fillStyle = edge;
    g.fillRect(0, 0, W, H);
    return g.canvas;
  }
  function ramp(value) {
    const t = Math.max(0, Math.min(1, value));
    return t * t * (3 - 2 * t);
  }
  function paint(ms, still, willAdvance = true) {
    if (current >= 0 && lastTime === ms && reduced === still && advance === willAdvance) return;
    lastTime = ms;
    reduced = still;
    advance = willAdvance;
    const coverMs = ms - coverDelayMs;
    if (!still && coverMs <= 0) {
      current = -1;
      issue.style.opacity = 0;
      return;
    }
    const start = firstLookMs - (still ? 0 : turnMs);
    const page = ms < start ? 0 : Math.min(looks.length + 1, 1 + Math.floor((ms - start) / pageIntervalMs));
    const progress = (ms - start - (page - 1) * pageIntervalMs) / turnMs;
    const travel = ramp(progress);
    const moving = !still && page > 0 && (1 - travel) * W > 0.5;
    const shine = !still && page === 0 && ms < 1200;
    const exit = still || !willAdvance ? 0 : ramp(1 - (read - ms) / 220);
    if (page === current && !moving && !shine && !exit && !animated) return;
    animated = moving || shine || exit;
    const lift = shine ? (1 - Math.min(1, coverMs / 720)) ** 3 : 0;
    issue.style.transform =
      lift || exit
        ? `perspective(1000px) translateY(${7 * lift - 2 * exit}%) rotateX(${12 * lift}deg)
       rotate(${5 * lift - 1.4}deg) scale(${1 - 0.06 * lift - 0.025 * exit})`
        : '';
    issue.style.opacity = still ? 1 : Math.min(ramp(coverMs / 260), 1 - exit);
    issue.style.setProperty('--open', page === 0 ? 0 : page === 1 && moving ? ramp((progress - 0.61) / 0.32) : 1);
    if (page !== current) {
      plan ??= flatplan();
      previous = moving && current === page - 1 ? front : null;
      front = render(page, previous);
      current = page;
    }
    screen.clearRect(-W / 2, -H / 5, W * 1.5, H * 1.4);
    if (page > 1 || (page === 1 && !moving)) paintPaperBack(verso, 0, 0);
    screen.drawImage(front, 0, 0, W, H);
    if (moving) {
      previous ??= render(page - 1, front);
      if (progress === 0) screen.drawImage(previous, 0, 0, W, H);
      else curl(previous, travel);
    } else previous = null;
    if (shine) {
      const x = ((ms / 1200) * 2 - 0.7) * W;
      const light = screen.createLinearGradient(x, 0, x + 325, 128);
      light.addColorStop(0, '#fff0');
      light.addColorStop(0.54, '#ffffff20');
      light.addColorStop(1, '#fff0');
      screen.fillStyle = light;
      screen.fillRect(0, 0, W, H);
    }
  }
  function refresh() {
    plan = null;
    current = -1;
    if (lastTime != null) paint(lastTime, reduced, advance);
  }
  new ResizeObserver(([entry]) => {
    if (!entry.contentRect.width) return;
    const pixels = entry.devicePixelContentBoxSize?.[0]?.inlineSize || issue.getBoundingClientRect().width * devicePixelRatio;
    const scale = Math.max(1, Math.min(1.5, Math.ceil(pixels / 200) / 4));
    if (scale === density) return;
    density = scale;
    screen.canvas.width = W * 1.5 * density;
    screen.canvas.height = H * 1.4 * density;
    screen.scale(density, density);
    screen.translate(W / 2, H / 5);
    refresh();
  }).observe(issue);
  for (const src of new Set(all.map((t) => t.src).filter(Boolean))) {
    const image = pic(src);
    if (looks.some((t) => t.src === src))
      image.dataset.original = ''; // The magazine crops the source to fill an entire canvas.
    else image.dataset.px = 200;
    image.onload = () => {
      const photo = measurePhoto(image);
      for (const look of all) if (look.src === src) look.photo = photo;
      refresh();
    };
    sources.append(image);
  }
  // Canvas does not repaint when a Latin or Cyrillic web font finishes loading.
  Promise.allSettled(['500 68px ' + face, 'italic 500 78px ' + face, '700 32px ' + sans].map((font) => document.fonts.load(font, 'ICONS Аутфит года'))).then(
    refresh
  );
  return { stage, read, onTime: paint };
}

export { fashionIssue };
