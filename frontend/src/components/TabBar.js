import { useEffect, useRef } from 'preact/hooks';
import { t } from '../i18n.js';
import { markColor } from '../theme.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { openMenu } from './Menu.js';

export const tabState = (tab) => (tab.state === 'closed' && tab.reason ? 'error' : tab.state);

// A session that had worked did not fail to connect.
export const errorTitle = (tab) => t(tab.wasConnected ? 'state.failed' : 'state.error');

// The actions of the active session: buttons on the desktop, a menu on a phone.
function actions(c, tab, ui) {
  // an editor is no connection of its own
  if (!tab || tab.state === 'gone' || tab.kind === 'editor') return [];
  const ssh = tab.kind !== 'local';
  const live = tab.state === 'connected' || tab.state === 'connecting';
  return [
    // the desktop has the terminal's menu for it
    tab.state === 'connected' && tab.kind !== 'tunnel' && {
      id: 'menu-find-files', icon: 'search', label: t('files.title'),
      onSelect: () => c.openDialog({ type: 'findFiles', tabId: tab.id }),
    },
    ssh && tab.kind !== 'tunnel' && {
      id: 'btn-tunnels', icon: 'tunnel', label: t('action.tunnels'), pressed: ui.tunnels,
      onSelect: c.toggleTunnels,
    },
    ssh && tab.state === 'connected' && {
      id: 'btn-install-key', icon: 'key', label: t('action.installKey'),
      onSelect: () => c.openDialog({ type: 'keys', tabId: tab.id }),
    },
    live && { id: 'btn-disconnect', icon: 'power', label: t('action.disconnect'), onSelect: () => c.disconnect(tab.id) },
    // the overlay of a closed tab carries the button that is tested
    !live && { id: 'menu-reconnect', icon: 'refresh', label: t('action.reconnect'), onSelect: () => c.reconnect(tab.id) },
  ].filter(Boolean);
}

function Tab({ c, tab, active, flavour }) {
  const ref = useRef(null);
  useEffect(() => {
    if (active) ref.current.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }, [active]);
  const state = tabState(tab);
  const label = state === 'gone' ? t('state.gone') : state === 'error' ? errorTitle(tab) : t(`state.${state}`);
  return html`
    <div class=${`tab ${active ? 'active' : ''}`} ref=${ref} role="tab" tabindex="0" aria-selected=${String(active)}
      data-testid="tab" data-id=${tab.id} data-state=${state} data-active=${String(active)}
      data-needs-input=${String(tab.needsInput)} title=${`${tab.name} — ${label}`}
      style=${{ '--mark': markColor(tab.color, flavour) || 'transparent' }}
      onClick=${() => c.activate(tab.id)}
      onAuxClick=${(e) => { if (e.button === 1) c.closeTab(tab.id); }}
      onKeyDown=${(e) => {
        if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) {
          e.preventDefault();
          c.activate(tab.id);
        }
      }}>
      <span class=${`dot ${tab.needsInput ? 'needs-input' : state}`} role="img" aria-label=${tab.needsInput ? t('tab.needsInput') : label}></span>
      <span class="tab-name">${tab.name}</span>
      <button type="button" class="tab-close" data-testid="tab-close" aria-label=${t('tab.close', tab.name)}
        onClick=${(e) => { e.stopPropagation(); c.closeTab(tab.id); }}>
        <${Icon} name="close" size=${14} />
      </button>
    </div>`;
}

export function TabBar({ c, state, ui }) {
  const phone = ui.layout === 'phone';
  const active = state.tabs.find((x) => x.id === state.active);
  const list = actions(c, active, ui);
  return html`
    <div class="tabbar">
      ${phone && html`<button type="button" class="icon-btn" data-testid="btn-drawer" aria-label=${t('nav.menu')}
        aria-expanded=${String(state.drawer)} onClick=${() => c.store.dispatch({ type: 'drawer', open: !state.drawer })}>
        <${Icon} name="menu" size=${22} />
        ${state.tabs.some((x) => x.needsInput) && html`<span class="badge"></span>`}
      </button>`}
      <div class="tabs" role="tablist" data-testid="tabs">
        ${state.tabs.map((tab) => html`<${Tab} key=${tab.id} c=${c} tab=${tab} active=${tab.id === state.active} flavour=${ui.flavour} />`)}
        ${phone && state.tabs.length === 0 && html`<span class="brand"><span class="brand-mark">>_</span>sshdeck</span>`}
      </div>
      ${list.length > 0 && (phone
        ? html`<button type="button" class="icon-btn" data-testid="more" aria-label=${t('app.more')} aria-haspopup="menu"
            onClick=${(e) => openMenu(c, e.currentTarget, list)}><${Icon} name="more" size=${22} /></button>`
        : html`<div class="tab-actions">
            ${list.filter((a) => !a.id.startsWith('menu-')).map((a) => html`
              <button type="button" class=${`icon-btn ${a.pressed ? 'pressed' : ''}`} data-testid=${a.id} key=${a.id}
                aria-label=${a.label} title=${a.label} aria-pressed=${a.pressed === undefined ? undefined : String(a.pressed)}
                onClick=${a.onSelect}><${Icon} name=${a.icon} /></button>`)}
          </div>`)}
    </div>`;
}
