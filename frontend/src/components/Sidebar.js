import { t } from '../i18n.js';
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
  return html`
    ${phone && state.drawer && html`<div class="scrim" onClick=${() => c.store.dispatch({ type: 'drawer', open: false })}></div>`}
    <aside class=${`sidebar ${state.drawer ? 'open' : ''}`} data-testid="sidebar" inert=${hidden}
      aria-label=${t('app.sessions')}
      onKeyDown=${(e) => {
        if (!phone || e.key !== 'Escape') return;
        e.preventDefault();
        e.stopPropagation();
        c.store.dispatch({ type: 'drawer', open: false });
      }}>
      <header class="sidebar-header">
        <span class="brand"><span class="brand-mark">>_</span>sshdeck</span>
        <button type="button" class="icon-btn" data-testid="btn-add" aria-label=${t('add.title')} title=${t('add.title')}
          aria-haspopup="menu" disabled=${items.length === 0}
          onClick=${(e) => openMenu(c, e.currentTarget, items)}>
          <${Icon} name="plus" />
        </button>
      </header>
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
        </button>
      </footer>
    </aside>`;
}
