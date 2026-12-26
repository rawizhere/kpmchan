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
  const splitter = host.locator('.room-splitter');
  const chatWidth = () => host.locator('.feed').evaluate((feed) => feed.offsetWidth);
  const checkFit = async () => assert.ok(await host.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  const drag = async (x) => {
    const box = await splitter.boundingBox();
    await host.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await host.mouse.down();
    await host.mouse.move(x, 400, { steps: 6 });
    await host.mouse.up();
    await checkFit();
  };
  await splitter.waitFor();
  const initial = await chatWidth();
  await drag(5);
  assert.equal(await host.locator('.room').evaluate((room) => room.offsetWidth), 28 * 16);
  await host.setViewportSize({ width: 960, height: 800 });
  await checkFit();
  await drag(955);
  assert.equal(await chatWidth(), 20 * 16);
  await host.setViewportSize({ width: 1280, height: 800 });
  await drag(700);
  const resized = await chatWidth();
  assert.ok(resized > initial);
  await shot(host, 'resized');
  await host.reload();
  await splitter.waitFor();
  assert.equal(await chatWidth(), resized);
  await splitter.press('ArrowRight');
  assert.equal(await chatWidth(), resized - 24);
  await splitter.dblclick();
  assert.equal(await chatWidth(), initial);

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
  assert.ok(await guest.locator('.room-splitter').isHidden());
  const early = await guest.evaluate(() => document.documentElement.scrollWidth - innerWidth);
  assert.ok(early <= 0, `the phone page is ${early}px too wide`);
  await shot(guest, 'phone');
  await guest.locator('[data-watch]').click();
  await guest.waitForFunction(() => document.querySelector('.screen iframe')?.dataset.state === '1');
  const guestCmds = await commands(guest);
  assert.ok(guestCmds.some(([f, pos]) => f === 'seekTo' && pos >= 89), `guest did not seek to host position: ${JSON.stringify(guestCmds)}`);
  const search = host.locator('.queue-panel [name=link]');
  await host.route('**/posts/player/youtube/*/cover', (route) => route.fulfill({ status: 204 }));
  await search.fill('kpop');
  await host.locator('.queue-panel [data-yt-search-btn]').click();
  const result = host.locator('.queue-panel .yt-results button', { hasText: 'Found kpop' });
  await result.waitFor();
  const messages = await host.locator('.feed .post').count();
  await guest.locator('.add-video [name=link]').fill('youtu.be/bbbbbbbbbbb');
  await guest.locator('.add-video > button').click();
  await host.locator('.queue-panel .queue li').waitFor();
  assert.equal(await host.locator('[data-queue-count]').textContent(), '1');
  assert.equal(await search.inputValue(), 'kpop');
  assert.ok(await result.isVisible());
  assert.equal(await host.locator('.feed .post').count(), messages);
  await search.clear();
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
  await host.locator('.add-video [name=link]').fill('https://example.com');
  await host.locator('.add-video > button').click();
  await host.locator('.add-video .error', { hasText: 'YouTube' }).waitFor();
  assert.equal(await host.locator('.add-video [name=link]').inputValue(), 'https://example.com');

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
  assert.ok(await plain.locator('.room-splitter').isHidden());
  assert.equal(await plain.locator('.feed').evaluate((feed) => feed.offsetWidth), initial);
  await plain.locator('.add-video [name=link]').fill('https://youtu.be/ccccccccccc');
  await plain.locator('.add-video > button').click();
  assert.equal(plain.url(), room);
  assert.ok(await plain.locator('.playing', { hasText: 'Video ccccccccccc' }).isVisible());
  await plain.locator('#reply textarea').fill('без скриптов');
  await plain.locator('#reply .post-form > button').click();
  assert.ok(await plain.locator('.feed .body', { hasText: 'без скриптов' }).isVisible());
  await shot(plain, 'plain');

  for (const page of [host, guest, reader]) assert.deepEqual(page.errors, []);
} finally {
  await browser.close();
}
