import { useEffect, useLayoutEffect, useReducer, useRef } from 'preact/hooks';
import { topLayer } from '../back.js';
import { t } from '../i18n.js';
import { createKeyboardMeter } from '../viewport.js';
import { html } from './html.js';
import { Button } from './Modal.js';
import { ConfirmDialog } from './ConfirmDialog.js';
import { BackupDialog } from './BackupDialog.js';
import { FindFilesDialog } from './FindFilesDialog.js';
import { FolderForm } from './FolderForm.js';
import { Help } from './Help.js';
import { KeyBar } from './KeyBar.js';
import { KeysDialog } from './KeysDialog.js';
import { Menu } from './Menu.js';
import { Pane } from './Pane.js';
import { PromptDialog } from './PromptDialog.js';
import { SessionForm } from './SessionForm.js';
import { SettingsDialog } from './SettingsDialog.js';
import { Sidebar } from './Sidebar.js';
import { TabBar } from './TabBar.js';
import { Toasts } from './Toasts.js';
import { Welcome } from './Welcome.js';

const DIALOGS = { session: SessionForm, folder: FolderForm, keys: KeysDialog, settings: SettingsDialog, backup: BackupDialog, findFiles: FindFilesDialog };

// Android intercepts Back only while something is open, so it is told in
// advance, once per change.
function useBack(ref) {
  const sent = useRef(null);
  useLayoutEffect(() => {
    const open = topLayer(ref.current) !== null;
    if (open === sent.current) return;
    sent.current = open;
    window.sshdeckAndroid?.setBack?.(open);
  });
}

// The app follows the visual viewport, so that the soft keyboard does not
// cover the terminal or the key bar.
function useViewport(ref) {
  useLayoutEffect(() => {
    const view = window.visualViewport;
    if (!view) return undefined;
    const meter = createKeyboardMeter();
    const fit = () => {
      ref.current.style.height = `${view.height}px`;
      ref.current.style.top = `${view.offsetTop}px`;
      const keyboard = meter.measure({
        width: window.innerWidth, innerHeight: window.innerHeight, offsetTop: view.offsetTop, height: view.height,
      });
      document.documentElement.style.setProperty('--keyboard', `${keyboard}px`);
    };
    fit();
    view.addEventListener('resize', fit);
    view.addEventListener('scroll', fit);
    return () => {
      view.removeEventListener('resize', fit);
      view.removeEventListener('scroll', fit);
    };
  }, []);
}

export function App({ c }) {
  const [, redraw] = useReducer((n) => n + 1, 0);
  const root = useRef(null);
  useEffect(() => {
    const off = [c.store.subscribe(redraw), c.ui.subscribe(redraw)];
    redraw();
    return () => off.forEach((f) => f());
  }, []);
  useViewport(root);
  useBack(root);

  const state = c.store.getState();
  const ui = c.ui.getState();
  const active = state.tabs.find((x) => x.id === state.active);
  const Dialog = state.dialog && DIALOGS[state.dialog.type];
  const dialogKey = state.dialog && `${state.dialog.type}:${state.dialog.node?.path.join('/') ?? ''}`;

  return html`
    <div class="app" ref=${root} data-testid="app" data-layout=${ui.layout} data-theme=${ui.flavour} data-scheme=${ui.scheme.id} data-lang=${ui.lang}>
      <${Sidebar} c=${c} state=${state} ui=${ui} />
      <main class="main">
        ${(state.tabs.length > 0 || ui.layout === 'phone') && html`<${TabBar} c=${c} state=${state} ui=${ui} />`}
        <div class="content">
          ${ui.bootError && html`<div class="banner" role="alert">
            ${ui.bootError}
            <${Button} onClick=${c.boot}>${t('common.retry')}<//>
          </div>`}
          ${state.tabs.length === 0 && !ui.bootError && html`<${Welcome} c=${c} state=${state} ui=${ui} />`}
          ${state.tabs.map((tab) => html`<${Pane} key=${tab.id} c=${c} state=${state} ui=${ui} tab=${tab} />`)}
        </div>
        ${(ui.touch || state.boot?.platform === 'android') && html`
          <${KeyBar} c=${c} ui=${ui} disabled=${active?.state !== 'connected' || active.kind === 'tunnel'} />`}
      </main>
      ${Dialog && html`<${Dialog} key=${dialogKey} c=${c} state=${state} dialog=${state.dialog} />`}
      ${ui.help && html`<${Help} c=${c} topic=${ui.help} lang=${ui.lang} platform=${state.boot?.platform} />`}
      ${!state.dialog && !ui.confirm && active?.prompt && html`
        <${PromptDialog} key=${active.prompt.id} c=${c} tab=${active} />`}
      ${ui.confirm && html`<${ConfirmDialog} confirm=${ui.confirm} />`}
      ${ui.menu && html`<${Menu} c=${c} menu=${ui.menu} />`}
      <${Toasts} c=${c} toasts=${state.toasts} />
    </div>`;
}
