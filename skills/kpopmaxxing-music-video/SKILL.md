---
name: kpopmaxxing-music-video
description: Produce the Kpopmaxxing Wrapped soundtrack mashup on LXC 108 (audio-ai), verify spoiler and vocal-bleed bans, upload the master FLAC, and capture a BT.709 9:16 1080x1920 MP4 video.
---

# Kpopmaxxing Music and Video

Use this skill to produce the final Wrapped audio mashup and vertical `1080x1920` video for a season.

Rules from `AGENTS.md`: English only for scripts, logs, and notes. Plain text or `[brackets]` in labels, no emoji.

## Prerequisites

- Compute host: LXC 108 (`audio-ai`) for stem separation and optional bridge generation.
- Reference mashup workspace: `/home/dev/music-mashups/final/` (`plan.py`, `mix.py`, `chk.py`, `sq.py`, `songs.py`).
- Reference video capture script: `/home/dev/music-mashups/video/cap.py`.
- Target tools on host: Python venv (`librosa`, `soundfile`, `soxr`, `pedalboard`, `scipy`, `numpy`), `rubberband`, `ffmpeg`, Playwright Chromium.

## 1. Export `cues.json`

Download the timed cue sheet from `/kpopmaxxing/{season}/cues.json` (or from `/staff/kpopmaxxing/wrapped`).

Expected fields (`internal/kpopmaxxing/cues.go`):
- `season_slug`, `total_sec`, `tail_sec` (default `3.0`)
- `cues[]`: `id`, `preset`, `mood` (`hype`, `warm`, `somber`, `climax`), `start_sec`, `end_sec`, `sub_cues[]`
- `spoiler_bans[]`: `key`, `reveal_slide_id`, `reveal_slide_index`, `banned_through`

## 2. Stem Separation on LXC 108

Split each candidate track into stems (`drums`, `bass`, `other`, `guitar`, `piano`, plus original full mix):

```bash
stem-split --no-dereverb <track.flac>
```

Keep `--no-dereverb` enabled so transient attacks stay crisp and harmonic stems do not pick up phasey dereverb tails. When a full mix is unavailable during rough iteration, `mix.py --rough` can sum the separated stems temporarily; never ship a `--rough` render.

## 3. Vocal-Bleed Bar Audit (`VOICE`)

Before arranging, audit every candidate song bar by bar for vocal bleed inside instrumental/stem regions. Record leaking bar indices in `VOICE` (as in `/home/dev/music-mashups/final/plan.py`):

```python
VOICE = dict(I=[29], B=[67, 68, 69], M=[], ...)
```

Any bar listed in `VOICE` is forbidden in the arrangement window for that song.

## 4. Multi-Layer `rubberband` Stem Mashup

Write the slide plan in the format used by `/home/dev/music-mashups/final/plan.py`:

```text
(level_db, 'SONGbar*bars[/DRUMSONGbar] ...')
```

- Shared BPM/key per slide window: `bpm = sum(bars) * 240 / (T[i] - T[i-1])`.
- Harmonic stretch limit: `< 6%` tempo change (`abs(bpm / song_bpm - 1) < 0.06`). On a deliberate `somber` slide (e.g. memorial or slow break), keep it `< 9%`.
- Drum stretch limit: `< 16%` tempo change when cross-swapping drums (`/DRUMSONGbar`).
- Cross-swapped drums: use `SONGbar*bars/DRUMSONGbar` to pair melodic stems (`nodr`) with another song's drum stem, level-matched to the replaced kit (`mix.py`).
- Drum drop: use `/-` on `somber` slides to strip drums completely.
- Time stretching: use `high_quality=True, transient_mode='crisp'` (`pedalboard` / `rubberband`) with `pitch_shift_in_semitones=0.`.
- Optional bridges: if no clean bar fits a transition or fill, generate a short bridge or fill on LXC 108 via `ACE-Step 1.5` (`:7860`) and verify BPM/key before inserting it.

