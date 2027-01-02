import { tr } from '../../../../ui.js';
import { oneLine as one, pctOf as pct, wins } from './model.js';
import { avatar, h, pic, plural, set, svg, th } from './lib.js';

// Reveal intros of the slides. slides.js calls REVEALS and after() while it builds them.
const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
const hash = (s) => {
  let a = [...s].reduce((a, c) => Math.imul(a ^ c.charCodeAt(0), 16777619), 2166136261);
  a ^= a >>> 15;
  return Math.imul(a, 2246822507) ^ (a >>> 13);
}; // FNV-1a and a final mix, so close strings land far apart
const mixBy = (list, key) => [...list].sort((a, b) => hash(key(a)) - hash(key(b))); // stable shuffle, the same order on each visit
const mix = (list) => mixBy(list, (t) => t.name + t.sub);
const cover = (t) => pic(t.img, t.name); // pic() is in wrapped.js, data-src so loadSlide() fetches it with the slide
// The CSP forbids <style>, so the keyframes go into a constructed sheet
const sheet = new CSSStyleSheet();
document.adoptedStyleSheets.push(sheet);
let kf = 0;
const keys = (frames) => {
  const name = 'pk' + kf++;
  sheet.insertRule(`@keyframes ${name} { ${frames} }`);
  return name;
};
const intro = (cls, ms, ...kids) => set(h('div', 'pi ' + cls, ...kids), { '--out': ms + 150 + 'ms' }); // fades while the content rises (its first blocks wait 240 ms), so there is no empty frame between
const full = (cls, ms, ...kids) => intro('full ' + cls, ms, ...kids); // the whole slide under the slide's kicker
const cap = (text, at, stay, len) => set(h('p', 'pcap' + (stay ? ' stay' : ''), text), { '--at': at + 'ms', ...(len && { '--len': len + 'ms' }) });
// A number that counts in CSS: an animated integer --n shown by a counter
const cnt = (frames, at, len, tf = 'linear') => set(h('b', 'cnt'), { '--anim': keys(frames), '--at': at + 'ms', '--len': len + 'ms', '--tf': tf });
const pctAt = (t, total) => ((t / total) * 100).toFixed(2) + '%';

