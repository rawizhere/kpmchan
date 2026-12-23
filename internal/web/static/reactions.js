import { tr } from './ui.js';

export function showReactions(post, counts) {
  const totals = post?.querySelector('.totals');
  if (!totals) return;
  const choices = new Set([...totals.parentElement.querySelectorAll('.choices button')].map(b => b.value));
  totals.replaceChildren(...(counts || []).map(({ Emoji, Total, Telegram }) => {
    const count = document.createElement('button');
    count.name = 'emoji';
    count.value = Emoji;
    count.disabled = !choices.has(Emoji);
    count.title = tr('Сайт ', 'Web ') + (Total - Telegram) + ' · Telegram ' + Telegram;
    count.textContent = Emoji + ' ' + Total;
    return count;
  }));
}

document.addEventListener('submit', async (event) => {
  const form = event.target;
  if (!form.matches('.reactions') || !event.submitter) return;
  event.preventDefault();
  if (form.hasAttribute('aria-busy')) return;
  form.setAttribute('aria-busy', 'true');
  const error = form.querySelector('[role=alert]');
  error.hidden = true;
  try {
    const response = await fetch(form.action, {
      method: 'POST', body: new URLSearchParams({ emoji: event.submitter.value }),
      headers: { Accept: 'application/json' },
    });
    const data = await response.json();
    if (response.ok) {
      showReactions(form, data);
      form.querySelector('details').open = false;
    } else {
      error.textContent = data.error;
      error.hidden = false;
    }
  } catch {
    error.textContent = tr('Не удалось сохранить реакцию.', 'Could not save reaction.');
    error.hidden = false;
  } finally {
    form.removeAttribute('aria-busy');
  }
});
