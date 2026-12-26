import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const [, , origin, shots] = process.argv;
const browser = await chromium.launch();

const player = `<!doctype html><script>
  window.commands = [];
  onmessage = (e) => {
    const m = JSON.parse(e.data);
    if (m.event === 'listening' && !window.ready) { window.ready = true; report({ playerState: 1, currentTime: 0 }); }
    if (m.event === 'command') commands.push([m.func, ...m.args]);
  };
  function report(info, event = 'infoDelivery') { parent.postMessage(JSON.stringify({ event, info }), '*'); }
</script>`;

let visitors = 0;
async function visitor(options = {}) {
  const extraHTTPHeaders = { 'X-Address': `10.0.0.${++visitors}` };
  const context = await browser.newContext({ extraHTTPHeaders, viewport: { width: 1280, height: 800 }, ...options });
  await context.route('https://www.youtube-nocookie.com/**', (route) => route.fulfill({ contentType: 'text/html', body: player }));
  await context.route('**/posts/player/youtube/*/cover', (route) => route.fulfill({
    contentType: 'image/svg+xml',
    body: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 160 90"><rect width="160" height="90" fill="${route.request().url().includes('bbbbbbbbbbb') ? '#76418a' : '#226d78'}"/><path fill="white" d="M68 25v40l34-20z"/></svg>`,
  }));
  const page = await context.newPage();
  page.errors = [];
  page.on('pageerror', (e) => page.errors.push(e.message));
  page.on('console', (m) => { if (m.type() === 'error' && !/status of 4/.test(m.text())) page.errors.push(m.text()); });
  return page;
}
const frameOf = (page) => page.frames().find((f) => f.url().startsWith('https://www.youtube-nocookie.com'));
const shot = (page, name) => shots && page.screenshot({ path: `${shots}/${name}.png` });
const commands = (page) => frameOf(page).evaluate(() => window.commands.splice(0));