// --- music, called from the music loop in wrapped.js ---
const albums = (items, view) => {
  // grid -> losers fade from the bottom of the ranking -> the winner grows -> the usual slide
  const n = items.length,
    cols = Math.max(5, Math.ceil(Math.sqrt(n / 1.2))),
    rows = Math.ceil(n / cols),
    deal = mix(items),
    win = 4100,
    ms = 5600; // past 30 covers the grid gets more columns, so it stays on the slide
  const cells = deal.map((t, j) => {
    const r = items.indexOf(t),
      c = h('div', 'c', cover(t));
    if (r === 0) c.firstElementChild.dataset.zoom = cols * 0.6;
    else if (r < 3) c.firstElementChild.dataset.zoom = 1.25;
    const vars = { '--in': 250 + j * 35 + 'ms' };
    if (r === 0)
      (Object.assign(vars, {
        '--at': win + 'ms',
        '--tx': `calc(${(cols - 1) / 2 - (j % cols)} * (100% + 6px))`,
        '--ty': `calc(${(rows - 1) / 2 - Math.floor(j / cols)} * (100% + 6px))`,
      }),
        c.classList.add('win'));
    else if (r < 3) (Object.assign(vars, { '--at': (r === 2 ? 3000 : 3500) + 'ms' }), c.classList.add('near'));
    else vars['--at'] = Math.round(1500 + ((n - 1 - r) / Math.max(1, n - 4)) * 1300) + 'ms';
    return set(c, vars);
  });
  return {
    kids: [
      intro(
        'pa',
        ms,
        cap(
          tr(`${n} ${plural(n, 'альбом', 'альбома', 'альбомов')} из анкет`, `${n} albums from the ballots`, `설문에 나온 앨범 ${n}장`),
          300,
          false,
          win - 300
        ),
        set(h('div', 'g', ...cells), { '--cols': cols, '--fit': Math.min(1, cols / rows) }),
        cap(tr('и лучший из них…', 'and the best of them…', '그중 최고는…'), win, true)
      ),
      ...view(items),
    ],
    intro: ms,
  };
};
const wall = (items, view) => {
  // a wall of covers behind, the places come from the last one up, the winner drops in last
  const kids = view(items),
    ol = kids.find((k) => k.classList.contains('rows')),
    n = ol.children.length;
  [...ol.children].forEach((li, k) => set(li, { '--rv': n - 1 - k }));
  const hero = 300 + n * 420 + 400;
  kids[0].style.setProperty('--hero', hero + 'ms');
  const all = mix(items),
    w = h('div', 'w', ...[...all, ...all, ...all].map((t) => h('div', '', cover(t))));
  const box = h('div', 'pc', ...kids);
  box.style.display = 'contents';
  return { kids: [h('div', 'pm', w), box], extra: hero - 400 };
};
const mvs = (items, view, data) => {
  // a fast feed with motion blur that stops on the winner
  const sq = (s) => (s || '').toLowerCase().replace(/[^\p{L}\p{N}_]+/gu, ''),
    face = new Map(); // sq is catalog.squash, so a typed 'ive' finds IVE
  for (const a of data?.artists || []) if (a.img) [sq(a.name), a.key].forEach((k) => face.set(k, a.img));
  const avatar = (t) => {
    const img = face.get(sq((t.sub || '').split(',')[0]));
    return img ? pic(img, '') : (t.sub || t.name)[0];
  }; // the first artist of a collab
  const deal = mix(items.slice(1));
  deal.splice(deal.length - 2, 0, items[0]);
  const w = deal.length - 3,
    len = 5000,
    stop = len + 300,
    ms = stop + 1500;
  const feed = set(
    h(
      'div',
      'feed',
      ...deal.map((t, k) =>
        h(
          'div',
          'v' + (k === w ? ' win' : ''),
          h('div', 't', cover(t)),
          h('div', 'm', h('div', 'a', avatar(t)), h('div', '', h('b', '', t.name), h('span', '', t.sub)))
        )
      )
    ),
    { '--w': w, '--len': len + 'ms' }
  );
  // Mark feed images so loadSlide() loads and decodes them during preload, after slide filtering.
  feed.querySelectorAll('img[data-src]').forEach((i) => {
    if (i.closest('.win .t')) i.dataset.zoom = 1.04;
    else if (i.closest('.t')) i.dataset.px = 240;
    i.dataset.decode = '';
  });
  return { kids: [set(intro('pf', ms, feed), { '--stop': stop + 'ms' }), ...view(items)], intro: ms };
};
const titles = (items, view) => {
  // covers of up to 16 other title tracks fly out of a crate, then the record leaves its sleeve, lands on the player, the arm drops
  const t = items[0],
    pile = items
      .slice(1)
      .map((x) => [Math.random(), x])
      .sort((a, b) => a[0] - b[0])
      .map((x) => x[1])
      .slice(0, 16); // 16 random of the other titles
  const fly = (k) => 600 + k * 150,
    out = pile.length ? fly(pile.length - 1) + 380 : 200,
    d = out + 100,
    ms = 4700 + d; // d delays the record, so it leaves 900 ms after the crate empties
  const crate = pile.map((x, k) =>
    set(h('div', 'crate', cover(x)), {
      '--at': fly(k) + 'ms',
      '--dx': k % 2 ? '120%' : '-120%',
      '--rr': k % 2 ? '22deg' : '-22deg',
      rotate: ((k * 37) % 9) - 4 + 'deg',
      'z-index': 4 + pile.length - k,
    })
  );
  const deck = h(
    'div',
    'deck',
    set(h('div', 'disc', cover(t)), { 'animation-delay': `.2s, ${800 + d}ms, ${2400 + d}ms` }),
    set(h('div', 'sleeve secret', h('b', '', '?')), { 'animation-delay': `.2s, ${1900 + d}ms` }),
    ...crate,
    set(h('div', 'arm'), { 'animation-delay': `.2s, ${2600 + d}ms` }),
    h('div', 'base')
  );
  return {
    kids: [
      full(
        'pv',
        ms,
        pile.length && cap(tr('перебираем заглавки…', 'digging through title tracks…', '타이틀곡을 고르는 중…'), 200, false, out),
        cap(tr('достаём пластинку…', 'pulling out the record…', '레코드를 꺼내는 중…'), out + 200, false, 2600 + d - out - 200),
        deck,
        set(h('div', 'pcap stay pbig', h('b', '', t.name), h('span', '', t.sub)), { '--at': 3000 + d + 'ms' })
      ),
      ...view(items),
    ],
    intro: ms,
  };
};

// --- the other slides, changed after build(). An intro gets its slide and the results ---
const put = (s, overlay, ms) => {
  s.splice(2, 0, overlay);
  s.intro = ms;
};

