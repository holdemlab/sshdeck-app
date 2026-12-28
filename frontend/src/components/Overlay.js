import { t } from '../i18n.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { Button, Spinner } from './Modal.js';
import { errorTitle, tabState } from './TabBar.js';

// Overlay covers a terminal whose session is not connected.
export function Overlay({ c, tab }) {
  if (tab.state === 'connected') return null;
  const state = tabState(tab);
  let content;
  if (state === 'connecting') {
    content = html`
      <h2><${Spinner} />${t('state.connecting')}</h2>
      <p class="route">${tab.route}</p>
      ${tab.lines.length > 0 && html`<div class="lines">${tab.lines.map((line, i) => html`<p key=${i}>${line}</p>`)}</div>`}
      ${tab.kind !== 'editor' && html`<div class="actions">
        <${Button} data-testid="btn-cancel-connect" onClick=${() => c.disconnect(tab.id)}>${t('action.cancelConnect')}<//>
      </div>`}`;
  } else if (state === 'gone') {
    content = html`
      <h2>${t('state.gone')}</h2>
      <div class="actions"><${Button} onClick=${() => c.closeTab(tab.id)}>${t('action.closeTab')}<//></div>`;
  } else {
    const failed = state === 'error';
    content = html`
      <h2 class=${failed ? 'failed' : ''}>
        ${failed && html`<${Icon} name="warning" />`}${failed ? errorTitle(tab) : t('state.closed')}
      </h2>
      <p class="route">${tab.route}</p>
      ${failed && html`<p class="reason" data-testid="overlay-reason">${tab.reason}</p>`}
      <div class="actions">
        ${tab.kind !== 'editor' && html`<${Button} kind="primary" data-testid="btn-reconnect" onClick=${() => c.reconnect(tab.id)}>
          <${Icon} name="refresh" />${t('action.reconnect')}
        <//>`}
        ${failed && tab.reason.includes('SHA256:') && html`
          <${Button} data-testid="btn-known-hosts" onClick=${() => c.openDialog({ type: 'settings', section: 'hosts' })}>
            ${t('action.knownHosts')}
          <//>`}
        <${Button} kind="quiet" onClick=${() => c.closeTab(tab.id)}>${t('action.closeTab')}<//>
      </div>`;
  }
  return html`<div class=${`overlay overlay-${state}`} data-testid="overlay" data-state=${state} role="status">
    <div class="card">${content}</div>
  </div>`;
}
