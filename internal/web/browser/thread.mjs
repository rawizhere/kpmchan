import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const url = process.argv[2];
const browser = await chromium.launch();
try {
  for (const lang of ['ru', 'en']) {
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', e => errors.push(e.message));
    await page.context().addCookies([{ url, name: 'lang', value: lang }]);
    await page.addInitScript(() => {
      localStorage.setItem('live', '1');
      window.EventSource = class extends EventTarget {
        constructor() { super(); window.events = this; }
        close() {}
      };
    });
    await page.goto(url);
    await page.evaluate(() => document.fonts.ready);
    assert.deepEqual(errors, []);
    assert.equal(await page.locator('html').getAttribute('lang'), lang);
    await page.locator('.live-toggle').waitFor({ timeout: 3000 });
    for (const width of [320, 360, 375, 390, 412, 430, 462, 480, 540, 600, 768, 1024]) {
      await page.setViewportSize({ width, height: 800 });
      for (const unread of [false, true]) {
        const result = await page.evaluate(unread => {
          const nav = document.querySelector('.jump');
          const badge = nav.querySelector('.unread');
          badge.hidden = !unread;
          badge.textContent = badge.dataset.count = '+123';
          const timer = nav.querySelector('.live-timer');
          const reply = nav.querySelector('.respond');
          timer.textContent = '10';
          const left = reply.getBoundingClientRect().left;
          timer.textContent = '9';
          const range = document.createRange();
          range.selectNodeContents(nav.querySelector('.live-toggle span'));
          return {
            lines: range.getClientRects().length,
            shift: reply.getBoundingClientRect().left - left,
            fits: nav.scrollWidth <= innerWidth && nav.offsetHeight < 75 || [nav.scrollWidth, nav.offsetHeight, ...[...nav.children].map(c=>c.offsetWidth)],
          };
        }, unread);
        assert.deepEqual(result, {lines: 1, shift: 0, fits: true}, JSON.stringify({lang, width, unread}));
      }
    }
    const ids = await page.evaluate(() => {
      for (const id of ['4', '2', '3', '4']) {
        const post = document.querySelector('.post').cloneNode(true);
        post.id = 'p' + id;
        window.events.dispatchEvent(new MessageEvent('post', {lastEventId: id, data: JSON.stringify(post.outerHTML)}));
      }
      return [...document.querySelectorAll('[data-thread] .post')].map(el => el.id);
    });
    assert.deepEqual(ids, ['p1', 'p2', 'p3', 'p4']);
    // Test nested hover popups and absence of inner double border on .mine posts.
    const nested = await page.evaluate(async () => {
      const p1 = document.getElementById('p1');
      p1.classList.add('mine');
      const p2 = document.getElementById('p2');
      const makeRef = (id) => {
        const a = document.createElement('a');
        a.className = 'ref';
        a.dataset.ref = String(id);
        a.href = '#p' + id;
        a.textContent = '>>' + id;
        return a;
      };
      p2.querySelector('.body').replaceChildren(makeRef(1));
      // Push p2 offscreen without inline styles (blocked by CSP) so hovering >>2 opens a popup.
      const spacer = document.createElement('div');
      for (let i = 0; i < 60; i++) spacer.append(document.createElement('br'));
      p2.after(spacer);
      const p3 = document.getElementById('p3');
      p3.querySelector('.body').replaceChildren(makeRef(2));
      p3.scrollIntoView();
      await new Promise(r => setTimeout(r, 50));
      const trigger = p3.querySelector('a[data-ref="2"]');
      trigger.dispatchEvent(new PointerEvent('pointerover', { bubbles: true, pointerType: 'mouse' }));
      await new Promise(r => setTimeout(r, 30));
      const pop1 = document.querySelectorAll('.preview')[0];
      if (!pop1) return { count1: 0, p2Top: p2.getBoundingClientRect().top, p3Top: p3.getBoundingClientRect().top };
      const innerLink = pop1.querySelector('a[data-ref="1"]');
      innerLink.dispatchEvent(new PointerEvent('pointerover', { bubbles: true, pointerType: 'mouse' }));
      await new Promise(r => setTimeout(r, 30));
      const pops = document.querySelectorAll('.preview');
      const shadow = getComputedStyle(pops[1].querySelector('.post-content')).boxShadow;
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      const afterEsc = document.querySelectorAll('.preview').length;
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      spacer.remove();
      return { count: pops.length, shadow, afterEsc, afterEsc2: document.querySelectorAll('.preview').length };
    });
    assert.deepEqual(nested, { count: 2, shadow: 'none', afterEsc: 1, afterEsc2: 0 }, JSON.stringify(nested));
    await page.locator('.respond').click();
    await page.locator('dialog textarea').waitFor({ timeout: 3000 });
    assert.deepEqual(errors, []);
    await page.close();
  }
} finally {
  await browser.close();
}