// Artist of the year: a bar race of 15 artists for 8 places, nomination by nomination from the smallest. Small ones go in bunches, for about 8 calm steps.
const artist = (s, { w }) => {
  const pool = w.artists.slice(0, 15),
    VIS = 8,
    votesIn = (t) => pool.reduce((x, a) => x + (a.pts[t] || 0), 0);
  const sorted = [...new Set(w.nominations.map((n) => n.title))].filter(votesIn).sort((a, b) => votesIn(a) - votesIn(b));
  const mass = sorted.reduce((x, t) => x + votesIn(t), 0),
    steps = [[]];
  let acc = 0;
  for (const t of sorted) {
    steps.at(-1).push(t);
    acc += votesIn(t);
    if (acc >= (mass * steps.length) / 10 && steps.length < 10) steps.push([]);
  } // about equal votes per step
  if (!steps.at(-1).length) steps.pop();
  const share = (a, ts) => ts.reduce((x, t) => x + (a.pts[t] || 0), 0);
  const cum = pool.map((a) => {
    let s = 0;
    return steps.map((ts) => (s += share(a, ts)));
  });
  const ST = 900,
    MOVE = 0.6,
    T0 = 300,
    total = T0 + steps.length * ST + 300;
  const place = (k) => {
    const o = pool.map((_, i) => i).sort((a, b) => cum[b][k] - cum[a][k] || a - b);
    return (i) => Math.min(o.indexOf(i), VIS);
  }; // everyone past the 8th waits in the 9th slot, under the edge
  const rows = pool.map((a, i) => {
    const fr = [`0% { translate: 0 calc(${place(0)(i)} * 100cqh / ${VIS}); }`],
      fb = ['0% { scale: 0 1; }'],
      fn = ['0% { --n: 0; }'];
    steps.forEach((_, k) => {
      const moved = pctAt(T0 + (k + MOVE) * ST, total),
        held = pctAt(T0 + (k + 1) * ST, total),
        max = Math.max(...pool.map((_, x) => cum[x][k])) || 1;
      const y = `translate: 0 calc(${place(k)(i)} * 100cqh / ${VIS});`,
        b = `scale: ${(cum[i][k] / max).toFixed(3)} 1;`,
        n = `--n: ${Math.round(cum[i][k])};`;
      fr.push(`${moved}, ${held} { ${y} }`);
      fb.push(`${moved}, ${held} { ${b} }`);
      fn.push(`${moved}, ${held} { ${n} }`);
    }); // move, then hold still until the next step
    fr.push(`100% { translate: 0 calc(${Math.min(i, VIS)} * 100cqh / ${VIS}); }`);
    fb.push(`100% { scale: ${(a.points / pool[0].points).toFixed(3)} 1; }`);
    fn.push(`100% { --n: ${a.points}; }`);
    const n = set(h('b', 'cnt'), { '--anim': keys(fn.join(' ')), '--len': total + 'ms', '--tf': 'ease-out' });
    return set(
      h('div', 'rr', th(a.img), h('div', '', h('strong', '', a.name), h('i', 'rb', set(h('i'), { '--anim': keys(fb.join(' ')), '--len': total + 'ms' }))), n),
      { '--anim': keys(fr.join(' ')), '--len': total + 'ms' }
    );
  });
  const name = (ts) =>
    ts.length === 1 ? one(ts[0]) : tr(`${one(ts[0])} и ещё ${ts.length - 1}`, `${one(ts[0])} and ${ts.length - 1} more`, `${one(ts[0])} 외 ${ts.length - 1}개`);
  const lab = h(
    'div',
    'rlab',
    ...steps.map((ts, k) => cap(name(ts), T0 + k * ST, false, ST)),
    cap(tr('итог по баллам', 'final points', '최종 점수'), T0 + steps.length * ST, true)
  );
  s.splice(2, Infinity, lab, h('div', 'race', ...rows));
  s.extra = total - 2000;
};

// Unites everyone: every nick, the ones who named the artist light up and the counter follows
const unite = (s, { w }) => {
  const a = w.artists[0],
    nicks = Object.keys(w.people),
    on = a.voters.filter((v) => nicks.includes(v)),
    STEP = 260,
    t0 = 700,
    end = t0 + on.length * STEP,
    ms = end + 1600;
  const chips = mixBy(nicks, (x) => x).map((n, j) =>
    set(h('div', on.includes(n) ? 'nk on' : 'nk', avatar(w, n, 'ava'), set(h('span', /\s/.test(n) ? '' : 'solid', n), { '--n': [...n].length })), {
      '--in': 150 + j * 40 + 'ms',
      '--at': t0 + on.indexOf(n) * STEP + 'ms',
    })
  );
  put(
    s,
    full(
      'pu',
      ms,
      cap(tr('кого назвали больше всех?', 'who was named the most?', '가장 많이 언급된 팀은?'), 200, false, end - 200),
      set(h('div', 'nks', ...chips), { '--rows': Math.ceil(nicks.length / 5) }),
      h(
        'div',
        'ucount',
        cnt(`from { --n: 0; } to { --n: ${on.length}; }`, t0, on.length * STEP, `steps(${on.length}, jump-start)`),
        tr(`из ${w.forms} анкет`, `of ${w.forms} ballots`, `/ 설문 ${w.forms}개`)
      ),
      cap(tr(`назвали ${a.name}`, `named ${a.name}`, `${a.name} 선택`), end, true)
    ),
    ms
  );
};

