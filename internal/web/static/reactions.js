import { lang, tr } from './ui.js';

const votePlurals = new Intl.PluralRules(lang);

function voteCountText(total) {
  if (lang === 'ko') return `${total}표`;
  const unit = lang === 'ru' ? { one: 'голос', few: 'голоса', many: 'голосов' } : { one: 'vote', other: 'votes' };
  return total + ' ' + unit[votePlurals.select(total)];
}

export function showPoll(post, poll) {
  const form = post?.matches?.('.poll') ? post : post?.querySelector('.poll');
  if (!form || !poll) return;
  const total = Number(poll.total) || 0;
  const maxVal = Math.max(1, total);
  const byID = new Map((poll.options || []).map((o) => [String(o.id), o]));
  for (const btn of form.querySelectorAll('.poll-option')) {
    const opt = byID.get(btn.value);
    if (!opt) continue;
    const votes = Number(opt.votes) || 0;
    const pct = total > 0 ? Math.round((votes * 100) / total) : 0;
    const stat = btn.querySelector('.poll-stat');
    if (stat) stat.textContent = `${votes} (${pct}%)`;
    const bar = btn.querySelector('.poll-bar');
    if (bar) {
      bar.max = maxVal;
      bar.value = votes;
    }
  }
  const totalEl = form.querySelector('.poll-total');
  if (totalEl) totalEl.textContent = voteCountText(total);
}

let reactionChoices;

export function showReactions(post, counts) {
  const totals = post?.querySelector('.totals');
  if (!totals) return;
  reactionChoices ||= new Set([...document.querySelectorAll('#react button')].map(b => b.value));
  totals.replaceChildren(...(counts || []).map(({ Emoji, Total, Telegram }) => {
    const count = document.createElement('button');
    count.name = 'emoji';
    count.value = Emoji;
    count.disabled = !reactionChoices.has(Emoji);
    count.title = tr('Сайт ', 'Web ', '웹 ') + (Total - Telegram) + ' · Telegram ' + Telegram;
    count.textContent = Emoji + ' ' + Total;
    return count;
  }));
}

document.addEventListener('submit', async (event) => {
  const picker = event.target.closest('#react');
  const form = picker ? document.querySelector(`.reactions[action="${CSS.escape(picker.getAttribute('action') || '')}"]`) : event.target;
  if (!form?.matches('.reactions, .poll') || !event.submitter) return;
  event.preventDefault();
  if (picker?.popover) picker.hidePopover();
  if (form.hasAttribute('aria-busy')) return;
  form.setAttribute('aria-busy', 'true');
  const error = form.querySelector('[role=alert]');
  error.hidden = true;
  const isPoll = form.matches('.poll');
  const field = isPoll ? 'option' : 'emoji';
  try {
    const response = await fetch(form.action, {
      method: 'POST', body: new URLSearchParams({ [field]: event.submitter.value }),
      headers: { Accept: 'application/json' },
    });
    const data = await response.json();
    if (response.ok) {
      if (isPoll) {
        showPoll(form, data);
      } else {
        showReactions(form, data);
      }
    } else {
      error.textContent = data.error;
      error.hidden = false;
    }
  } catch {
    error.textContent = isPoll
      ? tr('Не удалось сохранить голос.', 'Could not save your vote.', '투표를 저장하지 못했습니다.')
      : tr('Не удалось сохранить реакцию.', 'Could not save your reaction.', '반응을 저장하지 못했습니다.');
    error.hidden = false;
  } finally {
    form.removeAttribute('aria-busy');
  }
});
