import { parseDocument } from './ui.js';

export function setupNavigation(mountPage, unmountPage) {
  const topBar = document.querySelector('.top');
  const roomsLink = document.querySelector('.rooms-link');
  let navAbort;
  let mountedPath = location.pathname + location.search;

  const roomWindowOpen = () => Boolean(document.querySelector('dialog.room-window[open]'));
  const nonPagePath = /^\/(?:staff(?:\/|$)|rooms\/\d+(?:\/|$)|media\/|captcha\/|events\/|posts\/(?!search(?:\/|$))|lang(?:\/|$))/;

  const ownModulesPath = /^\/kpopmaxxing(?:\/|$)/; // these pages load their own scripts, which soft navigation neither starts nor stops

  function canSoftNavigate(rawUrl, el) {
    if (!rawUrl || el?.closest('dialog.room-window, .rooms-menu .cards')) return false;
    if (el && (el.hasAttribute('download') || (el.target && el.target !== '_self'))) return false;
    const url = new URL(rawUrl, location.href);
    if (url.origin !== location.origin) return false;
    if (url.pathname === location.pathname && url.search === location.search && url.hash) return false;
    return !nonPagePath.test(url.pathname) && !ownModulesPath.test(url.pathname) && !ownModulesPath.test(location.pathname);
  }

  function sameAssets(nextDoc) {
    const css = document.head.querySelector('link[rel="stylesheet"]')?.getAttribute('href');
    const nextCss = nextDoc.head.querySelector('link[rel="stylesheet"]')?.getAttribute('href');
    const js = document.head.querySelector('script[type="module"]')?.getAttribute('src');
    const nextJs = nextDoc.head.querySelector('script[type="module"]')?.getAttribute('src');
    return css === nextCss && js === nextJs;
  }

  function syncHeader(nextHeader) {
    const nextLinks = new Map();
    for (const a of nextHeader.querySelectorAll('nav.boards a, .rooms-link, .releases-link')) {
      nextLinks.set(a.getAttribute('href'), a.hasAttribute('aria-current'));
    }
    for (const a of topBar.querySelectorAll('nav.boards a, .rooms-link, .releases-link')) {
      if (nextLinks.get(a.getAttribute('href'))) a.setAttribute('aria-current', 'page');
      else a.removeAttribute('aria-current');
    }
    const search = topBar.querySelector('.search-link');
    const nextSearch = nextHeader.querySelector('.search-link');
    if (search && nextSearch) search.setAttribute('href', nextSearch.getAttribute('href'));
    const nextRooms = nextHeader.querySelector('.rooms-link');
    if (roomsLink && nextRooms) {
      roomsLink.className = nextRooms.className;
      roomsLink.ariaLabel = nextRooms.ariaLabel;
      roomsLink.replaceChildren(...nextRooms.childNodes);
    }
  }

  async function navigate(rawUrl, { mode = 'push' } = {}) {
    const parsed = new URL(rawUrl, location.href);
    const fallback = () => {
      if (mode === 'pop') location.reload();
      else if (mode === 'replace') location.replace(parsed.href);
      else location.assign(parsed.href);
    };
    navAbort?.abort();
    const controller = navAbort = new AbortController();
    let response;
    let html;
    try {
      response = await fetch(parsed.href, { headers: { Accept: 'text/html' }, signal: controller.signal });
      if (controller.signal.aborted) return;
      if (!response.headers.get('content-type')?.includes('text/html')) {
        fallback();
        return;
      }
      html = await response.text();
      if (controller.signal.aborted) return;
    } catch (error) {
      if (error.name === 'AbortError') return;
      fallback();
      return;
    }
    const nextDoc = parseDocument(html);
    const nextHeader = nextDoc.querySelector('header.top');
    if (nextDoc.documentElement.lang !== document.documentElement.lang || !nextHeader || !nextDoc.body || nextDoc.querySelector('[data-room]') || !sameAssets(nextDoc)) {
      fallback();
      return;
    }
    if (navAbort === controller) navAbort = null;
    if (mode === 'push') history.replaceState({ ...history.state, scrollY }, '');
    const roomsMenuEl = document.querySelector('.rooms-menu');
    if (roomsMenuEl?.matches(':popover-open')) roomsMenuEl.hidePopover();
    unmountPage();
    for (const node of [...document.body.childNodes]) {
      if (!(topBar.compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING)) continue;
      if (node instanceof Element && node.matches('dialog.room-window, .rooms-menu')) continue;
      node.remove();
    }
    const incoming = [];
    for (let node = nextHeader.nextSibling; node; node = node.nextSibling) {
      incoming.push(node);
    }
    topBar.after(...incoming);
    syncHeader(nextHeader);
    document.title = nextDoc.title;
    document.body.className = nextDoc.body.className;
    for (const key of Object.keys(document.body.dataset)) delete document.body.dataset[key];
    Object.assign(document.body.dataset, nextDoc.body.dataset);
    const target = new URL(response.url || parsed.href);
    if (parsed.hash && (!response.redirected || document.getElementById(parsed.hash.slice(1)))) {
      target.hash = parsed.hash;
    }
    mountedPath = target.pathname + target.search;
    if (mode === 'push') history.pushState({ scrollY: 0 }, '', target.pathname + target.search + target.hash);
    else if (mode === 'replace') history.replaceState(history.state, '', target.pathname + target.search + target.hash);
    if (mode === 'pop' && typeof history.state?.scrollY === 'number') {
      scrollTo(0, history.state.scrollY);
    } else if (target.hash) {
      const anchor = document.getElementById(target.hash.slice(1));
      if (anchor) anchor.scrollIntoView();
      else scrollTo(0, 0);
    } else {
      scrollTo(0, 0);
    }
    mountPage({ backForward: mode === 'pop' });
  }

  addEventListener('popstate', () => {
    const nextPath = location.pathname + location.search;
    if (nextPath === mountedPath) {
      navAbort?.abort();
      return;
    }
    if (roomWindowOpen()) navigate(location.href, { mode: 'pop' });
    else location.reload();
  });

  document.addEventListener('submit', (event) => {
    if (event.defaultPrevented || !roomWindowOpen()) return;
    const form = event.target;
    if (!(form instanceof HTMLFormElement) || form.method !== 'get' || form.matches('[data-form]')) return;
    const url = new URL(form.action || location.href, location.href);
    url.search = new URLSearchParams(new FormData(form)).toString();
    if (!canSoftNavigate(url.href, form)) return;
    event.preventDefault();
    navigate(url.href);
  });

  return { navigate, canSoftNavigate, roomWindowOpen };
}