// Idol of the year: a spotlight wanders over nine faces, slower and slower, and stops on the winner
const idol = (s, { w }) => {
  const nine = mixBy(w.idols.slice(0, 9), (t) => t.name),
    win = nine.indexOf(w.idols[0]),
    xy = (j) => [j % 3, Math.floor(j / 3)].map((c) => `${(((c + 0.5) / 3) * 100 - 50).toFixed(2)}cqw`); // a face centre from the square's centre
  const path = [4];
  for (let k = 0; k < 9; k++) {
    let j = Math.abs(hash('s' + k)) % 9;
    if (j === path.at(-1)) j = (j + 4) % 9;
    path.push(j);
  }
  path.push(win);
  const at = [400];
  for (let k = 1; k < path.length; k++) at.push(at.at(-1) + 220 * 1.12 ** k);
  const stop = at.at(-1),
    total = stop + 200,
    lit = stop + 1000,
    ms = lit + 350;
  const frames =
    path.map((j, k) => `${pctAt(at[k], total)} { translate: ${xy(j).join(' ')}; animation-timing-function: ease-in-out; }`).join(' ') +
    ` 0% { translate: 0 0; } 100% { translate: ${xy(win).join(' ')}; }`;
  const sq = h(
    'div',
    'sq',
    ...nine.map((t, j) => set(h('div', j === win ? 'f win' : 'f', pic(t.img, t.name)), { '--o': `${(j % 3) * 50}% ${Math.floor(j / 3) * 50}%` })),
    set(h('div', 'spot'), { '--anim': keys(frames), '--len': total + 'ms' })
  );
  sq.querySelector('.win').firstElementChild.dataset.zoom = 1.12;
  put(
    s,
    set(
      full(
        'pl',
        ms,
        cap(tr('кто же…', 'who is it…', '과연 누구…'), 200, false, stop),
        sq,
        cap(`${w.idols[0].name} · ${w.idols[0].group || ''}`, stop + 200, true)
      ),
      { '--stop': stop + 'ms', '--lit': lit + 'ms' }
    ),
    ms
  );
};

// Each letter is one pixel. Merge pixels of the same colour into one SVG path.
const fighter = (name, pixels) => {
  const colours = {
    k: '#241934',
    h: '#513065',
    v: '#6895ff',
    p: '#ff76ab',
    m: '#67f2d4',
    a: '#ffc6d9',
    c: '#503343',
    n: '#805263',
    l: '#d8ff75',
    s: '#ffdbb0',
    b: '#ff947b',
    w: '#fff9ed',
    g: '#aaa6c7',
    d: '#208481',
    y: '#ffcf51',
    t: '#a65bcd',
    u: '#663784',
    f: '#ead1ff',
  };
  const art = svg('svg', { class: name, viewBox: '0 0 32 30', 'aria-hidden': 'true', 'shape-rendering': 'crispEdges' });
  const paths = {};
  pixels
    .trim()
    .split('\n')
    .forEach((row, y) =>
      [...row.trim()].forEach((c, x) => {
        if (c !== '.') paths[c] = (paths[c] || '') + `M${x} ${y}h1v1h-1z`;
      })
    );
  for (const [c, d] of Object.entries(paths)) art.append(svg('path', { fill: colours[c], d }));
  return art;
};

const girl = () =>
  fighter(
    'girl',
    `
    ......kk...........kk
    .....knck.........kcnk
    .....kccnkk.....kkccck
    .....kccccckkkkkccccck
    ....kckccnnncccnnnkcck
    ...kcccncccccccccccccck
    ...kcnccccckccckcckccck
    ...kcccccskccskccskcckk
    ...kcccckssksssksssskck
    ....kcccksskkksssskkksk
    ...kccckssskwksssskwksk
    ...kcnckssskkksssskkksk
    ..kcncckssbbssssssssbbk
    ..kccccckssssskkksssskk
    ...kccckckksssssssskkck
    ...kcnckccckkkkkkkkccck
    ..kcncckkmmdksskdmmmkk
    ..kccckmmmmmdwmmmmmmmk
    .kccckmmmdkmmmmwmmmdmmk..kk
    .kccckdddkdmmmmmmmmkddkkssk
    ..kkkksskkdmmmmmmmdkksssbk
    ....ksskkpammmmmmmdpkkkkk
    ....ksbkkapmmmmmmmapk
    .....kkkpkmaaaaaaamkpk
    .......kpkkssk..ksskkpk
    ..........kwgk..kgwk
    ..........kglk..klgk
    .........kwwwkk.kwwwkk
    .........kvvvvk.kvvvvk
    .........kkkkkk.kkkkkk
  `
  );

