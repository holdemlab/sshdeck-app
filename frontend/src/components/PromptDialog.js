import { useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { html } from './html.js';
import { Button, Modal, plain } from './Modal.js';

const FINGERPRINT = /SHA256:[A-Za-z0-9+/=]+/;

// The core's host-key question in its two languages (sshclient/hostkeys.go),
// matched as a whole: any other text is shown as it is.
const HOSTKEY_TEXTS = [
  /^The authenticity of host '([^'\s]+)' can't be established\.\r\n(\S+) key fingerprint is (SHA256:[A-Za-z0-9+/=]+)\.\r\nAre you sure you want to continue connecting \(yes\/no\)\? $/,
  /^Справжність хоста '([^'\s]+)' не підтверджено\.\r\nВідбиток ключа (\S+): (SHA256:[A-Za-z0-9+/=]+)\.\r\nПродовжити підключення \(yes\/no, так\/ні\)\? $/,
];

function coreHostKey(text) {
  for (const re of HOSTKEY_TEXTS) {
    const m = re.exec(text);
    if (m) return { host: m[1], type: m[2], fingerprint: m[3] };
  }
  return null;
}

// PromptDialog shows a question of a connecting session. The text comes from
// the server and is only ever shown as text.
export function PromptDialog({ c, tab }) {
  const { prompt } = tab;
  const [value, setValue] = useState('');
  const hostkey = prompt.kind === 'hostkey';
  const cancel = () => c.cancelPrompt(tab.id, prompt);
  const submit = () => {
    const text = hostkey ? 'yes' : value;
    setValue('');
    c.answer(tab.id, prompt, text);
  };
  const known = hostkey ? coreHostKey(prompt.text) : null;
  const fingerprint = known?.fingerprint ?? FINGERPRINT.exec(prompt.text)?.[0];
  const title = hostkey ? t('prompt.hostkey') : prompt.kind === 'secret' ? t('prompt.secret') : t('prompt.text');

  return html`
    <${Modal} testid="dlg-prompt" data-kind=${prompt.kind} title=${title} onClose=${cancel} onSubmit=${submit}
      footer=${html`
        <${Button} data-testid="prompt-cancel" onClick=${cancel}>${t('common.cancel')}<//>
        <${Button} type="submit" kind="primary" data-testid="prompt-ok">${hostkey ? t('prompt.trust') : t('common.ok')}<//>`}>
      <p class="subject">${tab.name}<span class="route">${tab.route}</span></p>
      ${known
        ? html`<dl class="facts">
            <dt>${t('form.host')}</dt><dd>${known.host}</dd>
            <dt>${t('prompt.keyType')}</dt><dd>${known.type}</dd>
          </dl>`
        : html`<p class="prompt-text" data-testid="prompt-text" id="prompt-text">${prompt.text.trim()}</p>`}
      ${hostkey
        ? html`
          ${fingerprint && html`<code class="fingerprint boxed" data-testid="prompt-fingerprint">${fingerprint}</code>`}
          <p class="hint">${t('prompt.hostkeyHint')}</p>`
        : html`<input data-testid="prompt-input" data-autofocus ...${plain} type=${prompt.kind === 'secret' ? 'password' : 'text'}
            aria-label=${t('prompt.answer')} aria-describedby="prompt-text" value=${value}
            onInput=${(e) => setValue(e.currentTarget.value)} />`}
    <//>`;
}
