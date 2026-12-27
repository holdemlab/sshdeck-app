import { t } from '../i18n.js';
import { help, helpBlocks } from '../help.js';
import { html } from './html.js';
import { Button, Modal } from './Modal.js';

function Block({ block }) {
  if (block.h) return html`<h3>${block.h}</h3>`;
  if (block.p) return html`<p>${block.p}</p>`;
  return html`<div class="help-item"><code>${block.form ?? block.code}</code><p>${block.text}</p></div>`;
}

// Help is stacked above the form it explains, which stays as it was typed.
export function Help({ c, topic, lang, platform }) {
  const { title } = help[lang][topic];
  return html`
    <${Modal} testid="dlg-help" form title=${title} data-topic=${topic} onClose=${c.closeHelp} className="help"
      footer=${html`<${Button} kind="primary" data-testid="help-close" onClick=${c.closeHelp}>${t('common.close')}<//>`}>
      ${helpBlocks(lang, topic, platform).map((block, i) => html`<${Block} key=${i} block=${block} />`)}
    <//>`;
}