const granny = () => {
  const art = fighter(
    'granny',
    `
      .......................kkkk
      ......................kwwwwk
      .....................kwwwwwgk
      ................kkkkkkggwwwgk
      ..............kkwwwwwwkkgggk
      .............kwwwwwwwwwwkkk
      ............kwwwwggwwwwwwgk
      ...........kwwwggssggwwwwgk
      ...........kwggssssssggwwggk
      ...........kgssssssssssggggk
      ..........kkkkkssskkkkksskgk
      ..........kwkwkkkkkwkwkkkkgk
      ..........kwkwkssskwkwksskgk
      ...........kkkssssskkkbbkyk
      ...........kssskkkssssskkk
      ............kkssssssskkuukk
      ..........kk..kkkffffkttttk
      .........ksskktttkffktttuttk
      .........ksskwttttkytttukttk
      ..........kkkkuuuktttttukwwk
      ..............kkkttytttukssk
      ................kttttttukkk
      ...............ktttyttttuk
      ...............kttttttttuk
      ..............kuuuuuuuuuuuk
      ..............kkkkkkkkkkkkk
      ................kggk..kggk
      ..............kkhhhk.kkhhk
      ..............kkkkkk.kkkkk
    `
  );
  const cane = svg('g', { class: 'cane' });
  cane.append(svg('path', { fill: '#241934', d: 'M9 17V6H6v3H3V5h1V4h1V3h6v1h1v13Z' }), svg('path', { fill: '#ffcf51', d: 'M10 17V5H5v3H4V5h1V4h5v1h1v12Z' }));
  art.append(cane);
  return art;
};

// Generations: the score ticks nomination by nomination, each named, the rope follows, then settles on the points
const generations = (s) => {
  const { rounds } = s;
  if (!rounds.length) return;
  const tally = Math.min(6000, rounds.length * 280),
    ms = tally + 1000;
  const left = h('b'),
    right = h('b'),
    bar = h('i'),
    round = h('div', 'kicker');
  const step = tally / rounds.length;
  const titles = h('div', 'rlab', ...rounds.map(({ title }, i) => cap(title, i * step, false, i === rounds.length - 1 ? ms - i * step : step)));
  const fighters = set(h('div', 'fighters', girl(), granny()), { '--rounds': Math.ceil(tally / 560) });
  // Same 175 × 265 Dvach bolt as bolt() in poster.js.
  const bolt = svg('svg', { class: 'bolt', viewBox: '0 0 175 265', 'aria-hidden': 'true' });
  const gradient = svg('linearGradient', { id: 'duel-bolt', x2: '0%', y2: '100%' });
  gradient.append(svg('stop', { 'stop-color': '#ffa915' }), svg('stop', { offset: 1, 'stop-color': '#ff6b1e' }));
  bolt.append(
    gradient,
    svg('path', { d: 'M55 0H125L103 90H175L35 265L68 135H0Z', fill: 'url(#duel-bolt)', stroke: '#bd642c', 'stroke-width': 16, 'stroke-linejoin': 'round' })
  );
  put(
    s,
    intro('pg', ms, h('div', 'arena', fighters, bolt), h('div', 'tug', bar), h('div', 'tug-num score', left, h('span', '', ':'), right), round, titles),
    ms
  );
  let last = -1;
  s.onTime = (elapsed) => {
    const i = Math.min(rounds.length - 1, Math.floor((elapsed * rounds.length) / tally));
    if (last === i) return;
    last = i;
    const { ycc, oldcc } = rounds[i];
    left.textContent = ycc;
    right.textContent = oldcc;
    bar.style.width = pct(ycc, i + 1) + '%';
    round.textContent = tr(`Номинация ${i + 1} из ${rounds.length}`, `Category ${i + 1} of ${rounds.length}`, `부문 ${i + 1} / ${rounds.length}`);
  };
};

