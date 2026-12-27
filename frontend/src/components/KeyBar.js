import { useEffect, useMemo } from 'preact/hooks';
import { t } from '../i18n.js';
import { KEYBAR, createRepeater } from '../keys.js';
import { html } from './html.js';
import { Icon } from './Icon.js';

const LABELS = {
  esc: 'Esc', tab: 'Tab', ctrl: 'Ctrl', alt: 'Alt', left: '←', down: '↓', up: '↑', right: '→', home: 'Home',
  end: 'End', pgup: 'PgUp', pgdn: 'PgDn', slash: '/', dash: '-', pipe: '|', tilde: '~',
};
const REPEATS = new Set(['left', 'down', 'up', 'right', 'pgup', 'pgdn']);
const HOLD_MS = 120; // a swipe over the bar is recognised within this time
const SLOP = 10;

// press follows one finger on a key: nothing is sent if it turns into a swipe
// of the bar, and arrows repeat while held.
function pressHandlers(c) {
  let press = null;
  const end = (send) => {
    if (!press) return;
    const { key, timer, repeater, started } = press;
    press = null;
    clearTimeout(timer);
    repeater?.stop();
    if (send && !started()) c.pressKey(key);
  };
  return {
    stop: () => end(false),
    down(key, e) {
      e.preventDefault(); // the soft keyboard stays open
      end(false);
      let started = false;
      const repeater = REPEATS.has(key) ? createRepeater(() => c.pressKey(key)) : null;
      const timer = repeater && setTimeout(() => {
        started = true;
        repeater.start();
      }, HOLD_MS);
      press = { key, timer, repeater, x: e.clientX, y: e.clientY, started: () => started };
    },
    move(e) {
      if (press && Math.hypot(e.clientX - press.x, e.clientY - press.y) > SLOP) end(false);
    },
    up: () => end(true),
    cancel: () => end(false),
  };
}

export function KeyBar({ c, ui, disabled }) {
  const press = useMemo(() => pressHandlers(c), []);
  useEffect(() => press.stop, []);
  return html`
    <div class=${`keybar ${disabled ? 'idle' : ''}`} data-testid="keybar" role="toolbar" aria-label=${t('keybar.label')}
      onMouseDown=${(e) => e.preventDefault()}>
      ${KEYBAR.map((key) => {
        const mod = key === 'ctrl' || key === 'alt' ? ui.mods[key] : undefined;
        return html`
          <button type="button" key=${key} class="key-cap" data-testid=${`key-${key}`} data-mod=${mod} tabindex="-1"
            aria-pressed=${mod === undefined ? undefined : String(mod !== 'off')}
            aria-label=${key === 'paste' ? t('keybar.paste') : undefined}
            onPointerDown=${(e) => press.down(key, e)} onPointerMove=${press.move} onPointerUp=${press.up}
            onPointerCancel=${press.cancel} onPointerLeave=${press.cancel} onContextMenu=${(e) => e.preventDefault()}>
            ${key === 'paste' ? html`<${Icon} name="paste" />` : LABELS[key]}
          </button>`;
      })}
    </div>`;
}
