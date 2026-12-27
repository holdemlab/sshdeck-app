import { useLayoutEffect, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { validateFolder } from '../validate.js';
import { html } from './html.js';
import { Button, Modal } from './Modal.js';
import { Color, Text, useForm } from './fields.js';

// inherited lists what sessions take from the folder and this form keeps as it is.
function inherited(node) {
  const { user, port, jump, identity } = node.defaults;
  return [['form.user', user], ['form.port', port], ['form.jump', jump], ['form.identity', identity]]
    .filter(([, value]) => value)
    .map(([label, value]) => `${t(label)}: ${value}`)
    .join(' · ');
}

export function FolderForm({ c, dialog }) {
  const { node } = dialog;
  const [form, bind] = useForm({
    name: node ? node.path.join('/') : dialog.parent ? `${dialog.parent}/` : '',
    color: node?.defaults.color ?? '',
  });
  const [errors, setErrors] = useState({});
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);
  const kept = node ? inherited(node) : '';

  // Typing goes on after the pre-filled path.
  useLayoutEffect(() => {
    const input = document.getElementById('f-name');
    input.setSelectionRange(input.value.length, input.value.length);
  }, []);

  const save = async () => {
    const found = validateFolder(form);
    setErrors(Object.fromEntries(Object.entries(found).map(([field, key]) => [field, t(key)])));
    setFailure('');
    if (found.name) {
      document.getElementById('f-name')?.focus();
      return;
    }
    if (busy) return;
    setBusy(true);
    try {
      c.setTree(await c.api.saveFolder({ ...form, oldPath: node?.path.join('/') ?? '' }));
      c.closeDialog();
    } catch (err) {
      setFailure(c.describe(err));
      setBusy(false);
    }
  };

  return html`
    <${Modal} testid="dlg-folder" form title=${node ? t('form.editFolder') : t('form.newFolder')}
      onClose=${c.closeDialog} onSubmit=${save}
      footer=${html`
        ${failure && html`<p class="form-error" data-testid="form-error" role="alert">${failure}</p>`}
        <${Button} data-testid="form-cancel" onClick=${c.closeDialog}>${t('common.cancel')}<//>
        <${Button} type="submit" kind="primary" busy=${busy} data-testid="form-save">${t('common.save')}<//>`}>
      <${Text} name="name" label=${t('form.folderPath')} bind=${bind} error=${errors.name} hint=${t('form.folderPathHint')} />
      <${Color} c=${c} bind=${bind} form=${form} />
      ${kept && html`<p class="hint inherits" data-testid="folder-inherits">${t('form.folderInherits', kept)}</p>`}
    <//>`;
}