## 5. Cue-Sheet Verification and Master Export

Run `plan.py` and the render checks (`chk.py`, `sq.py`) before finalizing:

1. Spoiler bans: assert `0` violations against `spoiler_bans` from `cues.json`. Neither a winner's song nor its group/drum stem may play on any slide `0..banned_through`.
2. Vocal bleed: assert `0` `VOICE` bar overlaps across every slide segment.
3. Transitions and accents:
   - Apply beat-aligned ducking on slide handoffs.
   - Add a `0.65 s` riser leading into major reveals and reveal accents/hits on `sub_cues` (beat-quantized within `<= 85 ms`, skip hard hits on `somber` slides).
   - Keep a `3.0 s` final tail (or closing reverb ring-out matched to `tail_sec`).
4. Master checks:
   - Sample rate / bit depth: `48 kHz / 24-bit FLAC` (`soxr` VHQ resample, `PCM_24`).
   - True peak: `-1.00 dBFS` ceiling (zero clipping: `clip = 0`). Reference `mix.py` limits to `-1.6 dBFS` before final check so there is headroom for encoding.
   - Check `chk.py` output for half-bar jumps `> 4 dB`, joint steps `> 5 dB`, and squeaks `> 2.5 kHz`.

## 6. Archive Master and Upload Web Audio

Archive the `48 kHz / 24-bit FLAC` master locally or on LXC 108 (`audio-ai`). Because `internal/media` accepts MP3, OGG/Opus, and M4A (not raw FLAC), transcode a web-playable derivative before uploading in `/staff/kpopmaxxing/wrapped`:

```bash
ffmpeg -i master.flac -c:a libopus -b:a 192k master.ogg
# or
ffmpeg -i master.flac -c:a libmp3lame -q:a 0 master.mp3
```

Pabochan stores the uploaded file in `files` and serves it for the Wrapped player.

## 7. Headless 9:16 Video Capture (`1080x1920`, 30 fps)

Capture the live Wrapped page frame by frame using a deterministic fake clock (`window.__step(1000/30)`), matching `/home/dev/music-mashups/video/cap.py`:

- Viewport: `432x768` at `deviceScaleFactor: 2.5` (`1080x1920` physical pixels).
- Hide interactive chrome buttons/links/nav/end overlays and focus outlines for clean video frames.
- Override `requestAnimationFrame`, `setTimeout`, `setInterval`, `performance.now`, and `Math.random` with a seeded deterministic clock. Pause all Web Animations on discovery and advance `currentTime = now - born.get(a)`.
- Wait for `document.fonts.ready` and all slide `<img>` elements to finish decoding before frame 0.
- Step in increments of `1000/30` ms and pipe MJPEG frames into `ffmpeg` with exact BT.709 conversion:

```bash
ffmpeg -v error -y \
  -f image2pipe -framerate 30 -c:v mjpeg -i - \
  -vf "scale=1080:1920:in_color_matrix=bt601:out_color_matrix=bt709:in_range=pc:out_range=tv:flags=accurate_rnd+full_chroma_int+bicubic,format=yuv420p" \
  -c:v libx264 -preset fast -crf 18 -threads 2 \
  -colorspace bt709 -color_primaries bt709 -color_trc bt709 \
  out.mp4
```

Mux the final FLAC/AAC audio track onto the video using the exact `cues.json` `total_sec` length.

## 8. Final QA

Verify all of the following before publishing:
- Color accuracy: sample `#ffffff` background/text and the primary accent hex from decoded MP4 frames; RGB delta must be `<= 2` per channel.
- File size: target `~50-70 MB` for a 5-minute `1080x1920` 30 fps video (reference 2026 output: `63 MB`).
- Sync: confirm slide cuts and reveal hits line up with `cues.json` `start_sec` and `sub_cues` across intro, mid-deck somber drop, and finale.
- Audio integrity: zero clipping (`clip = 0`), clean `3.0 s` tail fade, no audible vocal bleed or spoiler hits.
