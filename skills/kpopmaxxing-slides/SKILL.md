---
name: kpopmaxxing-slides
description: Configure standard Kpopmaxxing Wrapped slides with the 19 built-in presets or author isolated bespoke ES module slides that pass pabochan's strict CSP, Trusted Types, and i18n checks.
---

# Kpopmaxxing Slides

Use this skill when building or updating a Kpopmaxxing Wrapped slide deck in pabochan.

Rules from `AGENTS.md`: English only for code, comments, and docs. Use plain text or `[brackets]` instead of emoji in labels. Wrap visitor-facing text in `tr(ru, en, ko)`.

## 1. Standard Slides: 19 Built-In Presets

Map normal nominations to built-in presets through `/staff/kpopmaxxing/wrapped` with zero code changes. `presets` in `internal/kpopmaxxing/slides.go` is the source of the names, default moods, durations and payload fields; the builder reads the names from the page. To add a preset, add it there and map its name to a renderer in `slides/presets/index.js`; `TestSlidePresetContract` fails until both match.

| Preset | Typical use | Default mood | Default duration |
| --- | --- | --- | --- |
| `grid6` | Six-card nomination showcase | `hype` | 8000 ms |
| `vinyl` | Song or album release highlight | `hype` | 8000 ms |
| `sideHero` | Hero image beside ranked entries | `hype` | 8000 ms |
| `heroBars` | Winner hero with score bars | `hype` | 8000 ms |
| `podium` | Ranked podium (fallback preset) | `hype` | 6500 ms |
| `rings` | Share of the points that each entry got | `hype` | 7500 ms |
| `board` | Multi-row leaderboard | `hype` | 7500 ms |
| `bias` | Bias / favorite picks breakdown | `warm` | 6500 ms |
| `heroIdol` | Single idol spotlight / reveal | `climax` | 10000 ms |
| `agencies` | Agency totals (`w.Agencies`, top 6) | `hype` | 6500 ms |
| `generations` | Generation breakdown (`w.Generations`) | `hype` | 6500 ms |
| `versus` | Head-to-head comparison | `hype` | 6500 ms |
| `numbers` | Year in numbers (`forms`, `artists`, `songs`) | `warm` | 8000 ms |
| `fans` | Voters who named one artist most | `warm` | 6500 ms |
| `carry` | Voters with the most answers nobody else gave | `warm` | 6500 ms |
| `mainstream` | Voters with the most popular artists | `warm` | 6500 ms |
| `taste` | Voters with the rarest artists | `warm` | 6500 ms |
| `matches` | Taste matches (`w.Matches`, top 6) | `warm` | 7500 ms |
| `summary` | Finale winner recap (`artist_winner`, `song_winner`) | `climax` | 10000 ms |

Valid moods (`internal/kpopmaxxing/cues.go`): `hype`, `warm`, `somber`, `climax`. Negative-sentiment nominations default to `somber`.

When `SlidesConfig.Order` is empty, `BuildDeck` emits `numbers`, every enabled nomination that has a `SlidePreset`, then `agencies`, `generations`, `fans`, `carry`, `matches`, and `summary`.

Payload notes:
- Nomination slides receive `nomination` (slug) and `top` (up to 6 entries), `total_points` (of all entries) plus any `spec.Options` keys.
- `BuildDeck` adds `top[0].Name` (and `Artist - Name` when `Artist` is non-empty) to `spoiler_keys`. `BuildCues` turns each key into a `spoiler_bans` entry covering every slide through and including the reveal slide (`banned_through == reveal_slide_index`).
- `tail_sec` defaults to `3.0` when unset or `<= 0`.

## 2. Bespoke Editorial or Gag Slides

Use a custom slide only when a nomination or gag (billboard, passport, notebook, curated outfit or event card) does not fit any of the 19 presets.

1. Pick a non-builtin `preset` name and a unique `id` in the season's `SlidesConfig`. `CustomAdapterPath` resolves it to `seasons/{slug}/{id}.js`.
2. Create one isolated ES module at:
   `internal/web/static/kpopmaxxing/slides/seasons/{slug}/{id}.js`
   Do not edit core `wrapped.js` to add season-specific slides.
3. Export the slide contract:

