import { tr } from '../../../../ui.js';
import {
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
  nominationTieKey,
  oneLine,
  pctOf,
  rankPlaces,
  shuffle,
  topCouples,
  voterLines,
  votePages,
  won2,
  wins,
} from './model.js';
import {
  GENS,
  avatar,
  faces2,
  h,
  head,
  label,
  meter,
  nickColour,
  nm,
  pic,
  plural,
  retryImg,
  ring,
  rise,
  rowThumb,
  rows,
  set,
  svg,
  th,
  votes,
  votesEach,
} from './lib.js';
import { REVEALS, after } from './reveals.js';
import { fashionIssue } from './issue.js';

// Slide colours as [background, text]. Each slide has its own loud background.
const PALETTE = [
  ['linear-gradient(160deg, #FF5CA8, #8B2FC9)', '#fff'],
  ['#C6F432', '#101010'],
  ['linear-gradient(160deg, #2E5BFF, #0B1A5C)', '#fff'],
  ['#FF7A1A', '#160800'],
  ['linear-gradient(160deg, #1A0B2E, #000)', '#fff'],
  ['#FFD84D', '#1A1200'],
  ['linear-gradient(160deg, #00C2A8, #064E46)', '#fff'],
  ['#F4EFFA', '#14061F'],
];
const READ = 7000,
  DENSE = 10500; // ms a slide stays after its animations, a slide with much text gets longer
const one = oneLine;

// The titles board holds the nominations about one idol that name a single winner
const TITLES = ['prettiest', 'cutest', 'horniest', 'sluttiest', 'stage-queen', 'tiktok-queen', 'bully', 'chat-wife', 'visual', 'vocal', 'dance'];
const pct = pctOf;
const countNoms = (n) => tr(`${n} ${plural(n, 'номинация', 'номинации', 'номинаций')}`, `${n} ${n === 1 ? 'category' : 'categories'}`, `${n}개 부문`);
const answers = (n) => tr(`${n} ${plural(n, 'ответ', 'ответа', 'ответов')}`, `${n} ${n === 1 ? 'answer' : 'answers'}`, `답변 ${n}개`);
const moreAnswers = (n) => tr(`Ещё ${n} ${plural(n, 'ответ', 'ответа', 'ответов')}`, `${n} more ${n === 1 ? 'answer' : 'answers'}`, `그 외 답변 ${n}개`);
const points = (n) => tr(`${n}\u00a0б.`, `${n}\u00a0pts`, `${n}점`);
const outOf = (n, all) => tr(`${n} из ${all}`, `${n} of ${all}`, `${all}명 중 ${n}명`);
const andMore = (n) => tr(`и ещё ${n}`, `and ${n} more`, `외 ${n}명`);
const short = (s) => s.replace(/ (Entertainment|Corporation)$/, '');
const mono = (s) => short(s).replace(/^The /i, '').split(' ')[0].slice(0, 4); // a logo stand-in, 'Muse' for 'The Muse Entertainment', not 'The'
const logo = (src) => {
  const i = h('img', 'logo');
  i.dataset.src = src;
  i.dataset.original = '';
  i.alt = '';
  i.decoding = 'async';
  return retryImg(i, () => i.replaceWith(h('span', 'logo', '?')));
};

function indexPlot(values, maximum) {
  const y = (v) => 45 - (40 * v) / (maximum || 1);
  const dx = 156 / Math.max(1, values.length - 1);
  let path = 'M2 ' + y(values[0]);
  for (let i = 1; i < values.length; i++) {
    const x = 2 + i * dx,
      mid = x - dx / 2;
    path += ` C${mid} ${y(values[i - 1])} ${mid} ${y(values[i])} ${x} ${y(values[i])}`;
  }
  if (values.length === 1) path += ' H158';
  return svg(
    'svg',
    {
      viewBox: '0 0 160 50',
      preserveAspectRatio: 'none',
      role: 'img',
      'aria-label': tr('Как меняется индекс после каждой номинации', 'The index after each category', '부문별 지수 변화'),
    },
    svg('path', { fill: 'currentColor', opacity: '.12', d: `${path} V50 H2 Z` }),
    svg('path', { d: path, fill: 'none', stroke: 'currentColor', 'stroke-width': 2, pathLength: 1 }),
    svg('circle', { cx: 158, cy: y(values.at(-1)), r: 2, fill: 'currentColor' })
  );
}

// The notebook follows the player's clock, including pause, replay and reduced motion.
function flopNotebook(w, n) {
  const start = 2400,
    winners = lead(n).map(bare),
    { box, end, onTime: showScreen } = voteScreens(w, n, start);
  const eye = h('div', 'flop-eye'),
    glint = h('div', 'flop-glint'),
    veil = h('div', 'flop-veil');
  const dust = h(
    'div',
    'flop-dust',
    ...Array.from({ length: 28 }, (_, j) => set(h('i'), { left: ((j * 53 + 7) % 100) + '%', '--period': 14 + (j % 4) * 3 + 's', '--delay': -j * 3.77 + 's' }))
  );
  const art = h('div', 'flop-art', eye, glint, veil, dust, h('div', 'flop-ink'));
  const cover = h(
    'div',
    'flop-lead',
    h('small', '', (winners.length > 1 ? votesEach : votes)(n.top[0].votes)),
    ...winners.slice(0, 3).map((name) => h('strong', '', name)),
    winners.length > 3 && h('small', '', andMore(winners.length - 3))
  );
  function onTime(ms, still) {
    const fade = (a, b) => {
      if (still) return Number(ms >= a);
      const t = Math.max(0, Math.min(1, (ms - a) / (b - a)));
      return t * t * (3 - 2 * t);
    };
    veil.style.opacity = fade(start - 450, start + 120);
    eye.style.opacity = still ? 0 : 0.13 + 0.78 * (fade(250, 800) - fade(800, 1700));
    glint.style.opacity = still ? 0 : 0.8 * (fade(700, 1100) - fade(1100, 1800));
    cover.style.opacity = fade(450, 950) - fade(start - 500, start - 100);
    showScreen(ms);
  }
  return [
    [art, rise(h('p', 'kicker', tr('Чёрный список', 'Blacklist', '블랙리스트')), 0), h('h2', 'big', one(n.title)), cover, box],
    { theme: ['#030304', '#fff4e5'], read: end, onTime },
  ];
}

// Rankings. Every list gets its own chart, so the four music slides do not look the same.
const place = (items, i) => items[i].place ?? 1 + items.findIndex((x) => x.v === items[i].v); // a tie shares the place, like the details page
const ranked = (items, from, to, { round, bar, sub = true, d } = {}) =>
  rows(
    items.slice(from, to),
    (t, i) =>
      h('li', 'row', rowThumb(t.img, round), nm(`${place(items, from + i)}. ${t.name}`, sub && t.sub, bar && meter(t.v, items[0].v)), h('b', 'n', String(t.v))),
    d
  );
const barsRank = (items, n, d = 2) => ranked(items, 0, n, { bar: true, d });
const heroBars = (items) => [
  rise(
    h(
      'figure',
      'hero sm',
      pic(items[0].img, items[0].name),
      h('span', 'n1', '#1'),
      h('figcaption', '', h('b', '', items[0].name), h('span', '', `${items[0].sub} · ${items[0].say}`))
    ),
    2
  ),
  ranked(items, 1, 7, { bar: true, sub: false }),
];
const vinyl = (items) => [
  rise(
    h(
      'div',
      'vinyl',
      h('div', 'disc', pic(items[0].img, items[0].name)),
      h('div', '', h('small', '', '#1'), h('b', '', items[0].name), h('span', '', items[0].sub), h('em', '', items[0].say))
    ),
    2
  ),
  ranked(items, 1, 7, { round: true }),
];
const grid6 = (items) => [
  h(
    'div',
    'tiles' + (items.length > 1 && items[1].place !== 1 ? ' premiere' : ''),
    ...items
      .slice(0, 6)
      .map((t, i) =>
        rise(
          h('div', 'tile', pic(t.img, t.name), h('span', 'n1', '#' + place(items, i)), h('div', '', h('b', '', t.name), h('em', '', `${t.sub} · ${t.say}`))),
          2 + i
        )
      )
  ),
];
const sideHero = (items) => [
  rise(
    h(
      'div',
      'side-hero',
      th(items[0].img, items[0].name, 'cover'),
      h('div', '', h('small', 'kicker', '#1'), h('b', '', items[0].name), h('span', '', items[0].sub), h('em', '', items[0].say))
    ),
    2
  ),
  ranked(items, 1, 8),
];
const podium = (items) => [
  rise(
    h(
      'div',
      'podium',
      ...[1, 0, 2].map((k) => {
        const t = items[k];
        if (!t) return h('div');
        return h(
          'div',
          'step s' + (k + 1),
          h('div', 'face-w', th(t.img, '', 'face'), h('i', 'medal', String(place(items, k)))),
          h('b', '', t.name),
          t.grp && h('small', '', t.grp),
          t.from && h('em', 'noms', ...t.from.map((s) => h('span', '', s))),
          h('div', 'block', h('strong', '', String(place(items, k))), h('span', '', t.say))
        );
      })
    ),
    2
  ),
  ranked(items, 3, 8, { round: true }),
];
const isLink = isLinkText;

