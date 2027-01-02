import { exportPosterWebP, loadImage } from './poster.js';

const root = document.getElementById('kpop-posters');
const button = root?.querySelector('button');
const status = root?.querySelector('.kpm-status');

async function readJSON(url) {
  const res = await fetch(url, { headers: { Accept: 'application/json' } });
  if (!res.ok) throw new Error(`${url}: ${res.status}`);
  return res.json();
}

// The server takes about one write a second from one visitor, so a refusal means wait and repeat.
async function upload(url, body) {
  for (let attempt = 0; ; attempt += 1) {
    const res = await fetch(url, { method: 'POST', body });
    if (res.ok) return;
    if (res.status !== 429 || attempt === 5) throw new Error(`${url}: ${res.status}`);
    await new Promise((resolve) => { setTimeout(resolve, 2000); });
  }
}

async function renderOne(ballot, plans) {
  plans[ballot.layout] ??= await readJSON(ballot.layout);
  const assets = {};
  await Promise.all(Object.entries(ballot.images).map(async ([slot, url]) => {
    const img = await loadImage(url);
    if (img) assets[`${slot}-img`] = img;
  }));
  const state = { ...ballot.state.texts, theme: ballot.state.theme };
  const blob = await exportPosterWebP(plans[ballot.layout], state, assets, ballot.state.slots);
  const body = new FormData();
  body.append('poster', blob, 'poster.webp');
  body.append('version', String(ballot.version));
  await upload(ballot.upload, body);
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
