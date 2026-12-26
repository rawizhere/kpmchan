const en = document.documentElement.lang === 'en';
const tr = (ru, enText) => (en ? enText : ru);
const pad = (n) => String(n).padStart(2, '0');
const fileLimit = (maxFiles) => tr(`Файлов в посте может быть не больше ${maxFiles}.`, `You can attach up to ${maxFiles} files per post.`);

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

function openDialog(label, heading, modal = true) {
  const dialog = document.createElement('dialog');
  dialog.setAttribute('aria-label', label);
  const header = document.createElement('header');
  const close = document.createElement('button');
  close.className = 'dismiss';
  close.textContent = tr('Закрыть', 'Close');
  close.onclick = () => dialog.close();
  header.append(heading, close);
  dialog.append(header);
  document.body.append(dialog);
  dialog.addEventListener('close', () => dialog.remove());
  if (modal) dialog.showModal();
  else dialog.show();
  return dialog;
}

export { en, tr, pad, fileLimit, readStorage, writeStorage, openDialog };