// What the slides read: the results, the nominations with counted answers by id, the generation of an answer and the pictures of artists
function resultsData(w) {
  const nom = Object.fromEntries(w.nominations.filter((n) => n.kind !== 'free').map((n) => [n.id, n]));
  // Two first uploads do not suit their slides, so the photo comes from another nomination
  const swapPhoto = (t, id, name) => {
    const img = nom[id]?.top.find((x) => x.name.toLowerCase() === name.toLowerCase())?.img;
    if (t && img) t.img = img;
  };
  swapPhoto(
    w.idols.find((t) => t.name === 'Karina' && t.group === 'aespa'),
    'stage-queen',
    'Karina (aespa)'
  ); // her face is small and turned away
  swapPhoto(
    nom['no-shame']?.top.find((t) => t.name === 'BABYMONSTER'),
    'group',
    'BABYMONSTER'
  ); // shows only Asa
  const genOf = dict(),
    artImg = dict();
  for (const a of w.artists) {
    genOf[a.name.toLowerCase()] = a.gen;
    artImg[a.name] = a.img;
  }
  return { w, nom, noms: Object.values(nom), gen: (t) => t.gen ?? genOf[(t.group || t.name).toLowerCase()], artImg };
}

// A slide is a list of elements. Its id is the switch in slides.js, props are its theme and timing
const slide = (kids, props) => Object.assign(kids, props);

function numbersSlide({ w, nom, noms }) {
  // The opening collage leaves the winners for the reveals and shows each artist once.
  const sleeves = new Map();
  for (const id of ['albums', 'tracks', 'titles']) {
    const n = nom[id];
    if (!n?.top.length) continue;
    for (const t of n.top.slice(lead(n).length)) {
      if (t.img && !sleeves.has(t.artist || t.img)) sleeves.set(t.artist || t.img, t.img);
      if (sleeves.size === 5) break;
    }
    if (sleeves.size === 5) break;
  }
  const total = noms.reduce((s, n) => s + n.top.reduce((a, t) => a + t.votes, 0), 0);
  return slide(
    [
      rise(h('p', 'kicker', tr('Наш год в k-pop', 'Our year in k-pop', '우리의 K-pop 한 해')), 0),
      rise(h('h1', 'big', '2026'), 1),
      sleeves.size && rise(h('div', 'sleeves', ...[...sleeves.values()].map((src) => pic(src))), 2),
      rise(
        h(
          'div',
          'stats',
          h(
            'div',
            'wide',
            h('b', 'huge', String(w.forms)),
            tr(`${plural(w.forms, 'анкета', 'анкеты', 'анкет')}`, `${w.forms === 1 ? 'ballot' : 'ballots'}`, '설문')
          ),
          h('div', '', h('b', '', String(total)), tr(`${plural(total, 'ответ', 'ответа', 'ответов')}`, `${total === 1 ? 'answer' : 'answers'}`, '답변')),
          h(
            'div',
            '',
            h('b', '', String(noms.length)),
            tr(`${plural(noms.length, 'номинация', 'номинации', 'номинаций')}`, `${noms.length === 1 ? 'category' : 'categories'}`, '부문')
          ),
          h(
            'div',
            '',
            h('b', '', String(w.artists.length)),
            tr(`${plural(w.artists.length, 'артист', 'артиста', 'артистов')}`, `${w.artists.length === 1 ? 'artist' : 'artists'}`, '아티스트')
          ),
          h(
            'div',
            '',
            h('b', '', String(w.idols.length)),
            tr(`${plural(w.idols.length, 'айдолка', 'айдолки', 'айдолок')}`, `${w.idols.length === 1 ? 'idol' : 'idols'}`, '아이돌')
          )
        ),
        2
      ),
    ],
    { theme: ['linear-gradient(155deg, #360a45, #9e144d 68%, #ff5269)', '#fff'] }
  );
}

// Music, building up to the album of the year
function musicSlide({ w, nom, calm }, { id, name }, view) {
  if (!nom[id]?.top.length) return null;
  const items = rankPlaces(nom[id].top, (t, i) => nominationTieKey(nom[id], t, i)).map((t) => ({
    name: t.name,
    sub: t.artist,
    img: t.img,
    v: t.points,
    place: t.place,
    say: points(t.points),
  }));
  const { kids, ...timing } = (!calm && REVEALS[id]?.(items, view, w)) || { kids: view(items) };
  return slide([...head(tr('Музыка', 'Music', '음악'), name), ...kids], timing);
}

const FLAG = {
  'Korea, Republic of': ['🇰🇷', tr('Корея', 'South Korea', '한국'), 'KOR'],
  Japan: ['🇯🇵', tr('Япония', 'Japan', '일본'), 'JPN'],
  "China, People's Republic of": ['🇨🇳', tr('Китай', 'China', '중국'), 'CHN'],
  'United States of America': ['🇺🇸', tr('США', 'USA', '미국'), 'USA'],
  Australia: ['🇦🇺', tr('Австралия', 'Australia', '호주'), 'AUS'],
  Canada: ['🇨🇦', tr('Канада', 'Canada', '캐나다'), 'CAN'],
  Thailand: ['🇹🇭', tr('Таиланд', 'Thailand', '태국'), 'THA'],
  Sweden: ['🇸🇪', tr('Швеция', 'Sweden', '스웨덴'), 'SWE'],
  Taiwan: ['🇹🇼', tr('Тайвань', 'Taiwan', '대만'), 'TWN'],
  'Viet Nam': ['🇻🇳', tr('Вьетнам', 'Vietnam', '베트남'), 'VNM'],
  Philippines: ['🇵🇭', tr('Филиппины', 'Philippines', '필리핀'), 'PHL'],
  Indonesia: ['🇮🇩', tr('Индонезия', 'Indonesia', '인도네시아'), 'IDN'],
  'New Zealand': ['🇳🇿', tr('Новая Зеландия', 'New Zealand', '뉴질랜드'), 'NZL'],
};
const flag = (c) => FLAG[c] || ['🏳️', c, 'XXX'];

const PASS_SKIP = new Set(['Elisia|UNIS']); // her uploaded photo does not suit a passport
// The passport of the average idol and the countries: where the named idols come from, their MBTI, height and age, from kpop.db
function passportSlide({ w, noms }) {
  const ids = w.idols,
    tally = (k) => Object.entries(ids.reduce((o, x) => (x[k] && (o[x[k]] = (o[x[k]] || 0) + 1), o), {})).sort((a, b) => b[1] - a[1]);
  const lands = tally('country'),
    types = tally('mbti'),
    mean = (xs, f) => xs.length && Math.round(xs.reduce((a, x) => a + f(x), 0) / xs.length);
  const cm = mean(
      ids.filter((x) => x.height),
      (x) => x.height
    ),
    age = mean(
      ids.filter((x) => x.born),
      (x) => (Date.now() - Date.parse(x.born)) / 31557600000
    );
  if (lands.length < 2 || ids.length < 10) return null;
  // The photos are random idols, not the top ones and not the nomination winners, so the passport does not tell the results
  const won = new Set(
    noms
      .flatMap((n) => (n.top.length ? lead(n) : []))
      .filter((t) => t.stage)
      .map((t) => `${t.stage}|${t.group}`)
  );
  const fits = (x) => x.img && !PASS_SKIP.has(`${x.name}|${x.group}`);
  const rest = shuffle(ids.slice(8).filter((x) => fits(x) && !won.has(`${x.name}|${x.group}`)));
  const faces = [...rest, ...ids.filter((x) => fits(x) && !rest.includes(x)).reverse()].slice(0, 4); // too few left: the least named idols fill the rest
  const [f0, c0, code] = flag(lands[0][0]),
    field = (k, v) => h('div', '', h('small', '', k), h('b', '', v));
  return slide([
    ...head(tr('Айдолки', 'Idols', '아이돌'), tr('Паспорт средней айдолки', 'The average idol’s passport', '평균 아이돌의 여권')),
    rise(
      h(
        'div',
        'pass',
        h('div', 'pass-top', h('span', '', tr('ПАСПОРТ · PASSPORT', 'PASSPORT', '여권 · PASSPORT')), h('span', '', '2026')),
        h(
          'div',
          'pass-body',
          h('div', 'pass-ph', ...faces.map((x) => th(x.img, x.name, 'face-q'))),
          h(
            'div',
            'pass-f',
            field(tr('Гражданство', 'Nationality', '국적'), `${f0} ${c0}`),
            age ? field(tr('Возраст', 'Age', '나이'), tr(`${age} ${plural(age, 'год', 'года', 'лет')}`, `${age} years`, `${age}세`)) : null,
            cm ? field(tr('Рост', 'Height', '키'), tr(`${cm} см`, `${cm} cm`, `${cm}cm`)) : null,
            types.length ? field('MBTI', types[0][0]) : null
          )
        ),
        h('div', 'pass-mrz', `P<${code}MATURE<<WOMAN`.padEnd(44, '<')),
        h('div', 'stamp', h('b', '', tr('ОДОБРЕНО', 'APPROVED', '승인')), 'KPOPMAXXING · 2026')
      ),
      2
    ), // the machine-readable line of a real passport, for the look
    rise(
      h(
        'p',
        'sub',
        tr(`Собрана из ${ids.length} айдолок из анкет`, `Made of the ${ids.length} idols named in the ballots`, `설문에 나온 아이돌 ${ids.length}명의 평균`)
      ),
      2
    ),
    rows(lands.slice(0, 5), ([c, n]) => h('li', 'row', h('span', 'flag', flag(c)[0]), nm(flag(c)[1], null, meter(n, lands[0][1])), h('b', 'n', String(n)))),
  ]);
}

