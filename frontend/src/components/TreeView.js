import { t } from '../i18n.js';
import { countSessions, filterTree, visibleRows } from '../tree.js';
import { markColor } from '../theme.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { openMenu } from './Menu.js';

async function toggle(c, node) {
  const path = node.path.join('/');
  const collapsed = !node.collapsed;
  const tree = c.store.getState().tree;
  const flip = (folder) => ({
    ...folder,
    collapsed: folder.path.join('/') === path ? collapsed : folder.collapsed,
    folders: folder.folders.map(flip),
  });
  c.setTree({ ...tree, root: flip(tree.root) });
  try {
    await c.api.setCollapsed(path, collapsed);
  } catch (err) {
    c.fail(err);
  }
}

async function remove(c, what, call) {
  if (!(await c.confirm({ ...what, ok: t('common.delete'), danger: true }))) return;
  try {
    c.setTree(await call());
  } catch (err) {
    c.fail(err);
  }
}

const withJumpUsers = (text, n) => (n > 0 ? `${text}\n\n${t('delete.jumpUsers', n)}` : text);

function sessionItems(c, node) {
  return [
    { id: 'act-connect-new', icon: 'terminal', label: t('act.connectNew'), onSelect: () => c.connect(node.id) },
    node.forwards.length > 0 && {
      id: 'act-connect-tunnels', icon: 'tunnel', label: t('act.connectTunnels'), onSelect: () => c.connect(node.id, true),
    },
    { id: 'act-edit', icon: 'edit', label: t('act.edit'), onSelect: () => c.openDialog({ type: 'session', node }) },
    {
      id: 'act-delete', icon: 'trash', label: t('act.delete'), danger: true,
      onSelect: () => remove(c, {
        title: t('delete.sessionTitle'), text: withJumpUsers(t('delete.session', node.name), node.jumpUsers),
      }, () => c.api.deleteSession(node.id)),
    },
  ].filter(Boolean);
}

function folderItems(c, node) {
  const path = node.path.join('/');
  return [
    { id: 'act-add-session', icon: 'plus', label: t('add.session'), onSelect: () => c.openDialog({ type: 'session', folder: path }) },
    { id: 'act-add-folder', icon: 'folder', label: t('add.folder'), onSelect: () => c.openDialog({ type: 'folder', parent: path }) },
    { id: 'act-edit', icon: 'edit', label: t('act.edit'), onSelect: () => c.openDialog({ type: 'folder', node }) },
    {
      id: 'act-delete', icon: 'trash', label: t('act.delete'), danger: true,
      onSelect: () => remove(c, {
        title: t('delete.folderTitle'),
        text: withJumpUsers(t('delete.folder', node.name, countSessions(node)), node.jumpUsers),
      }, () => c.api.deleteFolder(path)),
    },
  ];
}

export function TreeView({ c, state, ui }) {
  const { tree, query } = state;
  if (!tree.root) return html`<div class="tree-note" data-testid="tree">${t('common.loading')}</div>`;

  const filtering = query.trim() !== '';
  const rows = visibleRows(filterTree(tree.root, query), filtering);
  const activeTab = state.tabs.find((x) => x.id === state.active);

  const activate = (row) => {
    if (row.type === 'session') c.openEntry(row.node.id);
    else if (!filtering) toggle(c, row.node);
  };

  const onKeyDown = (row) => (e) => {
    if (e.target !== e.currentTarget) return;
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (step) {
      const all = [...e.currentTarget.parentElement.querySelectorAll('.row')];
      all[all.indexOf(e.currentTarget) + step]?.focus();
    } else if (e.key === 'Enter' || e.key === ' ') {
      activate(row);
    } else if (row.type === 'folder' && !filtering
      && ((e.key === 'ArrowRight' && row.node.collapsed) || (e.key === 'ArrowLeft' && !row.node.collapsed))) {
      toggle(c, row.node);
    } else {
      return;
    }
    e.preventDefault();
  };

  return html`
    ${tree.error && html`<div class="banner" role="alert">
      <strong>${t('tree.error')}</strong><span>${tree.error}</span>
    </div>`}
    <div class="tree" role="tree" data-testid="tree">
      ${rows.length === 0 && !tree.error && html`<p class="tree-note">${filtering ? t('tree.nothing') : t('tree.empty')}</p>`}
      ${rows.map((row, i) => {
        const { node } = row;
        const folder = row.type === 'folder';
        const key = folder ? `f:${node.path.join('/')}` : `s:${node.id}`;
        const open = folder && (filtering || !node.collapsed);
        const selected = !folder && activeTab?.configId === node.id;
        const color = markColor(node.color, ui.palette);
        return html`
          <div class=${`row ${folder ? 'row-folder' : 'row-session'} ${selected ? 'selected' : ''}`} key=${key}
            role="treeitem" tabindex=${i === 0 ? 0 : -1} aria-level=${row.depth + 1}
            aria-expanded=${folder ? String(open) : undefined} aria-selected=${selected ? 'true' : undefined}
            data-testid=${folder ? 'row-folder' : 'row-session'}
            data-path=${folder ? node.path.join('/') : undefined} data-id=${folder ? undefined : node.id}
            title=${folder ? node.name : `${node.name} — ${node.target}${node.note ? `\n${node.note}` : ''}`}
            style=${{ paddingLeft: `${10 + row.depth * 16}px`, '--mark': color || 'transparent' }}
            onClick=${() => activate(row)} onKeyDown=${onKeyDown(row)}>
            <span class=${`row-icon ${open ? 'open' : ''}`}>
              ${ui.connecting[node.id]
                ? html`<span class="spinner"></span>`
                : html`<${Icon} name=${folder ? 'chevron' : 'server'} size=${folder ? 16 : 15} />`}
            </span>
            <span class="row-text">
              <span class="row-name">${node.name}</span>
              ${!folder && html`<span class="row-target">${node.target}</span>`}
            </span>
            ${!tree.error && html`<button type="button" class="icon-btn row-menu" data-testid="row-menu" tabindex="0"
              aria-label=${t('tree.actions', node.name)} aria-haspopup="menu"
              onClick=${(e) => {
                e.stopPropagation();
                openMenu(c, e.currentTarget, folder ? folderItems(c, node) : sessionItems(c, node));
              }}>
              <${Icon} name="more" />
            </button>`}
          </div>`;
      })}
    </div>`;
}
