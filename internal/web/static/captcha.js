import { tr, fromServer } from './ui.js';

export function setCaptcha(form, id) {
  const box = form.querySelector('[data-captcha]');
  box.hidden = box.disabled = !id;
  box.querySelector('audio')?.remove();
  if (!id) return;
  box.querySelector('img').src = `/captcha/${id}.png`;
  box.querySelector('a').href = `/captcha/${id}.wav`;
  form.elements.captcha_id.value = id;
  form.elements.captcha.value = '';
}

const failed = tr('Картинка не загрузилась. Попробуйте ещё раз через минуту.', 'The picture did not load. Try again in a minute.', '이미지를 불러오지 못했습니다. 1분 후 다시 시도하세요.');

async function renew(box, reason) {
  if (box.ariaBusy) return;
  box.ariaBusy = 'true';
  box.dataset.renewed = reason;
  const page = await fetch(location.href, { cache: 'reload' }).then((r) => r.text()).catch(() => '');
  box.ariaBusy = null;
  if (box.hidden) return;
  const field = fromServer(page).querySelector('[data-captcha] [name="captcha_id"]');
  if (field) setCaptcha(box.closest('form'), field.value);
  else giveUp(box);
}

function giveUp(box) {
  if (box.dataset.renewed !== 'asked') return;
  const error = box.closest('form').querySelector('.error');
  error.textContent = failed;
  error.hidden = false;
}

export function initCaptchas() {
  for (const box of document.querySelectorAll('[data-captcha]')) {
    box.querySelector('button').hidden = false;
    const img = box.querySelector('img');
    // The picture can fail before this module runs.
    if (!box.hidden && img.complete && img.currentSrc && !img.naturalWidth) renew(box, 'expired');
  }
}

export function setupCaptcha() {
  const boxOf = (event) => event.target.closest?.('[data-captcha]');

  function listen(box, link) {
    let audio = box.querySelector('audio');
    if (!audio) {
      audio = document.createElement('audio');
      audio.controls = true;
      audio.src = link.href;
      box.append(audio);
    }
    audio.currentTime = 0;
    audio.play().catch(() => {});
  }

  document.addEventListener('error', (event) => {
    const box = boxOf(event);
    if (!box) return;
    if (box.dataset.renewed) giveUp(box);
    else renew(box, 'expired');
  }, true);

  document.addEventListener('load', (event) => {
    const box = boxOf(event);
    if (!box) return;
    delete box.dataset.renewed;
    const error = box.closest('form').querySelector('.error');
    if (error.textContent === failed) error.hidden = true;
  }, true);

  document.addEventListener('click', (event) => {
    const box = boxOf(event);
    if (!box || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const link = event.target.closest('a');
    if (link) {
      event.preventDefault();
      listen(box, link);
    } else if (event.target.closest('button')) {
      renew(box, 'asked');
    }
  });

  initCaptchas();
}