// Where the face is in our photos: object-position in percent and the zoom, for a 4:5 window. A photo not listed shows its upper middle.
const FACES = {
  suikiiikiii: [68.7, 5.6, 1.908],
  annameovv: [65.5, 32, 1.688],
  jiyukiiikiii: [44.8, 0, 1.249],
  asababymonster: [60.8, 24.3, 1.259],
  ahnyujinive: [50, 50, 1],
  reiive: [17.9, 10.3, 1.592],
  sullyoonnmixx: [4.5, 19, 1.225],
  jangwonyoungive: [50, 50, 1],
  lilynmixx: [50, 13.2, 1],
  irohaillit: [23.5, 4.6, 1.824],
};

// The board of titles. It keeps ties and single votes. The first title gets the spotlight
function boardSlide({ nom }) {
  const board = TITLES.map((id) => nom[id]).filter(won2);
  if (board.length < 4) return null;
  const sure = (n) => (clear(n) ? n.top[0] : null);
  const won = dict();
  for (const n of board) {
    const t = sure(n);
    if (t) (won[t.name] ||= { t, k: [] }).k.push(`${one(n.title)} (${t.votes})`);
  }
  const most = Math.max(0, ...Object.values(won).map((x) => x.k.length)),
    queens = Object.values(won).filter((x) => x.k.length === most),
    queen = most >= 2 && queens[0]; // a tie shows them all
  const ties = board.filter((n) => lead(n).length > 1),
    duels = new Map(duelOrder(ties.map(lead)).map((l, i) => [ties[i], l]));
  const photo = (t) => {
    const src = t.photo || t.img,
      [x, y, z] = Object.hasOwn(FACES, t.key) ? FACES[t.key] : [50, 22, 1];
    const p = set(th(src, '', 'face'), { '--x': x + '%', '--y': y + '%', '--z': z });
    p.dataset.zoom = z;
    p.dataset.px = Math.round(150 * z);
    return p;
  };
  return slide(
    [
      h('i', 'beam'),
      ...head(tr('Айдолки', 'Idols', '아이돌'), tr('Доска званий', 'Board of titles', '타이틀 보드')),
      h(
        'div',
        'board',
        ...board.map((n, i) => {
          const l = duels.get(n) || lead(n),
            t = sure(n),
            tie = l.length > 1;
          return set(
            h(
              'div',
              ['spot', tie && 'tie', !i && 'hero', t && queen && queens.some((x) => x.t.name === t.name) && 'mine'].filter(Boolean).join(' '),
              ...l.map((t) => h('div', 'half', photo(t), h('b', '', bare(t)))),
              h('span', 'title', one(n.title)),
              h(
                'em',
                '',
                tie
                  ? tr(`ничья · ${votesEach(l[0].votes)}`, `tie · ${votesEach(l[0].votes)}`, `동률 · ${votesEach(l[0].votes)}`)
                  : votes(l[0].votes) + (t ? '' : tr(' · мало', ' · too few', ' · 부족'))
              )
            ),
            { '--i': i }
          );
        })
      ),
      queen &&
        rise(
          h(
            'div',
            'worst queen',
            th(queen.t.img, '', 'th r'),
            h(
              'div',
              '',
              h('small', 'kicker', tr('Больше всех званий', 'Most titles', '최다 타이틀')),
              h('b', '', queens.map((x) => bare(x.t)).join(' · ')),
              queens.length > 1
                ? tr(`по ${most} ${plural(most, 'званию', 'звания', 'званий')}`, `${most} titles each`, `각 타이틀 ${most}개`)
                : tr(
                    `${most} ${plural(most, 'звание', 'звания', 'званий')}: ${queen.k.join(' · ')}`,
                    `${most} titles: ${queen.k.join(' · ')}`,
                    `타이틀 ${most}개: ${queen.k.join(' · ')}`
                  )
            )
          ),
          8
        ),
    ],
    { read: DENSE }
  );
}

function biasSlide({ nom }) {
  const bias = nom.biases,
    mak = nom.maknae;
  if (!(bias?.top.length >= 3)) return null;
  const cards = bias.top.slice(0, 5),
    first = lead(bias).length;
  return slide(
    [
      ...head(tr('Мои девочки', 'My girls', '내 최애'), tr('Любимые биаски', 'Favorite biases', '최애 멤버')),
      rise(
        h(
          'div',
          `photocards of${cards.length}`,
          ...cards.map((t, i) =>
            h(
              'div',
              i < first ? 'first' : '',
              th(t.img, '', 'face'),
              h('b', '', bare(t)),
              h('span', '', t.group && h('i', '', t.group + ' ·'), points(t.points))
            )
          )
        ),
        2
      ),
      won2(mak) &&
        rise(
          h(
            'div',
            'worst',
            h('div', 'duo', ...won2(mak).map((t) => th(t.img, '', 'face-s'))),
            h(
              'div',
              '',
              h('small', 'kicker', tr('Макнэ года', 'Maknae of the year', '올해의 막내')),
              h('b', '', won2(mak).map(bare).join(' · ')),
              votes(mak.top[0].votes)
            )
          ),
          3
        ),
    ],
    { theme: ['linear-gradient(145deg, #ffe4fa, #c8c0ff 62%, #96d9ff)', '#23103c'] }
  );
}

function idolSlide({ w, nom }) {
  if (!(w.idols[0]?.votes >= 3)) return null;
  const title = nom.idol && one(nom.idol.title);
  const all = new Set(w.idols.flatMap((t) => t.cats.map(([name]) => name))).size;
  const items = w.idols.map((t) => {
    const own = nom.idol?.top.find((x) => x.stage === t.name && x.group === t.group)?.votes,
      rest = t.cats.length - 1;
    const from = own
      ? [title, votes(own), rest > 0 && tr(`и ещё ${countNoms(rest)}`, `and ${countNoms(rest)} more`, `외 ${countNoms(rest)}`)]
      : [countNoms(t.cats.length)];
    return {
      name: t.name,
      grp: t.group,
      img: t.img,
      v: t.points,
      say: points(t.points),
      from: from.filter(Boolean),
      sub: [t.group, countNoms(t.cats.length)].filter(Boolean).join(' · '),
    };
  });
  return slide(
    [
      ...head(tr('Айдолка года', 'Idol of the year', '올해의 아이돌'), tr('По всем номинациям', 'Across all categories', '모든 부문 합산')),
      rise(
        h(
          'p',
          'sub',
          tr(
            `Сумма баллов за ${all} ${plural(all, 'номинацию', 'номинации', 'номинаций')}${title ? `, не только «${title}»` : ''}`,
            `Points from ${countNoms(all)}${title ? `, not only “${title}”` : ''}`,
            `${countNoms(all)} 점수 합계${title ? ` (“${title}”만이 아님)` : ''}`
          )
        ),
        2
      ),
      ...podium(items),
    ],
    { theme: ['radial-gradient(120% 70% at 50% 35%, #4A1A7A, #12061F 75%)', '#fff'] }
  ); // dark, so gold, silver and bronze stand out
}

function ringsSlides(kicker, title, list, awards = false) {
  const slides = [];
  for (let i = 0; i < list.length; i += 6) {
    const cells = list.slice(i, i + 6).map((n, j) => {
      const l = wins(n);
      const cell = rise(
        h(
          'div',
          '',
          ring(pct(l[0].votes, n.respondents), faces2(l)),
          h('small', '', one(n.title)),
          h('b', '', l.map(label).join(' · ')),
          h('em', '', outOf(l[0].votes, n.respondents))
        ),
        2 + j
      );
      cell.dataset.nomId = n.id;
      return cell;
    });
    slides.push(
      slide([...head(kicker, title), h('div', awards ? 'awards' : list.length - i > 4 ? 'rings many' : 'rings', ...cells)], awards && { theme: PALETTE[5] })
    );
  }
  return slides;
}

function winnersSlides({ nom }) {
  const won = (ids) => ids.map((id) => nom[id]).filter(wins);
  const artists = won(['group', 'solo', 'debut', 'rookie', 'nugu', 'choreo']),
    shames = won(['shame', 'no-shame', 'hate-love']);
  if (artists.length + shames.length <= 6)
    return ringsSlides(tr('Номинации', 'Categories', '부문'), tr('Лидеры номинаций', 'Category leaders', '부문별 1위'), [...artists, ...shames]); // two half-empty slides make one full
  const posters = shames.map((n, i) => {
    const leaders = wins(n);
    return rise(
      h(
        'div',
        'confession',
        h('small', '', one(n.title)),
        ...leaders.map((t) => h('figure', 'hero', pic(t.img), h('figcaption', '', h('b', '', label(t)), h('span', '', outOf(t.votes, n.respondents)))))
      ),
      i + 2
    );
  });
  return [
    ...ringsSlides(tr('Артисты', 'Artists', '아티스트'), tr('Артисты года', 'Artists of the year', '올해의 아티스트들'), artists, true),
    slide([...head(tr('Признания', 'Confessions', '고백'), tr('Без осуждения', 'No judgment', '비난 금지')), ...posters]),
  ];
}

