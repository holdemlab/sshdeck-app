import { t } from '../i18n.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { Button } from './Modal.js';
import { importSessions } from './Sidebar.js';

export function Welcome({ c, state, ui }) {
  const { boot, tree } = state;
  if (!boot) return html`<div class="welcome"><p class="hint"><span class="spinner"></span>${t('common.loading')}</p></div>`;
  const empty = tree.root && tree.root.folders.length === 0 && tree.root.sessions.length === 0;
  return html`
    <div class="welcome" data-testid="welcome">
      <div class="welcome-mark" aria-hidden="true">>_</div>
      <h1>${t('welcome.title')}</h1>
      <p>${tree.error ? t('tree.error') : empty ? t('welcome.text') : t('welcome.pick')}</p>
      <div class="welcome-actions">
        ${ui.layout === 'phone' && !empty && html`
          <${Button} kind="primary" onClick=${() => c.store.dispatch({ type: 'drawer', open: true })}>
            <${Icon} name="server" />${t('welcome.show')}
          <//>`}
        ${!tree.error && html`
          <${Button} kind=${ui.layout === 'phone' && !empty ? '' : 'primary'} data-testid="welcome-add"
            onClick=${() => c.openDialog({ type: 'session' })}><${Icon} name="plus" />${t('welcome.add')}<//>`}
        ${boot.importOffer && empty && html`
          <${Button} data-testid="welcome-import" onClick=${() => importSessions(c)}><${Icon} name="import" />${t('welcome.import')}<//>`}
        ${boot.localShell && html`
          <${Button} data-testid="welcome-local" onClick=${() => c.openLocal()}><${Icon} name="terminal" />${t('welcome.local')}<//>`}
        <${Button} kind="quiet" data-testid="welcome-guide" onClick=${(e) => {
          e.currentTarget.focus(); // the guide gives the focus back to it
          c.openHelp('guide');
        }}><${Icon} name="info" />${t('guide.open')}<//>
      </div>
      ${boot.importOffer && empty && html`<p class="hint path">${boot.importOffer}</p>`}
    </div>`;
}
