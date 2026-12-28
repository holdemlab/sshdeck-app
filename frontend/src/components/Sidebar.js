import { useEffect, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { SIDEBAR_MIN, SIDEBAR_STEP, sidebarMax, sidebarWidth } from '../sidebar.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { openMenu } from './Menu.js';
import { TreeView } from './TreeView.js';

export function addItems(c, state) {
  const editable = !state.tree.error;
  const root = state.tree.root;
  const empty = root && root.folders.length === 0 && root.sessions.length === 0;
  return [
    editable && { id: 'menu-add-session', icon: 'server', label: t('add.session'), onSelect: () => c.openDialog({ type: 'session' }) },
    editable && { id: 'menu-add-folder', icon: 'folder', label: t('add.folder'), onSelect: () => c.openDialog({ type: 'folder' }) },
    state.boot?.localShell && { id: 'menu-local', icon: 'terminal', label: t('add.local'), onSelect: () => c.openLocal() },
    state.boot?.importOffer && empty && { id: 'menu-import', icon: 'import', label: t('add.import'), onSelect: () => importSessions(c) },
  ].filter(Boolean);
}

export async function importSessions(c) {
  try {
    c.setTree(await c.api.importSessions());
  } catch (err) {
    c.fail(err);
  }
}

export function Sidebar({ c, state, ui }) {
  const phone = ui.layout === 'phone';
  const hidden = phone && !state.drawer;
  const items = addItems(c, state);
  const settings = state.boot?.settings;
  const collapsed = !phone && settings?.sidebarCollapsed === true;
  const [dragged, setDragged] = useState(null); // the width under the pointer
  const width = dragged ?? sidebarWidth(settings?.sidebarWidth, ui.width);
  const toggleLabel = t(collapsed ? 'sidebar.expand' : 'sidebar.collapse');
  const newer = ui.update.found?.available;
  const dot = newer && html`<span class="badge" data-testid="update-badge" role="img" aria-label=${t('update.badge')}></span>`;
  return html`
    ${phone && state.drawer && html`<div class="scrim" onClick=${() => c.store.dispatch({ type: 'drawer', open: false })}></div>`}
    <aside class=${`sidebar ${state.drawer ? 'open' : ''} ${collapsed ? 'collapsed' : ''}`} data-testid="sidebar" inert=${hidden}
      aria-label=${t('app.sessions')} data-collapsed=${String(collapsed)}
      style=${phone || collapsed ? undefined : { width: `${width}px` }}
      onKeyDown=${(e) => {
        if (!phone || e.key !== 'Escape') return;
        e.preventDefault();
        e.stopPropagation();
        c.store.dispatch({ type: 'drawer', open: false });
      }}>
      <header class="sidebar-header">
        ${!collapsed && html`<span class="brand"><span class="brand-mark">>_</span>sshdeck</span>`}
        ${!collapsed && html`<button type="button" class="icon-btn" data-testid="btn-add" aria-label=${t('add.title')} title=${t('add.title')}
          aria-haspopup="menu" disabled=${items.length === 0}
          onClick=${(e) => openMenu(c, e.currentTarget, items)}>
          <${Icon} name="plus" />
        </button>`}
        ${!phone && html`<button type="button" class="icon-btn" data-testid="btn-sidebar-toggle" aria-label=${collapsed && newer ? `${toggleLabel}. ${t('update.badge')}` : toggleLabel} title=${toggleLabel}
          aria-expanded=${String(!collapsed)} disabled=${!settings}
          onClick=${() => c.setSidebar(settings.sidebarWidth, !collapsed)}>
          <${Icon} name="sidebar" />
          ${collapsed && dot}
        </button>`}
      </header>
      ${!collapsed && html`
        <div class="search">
          <${Icon} name="search" size=${16} />
          <input data-testid="search" type="search" autocomplete="off" autocapitalize="off" spellcheck=${false}
            placeholder=${t('tree.search')} aria-label=${t('tree.search')} value=${state.query}
            onInput=${(e) => c.store.dispatch({ type: 'query', query: e.currentTarget.value })} />
        </div>
        <div class="sidebar-tree"><${TreeView} c=${c} state=${state} ui=${ui} /></div>
        <footer class="sidebar-footer">
          <button type="button" class="nav-btn" data-testid="btn-keys" onClick=${() => c.openDialog({ type: 'keys' })}>
            <${Icon} name="key" /><span>${t('nav.keys')}</span>
          </button>
          <button type="button" class="nav-btn" data-testid="btn-settings" disabled=${!state.boot} onClick=${() => c.openDialog({ type: 'settings' })}>
            <${Icon} name="settings" /><span>${t('nav.settings')}</span>
            ${dot}
          </button>
        </footer>
      `}
      ${!phone && !collapsed && settings && html`<${Resizer} c=${c} width=${width} max=${sidebarMax(ui.width)}
        dragged=${dragged} setDragged=${setDragged} />`}
    </aside>`;
}

// Resizer is the right edge of the list: dragged with the pointer, or moved
// with the keys. A drag is saved when the pointer is released.
function Resizer({ c, width, max, dragged, setDragged }) {
  const clamp = (px) => Math.min(Math.max(px, SIDEBAR_MIN), max);
  const save = (px) => c.setSidebar(px, false);
  // The handle can go away under the pointer: the window became narrow.
  useEffect(() => () => setDragged(null), []);
  return html`
    <div class="sidebar-resizer" data-testid="sidebar-resizer" role="separator" tabindex="0" aria-orientation="vertical"
      aria-label=${t('sidebar.resize')} aria-valuemin=${SIDEBAR_MIN} aria-valuemax=${max} aria-valuenow=${width}
      onPointerDown=${(e) => {
        if (e.button !== 0) return;
        e.preventDefault(); // the keyboard stays where it is
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove=${(e) => {
        if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
        const { left } = e.currentTarget.parentElement.getBoundingClientRect();
        setDragged(clamp(Math.round(e.clientX - left)));
      }}
      onLostPointerCapture=${() => {
        if (dragged === null) return;
        save(dragged);
        setDragged(null);
      }}
      onKeyDown=${(e) => {
        const next = { ArrowLeft: width - SIDEBAR_STEP, ArrowRight: width + SIDEBAR_STEP, Home: SIDEBAR_MIN, End: max }[e.key];
        if (next === undefined) return;
        e.preventDefault();
        save(clamp(next));
      }}></div>`;
}
