"""Export the standalone 2026 Kpopmaxxing data for `chan kpop-import-2026`.

Run it in the root of the standalone app, with its Python environment and DATA_DIR:

    PYTHONPATH=. python3 /path/to/export-kpop-2026.py OUT_DIR

It writes OUT_DIR/season.json and OUT_DIR/files. It only reads the old data.
"""
import contextlib
import hashlib
import json
import os
import sqlite3
import sys

from kpopmaxxing import catalog, forms, media, settings
from kpopmaxxing import songs as song_mod

OUT = sys.argv[1]
FILES = os.path.join(OUT, 'files')
EXTENSIONS = {'image/jpeg': '.jpg', 'image/png': '.png', 'image/webp': '.webp', 'image/gif': '.gif'}


def rows(path, query):
    with contextlib.closing(sqlite3.connect(f'file:{path}?mode=ro', uri=True)) as c:
        c.row_factory = sqlite3.Row
        return [dict(r) for r in c.execute(query)]


def save(data):
    name = hashlib.sha256(data).hexdigest()[:32] + EXTENSIONS[media.sniff(data)]
    with open(os.path.join(FILES, name), 'wb') as f: f.write(data)
    return name


def save_path(path):
    if not path or not os.path.isfile(path): return ''
    with open(path, 'rb') as f: return save(f.read())


def ballots():
    images = {}
    for r in rows(os.path.join(settings.DATA, 'forms.db'), 'SELECT form, slot, mime, data, src FROM images'):
        _, data = media.image((r['mime'], r['data'], r['src']))
        if not data: raise SystemExit(f"picture {r['slot']} of form {r['form']} is missing: {r['src']}")
        images.setdefault(r['form'], {})[r['slot']] = save(data)
    posters = {f['id']: save_path(forms.poster_path(f['poster_key'])) for f in forms.public_forms()}
    return [dict(f, excluded=bool(f['excluded']), images=images.get(f['id'], {}), poster=posters.get(f['id'], ''))
            for f in rows(os.path.join(settings.DATA, 'forms.db'), 'SELECT id, state, created, updated, excluded FROM forms ORDER BY id')]


def agencies():
    names = [r['name'] for r in rows(settings.KPOP, 'SELECT name FROM agencies ORDER BY id')]
    names += {g['agency']: 1 for g in catalog.GROUPS.values() if g['agency'] and g['agency'] not in names and catalog.logo(g['agency'])}
    return [{'name': n, 'holding': catalog.HOLDING.get(n, ''), 'logo': logo(n)} for n in names]


def logo(name):
    url = catalog.logo(name)
    return save_path(os.path.join(settings.LOGOS_DIR, url.rsplit('/', 1)[1])) if url else ''


def artists():
    known = rows(os.path.join(settings.DATA, 'cache.db'), 'SELECT name, pop FROM artists WHERE pop IS NOT NULL')
    popularity = {catalog.squash(r['name']): r['pop'] for r in known}
    out = []
    for r in rows(settings.KPOP, '''SELECT g.slug, g.name, g.name_ko, g.company, g.fandom, g.debut, g.disbanded, p.slug AS parent,
            (SELECT a.name FROM group_agencies ga JOIN agencies a ON a.id = ga.agency_id WHERE ga.group_id = g.id LIMIT 1) AS agency
            FROM groups g LEFT JOIN groups p ON p.id = g.parent_id ORDER BY g.id'''):
        company = r.pop('company') or ''
        out.append({**{k: v or '' for k, v in r.items()}, 'agency': r['agency'] or company.split(',')[0].strip(),
                    'popularity': popularity.get(catalog.squash(r['name'])), 'photo': save_path(catalog.photo_of('group-' + r['slug']))})
    # Artists that people named but kpop.db lacks. Only their popularity is known. 'A2O' is the label in 'A2O, A2O MAY', not an artist.
    unlisted = [r for r in known if not catalog.groups_in(r['name']) and not any(g.startswith(catalog.squash(r['name'])) for g in catalog.GROUPS)]
    return out + [{'slug': '', 'name': r['name'], 'popularity': r['pop']} for r in unlisted]