// Matches: everyone on a circle, a faint thread for every pair, then each top couple lights up in its own colour
const matches = (s, { w, couples }) => {
  // Couples go two at a time as a1 b1 a2 b2, so each thread skips one nick and is never hidden between two neighbours
  const single = Object.keys(w.people).filter((n) => !couples.some((m) => m.pair.includes(n))),
    rest = [...single],
    nicks = [];
  for (let k = 0; k < couples.length; k += 2) {
    const g = couples.slice(k, k + 2);
    nicks.push(
      ...(g.length === 2 ? [g[0].pair[0], g[1].pair[0], g[0].pair[1], g[1].pair[1]] : [g[0].pair[0], ...rest.splice(0, 1), g[0].pair[1]]),
      ...rest.splice(0, 1)
    );
  }
  nicks.push(...rest);
  // Threads bend to the centre
  const mid = (a, b, k) => [0, 1].map((d) => 50 + ((a[d] + b[d]) / 2 - 50) * k),
    bend = (a, b, c = mid(a, b, 0.3)) => `M${a} Q${c} ${b}`,
    through = (a, c, b) =>
      bend(
        a,
        b,
        c.map((v, d) => 2 * v - (a[d] + b[d]) / 2)
      );
  // A circle, clockwise from the top. The points step evenly by height, not by angle, so each side has one nick per row and the top and bottom ones are not squeezed
  const N = nicks.length,
    pos = nicks.map((_, k) => {
      const v = (4 * Math.min(k, N - k)) / N - 1,
        dx = 50 * Math.sqrt(1 - v * v);
      return [k < N / 2 ? 50 + dx : 50 - dx, 50 + 50 * v];
    });
  const ix = Object.fromEntries(nicks.map((n, k) => [n, k])),
    max = Math.max(...w.matches.map((m) => m.score)) || 1,
    links = w.matches.filter((m) => m.pair.every((p) => p in ix)).sort((a, b) => a.score - b.score);
  // Someone without a couple gets a percent and a thin thread to the closest match. In a tie it goes to the one whose own best match is the weakest
  const best = (n) => w.matches.find((m) => m.pair.includes(n)).score,
    other = (m, n) => m.pair.find((p) => p !== n);
  const alts = single
    .map((n) => {
      const all = w.matches.filter((m) => m.pair.includes(n) && other(m, n) in ix),
        m = all.filter((m) => m.score === all[0].score).sort((a, b) => best(other(a, n)) - best(other(b, n)))[0];
      return m && { k: ix[n], to: ix[other(m, n)], m };
    })
    .filter(Boolean);
  const DRAW = 2400,
    HOT = 600 + DRAW + 400,
    STEP = 900,
    ALT = HOT + couples.length * STEP,
    ms = ALT + (alts.length ? STEP : 0) + 400;
  const COL = ['#FFE14D', '#7CF5C8', '#8EC5FF', '#FFB36B', '#FFFFFF'];
  const net = svg('svg', { viewBox: '0 0 100 100', 'aria-hidden': 'true' }),
    bg = svg('g', { class: 'bg' });
  net.append(bg);
  set(bg, { '--at': HOT + 'ms' });
  links.forEach((m, k) => {
    const [a, b] = m.pair.map((p) => pos[ix[p]]); // every link is drawn, the weakest first, so the brightest come last
    bg.append(
      set(svg('path', { d: bend(a, b), pathLength: 1, 'stroke-width': 0.15 + (m.score / max) * 0.45, 'stroke-opacity': 0.1 + (m.score / max) ** 2 * 0.6 }), {
        '--at': 600 + Math.round((k / links.length) * DRAW) + 'ms',
      })
    );
  });
  const col = {},
    at = {};
  couples.forEach((m, k) =>
    m.pair.forEach((p) => {
      col[p] = COL[k];
      at[p] = HOT + k * STEP;
    })
  );
  const mark = (l, cls, t, c = '') => {
    l.path = set(svg('path', { class: cls ? 'alt' : 'hot', pathLength: 1 }), { '--at': t + 'ms', '--c': c });
    net.append(l.path);
    l.sc = set(h('span', 'sc' + cls, l.m.score + '%'), { '--at': t + 350 + 'ms', '--c': c });
    return l;
  };
  alts.forEach((l) => mark(l, ' alt', ALT));
  const tops = couples.map((m, k) => mark({ m, ends: m.pair.map((p) => ix[p]) }, '', HOT + k * STEP, COL[k]));
  const whos = nicks.map((n, k) =>
    set(h('span', col[n] ? 'who hot' : 'who', n), { top: pos[k][1] + '%', '--in': 200 + k * 40 + 'ms', '--at': at[n] + 'ms', '--c': col[n] || '' })
  );
  const sq = set(h('div', 'sq', net, ...whos, ...[...alts, ...tops].map((l) => l.sc)), { '--n-who': N });
  // In % of the circle. A nick sits on its point, but stays on its half and on the screen. A long nick of a top couple is cut, the list has it in full. A thin thread's percent stands beside its nick, on the inner side
  const lay = () => {
    const D = sq.offsetWidth / 100,
      GAP = 1;
    if (!D) return; // the slide is not mounted
    const edge = (box.offsetWidth / 2 + 18) / D,
      wide = (e) => e.offsetWidth / D,
      tall = (e) => e.offsetHeight / D,
      inner = [];
    const spot = nicks.map((n, k) => {
      const e = whos[k],
        l = alts.find((l) => l.k === k),
        tag = l ? wide(l.sc) + GAP : 0,
        x = pos[k][0] - 50,
        side = Math.abs(x) < 0.1 ? 0 : Math.sign(x),
        cut = [...n],
        room = Math.min(side ? edge - tag - GAP : 2 * (edge - tag), col[n] ? (7.5 * parseFloat(getComputedStyle(e).fontSize)) / D : Infinity);
      e.textContent = n;
      while (wide(e) > room && cut.length > 1) {
        cut.pop();
        e.textContent = cut.join('').trim() + '…';
      }
      const half = wide(e) / 2,
        d = side && Math.min(Math.max(Math.abs(x), half + tag + GAP), edge - half);
      inner[k] = side ? side * (d - half - tag) : 0;
      e.style.left = 50 + side * d + '%';
      if (l) {
        l.at = [50 + side * d - (side || -1) * (half + GAP + wide(l.sc) / 2), pos[k][1]];
        set(l.sc, { left: l.at[0] + '%', top: l.at[1] + '%' });
      }
      return [50 + side * d, pos[k][1]];
    });
    // A couple's score stands on its thread, between the nicks of its rows and apart from the other scores
    for (const l of tops) l.at = mid(...l.ends.map((k) => spot[k]), 0.65);
    for (let n = 0; n < 20; n++) {
      for (const l of tops) {
        const near = inner.filter((_, k) => Math.abs(pos[k][1] - l.at[1]) < (tall(l.sc) + tall(whos[k])) / 2),
          r = wide(l.sc) / 2 + 4;
        l.at[0] = 50 + Math.max(Math.min(l.at[0] - 50, Math.min(...near.filter((x) => x > 0)) - r), Math.max(...near.filter((x) => x < 0)) + r);
      }
      tops.forEach((l, k) =>
        tops.slice(k + 1).forEach((o) => {
          const y = tall(l.sc) + GAP - Math.abs(l.at[1] - o.at[1]),
            up = l.at[1] <= o.at[1] ? 1 : -1;
          if (y > 0 && Math.abs(l.at[0] - o.at[0]) < (wide(l.sc) + wide(o.sc)) / 2 + GAP) {
            l.at[1] -= (up * y) / 2;
            o.at[1] += (up * y) / 2;
          }
        })
      );
    }
    for (const { ends, at, sc, path } of tops) {
      const [a, b] = ends.map((k) => spot[k]);
      set(sc, { left: at[0] + '%', top: at[1] + '%' });
      path.setAttribute('d', through(a, at, b));
    }
    // A thin thread goes straight to a neighbour. Between nicks of one side it passes on the inner side of everything in the rows between
    const inside = [
      ...inner.map((x, k) => [x, pos[k][1]]),
      ...tops.map((l) => {
        const x = l.at[0] - 50;
        return [x - (Math.sign(x) * wide(l.sc)) / 2, l.at[1]];
      }),
    ];
    for (const l of alts) {
      const a = l.at,
        b = spot[l.to],
        side = Math.sign(a[0] - 50);
      if (Math.abs(l.k - l.to) === 1) {
        l.path.setAttribute('d', bend(a, b, mid(a, b, 1)));
        continue;
      }
      const c = mid(a, b, 0.65),
        past = (b[0] - 50) * side > 1 ? inside.filter(([x, y]) => x * side > 0 && (y - a[1]) * (y - b[1]) < -1).map(([x]) => x * side - 3) : [];
      c[0] = 50 + side * Math.min((c[0] - 50) * side, ...past);
      l.path.setAttribute('d', through(a, c, b));
    }
  };
  new ResizeObserver(lay).observe(sq);
  document.fonts?.addEventListener('loadingdone', lay); // a late font changes the widths
  const place = (m) => couples.findIndex((c) => c.score === m.score) + 1; // a tie shares the place
  const caps = couples.map((m, k) =>
    cap(
      tr(
        `${place(m)}. ${m.pair[0]} ♥ ${m.pair[1]} · ${m.score}% вкусов совпали`,
        `${place(m)}. ${m.pair[0]} ♥ ${m.pair[1]} · ${m.score}% match`,
        `${place(m)}. ${m.pair[0]} ♥ ${m.pair[1]} · 취향 일치 ${m.score}%`
      ),
      HOT + k * STEP,
      false,
      STEP
    )
  );
  if (alts.length)
    caps.push(
      cap(
        tr('У остальных: тонкая нить к самому близкому', 'The others: a thin thread to the closest match', '나머지: 가장 가까운 사람과 가는 실로 연결'),
        ALT,
        false,
        STEP
      )
    );
  const legend = h(
    'ol',
    'leg',
    ...couples.map((m, k) =>
      set(h('li', place(m) === 1 ? 'best' : '', h('i'), h('span', '', `${m.pair[0]} ♥ ${m.pair[1]}`), h('b', '', m.score + '%')), {
        '--c': COL[k],
        '--at': HOT + k * STEP + 350 + 'ms',
      })
    )
  );
  const box = h(
    'div',
    'pn',
    cap(
      tr(
        `${links.length} ${plural(links.length, 'связь', 'связи', 'связей')}, чем ярче нить, тем ближе вкусы`,
        `${links.length} links, a brighter thread means closer tastes`,
        `연결 ${links.length}개, 실이 밝을수록 취향이 비슷해요`
      ),
      200,
      false,
      HOT - 200
    ),
    sq,
    legend,
    ...caps
  );
  s.splice(2, Infinity, box);
  s.extra = Math.max(0, ms - 3000); // the animation is the whole slide and its last frame stays
};

