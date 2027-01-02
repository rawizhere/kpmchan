import { tr } from '../../../../ui.js';

const oneLine = (s) => String(s ?? '').replace(/\n/g, ' ');
const pctOf = (a, b) => (b ? Math.round((a / b) * 100) : 0);

const cut = (x, n = 80) => (x.length > n ? x.slice(0, n - 1).trimEnd() + '…' : x);
const shuffle = (list) =>
  list
    .map((x) => [Math.random(), x])
    .sort((a, b) => a[0] - b[0])
    .map((x) => x[1]);
// Names and nicks come from the ballots. Without a prototype, one like "constructor" is a plain key.
const dict = (entries = []) => Object.assign(Object.create(null), Object.fromEntries(entries));

const isLinkText = (s) => /^(https?:|www\.)|\.(com|ru|be|tv)\b/i.test(String(s ?? ''));

function rankPlaces(items, keyFn) {
  let place = 0,
    prev;
  return items.map((item, i) => {
    const k = keyFn(item, i);
    if (k !== prev) {
      place = i + 1;
      prev = k;
    }
    return { ...item, place };
  });
}

function agencyIndices(w) {
  const leaders = w.agencies.slice(0, 4),
    history = leaders.map(() => [0]);
  const scores = new Map();
  for (const artist of w.artists) {
    if (!artist.agency) continue;
    for (const [title, points] of Object.entries(artist.pts)) {
      if (!points) continue;
      if (!scores.has(title)) scores.set(title, new Map());
      const pool = scores.get(title);
      pool.set(artist.agency, (pool.get(artist.agency) || 0) + points);
    }
  }
  for (const { title } of w.nominations) {
    const pool = scores.get(title);
    if (!pool) continue;
    leaders.forEach((a, i) => history[i].push(history[i].at(-1) + (pool.get(a.name) || 0)));
    scores.delete(title);
  }
  return history;
}

function topCouples(w, limit = 5) {
  const used = new Set(),
    couples = [];
  for (const m of w.matches) {
    if (!used.has(m.pair[0]) && !used.has(m.pair[1]) && couples.length < limit) {
      couples.push(m);
      used.add(m.pair[0]);
      used.add(m.pair[1]);
    }
  }
  return rankPlaces(couples, (m) => m.score);
}

const MUSIC_CHARTS = ['tracks', 'titles', 'albums', 'mvs'];
const isChart = (n) => n.id === 'songs' || MUSIC_CHARTS.includes(n.id);

function nominationTieKey(n, t, i) {
  return isChart(n) ? t.points + '/' + t.votes : n.kind === 'free' ? i : n.ranked ? t.points : t.votes;
}

function lead(n) {
  if (!n?.top?.length) return [];
  const k0 = nominationTieKey(n, n.top[0], 0);
  return n.top.filter((t, i) => nominationTieKey(n, t, i) === k0);
}

// The sides of each tie on the titles board. An idol who ties again further down goes second, so one face does not open every duel.
function duelOrder(ties) {
  const again = (t, i) => ties.slice(i + 1).filter((l) => l.some((x) => x.name === t.name)).length;
  return ties.map((l, i) => [...l].sort((a, b) => again(a, i) - again(b, i)));
}

