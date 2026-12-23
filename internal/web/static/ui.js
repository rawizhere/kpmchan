const en = document.documentElement.lang === 'en';
const tr = (ru, enText) => (en ? enText : ru);
const pad = (n) => String(n).padStart(2, '0');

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

export { en, tr, pad, readStorage, writeStorage };