const answerName = (t) => bare(t) + (t.stage && t.group ? ` (${t.group})` : '');
const entry = ({ nick, note }, face, answer) =>
  h('div', note ? 'entry' : 'entry silent', face, h('div', '', note && h('b', '', `«${note}»`), h('small', '', answer && answer + ' · ', nick)));

function lossSlide({ w, nom }) {
  const n = nom.loss;
  if (!n?.top.length) return null;
  const l = lead(n),
    notes = l.flatMap((t) => voterLines(t).map((x) => entry(x, avatar(w, x.nick, 'ava'), l.length > 1 && bare(t))));
  const stagger = Math.min(90, 1500 / Math.max(1, notes.length));
  return slide(
    [
      ...head(tr('На прощание · 2026', 'Farewell · 2026', '작별 · 2026'), one(n.title)),
      rise(
        h(
          'figure',
          'obituary',
          h('div', 'memorial', faces2(l.slice(0, 2))),
          h(
            'figcaption',
            '',
            h('b', '', l.slice(0, 3).map(bare).join(' · ') + (l.length > 3 ? ' ' + andMore(l.length - 3) : '')),
            h('span', '', (l.length > 1 ? votesEach : votes)(l[0].votes))
          )
        ),
        2
      ),
      h('div', 'wall', set(h('div', 'wall-in', ...notes.map((x, j) => set(x, { '--k': j }))), { '--sd': Math.round(700 + notes.length * stagger) + 'ms' })),
    ],
    { theme: ['#1b1b20', '#faf6eb'], read: DENSE }
  );
}

function shameSlide(n) {
  if (!n?.top.length) return null;
  const { frames, read } = broadcastFrames(n);
  const [first, ...rest] = one(n.title).split(' ');
  const air = (p, ...strip) =>
    h(
      'div',
      'air-cover',
      h('div', 'press-shot', p && h('div', '', p)),
      h('b', 'station', 'KMX'),
      h('div', 'news', h('h2', '', h('span', '', first), ' ' + rest.join(' ')), h('div', 'news-strip', ...strip))
    );
  let cells;
  // Stack complete billboard frames in one grid cell so the LED wipe sweeps cover and text together.
  const els = frames.map(({ who, img, votes: count, replies, single }) => {
    if (single) {
      const s = single.length;
      cells = h(
        'div',
        s < 4 ? 'air-cells few' : 'air-cells',
        ...single.map((x) =>
          h('div', '', th(x.img, [...x.who][0], 'cover'), h('div', '', h('strong', '', x.who), x.text && h('b', '', x.text), h('small', '', x.nick)))
        )
      );
      return h(
        'div',
        'air-frame all',
        air(null, h('b', '', (frames.length > 1 ? moreAnswers : answers)(s)), h('span', '', s > 1 ? votesEach(1) : votes(1))),
        cells
      );
    }
    const p = img ? pic(img) : null;
    if (p?.tagName === 'IMG') p.onload = () => p.classList.toggle('wide', p.naturalWidth > p.naturalHeight);
    return h(
      'div',
      'air-frame',
      air(p, h('b', '', who), h('span', '', votes(count))),
      h('div', '', ...replies.map((x) => h('div', 'air-reply', h('small', '', x.nick), h('div', '', x.text))))
    );
  });
  const screen = h('div', 'air-screen', ...els);
  screen.setAttribute('role', 'group');
  screen.setAttribute('aria-label', tr('Ответы участников', 'Voters’ answers', '참여자 답변'));
  screen.setAttribute('aria-live', 'polite');
  let current = -1,
    prev = -1;
  function onTime(ms, still) {
    if (still) return;
    if (current >= 0 && ms >= frames[current].start && ms < (frames[current + 1]?.start ?? read)) return;
    const i = frames.findLastIndex((f) => f.start <= ms);
    if (i === current) return;
    if (prev >= 0) els[prev].classList.remove('prev');
    if (current >= 0) {
      els[current].classList.remove('current', 'wipe');
      if (i > current) {
        els[current].classList.add('prev');
        prev = current;
      } else prev = -1;
    }
    current = i;
    els[i].classList.add('current');
    screen.classList.toggle('grown', !!frames[i].single);
    if (prev >= 0) els[i].classList.add('wipe');
  }
  onTime(0);
  const board = h('div', 'billboard', screen),
    street = h('div', 'broadcast', board);
  // The last screen makes the billboard taller. If the answers do not fit, the text shrinks, then the nicks join the names, and only then do long comments lose lines.
  if (cells)
    new ResizeObserver(() => {
      if (!street.clientHeight) return; // the slide is not mounted
      const { paddingTop, paddingBottom } = getComputedStyle(street);
      const room = street.clientHeight - parseFloat(paddingTop) - parseFloat(paddingBottom) - (board.offsetHeight - board.clientHeight);
      const height = () => cells.previousSibling.offsetHeight + cells.offsetHeight;
      const full = board.clientWidth / (cells.children.length < 4 ? 20 : 28);
      let px = full,
        lines = 99,
        dense = false;
      for (;;) {
        set(cells, { '--px': px + 'px', '--lines': lines }).classList.toggle('dense', dense);
        if (height() <= room || lines === 1) break;
        if (px > (dense ? 9 : 10)) px -= 0.5;
        else if (dense) lines = Math.min(lines, 12) - 1;
        else {
          dense = true;
          px = full;
        }
      }
      screen.style.setProperty('--full', height() + 'px');
    }).observe(street);
  return slide([street], { theme: ['#101419', '#fff'], read, onTime });
}

// The flop: the leaders with every voter, the other answers with two votes or more, then all the single votes on one screen.
function voteScreens(w, n, start) {
  const { lead: top, next, single } = votePages(n);
  const screens = [...top, ...next].map((items) => ({
    el: h(
      'div',
      'screen',
      ...items.map(({ t, lines }) =>
        h('section', '', h('header', '', h('b', '', answerName(t)), h('span', '', votes(t.votes))), ...lines.map((x) => entry(x, avatar(w, x.nick, 'ava'))))
      )
    ),
    time: 2600 + items.flatMap((x) => x.lines).reduce((sum, x) => sum + Math.max(250, 30 * (x.note?.length || 0)), 0),
  }));
  if (single.length) {
    const title = `${(screens.length ? moreAnswers : answers)(single.length)}${single.length > 1 ? ' ' + votesEach(1) : ', ' + votes(1)}`;
    screens.push({
      el: h(
        'div',
        'screen singles',
        h('p', 'kicker', title),
        h(
          'div',
          single.length > 10 ? 'cells dense' : 'cells',
          ...single.map((t) => {
            const [{ nick, note }] = voterLines(t);
            return h('div', '', th(t.img, '', 'cover'), h('div', '', h('strong', '', answerName(t)), note && h('b', '', `«${note}»`), h('small', '', nick)));
          })
        )
      ),
      time: 2400 + 170 * single.length,
    });
  }
  let end = start,
    current;
  for (const s of screens) {
    s.at = end;
    end += s.time;
  }
  return {
    box: h('div', 'screens', ...screens.map((s) => s.el)),
    end,
    onTime(ms) {
      const shown = screens.findLast((s) => ms >= s.at);
      if (shown === current) return;
      current = shown;
      for (const s of screens) s.el.classList.toggle('shown', s === shown);
    },
  };
}

function flopSlide({ w, nom }) {
  const n = nom.flop;
  if (!n?.top.length) return null;
  return slide(...flopNotebook(w, n));
}

// Love and hate: an artist some named among their favourites and others as the shame or the flop of the year. An idol counts for her group.
function lovehateSlide({ w, nom }) {
  const artBy = dict(w.artists.map((a) => [a.name.toLowerCase(), a])),
    hate = new Map();
  for (const id of ['shame-year', 'flop'])
    for (const t of nom[id]?.top || []) {
      const a = artBy[(t.group || t.name).toLowerCase()];
      if (!a) continue;
      if (!hate.has(a)) hate.set(a, new Set());
      for (const [nick] of t.voters) hate.get(a).add(nick);
    }
  const torn = [...hate]
    .map(([a, s]) => ({ a, no: s.size, both: a.voters.filter((n) => s.has(n)) }))
    .filter((x) => x.a.people >= 3 && x.no >= 2)
    .sort((x, y) => y.a.people * y.no - x.a.people * x.no || y.no - x.no);
  if (!torn.length) return null;
  const x = torn[0],
    { a } = x;
  return slide([
    ...head(tr('Любовь и ненависть', 'Love and hate', '사랑과 미움'), a.name),
    rise(
      h(
        'div',
        'unite torn',
        ring(pct(a.people, a.people + x.no), pic(a.img, a.name)),
        h('b', 'huge frac', `${a.people}:${x.no}`),
        h(
          'span',
          '',
          tr(
            `${a.people} ${plural(a.people, 'анкета', 'анкеты', 'анкет')} в любимых, ${x.no} в позоре или флопе года`,
            `${a.people} ${a.people === 1 ? 'ballot' : 'ballots'} among favorites, ${x.no} as the shame or flop of the year`,
            `최애 ${a.people}명, 올해의 망신·플롭 ${x.no}명`
          )
        )
      ),
      2
    ),
    x.both.length > 0 &&
      rise(
        h(
          'div',
          'worst both',
          h('small', 'kicker', tr('И любят, и ругают', 'Love it and roast it', '사랑하면서 욕하는 사람들')),
          h('div', '', ...x.both.map((nick) => h('figure', '', avatar(w, nick, 'ava'), h('figcaption', '', nick))))
        ),
        3
      ),
  ]);
}