try {
  const host = await visitor();
  await host.goto(`${origin}/`);
  await host.locator('.rooms-link').click();
  await host.locator('.new-thread summary').first().click();
  await shot(host, 'create');
  const create = host.locator('.new-thread form');
  await create.locator('[name=subject]').fill('Вечер клипов');
  await create.locator('[name=link]').fill('https://youtu.be/aaaaaaaaaaa');
  await create.locator('[name=name]').fill('Mina#secret');
  await create.locator(':scope > button').click();
  await host.waitForURL(/\/rooms\/\d+$/);
  const room = host.url();

  await host.locator('[data-watch]').click();
  await host.waitForFunction(() => document.querySelector('.screen iframe')?.dataset.state === '1');
  const src = new URL(await host.locator('.screen iframe').getAttribute('src'));
  assert.equal(src.pathname, '/embed/aaaaaaaaaaa');
  assert.equal(await host.locator('.poster').isVisible(), false);

  await commands(host);
  await host.waitForTimeout(200);
  await frameOf(host).evaluate(() => report({ playerState: 1, currentTime: 90 }));
  await host.waitForTimeout(300);
  assert.ok(!(await commands(host)).some(([f]) => f === 'seekTo'), 'host seek snapped back');
  assert.ok(Number(await host.locator('[data-room-panel]').getAttribute('data-elapsed')) >= 89, 'host seek did not update server time');

  const guest = await visitor({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  await guest.goto(room);
  const early = await guest.evaluate(() => document.documentElement.scrollWidth - innerWidth);
  assert.ok(early <= 0, `the phone page is ${early}px too wide`);
  await shot(guest, 'phone');
  await guest.locator('[data-watch]').click();
  await guest.waitForFunction(() => document.querySelector('.screen iframe')?.dataset.state === '1');
  const guestCmds = await commands(guest);
  assert.ok(guestCmds.some(([f, pos]) => f === 'seekTo' && pos >= 89), `guest did not seek to host position: ${JSON.stringify(guestCmds)}`);
  const search = host.locator('.queue-panel [name=link]');
  for (const page of [host, guest]) {
    await page.locator('[data-open-queue]').click();
    await page.locator('dialog.queue-dialog[open]').waitFor();
  }
  await search.fill('kpop');
  await host.locator('.queue-panel [data-yt-search-btn]').click();
  const result = host.locator('.queue-panel .yt-results button', { hasText: 'Found kpop' });
  await result.waitFor();
  const messages = await host.locator('.feed .post').count();
  await guest.locator('.add-video [name=link]').fill('youtu.be/bbbbbbbbbbb');
  await guest.locator('.add-video > button').click();
  await host.locator('.queue-panel .queue li').waitFor();
  assert.equal(await host.locator('[data-open-queue] [data-queue-count]').textContent(), '1');
  assert.equal(await search.inputValue(), 'kpop');
  assert.ok(await result.isVisible());
  assert.equal(await host.locator('.feed .post').count(), messages);
  await guest.locator('.add-video [name=link]').fill('youtu.be/ddddddddddd');
  await guest.locator('.add-video > button').click();
  await guest.locator('.queue button', { hasText: '↑' }).click();
  for (const page of [host, guest]) {
    await page.locator('.queue li:first-child', { hasText: 'Video ddddddddddd' }).waitFor();
    assert.equal(await page.locator('[data-open-queue] [data-queue-count]').textContent(), '2');
    assert.ok(await page.locator('.queue-dialog').evaluate((d) => d.scrollWidth <= d.clientWidth));
  }
  assert.ok(await result.isVisible());
  await shot(host, 'queue');
  await shot(guest, 'queue-mobile');
  await guest.locator('.queue li:first-child button', { hasText: '×' }).click();
  await host.locator('.queue li:only-child', { hasText: 'Video bbbbbbbbbbb' }).waitFor();
  await search.clear();
  await host.keyboard.press('Escape');
  await guest.locator('[data-close-queue]').click();
  await guest.locator('#reply textarea').fill('привет из телефона');
  await guest.locator('#reply .post-form > button').click();
  await host.locator('.feed .body', { hasText: 'привет из телефона' }).waitFor();
  assert.equal(await guest.locator('[name=link]').inputValue(), '');
  const wide = await guest.evaluate(() => document.documentElement.scrollWidth - innerWidth);
  assert.ok(wide <= 0, `the phone page is ${wide}px too wide`);
  await shot(guest, 'phone-watching');
  await guest.locator('.feed').scrollIntoViewIfNeeded();
  await guest.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await shot(guest, 'phone-chat');
  const screenTop = await guest.locator('.room > .screen').evaluate((el) => el.getBoundingClientRect().top);
  assert.ok(screenTop >= 0 && screenTop < 60, `the player left the phone screen: ${screenTop}`);

  for (let i = 0; i < 14; i++) {
    await host.locator('#reply textarea').fill(`сообщение ${i}`);
    await host.locator('#reply textarea').press('Enter');
    await host.locator('.feed .body', { hasText: new RegExp(`^сообщение ${i}$`) }).waitFor();
  }
  const chat = await host.evaluate(() => {
    const feed = document.querySelector('.feed');
    return { left: feed.scrollHeight - feed.scrollTop - feed.clientHeight, scrolls: feed.scrollHeight > feed.clientHeight, page: document.documentElement.scrollHeight - innerHeight };
  });
  assert.ok(chat.left < 32 && chat.scrolls && chat.page <= 0, JSON.stringify(chat));
  await shot(host, 'room');

  await commands(guest);
  await host.locator('[data-key="/controlpause"]').click();
  await host.locator('[data-key="/controlresume"]').waitFor();
  await guest.waitForFunction(() => 'paused' in document.querySelector('[data-room-panel]').dataset);
  assert.ok((await commands(guest)).some(([f]) => f === 'pauseVideo'), 'the guest still plays');
  await host.locator('[data-key="/controlresume"]').click();
  await guest.waitForFunction(() => !('paused' in document.querySelector('[data-room-panel]').dataset));
  assert.ok((await commands(guest)).some(([f]) => f === 'playVideo'), 'the guest stays on pause');

  await guest.locator('.bar button', { hasText: 'Пропустить' }).click();
  await guest.locator('.bar button[aria-pressed]', { hasText: '1/2' }).waitFor();
  await commands(host);
  await host.locator('.bar button', { hasText: 'Пропустить' }).click();
  await host.waitForFunction(() => document.querySelector('[data-room-panel]').dataset.video === 'bbbbbbbbbbb');
  await guest.waitForFunction(() => document.querySelector('[data-room-panel]').dataset.video === 'bbbbbbbbbbb');
  for (const page of [host, guest]) {
    const loaded = (await commands(page)).find(([f]) => f === 'loadVideoById');
    assert.equal(loaded?.[1], 'bbbbbbbbbbb');
  }

  await frameOf(host).evaluate(() => report(150, 'onError'));
  await host.locator('[data-room-error]', { hasText: 'YouTube' }).waitFor();
  await host.locator('[data-open-queue]').click();
  await host.locator('.add-video [name=link]').fill('https://example.com');
  await host.locator('.add-video > button').click();
  await host.locator('.add-video .error', { hasText: 'YouTube' }).waitFor();
  assert.equal(await host.locator('.add-video [name=link]').inputValue(), 'https://example.com');
  await host.mouse.click(5, 5);
  await host.locator('.queue-dialog').waitFor({ state: 'hidden' });

  await host.locator('.bar button', { hasText: 'Пропустить' }).click();
  await host.locator('.poster', { hasText: 'Очередь пуста' }).waitFor();
  assert.equal(await host.locator('.screen iframe').count(), 0);

  await guest.goto(`${origin}/rooms/`);
  await shot(guest, 'phone-list');
  const reader = await visitor({ colorScheme: 'light' });
  await reader.goto(`${origin}/rooms/`);
  await reader.locator('[data-catalog-filter]').fill('вечер');
  assert.equal(await reader.locator('.cards > li:visible').count(), 1);
  await reader.locator('[data-catalog-filter]').fill('');
  await shot(reader, 'list');
  await reader.goto(`${origin}/`);
  await shot(reader, 'home');

  const plain = await visitor({ javaScriptEnabled: false });
  await plain.goto(room);
  await plain.locator('.add-video [name=link]').fill('https://youtu.be/ccccccccccc');
  await plain.locator('.add-video > button').click();
  assert.equal(plain.url(), room);
  assert.ok(await plain.locator('.playing', { hasText: 'Video ccccccccccc' }).isVisible());
  for (const id of ['eeeeeeeeeee', 'fffffffffff']) {
    await plain.locator('.add-video [name=link]').fill('https://youtu.be/' + id);
    await plain.locator('.add-video > button').click();
  }
  await plain.locator('.queue button', { hasText: '↓' }).click();
  assert.equal(await plain.locator('.queue li:first-child b').textContent(), 'Video fffffffffff');
  await plain.locator('#reply textarea').fill('без скриптов');
  await plain.locator('#reply .post-form > button').click();
  assert.ok(await plain.locator('.feed .body', { hasText: 'без скриптов' }).isVisible());
  await shot(plain, 'plain');

  for (const page of [host, guest, reader]) assert.deepEqual(page.errors, []);
} finally {
  await browser.close();
}
