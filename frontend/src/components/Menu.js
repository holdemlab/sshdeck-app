import { useEffect, useLayoutEffect, useRef } from 'preact/hooks';
import { html } from './html.js';
import { Icon } from './Icon.js';

// openMenu shows items next to the button that was pressed.
export function openMenu(c, anchor, items) {
  const app = anchor.closest('.app').getBoundingClientRect();
  const r = anchor.getBoundingClientRect();
  c.ui.dispatch({ menu: { anchor, items, right: r.right - app.left, top: r.bottom - app.top, above: r.top - app.top } });
}

export function Menu({ c, menu }) {
  const box = useRef(null);
  const close = (refocus) => {
    c.ui.dispatch({ menu: null });
    if (refocus && menu.anchor.isConnected) menu.anchor.focus();
  };

  useLayoutEffect(() => {
    const el = box.current;
    const app = el.parentElement;
    // 8 px inside the system bars, which the padding of the app keeps free
    const pad = getComputedStyle(app);
    const inset = (side) => parseFloat(pad[`padding${side}`]) + 8;
    const left = Math.max(inset('Left'), Math.min(menu.right - el.offsetWidth, app.clientWidth - inset('Right') - el.offsetWidth));
    let top = menu.top + 4;
    if (top + el.offsetHeight > app.clientHeight - inset('Bottom')) {
      top = Math.max(inset('Top'), menu.above - el.offsetHeight - 4);
    }
    el.style.left = `${left}px`;
    el.style.top = `${top}px`;
    el.querySelector('button')?.focus();
  }, [menu]);

  useEffect(() => {
    const outside = (e) => {
      if (!box.current.contains(e.target) && !menu.anchor.contains(e.target)) close(false);
    };
    document.addEventListener('pointerdown', outside, true);
    return () => document.removeEventListener('pointerdown', outside, true);
  }, [menu]);

  const onKeyDown = (e) => {
    const items = [...box.current.querySelectorAll('button')];
    const i = items.indexOf(document.activeElement);
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (step) items[(i + step + items.length) % items.length].focus();
    else if (e.key === 'Escape' || e.key === 'Tab') close(true);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };

  return html`<div class="menu" role="menu" ref=${box} onKeyDown=${onKeyDown}>
    ${menu.items.map((item) => html`
      <button type="button" role="menuitem" data-testid=${item.id} class=${item.danger ? 'danger' : ''}
        onClick=${() => { close(true); item.onSelect(); }}>
        <${Icon} name=${item.icon} /><span>${item.label}</span>
      </button>`)}
  </div>`;
}