```js
import { tr } from '../../../../ui.js';

export function render(ctx, payload) {
  const root = document.createElement('section');
  root.className = 'slide-custom slide-passport';

  const heading = document.createElement('h2');
  heading.textContent = tr('Паспорт года', 'Year Passport', '올해의 여권');
  root.append(heading);

  // Use CSS custom properties and Element.animate() instead of inline styles.
  root.style.setProperty('--accent', payload.accent || '#ff4d8d');
  root.animate(
    [
      { opacity: 0, transform: 'translateY(16px)' },
      { opacity: 1, transform: 'translateY(0)' },
    ],
    { duration: 450, easing: 'cubic-bezier(0.22, 1, 0.36, 1)', fill: 'both' }
  );

  ctx.mount(root);
}
```

Contract details:
- The title, mood and seconds come from the slide's row on the staff Wrapped screen. The player and `cues.json` both read them from there, so a module exports only `render`.
- `ctx.slide.duration_ms`: how long the slide stays, at least 1000.
- `ctx.subCues`: millisecond offsets of the reveals, the same ones as `sub_cues` in `cues.json`. Use them as the `delay` of `Element.animate(...)`. The player moves these animations with its own clock, so they pause and seek with the slide. Timers do not.
- `render(ctx, payload)`: builds DOM nodes directly and renders into `ctx` without mutating global player state.

Keep any custom slide styles in an external `.css` file loaded by the page, never inside the JS module.

### A whole story of its own

A season plays its own story when `slides/seasons/{slug}/story.js` and `story.css` exist. The page then has no site layout and ignores the slides table, and `cues.json` does not describe it. `story.js` reads the addresses of `wrapped.json` and `deck.json` from the `data-` attributes of `#app`, and takes only the music from the deck. Follow `slides/seasons/2026` and the rules below, with these differences:

- It may set styles through CSSOM (`el.style`, `CSSStyleSheet.insertRule`). The CSP allows that, and only `<style>` tags and `style` attributes are blocked.
- It may load `/thumb/` pictures and files that lie beside `story.css`.
- It is played live and never captured, so it may animate other properties than `transform` and `opacity`. Check that it stays smooth on a phone.
- With reduced motion each slide must last as long as with animations, or the slides drift from the soundtrack.

## 3. Strict CSP and Trusted Types Contract

Pabochan sends this header from `internal/web/server.go`:

```text
default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:;
media-src 'self' https://video.twimg.com https://i.imgur.com; font-src 'self';
connect-src 'self'; ...; require-trusted-types-for 'script'; trusted-types board
```

Required rules for every slide module:
- Use `document.createElement`, `textContent`, and `Element.append`.
- Use CSS custom properties via `el.style.setProperty('--name', value)` and animate with `Element.animate(...)`.
- Import `tr(ru, en, ko)` from `ui.js` with three non-empty string literals in `(ru, en, ko)` order. No Cyrillic in the `ko` argument.
- Load images only from local `/media/` paths or `blob:` URLs. Self-hosted fonts only (`font-src 'self'`).
- Never emit `<style>` tags, `style="..."` HTML attributes, `.cssText`, or `innerHTML`.
- Do not call `eval`, `new Function`, or load external scripts/images.

Check CSP in Chromium, Firefox, and WebKit when introducing new CSS custom properties.

## 4. Verification Checklist

Run these checks before shipping a deck or custom slide:

1. Data coverage: as an admin, open the deck with real ballots and with `?testdata=1`, which scores synthetic ballots from `internal/kpopmaxxing/testdata.go`.
2. Locales: open the deck in EN, RU, and KO. Verify no missing translations, no layout overflow, and no broken Hangul/Cyrillic wrapping.
3. Cue sheet: inspect `/kpopmaxxing/{season}/cues.json`. Confirm:
   - `start_sec` is strictly monotonic (`cues[i].start_sec >= cues[i-1].end_sec`).
   - `end_sec > start_sec` for every cue.
   - Every `mood` is `hype`, `warm`, `somber`, or `climax`.
   - `total_sec == cues.at(-1).end_sec + tail_sec`.
   - `spoiler_bans` lists every winner key with `banned_through == reveal_slide_index`.
4. Tests: run `make test` (specifically `TestStaticI18n` in `internal/web/static_i18n_test.go`, `TestSlideDeckAndCues` in `internal/kpopmaxxing/slides_test.go` and `TestSlidePresetContract` in `internal/kpopmaxxing/slides_contract_test.go`, which needs `node`) and `make lint`.
5. Motion: animate only `transform` and `opacity` to stay at 60 fps and avoid layout thrashing during headless capture.
6. Console: confirm zero CSP or Trusted Types violations in browser DevTools.
