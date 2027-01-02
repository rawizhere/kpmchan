import { exportPoster, loadImage, postForm } from './poster.js';

const root = document.getElementById('kpop-posters');
const button = root?.querySelector('button');
const status = root?.querySelector('.kpm-status');

async function readJSON(url) {
  const res = await fetch(url, { headers: { Accept: 'application/json' } });
  if (!res.ok) throw new Error(`${url}: ${res.status}`);
  return res.json();
}

async function renderOne(ballot, plans) {
  plans[ballot.layout] ??= await readJSON(ballot.layout);
  const assets = {};
  await Promise.all(Object.entries(ballot.images).map(async ([slot, url]) => {
    const img = await loadImage(url);
    if (!img) throw new Error(`${url} did not load`); // a poster without it would count as done
    assets[`${slot}-img`] = img;
  }));
  const state = { ...ballot.state.texts, theme: ballot.state.theme };
  const blob = await exportPoster(plans[ballot.layout], state, assets, ballot.state.slots ?? {});
  const body = new FormData();
  body.append('poster', blob, 'poster');
  body.append('version', String(ballot.version));
  body.append('shape', ballot.shape);
  const res = await postForm(ballot.upload, body);
  if (!res.ok) throw new Error(`${ballot.upload}: ${res.status}`);
}

button?.addEventListener('click', async () => {
  button.disabled = true;
  try {
    const list = await readJSON(root.dataset.list);
    const plans = {};
    let failed = 0;
    for (const [i, ballot] of list.entries()) {
      status.textContent = `Poster ${i + 1} of ${list.length}`;
      try {
        await renderOne(ballot, plans);
      } catch (err) {
        console.error(err);
        failed += 1;
      }
    }
    status.textContent = `Rendered: ${list.length - failed}. Failed: ${failed}.`;
  } catch (err) {
    console.error(err);
    status.textContent = 'Could not read the list of ballots.';
  }
  button.disabled = false;
});
