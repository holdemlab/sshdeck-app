import { useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { validateSession } from '../validate.js';
import { html } from './html.js';
import { Button, Field, Modal } from './Modal.js';
import { Common, FolderList, Text, useForm } from './fields.js';

export function SessionForm({ c, state, dialog }) {
  const { node } = dialog;
  const [form, bind, set] = useForm({
    name: node?.name ?? '',
    host: node?.host ?? '',
    folder: node ? node.path.join('/') : dialog.folder ?? '',
    user: node?.defaults.user ?? '',
    port: node?.defaults.port ? String(node.defaults.port) : '',
    jump: node?.defaults.jump ?? '',
    identity: node?.defaults.identity ?? '',
    color: node?.defaults.color ?? '',
    command: node?.command ?? '',
    forwards: node?.forwards.join('\n') ?? '',
    note: node?.note ?? '',
  });
  const [errors, setErrors] = useState({});
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);

  const waiting = useRef(null); // set while a picked key file waits for its name

  const save = async () => {
    if (waiting.current) return waiting.current();
    const found = validateSession(form);
    setErrors(Object.fromEntries(Object.entries(found).map(([field, key]) => [field, t(key)])));
    setFailure('');
    const first = Object.keys(found)[0];
    if (first) {
      document.getElementById(`f-${first}`)?.focus();
      return;
    }
    if (busy) return;
    setBusy(true);
    try {
      c.setTree(await c.api.saveSession({
        ...form, oldId: node?.id ?? '', port: Number(form.port.trim() || 0), forwards: form.forwards.split('\n'),
      }));
      c.closeDialog();
    } catch (err) {
      setFailure(c.describe(err));
      setBusy(false);
    }
  };

  return html`
    <${Modal} testid="dlg-session" form title=${node ? t('form.editSession') : t('form.newSession')}
      onClose=${c.closeDialog} onSubmit=${save}
      footer=${html`
        ${failure && html`<p class="form-error" data-testid="form-error" role="alert">${failure}</p>`}
        <${Button} data-testid="form-cancel" onClick=${c.closeDialog}>${t('common.cancel')}<//>
        <${Button} type="submit" kind="primary" busy=${busy} data-testid="form-save">${t('common.save')}<//>`}>
      <${Text} name="name" label=${t('form.name')} bind=${bind} error=${errors.name} />
      <${Text} name="host" label=${t('form.host')} bind=${bind} error=${errors.host} inputmode="url" />
      <${Common} c=${c} state=${state} bind=${bind} set=${set} form=${form} errors=${errors} hold=${waiting} />
      <${Text} name="folder" label=${t('form.folder')} bind=${bind} list="folders" placeholder=${t('form.topLevel')} />
      <${FolderList} state=${state} />
      <${Text} name="command" label=${t('form.command')} bind=${bind} help="command" onHelp=${c.openHelp} />
      <${Field} id="f-forwards" label=${t('form.forwards')} help="tunnels" onHelp=${c.openHelp}>
        <textarea id="f-forwards" data-testid="f-forwards" rows="3" autocomplete="off" autocapitalize="off" spellcheck=${false}
          placeholder="L 8080:localhost:80" ...${bind('forwards')}></textarea>
      <//>
      <${Field} id="f-note" label=${t('form.note')}>
        <textarea id="f-note" data-testid="f-note" rows="2" ...${bind('note')}></textarea>
      <//>
    <//>`;
}
