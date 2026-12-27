import { t } from '../i18n.js';
import { html } from './html.js';
import { Button, Modal } from './Modal.js';

export function ConfirmDialog({ confirm }) {
  const { title, text, ok, danger, resolve } = confirm;
  return html`
    <${Modal} testid="dlg-confirm" title=${title} onClose=${() => resolve(false)} className="modal-small"
      footer=${html`
        <${Button} data-testid="confirm-cancel" data-autofocus=${danger ? true : undefined} onClick=${() => resolve(false)}>${t('common.cancel')}<//>
        <${Button} kind=${danger ? 'danger' : 'primary'} data-testid="confirm-ok" data-autofocus=${danger ? undefined : true}
          onClick=${() => resolve(true)}>${ok}<//>`}>
      <p class="confirm-text" data-testid="confirm-text">${text}</p>
    <//>`;
}
