const lang = document.documentElement.lang === 'ru' ? 'ru' : document.documentElement.lang === 'ko' ? 'ko' : 'en';
const tr = (ru, enText, ko) => (lang === 'ru' ? ru : lang === 'ko' ? ko : enText);
const pad = (n) => String(n).padStart(2, '0');
const formatDuration = (n) => (n > 0 ? (n >= 3600 ? `${Math.floor(n / 3600)}:${pad(Math.floor((n % 3600) / 60))}` : Math.floor(n / 60)) + `:${pad(n % 60)}` : '');
const fileLimit = (maxFiles) => tr(`Файлов в посте может быть не больше ${maxFiles}.`, `You can attach up to ${maxFiles} files per post.`, `글당 최대 ${maxFiles}개의 파일을 첨부할 수 있습니다.`);
const youtubeOrigin = () => `https://www.youtube${'ytNocookie' in document.body.dataset ? '-nocookie' : ''}.com`;

function readStorage(key) {
  try {
    return localStorage.getItem(key) || '';
  } catch {
    return '';
  }
}

function writeStorage(key, value) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Private profiles can block storage; the choice still works on this page.
  }
}

const policy = globalThis.trustedTypes?.createPolicy('board', { createHTML: (html) => html });

function fromServer(html) {
  const template = document.createElement('template');
  template.innerHTML = policy ? policy.createHTML(html) : html;
  return template.content;
}

function openDialog(label, heading, modal = true) {
  const dialog = document.createElement('dialog');
  dialog.setAttribute('aria-label', label);
  const header = document.createElement('header');
  const close = document.createElement('button');
  close.className = 'dismiss';
  close.textContent = tr('Закрыть', 'Close', '닫기');
  close.onclick = () => dialog.close();
  header.append(heading, close);
  dialog.append(header);
  document.body.append(dialog);
  dialog.addEventListener('close', () => dialog.remove());
  if (modal) dialog.showModal();
  else dialog.show();
  return dialog;
}

function parseDocument(html) {
  return new DOMParser().parseFromString(policy ? policy.createHTML(html) : html, 'text/html');
}

export { lang, tr, pad, formatDuration, fileLimit, youtubeOrigin, readStorage, writeStorage, fromServer, parseDocument, openDialog };