// Returns [x, y, width, height] of each titles card. It tries every split into rows, because the best fit depends on the ties and the screen.
function spotlightLayout(units, W, H, gap) {
  const rowHeight = (u, w) => ((w - (u - 1) * gap) / u) * 1.25;
  const splits = (k) =>
    k === units.length
      ? [[]]
      : [2, 3, 4, 5].flatMap((u) => {
          let end = k,
            sum = 0;
          while (end < units.length && sum < u) sum += units[end++];
          return sum === u ? splits(end).map((rest) => [{ from: k, end, u }, ...rest]) : [];
        });
  const heads = [{ from: 0, height: () => -gap, cost: 0.7 }]; // no head: the first card stands in a plain row
  if (units[0] === 2) heads.push({ from: 1, height: (w) => (w / 2) * 1.25, cost: 1 });
  const photo = (w) => (w - gap + 0.4 * gap * units[1]) / (units[0] + units[1] / 2); // the width of a head photo with two cards beside it
  if (units.length > 2 && units[1] === units[2]) heads.push({ from: 3, height: (w) => photo(w) * 1.25, cost: 1 });
  let best = null;
  for (const head of heads)
    for (const rows of splits(head.from)) {
      const height = (w) => head.height(w) + rows.reduce((y, r) => y + gap + rowHeight(r.u, w), 0);
      const w = Math.min(W, (W * (H - height(0))) / (height(W) - height(0)));
      const uneven = rows.filter((r, i) => i && r.u < rows[i - 1].u).length,
        tight = rows.filter((r) => r.u > 4).length;
      const upstaged = head.from && rows.some((r) => rowHeight(r.u, w) > head.height(w) + 0.01); // a later card bigger than the first one
      const score = w > 0 ? (w / W) ** 2 * height(w) * head.cost * 0.8 ** uneven * 0.85 ** tight * (upstaged ? 0.5 : 1) : -1;
      if (!best || score > best.score) best = { score, head, rows, w, height: height(w) };
    }
  if (!best) return units.length > 1 ? spotlightLayout(units.slice(0, -1), W, H, gap) : [];
  const { head, rows, w } = best,
    left = (W - w) / 2,
    boxes = [];
  let y = (H - best.height) / 2;
  if (head.from === 1) boxes.push([left, y, w, head.height(w)]);
  if (head.from === 3) {
    const a = photo(w),
      high = (a * 1.25 - gap) / 2,
      x = left + a * units[0] + gap,
      wide = (high / 1.25) * units[1];
    boxes.push([left, y, a * units[0], a * 1.25], [x, y, wide, high], [x, y + high + gap, wide, high]);
  }
  y += head.height(w) + gap;
  for (const { from, end, u } of rows) {
    const high = rowHeight(u, w),
      one = high / 1.25;
    for (let i = from, x = left; i < end; i++) {
      const wide = one * units[i] + gap * (units[i] - 1);
      boxes.push([x, y, wide, high]);
      x += wide + gap;
    }
    y += high + gap;
  }
  return units.length > 3 && boxes.some((b, i) => b[2] < (54 * (units[i] + 1)) / 2) ? spotlightLayout(units.slice(0, -1), W, H, gap) : boxes;
}

// Leaders get a full frame each, but a tie of more than six would run too long, so it goes to the shared screen with the others.
function choreoPlan(n) {
  const leaders = lead(n),
    full = leaders.length > 6 ? [] : leaders,
    rest = n.top.slice(full.length);
  const frame = full.length === 1 ? 4000 : 2300,
    sheetAt = full.length * frame;
  return { full, rest, frame, sheetAt, time: sheetAt + (rest.length && 5000) };
}

// Every voter of an answer, with the note if they left one, the silent ones last. Two forms can share a nick, so each note is used once.
function voterLines(t) {
  const notes = [...(t.notes || [])];
  return t.voters
    .map(([nick]) => {
      const k = notes.findIndex(([who]) => who === nick);
      return { nick, note: k < 0 ? undefined : notes.splice(k, 1)[0][1] };
    })
    .sort((a, b) => !a.note - !b.note);
}

// Pages of ten lines for answers with two votes or more. Single votes share one screen.
function votePages(n) {
  const pack = (items) => {
    const pages = [];
    let room = 0;
    for (const t of items) {
      const lines = voterLines(t),
        size = (x) => (x.note?.length > 24 ? 2 : 1);
      const need = lines.reduce((sum, x) => sum + size(x), 1);
      let part;
      for (const x of lines) {
        if (!part || size(x) > room) {
          if (part || need > room) {
            pages.push([]);
            room = 10;
          }
          pages.at(-1).push((part = { t, lines: [] }));
          room--;
        }
        part.lines.push(x);
        room -= size(x);
      }
    }
    return pages;
  };
  const shared = n.top.filter((t) => t.votes > 1),
    best = shared[0]?.votes;
  return { lead: pack(shared.filter((t) => t.votes === best)), next: pack(shared.filter((t) => t.votes !== best)), single: n.top.filter((t) => t.votes === 1) };
}

// One form can be signed by several people. The slides show only the first name of such a list.
function shortenNicks(w) {
  const short = new Map();
  for (const nick of Object.keys(w.people)) {
    const names = nick.split(',').map((s) => s.trim());
    if (names.length > 2 && names[0] && !(names[0] in w.people) && ![...short.values()].includes(names[0])) short.set(nick, names[0]);
  }
  if (!short.size) return w;
  const name = (nick) => short.get(nick) ?? nick;
  const keys = (byNick) => dict(Object.entries(byNick).map(([nick, v]) => [name(nick), v]));
  const firsts = (list) => list.map(([nick, ...rest]) => [name(nick), ...rest]);
  return {
    ...w,
    people: keys(w.people),
    artists: w.artists.map((a) => ({ ...a, by: keys(a.by), voters: a.voters.map(name) })),
    idols: w.idols.map((x) => ({ ...x, by: keys(x.by) })),
    matches: w.matches.map((m) => ({ ...m, pair: m.pair.map(name) })),
    nominations: w.nominations.map((n) => ({ ...n, top: n.top.map((t) => ({ ...t, voters: firsts(t.voters), notes: firsts(t.notes) })) })),
  };
}

