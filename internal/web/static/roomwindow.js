import { movable } from './movable.js';
import { tr, fromServer, openDialog, readStorage, writeStorage } from './ui.js';

let menu;
let opener;
let leaving;
let dialog;

function closeSoon() {
  clearTimeout(leaving);
  leaving = setTimeout(() => {
    if (!opener.matches(':hover') && !menu.matches(':hover')) menu.hidePopover();
  }, 250);
}

function createMenu() {
  menu = document.createElement('div');
  menu.className = 'rooms-menu';
  menu.popover = 'auto';
  menu.addEventListener('click', (event) => {
    const link = event.target.closest('.cards a');
    if (!link || event.ctrlKey || event.metaKey || event.shiftKey) return;
    if (document.querySelector('[data-room]')) return;
    event.preventDefault();
    menu.hidePopover();
    openRoom(link.href);
  });
  document.body.append(menu);
}

export async function showRooms(link, hovering) {
  opener = link;
  const response = await fetch('/rooms/active');
  if (!response.ok || (hovering && !link.matches(':hover'))) return;
  if (!menu) createMenu();
  menu.replaceChildren(fromServer(await response.text()));
  const box = link.getBoundingClientRect();
  menu.style.top = `${box.bottom}px`;
  menu.showPopover();
  menu.style.left = `${Math.max(8, Math.min(box.left, document.documentElement.clientWidth - menu.offsetWidth - 8))}px`;
  if (hovering) menu.onpointerleave = link.onpointerleave = closeSoon;
}

function control(tag, path, label, action) {
  const el = document.createElement(tag);
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  const line = document.createElementNS(svg.namespaceURI, 'path');
  line.setAttribute('d', path);
  svg.append(line);
  el.append(svg, document.createElement('span'));
  if (action) el.onclick = action;
  el.lastChild.textContent = el.title = label;
  return el;
}

function resizable(grip) {
  let start;
  grip.onpointerdown = (event) => {
    if (event.button) return;
    event.preventDefault();
    grip.setPointerCapture(event.pointerId);
    const box = dialog.getBoundingClientRect();
    start = { right: box.right, x: box.left - event.clientX };
  };
  grip.onpointermove = (event) => {
    if (!grip.hasPointerCapture(event.pointerId)) return;
    const width = Math.max(200, start.right - Math.max(0, event.clientX + start.x));
    dialog.style.width = `${width}px`;
    dialog.style.right = 'auto';
    dialog.style.left = `${start.right - width}px`;
  };
  grip.onlostpointercapture = () => writeStorage('room-width', dialog.style.width);
  grip.ondblclick = () => {
    dialog.style.width = '';
    writeStorage('room-width', '');
  };
}

function openRoom(url) {
  if (dialog?.isConnected) {
    dialog.querySelector('header a').href = dialog.querySelector('iframe').src = url;
    return;
  }
  const visit = control('a', 'M14 4h6v6M20 4l-9 9M18 14v6H4V6h6', tr('Перейти в комнату', 'Go to the room', '방으로 이동'));
  visit.href = url;
  dialog = openDialog(tr('Комната', 'Room', '방'), visit, false);
  dialog.className = 'room-window';
  const close = dialog.querySelector('.dismiss');
  close.replaceWith(control('button', 'M6 6l12 12M18 6L6 18', tr('Закрыть', 'Close', '닫기'), () => dialog.close()));
  const frame = document.createElement('iframe');
  frame.title = tr('Комната', 'Room', '방');
  frame.allow = 'autoplay; encrypted-media; fullscreen; picture-in-picture';
  frame.src = url;
  let compact = readStorage('room-compact') === '1';
  const rotate = control('button', 'M20 4v6h-6M20 10a8 8 0 1 0 0 5', tr('Повернуть', 'Rotate', '회전'), () => {
    frame.contentDocument.querySelector('[data-rotate]')?.click();
    fit();
  });
  rotate.className = 'rotate';
  const toggle = control('button', 'M4 5h16v11H10l-6 4z', '', () => {
    compact = !compact;
    writeStorage('room-compact', compact ? '1' : '');
    apply();
  });
  function fit() {
    dialog.classList.toggle('turned', Boolean(frame.contentDocument?.querySelector('.screen.turned')));
  }
  function apply() {
    toggle.title = toggle.lastChild.textContent = compact ? tr('Показать чат', 'Show chat', '채팅 보이기') : tr('Скрыть чат', 'Hide chat', '채팅 숨기기');
    dialog.classList.toggle('compact', compact);
    frame.contentDocument?.body?.toggleAttribute('data-compact', compact);
    dialog.style.height = '';
    dialog.style.width = compact ? readStorage('room-width') ?? '' : '';
    fit();
  }
  frame.onload = apply;
  visit.after(toggle, rotate);
  const stage = document.createElement('div');
  stage.className = 'stage';
  stage.append(frame);
  const grip = document.createElement('i');
  grip.title = tr('Потяните, чтобы изменить размер. Двойной щелчок вернёт обычный.', 'Drag to resize. Double-click to reset.', '드래그하여 크기 조정. 더블 클릭하면 초기화됩니다.');
  resizable(grip);
  dialog.append(stage, grip);
  apply();
  movable(dialog);
  // On iOS the keyboard covers the page, and the frame cannot see it.
  const view = window.visualViewport;
  const seen = () => {
    if (view.scale === 1) dialog.style.setProperty('--seen', `${view.height}px`);
  };
  view?.addEventListener('resize', seen);
  dialog.addEventListener('close', () => view?.removeEventListener('resize', seen));
}