const pair = (l) => (l.length > 1 ? h('div', 'f two', ...l.map((t) => pic(t.img, t.name))) : h('div', 'f', pic(l[0].img, l[0].name)));
// Rings: a slot reel spins in each ring and stops on the winner, ring by ring
const rings = (s, { nom }) => {
  const box = s.find((k) => k?.classList?.contains('rings'));
  if (!box) return; // the awards board has no rings
  box.classList.add('ps');
  let last = 0;
  [...box.children].forEach((d, j) => {
    const n = nom[d.dataset.nomId];
    if (!n) return;
    const l = wins(n) || [n.top[0]];
    let pool = mixBy(n.top.slice(l.length), (t) => t.name).slice(0, 6);
    if (!pool.length) pool = l;
    const faces = [...pool, ...pool, ...pool]
        .slice(0, 10)
        .map((t) => pair([t]))
        .concat(pair(l)),
      at = 300 + j * 280,
      len = 1500 + j * 260;
    last = Math.max(last, at + len);
    d.querySelector('.ring').append(h('div', 'reel', set(h('div', '', ...faces), { '--k': faces.length, '--at': at + 'ms', '--len': len + 'ms' })));
    set(d, { '--stop': at + len + 'ms' });
  });
  s.extra = last;
};

// Summary: dealt faces, then each winner is scratched off a foil, one by one
const summary = (s) => {
  for (const k of s) if (k?.classList?.contains('card') || k?.classList?.contains('fan')) k.classList.add('pz');
  const card = s.find((k) => k?.classList?.contains('card'));
  if (card)
    [...card.children].forEach((d, j) => {
      const id = 'foil' + j,
        at = 900 + j * 380 + 'ms';
      // a zigzag of a wide stroke, drawn by its dash, cuts the foil away
      const m = svg('mask', { id });
      m.append(
        svg('rect', { width: 100, height: 100, fill: '#fff' }),
        svg('path', {
          d: 'M-8 6 L108 16 L-8 30 L108 42 L-8 56 L108 68 L-8 82 L108 94 L-8 106',
          pathLength: 1,
          fill: 'none',
          stroke: '#000',
          'stroke-width': 22,
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
        })
      );
      const g = svg('linearGradient', { id: id + 'g', x1: 0, y1: 0, x2: 1, y2: 1 });
      [
        ['0', '#D9DDE3'],
        ['.45', '#F7F8FA'],
        ['.55', '#B9BFC9'],
        ['1', '#E6E9EE'],
      ].forEach(([o, c]) => g.append(svg('stop', { offset: o, 'stop-color': c })));
      const f = svg('svg', { class: 'foil', viewBox: '0 0 100 100', preserveAspectRatio: 'none', 'aria-hidden': 'true' }),
        defs = svg('defs', {});
      defs.append(m, g);
      f.append(defs, svg('rect', { width: 100, height: 100, fill: `url(#${id}g)`, mask: `url(#${id})` }));
      set(f, { '--at': at });
      set(d, { '--at': at });
      d.append(f);
    });
};

