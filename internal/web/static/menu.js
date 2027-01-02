import { tr, fromServer } from './ui.js';

// Keeps a popover next to its anchor until it closes.
function openNear(popover, anchor) {
  const position = () => {
    const rect = anchor.getBoundingClientRect();
    if (!anchor.isConnected || rect.bottom < 0 || rect.top > innerHeight) {
      popover.hidePopover();
      return;
    }
    const below = rect.bottom + 4;
    const y = below + popover.offsetHeight < innerHeight ? below : rect.top - popover.offsetHeight - 4;
    popover.style.left = Math.max(8, Math.min(rect.left, innerWidth - popover.offsetWidth - 8)) + 'px';
    popover.style.top = Math.max(8, y) + 'px';
  };
  const observer = new ResizeObserver(position);
  const closed = new AbortController();
  popover.addEventListener('beforetoggle', (event) => {
    if (event.newState === 'open') return;
    observer.disconnect();
    closed.abort();
  }, { signal: closed.signal });
  popover.showPopover();
  position();
  observer.observe(popover);
  addEventListener('resize', position, { signal: closed.signal });
  addEventListener('scroll', position, { capture: true, passive: true, signal: closed.signal });
}

export function pickReaction(link) {
  const picker = document.querySelector('#react');
  picker.setAttribute('action', link.pathname + '/react');
  openNear(picker, link);
}

export async function postMenu(link, { thread, removePost, hidePost }) {
  if (link.dataset.loading) return;
  link.dataset.loading = '1';
  let forms;
  try {
    const res = await fetch(link.href + '?menu', { redirect: 'error' });
    if (!res.ok) throw new Error();
    forms = fromServer(await res.text());
  } catch {
    forms = null;
  } finally {
    delete link.dataset.loading;
  }
  const menu = document.createElement('div');
  menu.className = 'post-menu';
  menu.popover = 'auto';
  menu.setAttribute('role', 'dialog');
  menu.setAttribute('aria-label', link.getAttribute('aria-label'));
  if (forms) {
    for (const form of forms.querySelectorAll('form')) {
      const title = form.querySelector('h2');
      if (!title) continue;
      const item = document.createElement('details');
      item.name = 'post-action';
      const summary = document.createElement('summary');
      summary.textContent = title.textContent;
      title.remove();
      form.replaceWith(item);
      item.append(summary, form);
    }
    menu.replaceChildren(forms);
    menu.onsubmit = (event) => submitAction(event, thread, removePost);
  } else {
    const fallback = document.createElement('a');
    fallback.href = link.href;
    fallback.textContent = tr('Открыть действия на отдельной странице', 'Open actions on a separate page', '별도 페이지에서 작업 열기');
    menu.replaceChildren(fallback);
  }
  const post = link.closest('.post[id]');
  if (post) {
    const hide = document.createElement('button');
    hide.className = 'link hide-post';
    hide.textContent = tr('Скрыть пост', 'Hide post', '글 숨기기');
    hide.onclick = () => {
      menu.hidePopover();
      hidePost(post).focus({ preventScroll: true });
    };
    menu.append(hide);
  }
  document.body.append(menu);
  menu.ontoggle = () => {
    if (menu.matches(':popover-open')) return;
    const returnFocus = menu.contains(document.activeElement) || document.activeElement === document.body;
    menu.remove();
    if (returnFocus && link.isConnected) link.focus({ preventScroll: true });
  };
  openNear(menu, link);
  menu.querySelector('summary')?.focus({ preventScroll: true });
}

async function submitAction(event, thread, removePost) {
  event.preventDefault();
  const menu = event.currentTarget;
  const form = event.target;
  const button = form.querySelector('button');
  if (button.disabled) return;
  button.disabled = true;
  const status = document.createElement('p');
  status.setAttribute('role', 'status');
  form.querySelector('[role=status]')?.remove();
  form.append(status);
  try {
    const response = await fetch(form.action, {
      method: 'POST', body: new URLSearchParams(new FormData(form)), headers: { Accept: 'application/json' },
    });
    const data = await response.json();
    if (data.error) {
      status.textContent = data.error;
    } else if (data.message) {
      status.textContent = data.message;
      menu.replaceChildren(status);
    } else if (data.deleted && thread && String(data.deleted) !== thread.dataset.thread) {
      if (document.getElementById('p' + data.deleted)) removePost(String(data.deleted));
      if (menu.matches(':popover-open')) menu.hidePopover();
    } else if (data.url && data.url.endsWith('/')) {
      location.assign(data.url);
    } else {
      location.reload();
    }
  } catch {
    status.textContent = tr('Сервер не ответил.', 'The server did not respond.', '서버 응답이 없습니다.');
  } finally {
    button.disabled = false;
  }
}