def idols():
    groups = {}
    for r in rows(settings.KPOP, 'SELECT i.slug, g.slug AS grp FROM memberships m JOIN idols i ON i.id = m.idol_id JOIN groups g ON g.id = m.group_id'):
        groups.setdefault(r['slug'], []).append(r['grp'])
    return [{**{k: v or '' for k, v in r.items() if k != 'height_cm'}, 'height_cm': r['height_cm'] or 0,
             'groups': groups.get(r['slug'], []), 'photo': save_path(catalog.photo_of(r['slug']))}
            for r in rows(settings.KPOP, '''SELECT i.slug, i.stage, g.slug AS artist, i.real, i.real_ko, i.birth, i.height_cm, i.mbti, i.debut, i.country, i.city
                                            FROM idols i LEFT JOIN groups g ON g.id = i.group_id ORDER BY i.id''')]


def mvs():
    return [{'youtube': m['yt'], 'artist': m['artist'], 'title': m['name'], 'aliases': m['alt'],
             'cover': save_path(os.path.join(settings.MV_COVERS, 'yt-' + m['yt']))} for m in catalog.mvs()]


def songs():
    """Play counts and Spotify matches by the song key that scoring uses."""
    data = os.path.join(settings.DATA, 'forms.db')
    names = {r['uri']: r for r in rows(data, 'SELECT uri, artist, name FROM tracks')}
    spelled = answers()
    out = {}
    for r in rows(data, 'SELECT key, uri, how FROM song_matches'):
        out[r['key']] = {'uri': r['uri'], 'how': r['how']}
    for r in rows(os.path.join(settings.DATA, 'cache.db'), 'SELECT key, plays, source, plays_date, track_id FROM song_plays WHERE plays IS NOT NULL'):
        out.setdefault(r['key'], {}).update(plays=r['plays'], plays_source=r['source'] or '', plays_date=r['plays_date'] or '', track_id=r['track_id'] or '')
    for key, row in out.items():
        track = names.get(row.get('uri'))
        artist, name = (track['artist'], track['name']) if track else spelled.get(key, key.split('|', 1))
        row.update(key=key, artist=artist, name=name)
    return [out[key] for key in sorted(out)]


def answers():
    counted, _, _, _ = forms.counted_forms()
    return {key: song_mod.common(s) for key, s in song_mod.extract_answers(counted, {**song_mod.MV_SONG_NOMS, **song_mod.ALBUM_NOMS}).items()}


def albums():
    data = os.path.join(settings.DATA, 'forms.db')
    tracks = {}
    for r in rows(data, 'SELECT album_uri, track_uri AS uri, artist, name FROM album_tracks ORDER BY album_uri, pos'):
        tracks.setdefault(r.pop('album_uri'), []).append(r)
    return [dict(r, tracks=tracks.get(r['uri'], [])) for r in rows(data, 'SELECT key, uri, how FROM album_matches ORDER BY key')]


os.makedirs(FILES, exist_ok=True)
season = {
    'min_fill': settings.min_fill(), 'deadline': settings.DEADLINE.isoformat(), 'timezone': str(settings.TIMEZONE),
    'outfits': settings.outfits(), 'events': settings.events(),
    'forms': ballots(), 'agencies': agencies(), 'artists': artists(), 'idols': idols(), 'mvs': mvs(), 'songs': songs(), 'albums': albums(),
}
with open(os.path.join(OUT, 'season.json'), 'w', encoding='utf-8') as f: json.dump(season, f, ensure_ascii=False)
print({k: len(v) for k, v in season.items() if isinstance(v, (list, dict))}, 'files:', len(os.listdir(FILES)))