// Biases: the faces float up, the last place first, then a heart behind everyone in first place
const bias = (s) => {
  const box = s.find((k) => k?.classList?.contains('photocards'));
  if (!box) return;
  const kids = [...box.children],
    n = kids.length;
  box.classList.add('pb');
  kids.forEach((d, j) => {
    const face = d.querySelector('.face'),
      fw = h('div', 'fw');
    face.replaceWith(fw);
    fw.append(face); // fw holds the heart behind the face
    set(d, { '--at': 300 + (n - 1 - j) * 320 + 'ms' });
  });
  for (const d of box.querySelectorAll('.first'))
    d.querySelector('.fw').prepend(set(h('i', 'hb', '♥'), { '--hat': 300 + (n - 1) * 320 + 700 + 'ms', '--hs': 180 }));
  s.extra = 1500;
};

// The first slide: rows of artist names run behind the numbers, the tiles rise one by one
const numbers = (s, { w }) => {
  const names = w.artists.slice(0, 40).map((a) => a.name);
  const rowsEl = h(
    'div',
    'p0 mq',
    ...[0, 1, 2, 3, 4, 5, 6].map((k) => {
      const line = mixBy(names, (x) => x + k).join(' · ') + ' · ';
      return set(h('div', '', h('span', '', line), h('span', '', line)), { '--len': 60 + k * 7 + 's' });
    })
  );
  rowsEl.setAttribute('aria-hidden', 'true');
  s.unshift(rowsEl);
  const st = s.find((k) => k?.classList?.contains('stats'));
  st?.classList.add('p1');
  [...(st?.children || [])].forEach((c, k) => c.style.setProperty('--si', k + 1));
};

const INTROS = { numbers, idol, bias, rings, artist, unite, generations, matches, summary }; // by the slide's id, so a renamed title keeps its intro
const after = (slides, data) => {
  if (calm) return;
  for (const s of slides) INTROS[s.id]?.(s, data);
};

const REVEALS = calm ? {} : { albums, mvs, titles, tracks: wall };

export { REVEALS, after };