// The top twelve at once: four monitors with charts and a board of eight.
function agenciesSlide({ w, nom }) {
  if (!w.agencies.length) return null;
  const worst = nom['agency-worst'],
    bad = wins(worst);
  const rep = new Map();
  for (const [id, side] of [
    ['agency-best', 'up'],
    ['agency-worst', 'down'],
  ]) {
    for (const t of nom[id]?.top || []) {
      if (!rep.has(t.name)) rep.set(t.name, { up: 0, down: 0 });
      rep.get(t.name)[side] += t.votes;
    }
  }
  const colours = ['#62ffd3', '#ffd562', '#6bb5ff', '#d699ff', '#ff9286'];
  const line = (i) => ({ '--line': colours[i % colours.length] });
  const issuer = (a) => h('div', 'issuer', a.img ? logo(a.img) : h('span', 'logo', mono(a.name)), h('strong', '', short(a.name)));
  const breakdown = (a, count) =>
    h(
      'small',
      '',
      a.list
        .slice(0, count)
        .map(([name, points]) => name + ' ' + points)
        .join(' · ')
    );
  const ballot = (a) => {
    const { up, down } = rep.get(a.name) || {};
    return [h('span', 'bid', up ? '▲ ' + up : '–'), h('span', 'ask', down ? '▼ ' + down : '–')];
  };
  const listed = w.agencies.slice(0, 12);
  const ticker = h('div', 'ticker', ...listed.map((a, i) => set(h('span', '', short(a.name), h('b', '', a.points)), line(i))));
  const tape = h('div', 'tape', ticker, ticker.cloneNode(true));
  tape.setAttribute('aria-hidden', 'true');
  tape.style.setProperty('--period', Math.max(10, listed.length * 1.5) + 's');
  const history = agencyIndices(w);
  const monitors = h(
    'div',
    'monitors',
    ...listed
      .slice(0, 4)
      .map((a, i) =>
        set(
          h('div', 'monitor', issuer(a), h('div', 'reading', h('b', '', a.points), ...ballot(a)), indexPlot(history[i], w.agencies[0].points), breakdown(a, 1)),
          line(i)
        )
      )
  );
  const rest = listed.slice(4);
  const table =
    rest.length > 0 &&
    h('div', 'listing', ...rest.map((a, i) => set(h('div', 'quote', issuer(a), h('div', 'reading', h('b', '', a.points), ...ballot(a))), line(i + 4))));
  const labels = bad?.length === 1 ? w.agencies.filter((a) => a.holding === bad[0].name) : [];
  return slide(
    [
      ...head(tr('Биржа агентств', 'Agency exchange', '소속사 거래소'), tr('Котировки года', 'Quotes of the year', '올해의 시세')),
      tape,
      h('div', 'market', monitors, table),
      bad &&
        h(
          'div',
          'worst',
          h('div', 'logos', ...bad.map((t) => (t.img ? logo(t.img) : h('span', 'logo', '?')))),
          h(
            'div',
            '',
            h('small', 'kicker', tr('Худшее агентство', 'Worst agency', '최악의 소속사')),
            h('b', '', bad.map((t) => short(t.name)).join(' · ')),
            outOf(bad[0].votes, worst.respondents),
            labels.length > 0 && tr(' · Индекс саблейблов ', ' · Sublabel index ', ' · 산하 레이블 지수 ') + labels.reduce((sum, a) => sum + a.points, 0)
          )
        ),
    ],
    {
      theme: ['#081e21', '#e3fff3'],
      read: 8000,
    }
  );
}

function artistSlide({ w }) {
  if (!w.artists.length) return null;
  const items = w.artists.map((a) => ({ name: a.name, img: a.img, v: a.points, sub: a.agency && short(a.agency) }));
  return slide([...head(tr('Артист года', 'Artist of the year', '올해의 아티스트'), tr('Больше всех баллов', 'Most points', '최고 점수')), barsRank(items, 8)]);
}

// The artist of the year again, when at least half of the forms named them
function uniteSlide({ w }) {
  const a1 = w.artists[0];
  if (!a1 || a1.people * 2 < w.forms) return null;
  const wide = w.artists
    .slice(1)
    .sort((a, b) => b.people - a.people)
    .slice(0, 5);
  return slide([
    ...head(
      tr('Объединяет всех', 'Unites everyone', '모두의 선택'),
      tr(`${a1.people} из ${w.forms} назвали ${a1.name}`, `${a1.people} of ${w.forms} named ${a1.name}`, `${w.forms}명 중 ${a1.people}명이 ${a1.name} 선택`)
    ),
    rise(
      h(
        'div',
        'unite',
        ring(pct(a1.people, w.forms), pic(a1.img, a1.name)),
        h(
          'div',
          '',
          h('b', 'huge frac', pct(a1.people, w.forms) + '%'),
          h(
            'span',
            '',
            tr(
              `анкет, ${votes(a1.votes)} в ${a1.cats.length} ${plural(a1.cats.length, 'номинации', 'номинациях', 'номинациях')}`,
              `of ballots, ${votes(a1.votes)} in ${countNoms(a1.cats.length)}`,
              `의 설문, ${countNoms(a1.cats.length)}에서 ${votes(a1.votes)}`
            )
          )
        )
      ),
      2
    ),
    rise(
      h('p', 'sub', tr('Сколько анкет назвали артиста хотя бы раз', 'How many ballots named the artist at least once', '아티스트를 한 번 이상 언급한 설문 수')),
      2
    ),
    rows(wide, (a) => h('li', 'row', rowThumb(a.img, true), nm(a.name, null, meter(a.people, w.forms)), h('b', 'n', `${a.people}/${w.forms}`))),
  ]);
}

function generationsSlide({ w, noms, gen, artImg }) {
  const g = Object.fromEntries(w.generations.map((x) => [x.gen, x]));
  if (!g[5] || !g[4]) return null;
  const p = pct(g[5].points, g[5].points + g[4].points);
  const won = { 5: 0, 4: 0 },
    rounds = [];
  for (const n of noms) {
    if (!clear(n)) continue;
    const team = gen(n.top[0]);
    if (team !== 5 && team !== 4) continue;
    won[team]++;
    rounds.push({ title: one(n.title), ycc: won[5], oldcc: won[4] });
  }
  const side = (x) =>
    h(
      'div',
      'gen-col',
      h(
        'header',
        '',
        tr(
          `${x.points.toLocaleString('ru-RU')} ${plural(x.points, 'балл', 'балла', 'баллов')}`,
          `${x.points.toLocaleString('en-US')} points`,
          `${x.points.toLocaleString('ko-KR')}점`
        )
      ),
      ...x.list.slice(0, 4).map(([n, v]) => h('div', 'row', rowThumb(artImg[n], true), nm(n, String(v))))
    );
  const team = (name, gen) => h('span', '', name, h('small', '', GENS(gen)));
  const title = h('span', 'duel', team('YCC', 5), h('i', '', 'vs'), team('OLDCC', 4));
  return slide(
    [
      ...head(tr('Битва поколений', 'Battle of generations', '세대 대결'), title),
      rise(h('div', 'tug-num', h('b', '', p + '%'), h('b', '', 100 - p + '%')), 2),
      rise(h('div', 'tug', set(h('i'), { width: p + '%' })), 2),
      rise(h('div', 'gen-cols', side(g[5]), side(g[4])), 3),
      rounds.length > 0 && rise(h('div', 'score-line', tr('Победы в номинациях', 'Categories won', '부문 승리'), h('b', '', `${won[5]} : ${won[4]}`)), 4),
    ],
    { rounds }
  );
}