function broadcastFrames(n) {
  if (!n?.top?.length) return { frames: [], read: 0 };
  const frames = [];
  let read = 0;
  // Every screen stays as long as its comments take to read, the first one longer because the slide is still appearing.
  const time = (notes) => Math.max(2500, 1000 + notes.reduce((sum, note) => sum + 150 + 18 * (note?.length || 0), 0)) + (read ? 0 : 500);
  // An answer with two votes or more gets one card with all its voters, the silent ones last. A card holds about 12 lines, the rest goes to the next card.
  for (const t of n.top)
    if (t.votes > 1) {
      const cards = [];
      let room = 0;
      for (const { nick, note } of voterLines(t)) {
        const text = note || tr('Без комментариев', 'No comment', '코멘트 없음'),
          lines = 1 + Math.ceil(text.length / 30);
        if (lines > room) {
          cards.push([]);
          room = 12;
        }
        cards.at(-1).push({ nick: cut(nick, 24), text, note });
        room -= lines;
      }
      for (const replies of cards) {
        frames.push({ who: t.stage || t.name, img: t.img || null, votes: t.votes, replies, start: read });
        read += time(replies.map((x) => x.note));
      }
    }
  const single = n.top
    .filter((t) => t.votes === 1)
    .map((t) => {
      const [nick, text, img] = t.notes?.[0] || t.voters[0].slice(0, 1);
      return { who: t.stage || t.name, img: img || t.img || null, nick: cut(nick, 24), text };
    });
  if (single.length) {
    frames.push({ single, start: read });
    const ms = time(single.map((x) => x.text));
    read += read ? ms : Math.max(7000, ms); // alone it stays as long as other slides
  }
  return { frames, read };
}

const bare = (t) => t.stage || t.name;
const clear = (n) => n?.top[0]?.votes >= 2 && lead(n).length === 1;
// One or two winners, ahead of everyone else
const won2 = (n) => {
  const l = n?.top.length ? lead(n) : [];
  return l.length && l.length <= 2 && n.top.length > l.length ? l : null;
};
// A clear winner or a tie of two, with two votes or more
const wins = (n) => n?.top[0]?.votes >= 2 && won2(n);

// The slides came from the first service, which sent lists of pairs. This turns the named fields of wrapped.json into those pairs.
function adapt(w) {
  const voter = (v) => [v.nick, v.place];
  const count = (c) => [c.title, c.count];
  const sums = (list) => (list || []).map((x) => [x.name, x.points]);
  const named = (x) => ({
    ...x,
    cats: (x.cats || []).map(count),
    by: dict(Object.entries(x.by || {}).map(([nick, b]) => [nick, [b.points, (b.cats || []).map(count)]])),
  });
  return {
    ...w,
    artists: (w.artists || []).map((a) => ({ ...named(a), pts: a.pts || {}, voters: a.voters || [] })),
    idols: (w.idols || []).map(named),
    people: dict(Object.entries(w.people || {}).map(([nick, p]) => [nick, { ...p, fav: p.fav && [p.fav, p.fav_count] }])),
    agencies: (w.agencies || []).map((a) => ({ ...a, list: sums(a.list) })),
    generations: (w.generations || []).map((g) => ({ ...g, list: sums(g.list) })),
    matches: w.matches || [],
    nominations: (w.nominations || []).map((n) => ({
      ...n,
      top: (n.top || []).map((t) => ({
        ...t,
        name: n.kind === 'free' && t.name === 'photo' ? '' : t.name,
        voters: (t.voters || []).map(voter),
        notes: (t.notes || []).map((x) => [x.nick, x.note, x.img]),
      })),
    })),
  };
}

export {
  adapt,
  agencyIndices,
  bare,
  broadcastFrames,
  choreoPlan,
  clear,
  cut,
  dict,
  duelOrder,
  isLinkText,
  lead,
  oneLine,
  pctOf,
  rankPlaces,
  shortenNicks,
  shuffle,
  spotlightLayout,
  topCouples,
  voterLines,
  votePages,
  won2,
  wins,
  nominationTieKey,
};
