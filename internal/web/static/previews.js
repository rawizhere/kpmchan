export function setupPreviews({ postFor, enhancePost }) {
  const previews = [];
  let wanted;
  let highlighted;

  function clearHighlight() {
    highlighted?.classList.remove('hl');
    highlighted = null;
  }

  function previewIndex(target) {
    return previews.findIndex((item) => item.el.contains(target));
  }

  function cancelClose(upTo) {
    for (let i = 0; i <= upTo && i < previews.length; i++) {
      clearTimeout(previews[i].timer);
      previews[i].timer = null;
    }
  }

  function closeFrom(index) {
    if (index <= 0) {
      wanted = null;
      clearHighlight();
    }
    for (const item of previews.splice(index)) {
      clearTimeout(item.timer);
      if (item.el.hidePopover && item.el.matches(':popover-open')) item.el.hidePopover();
      item.el.remove();
    }
  }

  function scheduleClose(index) {
    const item = previews[index];
    if (!item || item.timer) return;
    item.timer = setTimeout(() => closeFrom(index), 180);
  }

  async function showPreview(link) {
    const parent = previewIndex(link);
    cancelClose(parent);
    if (previews[parent + 1]?.link === link) return;
    if (parent === -1) clearHighlight();
    closeFrom(parent + 1);
    wanted = link;
    const local = document.getElementById(`p${link.dataset.ref}`);
    if (parent === -1 && local) {
      local.classList.add('hl');
      highlighted = local;
      const rect = local.getBoundingClientRect();
      if (rect.top >= 0 && rect.bottom <= innerHeight) return;
    }
    const el = document.createElement('div');
    if (!el.showPopover) return;
    const post = local || await postFor(link.dataset.ref);
    if (wanted !== link || !post) return;
    el.className = 'preview';
    el.popover = 'manual';
    const copy = post.cloneNode(true);
    enhancePost(copy, { players: false });
    copy.removeAttribute('id');
    copy.classList.remove('hl');
    for (const frame of copy.querySelectorAll('iframe, .player video')) frame.remove();
    el.replaceChildren(copy);
    document.body.append(el);
    el.showPopover();
    const at = link.getBoundingClientRect();
    const box = el.getBoundingClientRect();
    const below = at.bottom + box.height + 8 < innerHeight;
    el.style.left = `${Math.max(4, Math.min(at.left, innerWidth - box.width - 4))}px`;
    el.style.top = `${below ? at.bottom + 4 : Math.max(4, at.top - box.height - 4)}px`;
    previews.push({ el, link, timer: null });
  }

  for (const [on, off] of [['pointerover', 'pointerout'], ['focusin', 'focusout']]) {
    document.addEventListener(on, (event) => {
      if (event.pointerType === 'touch') return;
      const link = event.target.closest?.('a[data-ref]');
      if (link) {
        showPreview(link);
        return;
      }
      const idx = previewIndex(event.target);
      if (idx >= 0) cancelClose(idx);
    });
    document.addEventListener(off, (event) => {
      if (event.pointerType === 'touch') return;
      const link = event.target.closest?.('a[data-ref]');
      if (link) {
        const idx = previews.findIndex((item) => item.link === link);
        if (idx >= 0) scheduleClose(idx);
        else if (!link.contains(event.relatedTarget) && wanted === link) {
          wanted = null;
          clearHighlight();
        }
        return;
      }
      const idx = previewIndex(event.target);
      if (idx >= 0 && !previews[idx].el.contains(event.relatedTarget)) scheduleClose(idx);
    });
  }
  document.addEventListener('scroll', (event) => {
    if (event.target === document) closeFrom(0);
  }, { passive: true });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && previews.length) closeFrom(previews.length - 1);
  });

  // The pointer may have moved on while this module was loading.
  const current = document.querySelector('a[data-ref]:hover, a[data-ref]:focus');
  if (current) showPreview(current);
}
