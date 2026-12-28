// The search for files by name on the machine of a tab.
import { useEffect, useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { Text, useForm } from './fields.js';
import { html } from './html.js';
import { Button, Modal } from './Modal.js';

const TIMEOUT_SECONDS = 30; // FindTimeout of the service

export function FindFilesDialog({ c, state, dialog }) {
  const id = dialog.tabId;
  const [form, bind] = useForm({ dir: '~', name: '' });
  const [found, setFound] = useState(null);
  const [error, setError] = useState(null);
  const [busy, setBusy] = useState(false);
  const running = useRef(false);
  const stop = () => c.api.cancelFindFiles(id).catch(c.fail);
  // closing the dialog ends its search
  useEffect(() => () => {
    if (running.current) stop();
  }, []);

  const search = async () => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setFound(null);
    setError(null);
    try {
      setFound(await c.api.findFiles(id, {
        dir: form.dir, name: form.name, ignore: '', recursive: true, followLinks: false, pattern: true,
        nameCase: true, skipHidden: false, content: '', words: false, regex: false, contentCase: true, firstHit: false,
      }));
    } catch (err) {
      if (err.code !== 'E_CANCELED') setError(err);
    } finally {
      running.current = false;
      setBusy(false);
    }
  };

  // a refusal of a value starts with the name of its field
  const refused = (field) => (error?.code === 'E_INVALID' && error.message.startsWith(`${field}: `)
    ? { 'aria-invalid': 'true' } : {});
  const status = busy ? [t('files.searching')] : found ? [
    found.truncated ? t('files.truncated', found.hits.length)
      : found.hits.length ? t('files.found', found.hits.length) : t('files.none'),
    found.timedOut && t('files.timedOut', TIMEOUT_SECONDS),
    found.partial && t('files.partial'),
  ].filter(Boolean) : [];

  return html`
    <${Modal} testid="dlg-find-files" title=${t('files.title', state.tabs.find((x) => x.id === id)?.name ?? '')} form
      onClose=${c.closeDialog} onSubmit=${search} footer=${html`
        ${busy && html`<${Button} data-testid="ff-stop" onClick=${stop}>${t('files.stop')}<//>`}
        <${Button} type="submit" kind="primary" data-testid="ff-search" busy=${busy}>${t('files.search')}<//>`}>
      <${Text} name="ff-dir" label=${t('files.dir')} hint=${t('files.dirHint')} bind=${() => bind('dir')}
        data-testid="ff-dir" ...${refused('dir')} />
      <${Text} name="ff-name" label=${t('files.name')} hint=${t('files.nameHint')} bind=${() => bind('name')}
        data-testid="ff-name" data-autofocus ...${refused('name')} />
      ${error && html`<p class="form-error" role="alert" data-testid="form-error">${c.describe(error)}</p>`}
      <div role="status" data-testid="ff-status">${status.map((line) => html`<p key=${line}>${line}</p>`)}</div>
      <ul class="ff-results" data-testid="ff-results">
        ${found?.hits.map((hit, i) => html`<li key=${i} data-testid="ff-row">${hit.path}</li>`)}
      </ul>
    <//>`;
}