// Out of one's generation: whose points lean the most to a generation the rest barely named. Artists with no known generation are left out.
function outgenSlide({ w }) {
  const allG = Object.fromEntries(w.generations.map((x) => [x.gen, x.points])),
    sumG = w.generations.reduce((s, x) => s + x.points, 0);
  const topG = w.generations.toSorted((a, b) => b.points - a.points)[0]?.gen,
    mineG = dict();
  for (const a of w.artists)
    if (a.gen)
      for (const [nick, [p]] of Object.entries(a.by)) {
        const x = (mineG[nick] ||= {});
        x[a.gen] = (x[a.gen] || 0) + p;
      }
  const outs = Object.entries(mineG)
    .filter(([nick]) => w.people[nick]?.answers >= 20)
    .map(([nick, x]) => {
      const sum = Object.values(x).reduce((s, v) => s + v, 0);
      const [g, d] =
        Object.keys(x)
          .filter((k) => +k !== topG)
          .map((k) => [+k, x[k] / sum - allG[k] / sumG])
          .sort((a, b) => b[1] - a[1])[0] || [];
      return { nick, x, sum, g, d };
    })
    .filter((o) => o.g)
    .sort((a, b) => b.d - a.d);
  if (!(outs[0]?.d >= 0.15)) return null;
  const o = outs[0],
    o2 = outs[1]?.d >= 0.15 && outs[1],
    of = pct(o.x[o.g], allG[o.g]);
  return slide([
    ...head(
      tr('Вне своего поколения', 'Out of one’s generation', '세대를 벗어난 취향'),
      tr(`Пока все слушали ${GENS(topG)}`, `While everyone played ${GENS(topG)}`, `모두가 ${GENS(topG)}를 들을 때`)
    ),
    rise(
      h(
        'div',
        'hero8 with-ava',
        avatar(w, o.nick, 'ava'),
        h('b', 'huge', pct(o.x[o.g], o.sum) + '%'),
        h(
          'div',
          '',
          h('b', 'who', cut(o.nick, 28)),
          h(
            'span',
            '',
            tr(
              `баллов ушло ${GENS(o.g)}, у всех вместе ${pct(allG[o.g], sumG)}%`,
              `of points went to ${GENS(o.g)}, ${pct(allG[o.g], sumG)}% for everyone together`,
              `의 점수가 ${GENS(o.g)}에게, 전체 평균은 ${pct(allG[o.g], sumG)}%`
            )
          ),
          of >= 30 &&
            h(
              'small',
              'hi',
              tr(`это ${of}% всех баллов ${GENS(o.g)} за год`, `that is ${of}% of all ${GENS(o.g)} points this year`, `올해 ${GENS(o.g)} 전체 점수의 ${of}%`)
            )
        )
      ),
      2
    ),
    rows(
      Object.keys(o.x)
        .sort((a, b) => b - a)
        .map(Number),
      (k) =>
        h(
          'li',
          'row own',
          h('b', 'n', GENS(k).replace(' gen', '')),
          h(
            'div',
            'nm',
            h('strong', '', `${pct(o.x[k], o.sum)}%`),
            h('span', '', tr(`у всех ${pct(allG[k], sumG)}%`, `${pct(allG[k], sumG)}% for everyone`, `전체 ${pct(allG[k], sumG)}%`)),
            meter(o.x[k], o.sum)
          )
        ),
      3
    ),
    o2 &&
      rise(
        h(
          'div',
          'worst',
          avatar(w, o2.nick, 'ava'),
          h(
            'div',
            '',
            h('small', 'kicker', tr('Тоже не со всеми', 'Also off the beaten path', '역시 남다른 취향')),
            h('b', '', cut(o2.nick, 28)),
            tr(
              `${pct(o2.x[o2.g], o2.sum)}% баллов ушло ${GENS(o2.g)}, у всех ${pct(allG[o2.g], sumG)}%`,
              `${pct(o2.x[o2.g], o2.sum)}% of points went to ${GENS(o2.g)}, ${pct(allG[o2.g], sumG)}% for everyone`,
              `점수의 ${pct(o2.x[o2.g], o2.sum)}%가 ${GENS(o2.g)}에게, 전체는 ${pct(allG[o2.g], sumG)}%`
            )
          )
        ),
        4
      ),
  ]);
}

// A nomination in people's own words, when three or more answered it
const freeAnswers = (w, id) => w.nominations.find((n) => n.id === id && n.kind === 'free' && n.top.length >= 3);

