import { t } from '../i18n.js';
import { html } from './html.js';
import { Icon } from './Icon.js';

export function Toasts({ c, toasts }) {
  return html`<div class="toasts" aria-live="polite">
    ${toasts.map((toast) => html`
      <div class=${`toast ${toast.kind}`} key=${toast.id} data-testid="toast" data-kind=${toast.kind}
        role=${toast.kind === 'error' ? 'alert' : 'status'}>
        <p>${toast.text}</p>
        <button type="button" class="icon-btn" data-testid="toast-close" aria-label=${t('common.close')}
          onClick=${() => c.store.dispatch({ type: 'toast/close', id: toast.id })}><${Icon} name="close" size=${16} /></button>
      </div>`)}
  </div>`;
}
