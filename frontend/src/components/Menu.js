import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { html } from './html.js';
import { Icon } from './Icon.js';

// openMenu shows items next to the button that was pressed.
export function openMenu(c, anchor, items) {
  const app = anchor.closest('.app').getBoundingClientRect();
  const r = anchor.getBoundingClientRect();
  c.ui.dispatch({ menu: { anchor, items, right: r.right - app.left, top: r.bottom - app.top, above: r.top - app.top } });
}

// openMenuAt shows items at a point of the window; onClose runs after the menu
// has closed.
export function openMenuAt(c, at, items, onClose) {
  c.ui.dispatch({ menu: { at, items, onClose } });
}

// place puts a menu at (x, y), or at (otherX, otherY) on the side where there is
// no room, 8 px inside the system bars, which the padding of the app keeps free.
function place(el, x, otherX, y, otherY) {
  const app = el.parentElement;
  const pad = getComputedStyle(app);
  const inset = (side) => parseFloat(pad[`padding${side}`]) + 8;
  const fit = (at, other, size, room, start, end) => {
    const last = room - inset(end) - size;
    return Math.max(inset(start), Math.min(at > last ? other - size : at, last));
  };
  el.style.left = `${fit(x, otherX, el.offsetWidth, app.clientWidth, 'Left', 'Right')}px`;
  el.style.top = `${fit(y, otherY, el.offsetHeight, app.clientHeight, 'Top', 'Bottom')}px`;
}

// how long a submenu waits for a pointer that crosses another item to it
const SUBMENU_CLOSE_MS = 300;

const buttons = (el) => [...el.querySelectorAll('button:not(:disabled)')];

// walk moves the focus with the up and down arrows.
function walk(e, el) {
  const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
  if (!step) return false;
  const all = buttons(el);
  all[(all.indexOf(document.activeElement) + step + all.length) % all.length].focus();
  return true;
}

export function Menu({ c, menu }) {
  const box = useRef(null);
  const side = useRef(null);
  const [sub, setSub] = useState(null); // { item, focus } of the open submenu
  const closing = useRef(0); // the timer that leaves it
  const stay = () => clearTimeout(closing.current);
  const close = (refocus) => {
    c.ui.dispatch({ menu: null });
    if (refocus && menu.anchor?.isConnected) menu.anchor.focus();
    menu.onClose?.();
  };
  const parentOf = (item) => box.current.querySelector(`[data-testid="${item.id}"]`);

  useLayoutEffect(() => {
    const el = box.current;
    setSub(null);
    if (menu.at) {
      const app = el.parentElement.getBoundingClientRect();
      const x = menu.at.x - app.left;
      const y = menu.at.y - app.top;
      place(el, x, x, y, y);
    } else {
      const x = menu.right - el.offsetWidth;
      place(el, x, x, menu.top + 4, menu.above - 4);
    }
    buttons(el)[0]?.focus();
  }, [menu]);

  useLayoutEffect(() => {
    if (!sub) return;
    const app = side.current.parentElement.getBoundingClientRect();
    const r = box.current.getBoundingClientRect();
    const item = parentOf(sub.item).getBoundingClientRect();
    place(side.current, r.right - app.left, r.left - app.left, item.top - app.top - 5, item.bottom - app.top + 5);
    if (sub.focus) buttons(side.current)[0]?.focus();
  }, [sub]);

  useEffect(() => {
    const outside = (e) => {
      if (![box.current, side.current, menu.anchor].some((el) => el?.contains(e.target))) close(false);
    };
    // a menu at a point could be left outside the window
    const resized = () => menu.at && close(false);
    document.addEventListener('pointerdown', outside, true);
    window.addEventListener('resize', resized);
    return () => {
      stay();
      document.removeEventListener('pointerdown', outside, true);
      window.removeEventListener('resize', resized);
    };
  }, [menu]);

  const consume = (e) => {
    e.preventDefault();
    e.stopPropagation();
  };

  const onKeyDown = (e) => {
    stay();
    const item = menu.items.find((x) => x.id === document.activeElement.dataset.testid);
    if (e.key === 'ArrowRight' && item?.items) setSub({ item, focus: true });
    else if (e.key === 'Escape' || e.key === 'Tab') close(true);
    else if (!walk(e, box.current)) return;
    consume(e);
  };

  const onSubKeyDown = (e) => {
    stay();
    if (e.key === 'ArrowLeft' || e.key === 'Escape') {
      parentOf(sub.item).focus();
      setSub(null);
    } else if (e.key === 'Tab') close(true);
    else if (!walk(e, side.current)) return;
    consume(e);
  };

  // The pointer over an item of the menu opens its submenu. Another item closes
  // an open one only after a moment: the way to the submenu may cross it.
  const hover = (item) => (e) => {
    stay();
    if (sub?.item === item) return;
    const target = e.currentTarget;
    const leave = () => {
      if (side.current?.contains(document.activeElement)) target.focus();
      setSub(item.items ? { item } : null);
    };
    if (sub) closing.current = setTimeout(leave, SUBMENU_CLOSE_MS);
    else leave();
  };

  const row = (item, onPointerEnter) => html`
    <button type="button" role="menuitem" key=${item.id} data-testid=${item.id} class=${item.danger ? 'danger' : ''}
      disabled=${item.disabled} aria-haspopup=${item.items ? 'menu' : undefined}
      aria-expanded=${item.items ? String(sub?.item === item) : undefined} onPointerEnter=${onPointerEnter}
      onClick=${() => {
        stay();
        if (item.items) {
          setSub({ item, focus: true });
          return;
        }
        close(true);
        item.onSelect();
      }}>
      <${Icon} name=${item.icon} /><span>${item.label}</span>${item.items && html`<${Icon} name="chevron" />`}
    </button>`;

  const keep = (e) => e.preventDefault(); // no menu of the web view over ours
  return html`
    <div class="menu" role="menu" ref=${box} onKeyDown=${onKeyDown} onContextMenu=${keep}>
      ${menu.items.map((item) => row(item, hover(item)))}
    </div>
    ${sub && html`<div class="menu submenu" role="menu" ref=${side} onKeyDown=${onSubKeyDown} onContextMenu=${keep}
      onPointerEnter=${stay}>
      ${sub.item.items.map((item) => row(item))}
    </div>`}`;
}