function outfitSlide({ w }) {
  const outfit = freeAnswers(w, 'outfit');
  const caption = (t) => t.caption || (isLink(t.name) ? '' : t.name.replace(/\s*\|.*$/, '').trim());
  const looks = outfit?.top.filter((t) => t.img || caption(t));
  if (!looks?.length) return null;
  const idols = [...w.idols].sort((a, b) => b.name.length - a.name.length);
  const named = (s) => idols.find((i) => s.toLowerCase().startsWith(i.name.toLowerCase()) && /^[\s,(]|^$/.test(s.slice(i.name.length)))?.name;
  const { stage, read, onTime } = fashionIssue(
    looks.map((t) => {
      const text = caption(t),
        parts = t.idol
          ? [t.idol]
          : text
              .split(/\s*[,&]\s*/)
              .map(named)
              .filter(Boolean);
      const person = parts[0] || text.match(/^([A-ZА-ЯЁ][A-Za-zА-Яа-яЁё\d.'’-]{1,23})(?=\s+(?:в|на|из|с|во)\s|[,(]|$)/u)?.[1];
      return {
        src: t.img,
        caption: text,
        nick: t.voters[0][0],
        people: parts.length ? [...new Set(parts)] : person ? [person] : [],
        count: t.votes || t.voters.length,
      };
    })
  );
  return slide([...head(tr('Своими словами', 'In their own words', '직접 쓴 답변'), one(outfit.title)), stage], { read, onTime, theme: PALETTE[4] });
}

// The leaders get a full frame each, then the strip zooms out to a contact sheet with all the others.
function choreoSlide({ nom }) {
  if (!nom.choreo?.top.length) return null;
  const { full, rest, frame, sheetAt, time } = choreoPlan(nom.choreo);
  const card = (t, name = t.name) => {
    const image = th(t.img, t.name, 'shot-ph');
    image.dataset.thumbnailOnly = '';
    return h(
      'figure',
      'shot',
      image,
      h('figcaption', '', h('b', '', name), h('strong', '', t.artist), h('span', '', t.voters.map(([nick]) => nick).join(', ')))
    );
  };
  const cards = full.map((t) => card(t)),
    strip = h('div', 'spool', ...cards);
  // Continue the strip past both edges without adding votes or playback time.
  if (full.length && nom.choreo.top.length > 1) {
    const edge = (t) => {
      const copy = card(t);
      copy.setAttribute('aria-hidden', 'true');
      return copy;
    };
    strip.prepend(edge(nom.choreo.top.at(-1)));
    strip.append(edge(rest[0] || full[0]));
  }
  const n = rest.length,
    cols = n < 9 ? Math.min(n, 2) : n < 16 ? 3 : 4;
  // Blank frames finish the last row, so every strip is equally long.
  const blanks = Array.from({ length: (cols - (n % cols)) % cols }, () => h('div', 'shot'));
  const even = rest.every((t) => t.votes === rest[0].votes);
  const small = (t) => {
    const cell = card(t, t.name.replace(/\s*[([]feat\..*?[)\]]/i, ''));
    if (!even) cell.append(h('small', '', String(t.votes)));
    return cell;
  };
  const sheet = n > 0 && set(h('div', 'sheet', ...rest.map(small), ...blanks), { '--cols': cols, '--rows': Math.ceil(n / cols) });
  const film = h('div', 'film', full.length > 0 && strip, sheet);
  const top =
    full.length > 1
      ? tr(`Ничья: ${votesEach(full[0].votes)}`, `Tie: ${votesEach(full[0].votes)}`, `동률: ${votesEach(full[0].votes)}`)
      : full.length
        ? (n ? tr('Больше всех: ', 'Most: ', '최다: ') : '') + votes(full[0].votes)
        : '';
  const others = `${full.length ? tr(`Ещё ${n} ${plural(n, 'танец', 'танца', 'танцев')}`, `${n} more ${n === 1 ? 'dance' : 'dances'}`, `그 외 안무 ${n}개`) : tr(`${n} ${plural(n, 'танец', 'танца', 'танцев')}`, `${n} ${n === 1 ? 'dance' : 'dances'}`, `안무 ${n}개`)}${n && even ? (n > 1 ? ' ' + votesEach(rest[0].votes) : ', ' + votes(rest[0].votes)) : ''}`;
  const [kicker, title] = head(top || others, one(nom.choreo.title));
  let current = -1;
  return slide([kicker, title, film], {
    theme: ['#261713', '#ffdca6'],
    read: Math.max(READ, time),
    onTime(ms) {
      const k = n && ms >= sheetAt ? full.length : Math.min(full.length - 1, Math.floor(ms / frame));
      if (k === current) return;
      current = k;
      const all = k === full.length;
      film.classList.toggle('all', all);
      kicker.textContent = all ? others : top;
      strip.style.setProperty('--frame', strip.children.length > full.length ? k + 1 : k);
      cards.forEach((c, j) => c.classList.toggle('active', k === j));
    },
  });
}

// The event of the year as a Telegram chat: our question goes out, the answers come in one by one, each after "typing", and push the old ones up
function eventSlide({ w }) {
  const ev = w.nominations.find((n) => n.id === 'event' && n.kind === 'free');
  if (!ev?.top.length) return null;
  const all = ev.top.map((t, i) => ({ i, x: t.name, img: t.img, who: t.voters[0][0], nick: cut(t.voters[0][0], 24) }));
  const linked = (x) =>
    x.split(/((?:https?:\/\/|www\.)\S+|\S+\.(?:com|ru|be|tv)\b\S*)/i).map((p, k) => (k % 2 ? h('a', '', p.replace(/^https?:\/\/(www\.)?/, '')) : p)); // only the url is blue, not the words around it
  const picked = (ev.picks || []).flatMap((nick) => all.find((a) => a.who === nick) || []);
  const said = picked.length
    ? picked
    : all
        .toSorted((a, b) => !!(b.img && b.x) - !!(a.img && a.x))
        .slice(0, 8)
        .sort((a, b) => a.i - b.i);
  const icon = (cls, d, box = '0 0 24 24') =>
    h(
      'span',
      cls,
      svg(
        'svg',
        { viewBox: box, 'aria-hidden': 'true' },
        svg('path', { d, fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' })
      )
    );
  const ava = (s) => avatar(w, s.who, 'tga');
  const Q = tr('Событие года: что запомнилось больше всего?', 'Event of the year: what do you remember most?', '올해의 사건: 가장 기억에 남는 일은?'),
    T0 = 600,
    STEP = Math.min(1500, 10500 / (said.length - 1)),
    at = (k) => T0 + 900 + k * STEP;
  const time = (t, read) => h('span', 'tgtm', t, read && icon('tgck', 'M1 7l3 3 6-7M8 9.5l.5.5 6-7', '0 0 16 12'));
  const msg = (s, k) =>
    set(
      h(
        'div',
        'tgm',
        ava(s),
        h(
          'div',
          'tgb' + (s.img ? ' pic' : ''),
          set(h('b', '', s.nick), { '--c': nickColour(s.who) }),
          h('div', 'tgr', h('b', '', tr('Админ', 'Admin', '관리자')), h('span', '', Q)),
          s.img && pic(s.img, ''),
          h('p', '', ...linked(s.x), time(`23:${41 + k * (said.length > 8 ? 1 : 2)}`))
        )
      ),
      { '--t': at(k) + 'ms' }
    );
  const typing = (s, k) => set(h('div', 'tgm tgty', ava(s), h('div', 'tgb', h('i'), h('i'), h('i'))), { '--t': at(k) - 900 + 'ms' });
  return slide(
    [
      rise(h('p', 'kicker', tr('Событие года', 'Event of the year', '올해의 사건')), 0),
      h(
        'div',
        'tg',
        h(
          'div',
          'tgw',
          h(
            'div',
            'tgl',
            set(h('div', 'tgd', tr('31 декабря', 'December 31', '12월 31일')), { '--t': '200ms' }),
            set(h('div', 'tgm out', h('div', 'tgb', h('p', '', Q + tr(' Пишите в ответ', ' Reply below', ' 답장해 주세요'), time('23:40', true)))), {
              '--t': T0 + 'ms',
            }),
            ...said.flatMap((s, k) => [typing(s, k), msg(s, k)])
          )
        ),
        h(
          'div',
          'tgi',
          icon('tgic', 'M21 11l-8.5 8.5a5 5 0 01-7-7L14 4a3.3 3.3 0 014.7 4.7l-8.5 8.5a1.7 1.7 0 01-2.4-2.4L15.5 7'),
          h('span', '', tr('Сообщение', 'Message', '메시지')),
          icon('tgic', 'M12 3a3 3 0 00-3 3v6a3 3 0 006 0V6a3 3 0 00-3-3zM5 11a7 7 0 0014 0M12 18v3')
        )
      ),
    ],
    {
      intro: at(said.length - 1) + 600,
      read: 3500,
      theme: [
        'radial-gradient(circle at 15% 25%, #e8eab0, transparent 45%), radial-gradient(circle at 85% 70%, #8cc39c, transparent 55%), radial-gradient(circle at 70% 10%, #c9dc9a, transparent 40%), #b6d19e',
        '#1b2a12',
      ],
    }
  ); // a chat wallpaper
}

// Fans of the year: the share of one's answers about one artist
function fansSlide({ w, artImg }) {
  const fans = Object.entries(w.people)
    .filter(([, x]) => x.answers >= 20 && x.fav)
    .map(([nick, x]) => ({ nick, all: x.answers, a: x.fav[0], n: x.fav[1], p: pct(x.fav[1], x.answers) }))
    .sort((a, b) => b.p - a.p);
  if (fans.length < 3) return null;
  const f = fans[0];
  return slide([
    ...head(tr('Фажики года', 'Stans of the year', '올해의 광팬'), tr('Все ответы про одних', 'All about one act', '오직 한 팀만')),
    rise(
      h(
        'div',
        'unite',
        ring(f.p, pic(artImg[f.a], f.a)),
        h(
          'div',
          '',
          h('small', 'kicker', tr('Фажик года', 'Stan of the year', '올해의 광팬')),
          h('b', 'who', f.nick),
          h(
            'span',
            '',
            tr(
              `${f.n} из ${f.all} ${plural(f.all, 'ответа', 'ответов', 'ответов')} про ${f.a}`,
              `${f.n} of ${f.all} answers are about ${f.a}`,
              `답변 ${f.all}개 중 ${f.n}개가 ${f.a}`
            )
          ),
          h('b', 'huge frac', f.p + '%')
        )
      ),
      2
    ),
    rows(
      fans.slice(1, 6),
      (x) =>
        h(
          'li',
          'row',
          rowThumb(artImg[x.a], true),
          nm(x.nick, tr(`${x.n} из ${x.all} про ${x.a}`, `${x.n} of ${x.all} about ${x.a}`, `${x.all}개 중 ${x.n}개가 ${x.a}`)),
          h('b', 'n', x.p + '%')
        ),
      3
    ),
  ]);
}

// The solo carry: how far a top artist falls without one form. Ranked like the server: points, then mentions, with one person's picks last.
function carrySlide({ w }) {
  const left = (b, nick) => {
    const m = b.by[nick];
    return [b.points - (m?.[0] || 0), b.votes - (m ? m[1].reduce((s, c) => s + c[1], 0) : 0)];
  };
  const carries = w.artists
    .slice(0, 15)
    .filter((a) => a.people >= 3)
    .flatMap((a) =>
      Object.entries(a.by).map(([nick, [p]]) => {
        const [ap, av] = left(a, nick),
          now =
            1 +
            w.artists.filter((b) => {
              if (b === a || b.people - !!b.by[nick] < 2) return false;
              const [bp, bv] = left(b, nick);
              return bp > ap || (bp === ap && bv > av);
            }).length;
        return { a, nick, p: pct(p, a.points), was: w.artists.indexOf(a) + 1, now };
      })
    )
    .sort((x, y) => y.now - y.was - (x.now - x.was) || y.p - x.p);
  const carry = [];
  for (const c of carries) if (c.p >= 40 && !carry.some((x) => x.a === c.a || x.nick === c.nick)) carry.push(c);
  if (!(carry[0]?.p >= 50 && carry[0].now - carry[0].was >= 5)) return null;
  const c = carry[0];
  // The → glyph comes from a fallback font, thin and low next to Unbounded digits, so the arrow is drawn to their weight.
  const move = (cls, x) =>
    h(
      'b',
      cls + ' move',
      '#' + x.was,
      h(
        'i',
        '',
        svg(
          'svg',
          { viewBox: '0 0 24 16', 'aria-hidden': 'true' },
          svg('path', {
            d: 'M2 8h18M14 2l6 6-6 6',
            fill: 'none',
            stroke: 'currentColor',
            'stroke-width': 3.4,
            'stroke-linecap': 'round',
            'stroke-linejoin': 'round',
          })
        )
      ),
      x.now
    );
  return slide([
    ...head(
      tr('Сольный керри', 'Solo carry', '단독 캐리'),
      tr(`Минус ${c.now - c.was} ${plural(c.now - c.was, 'место', 'места', 'мест')}`, `Down ${c.now - c.was} places`, `${c.now - c.was}계단 하락`)
    ),
    rise(
      h(
        'div',
        'unite',
        ring(c.p, pic(c.a.img, c.a.name)),
        h(
          'div',
          '',
          h('small', 'kicker', c.a.name),
          h('b', 'who', c.nick),
          h('span', '', tr(`${c.p}% баллов из одной анкеты`, `${c.p}% of the points from one ballot`, `설문 하나에서 점수의 ${c.p}%`))
        )
      ),
      2
    ),
    rise(
      h(
        'div',
        'carry-drop',
        tr(`Без этой анкеты ${c.a.name} опустились бы`, `Without this ballot ${c.a.name} would drop`, `이 설문이 없었다면 ${c.a.name}의 순위는`),
        move('huge frac', c)
      ),
      2
    ),
    carry.length > 1 &&
      rows(
        carry.slice(1, 5),
        (x) =>
          h(
            'li',
            'row',
            rowThumb(x.a.img, true),
            nm(x.nick, tr(`${x.p}% баллов ${x.a.name}`, `${x.p}% of ${x.a.name} points`, `${x.a.name} 점수의 ${x.p}%`)),
            move('n', x)
          ),
        3
      ),
  ]);
}

function matchesSlide({ artImg }, couples) {
  if (!couples.length) return null;
  return slide([
    ...head(tr('Мэтчи года', 'Matches of the year', '올해의 매치'), tr('У кого совпали вкусы?', 'Whose tastes match?', '누구의 취향이 통했을까?')),
    rows(
      couples,
      (m) =>
        h(
          'li',
          'couple',
          h(
            'div',
            'row',
            h('b', 'n', String(m.place)),
            h(
              'div',
              'nm',
              h('strong', 'pair', h('i', '', m.pair[0]), '♥', h('i', '', m.pair[1])),
              h(
                'span',
                '',
                tr(
                  `${m.shared} ${plural(m.shared, 'общий артист', 'общих артиста', 'общих артистов')}\n${m.same} ${plural(m.same, 'одинаковый ответ', 'одинаковых ответа', 'одинаковых ответов')}`,
                  `${m.shared} shared ${m.shared === 1 ? 'artist' : 'artists'}\n${m.same} same ${m.same === 1 ? 'answer' : 'answers'}`,
                  `공통 아티스트 ${m.shared}팀\n같은 답변 ${m.same}개`
                )
              )
            ),
            h('b', 'n', m.score + '%')
          ),
          h('div', 'faces', ...m.names.slice(0, 8).map((n) => th(artImg[n], '', 'face-s')))
        ),
      2
    ),
  ]);
}

// The results in short, with the links to the details and the playlist
function summarySlide({ w, nom }) {
  const a1 = w.artists[0],
    g = Object.fromEntries(w.generations.map((x) => [x.gen, x]));
  const ONE = { albums: tr('Альбом года', 'Album of the year', '올해의 앨범'), tracks: tr('Лучший трек', 'Best track', '베스트 트랙') }; // a single winner under a plural title reads wrong
  const best = (id) => {
    const l = wins(nom[id]);
    return (
      l &&
      h(
        'div',
        '',
        h('small', '', (l.length === 1 && ONE[id]) || one(nom[id].title)),
        h('b', '', l.map((t) => t.name).join(' · ')),
        l[0].artist && h('span', '', [...new Set(l.map((t) => t.artist))].join(' · '))
      )
    );
  };
  const details = h('a', 'primary', tr('Подробные данные', 'Full results', '자세한 결과'));
  details.href = w.links.details;
  const again = h('button', 'ghost again', tr('Смотреть заново', 'Watch again', '다시 보기'));
  again.type = 'button';
  const home = h('a', 'ghost', tr('К анкетам', 'To the ballots', '설문 보기'));
  home.href = w.links.season;
  // No track cover here. The top track is often from the top album, and its uploaded cover has another url, so a url check would miss the repeat.
  const faces = [...new Set([a1?.img, w.idols[0]?.img, nom.albums?.top[0]?.img, w.artists[1]?.img, w.artists[2]?.img].filter(Boolean))].slice(0, 4);
  return slide(
    [
      ...head(tr('Наш год в K-pop', 'Our year in K-pop', '우리의 K-pop 한 해'), tr('Итоги 2026', '2026 results', '2026 결산')),
      faces.length && rise(h('div', 'fan', ...faces.map((src) => pic(src))), 2),
      rise(
        h(
          'div',
          'card',
          a1 && h('div', '', h('small', '', tr('Артист года', 'Artist of the year', '올해의 아티스트')), h('b', '', a1.name)),
          w.idols[0]?.votes >= 3 && h('div', '', h('small', '', tr('Айдолка года', 'Idol of the year', '올해의 아이돌')), h('b', '', w.idols[0].name)),
          best('albums'),
          best('tracks'),
          best('choreo'),
          best('debut'),
          best('rookie'),
          g[5] && g[4] && h('div', '', h('small', '', tr('Поколение', 'Generation', '세대')), h('b', '', GENS(g[5].points >= g[4].points ? 5 : 4))),
          w.agencies[0] && h('div', '', h('small', '', tr('Агентство', 'Agency', '소속사')), h('b', '', short(w.agencies[0].name)))
        ),
        3
      ),
      h('div', 'end', w.links.playlist ? h('div', 'actions', details, playlistLink(w.links.playlist)) : details, again, home),
    ],
    { theme: ['linear-gradient(165deg, #430838, #a31551 55%, #3b0a42)', '#fff'] }
  );
}

function build(w) {
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
  const make = (calm) => {
    const data = { ...resultsData(w), couples: topCouples(w), calm },
      slides = buildSlides(data);
    if (!calm) after(slides, data);
    return slides;
  };
  const slides = make(calm);
  // Without animations each slide still stays as long as with them, because the soundtrack is cut to those times.
  if (calm)
    make(false).forEach((timed, k) => {
      slides[k].extra = (timed.intro || 0) + (timed.extra || 0) - (slides[k].intro || 0);
    });
  // Keep the music and award colours independent of the enabled slide switches.
  const colours = {
    mvs: 1,
    titles: 2,
    tracks: 3,
    albums: 4,
    passport: 5,
    board: 6,
    rings: 2,
    lovehate: 7,
    artist: 0,
    unite: 1,
    generations: 2,
    outgen: 3,
    fans: 7,
    carry: 0,
    matches: 3,
  };
  for (const slide of slides) slide.theme ??= PALETTE[colours[slide.id]];
  return slides;
}
// The slides in their order. A builder returns null for a slide that has nothing to show.
const SLIDES = [
  ['numbers', (d) => [numbersSlide(d)]],
  ['mvs', (d) => [musicSlide(d, { id: 'mvs', name: tr('Клип года', 'Music video of the year', '올해의 뮤직비디오') }, grid6)]],
  ['choreo', (d) => [choreoSlide(d)]],
  ['titles', (d) => [musicSlide(d, { id: 'titles', name: tr('Заглавка года', 'Title track of the year', '올해의 타이틀곡') }, vinyl)]],
  ['tracks', (d) => [musicSlide(d, { id: 'tracks', name: tr('Лучшие треки', 'Best tracks', '베스트 트랙') }, sideHero)]],
  ['albums', (d) => [musicSlide(d, { id: 'albums', name: tr('Альбом года', 'Album of the year', '올해의 앨범') }, heroBars)]],
  ['passport', (d) => [passportSlide(d)]],
  ['bias', (d) => [biasSlide(d)]],
  ['board', (d) => [boardSlide(d)]],
  ['idol', (d) => [idolSlide(d)]],
  ['outfit', (d) => [outfitSlide(d)]],
  ['rings', (d) => winnersSlides(d)],
  ['loss', (d) => [lossSlide(d)]],
  ['shame-year', (d) => [shameSlide(d.nom['shame-year'])]],
  ['flop', (d) => [flopSlide(d)]],
  ['lovehate', (d) => [lovehateSlide(d)]],
  ['event', (d) => [eventSlide(d)]],
  ['artist', (d) => [artistSlide(d)]],
  ['unite', (d) => [uniteSlide(d)]],
  ['agencies', (d) => [agenciesSlide(d)]],
  ['generations', (d) => [generationsSlide(d)]],
  ['outgen', (d) => [outgenSlide(d)]],
  ['fans', (d) => [fansSlide(d)]],
  ['carry', (d) => [carrySlide(d)]],
  ['matches', (d) => [matchesSlide(d, d.couples)]],
  ['summary', (d) => [summarySlide(d)]],
];

function buildSlides(data) {
  return SLIDES.flatMap(([id, make]) =>
    make(data)
      .filter(Boolean)
      .map((kids) => Object.assign(kids, { id }))
  );
}

function playlistLink(url) {
  const link = h(
    'a',
    'playlist',
    svg('svg', { viewBox: '0 0 24 24', fill: 'currentColor', 'aria-hidden': 'true' }, svg('path', { d: SPOTIFY })),
    tr('Плейлист', 'Playlist', '플레이리스트')
  );
  link.href = url;
  link.target = '_blank';
  link.rel = 'noopener';
  return link;
}
// The Spotify icon from Simple Icons
const SPOTIFY =
  'M12 0C5.4 0 0 5.4 0 12s5.4 12 12 12 12-5.4 12-12S18.66 0 12 0zm5.521 17.34c-.24.359-.66.48-1.021.24-2.82-1.74-6.36-2.101-10.561-1.141-.418.122-.779-.179-.899-.539-.12-.421.18-.78.54-.9 4.56-1.021 8.52-.6 11.64 1.32.42.18.479.659.301 1.02zm1.44-3.3c-.301.42-.841.6-1.262.3-3.239-1.98-8.159-2.58-11.939-1.38-.479.12-1.02-.12-1.14-.6-.12-.48.12-1.021.6-1.141C9.6 9.9 15 10.561 18.72 12.84c.361.181.54.78.241 1.2zm.12-3.36C15.24 8.4 8.82 8.16 5.16 9.301c-.6.179-1.2-.181-1.38-.721-.18-.601.18-1.2.72-1.381 4.26-1.26 11.28-1.02 15.721 1.621.539.3.719 1.02.419 1.56-.299.421-1.02.599-1.559.3z';

export { PALETTE, READ, build };
