import { useEffect, useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { validateKeyLabel, validateKeyName } from '../validate.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { KeyFileForm, labelError, usePickKeyFile } from './KeyFileForm.js';
import { Button, Field, Modal, Spinner, invalid, plain } from './Modal.js';

function GenerateForm({ c, keys, onDone, onCancel }) {
  const [name, setName] = useState('');
  const [pass, setPass] = useState('');
  const [pass2, setPass2] = useState('');
  const [all, setAll] = useState(null); // null: follow the suggestion
  const [errors, setErrors] = useState({});
  const [busy, setBusy] = useState(false);
  const useAll = all ?? !keys.some((k) => k.managed && k.default);

  const submit = async (e) => {
    e.preventDefault();
    const nameError = validateKeyName(name);
    const found = {
      name: nameError && t(nameError),
      pass2: pass !== pass2 ? t('err.passMismatch') : '',
    };
    setErrors(found);
    if (found.name || found.pass2 || busy) return;
    setBusy(true);
    try {
      const key = await c.api.generateKey(name, pass);
      if (useAll) await c.api.setKeyDefault(key.path, true);
      setPass('');
      setPass2('');
      await onDone();
    } catch (err) {
      c.fail(err);
      setBusy(false);
    }
  };

  return html`<form class="subform" onSubmit=${submit} novalidate>
    <${Field} id="f-key-name" label=${t('keys.name')} error=${errors.name} hint=${t('keys.nameHint')}>
      <input id="f-key-name" data-testid="f-key-name" data-autofocus ...${plain} value=${name}
        onInput=${(e) => setName(e.currentTarget.value)} ...${invalid('f-key-name', errors.name)} />
    <//>
    <div class="columns">
      <${Field} id="f-key-pass" label=${t('keys.pass')}>
        <input id="f-key-pass" data-testid="f-key-pass" type="password" autocomplete="new-password" value=${pass}
          onInput=${(e) => setPass(e.currentTarget.value)} />
      <//>
      <${Field} id="f-key-pass2" label=${t('keys.pass2')} error=${errors.pass2}>
        <input id="f-key-pass2" data-testid="f-key-pass2" type="password" autocomplete="new-password" value=${pass2}
          onInput=${(e) => setPass2(e.currentTarget.value)} ...${invalid('f-key-pass2', errors.pass2)} />
      <//>
    </div>
    <label class="check"><input type="checkbox" checked=${useAll} onChange=${(e) => setAll(e.currentTarget.checked)} />
      <span>${t('keys.useAll')}</span></label>
    <div class="actions">
      <${Button} onClick=${onCancel}>${t('common.cancel')}<//>
      <${Button} type="submit" kind="primary" busy=${busy} data-testid="key-create">${t('keys.create')}<//>
    </div>
  </form>`;
}

function PasteForm({ c, onDone, onCancel }) {
  const [name, setName] = useState('');
  const [text, setText] = useState('');
  const [errors, setErrors] = useState({});
  const [busy, setBusy] = useState(false);

  const submit = async (e) => {
    e.preventDefault();
    const nameError = name === '' ? 'err.keyNameRequired' : validateKeyName(name);
    const found = { name: nameError && t(nameError), text: text.trim() === '' ? t('err.keyTextRequired') : '' };
    setErrors(found);
    if (found.name || found.text || busy) return;
    setBusy(true);
    try {
      await c.api.importKey(name, text);
      setText('');
      await onDone();
    } catch (err) {
      c.fail(err);
      setBusy(false);
    }
  };

  return html`<form class="subform" onSubmit=${submit} novalidate>
    <${Field} id="f-key-name" label=${t('keys.name')} error=${errors.name}>
      <input id="f-key-name" data-testid="f-key-name" data-autofocus ...${plain} value=${name}
        onInput=${(e) => setName(e.currentTarget.value)} ...${invalid('f-key-name', errors.name)} />
    <//>
    <${Field} id="f-key-text" label=${t('keys.keyText')} error=${errors.text}>
      <textarea id="f-key-text" data-testid="f-key-text" class="mono secret-text" rows="5" autocomplete="off" autocapitalize="off"
        spellcheck=${false} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" value=${text}
        onInput=${(e) => setText(e.currentTarget.value)} ...${invalid('f-key-text', errors.text)}></textarea>
    <//>
    <div class="actions">
      <${Button} onClick=${onCancel}>${t('common.cancel')}<//>
      <${Button} type="submit" kind="primary" busy=${busy} data-testid="key-import-save">${t('keys.import')}<//>
    </div>
  </form>`;
}

// RenameForm stands in a row in place of the name of the key.
function RenameForm({ c, current, rename, onCancel }) {
  const [name, setName] = useState(current);
  const [error, setError] = useState('');
  const input = useRef(null);
  useEffect(() => input.current.focus(), []);

  const submit = async (e) => {
    e.preventDefault();
    const bad = validateKeyLabel(name);
    setError(bad && t(bad));
    if (bad) return;
    try {
      await rename(name);
    } catch (err) {
      const found = labelError(err);
      if (found) setError(t(found));
      else c.fail(err);
    }
  };

  return html`<form class="key-rename" onSubmit=${submit} novalidate>
    <${Field} id="f-key-rename" label=${t('keys.name')} error=${error}>
      <input id="f-key-rename" data-testid="f-key-rename" ...${plain} ref=${input} value=${name}
        onInput=${(e) => setName(e.currentTarget.value)} ...${invalid('f-key-rename', error)} />
    <//>
    <div class="actions">
      <${Button} data-testid="key-rename-cancel" onClick=${onCancel}>${t('common.cancel')}<//>
      <${Button} type="submit" kind="primary" data-testid="key-rename-save">${t('common.save')}<//>
    </div>
  </form>`;
}

export function KeysDialog({ c, state, dialog }) {
  const [keys, setKeys] = useState(null);
  const [form, setForm] = useState(''); // '' | 'generate' | 'paste' | the picked key file
  const [renaming, setRenaming] = useState(''); // the path of the key
  const [installing, setInstalling] = useState('');
  const [result, setResult] = useState(null); // { text, key }
  // The session a key can be installed for.
  const tab = state.tabs.find((x) => x.id === dialog.tabId && x.state === 'connected');

  const load = async () => {
    try {
      setKeys(await c.api.keys());
    } catch (err) {
      c.fail(err);
      setKeys([]);
    }
  };
  useEffect(() => {
    load();
  }, []);

  const done = async () => {
    await load();
    setForm('');
  };

  const run = async (call) => {
    try {
      await call();
    } catch (err) {
      c.fail(err);
    }
    await load();
  };

  const [fromFile, picking] = usePickKeyFile(c, {
    onKnown: (key) => {
      c.toast('info', t('keys.known', key.name));
      load();
    },
    onPick: setForm,
    onBadFile: () => c.toast('error', t('err.keyFile')),
  });
  const file = typeof form === 'object' ? form : null;

  const remove = async (key) => {
    const yes = await c.confirm(key.linked
      ? { title: t('keys.removeTitle'), text: t('keys.removeText', key.name), ok: t('keys.remove') }
      : { title: t('keys.deleteTitle'), text: t('keys.delete', key.name), ok: t('common.delete'), danger: true });
    if (yes) await run(async () => setKeys(await c.api.deleteKey(key.path)));
  };

  const rename = async (key, name) => {
    setKeys(await c.api.renameKey(key.path, name));
    setRenaming('');
  };

  const copy = (key) => c.copy(key.publicLine).then(() => c.toast('info', t('keys.copied')), (err) => c.fail({ message: String(err) }));

  const install = async (key) => {
    setInstalling(key.path);
    setResult(null);
    try {
      const { added } = await c.api.installKey(tab.id, key.path);
      setResult({ key, text: t(added ? 'keys.added' : 'keys.already', key.name), use: tab.configId !== '' });
    } catch (err) {
      c.fail(err);
    } finally {
      setInstalling('');
    }
  };

  const use = async () => {
    try {
      c.setTree(await c.api.useKey(tab.configId, result.key.path));
      setResult({ key: result.key, text: t('keys.used', result.key.name), use: false });
    } catch (err) {
      c.fail(err);
    }
  };

  return html`
    <${Modal} testid="dlg-keys" form title=${tab ? t('keys.installTo', tab.name) : t('keys.title')} onClose=${c.closeDialog}>
      <div class="toolbar">
        <${Button} data-testid="key-generate" onClick=${() => setForm('generate')}><${Icon} name="plus" />${t('keys.generate')}<//>
        <${Button} data-testid="key-import-paste" onClick=${() => setForm('paste')}><${Icon} name="paste" />${t('keys.paste')}<//>
        ${state.boot?.canPickFile && html`
          <${Button} data-testid="key-import-file" disabled=${picking || file !== null} onClick=${fromFile}><${Icon} name="upload" />${t('keys.file')}<//>`}
      </div>
      ${form === 'generate' && html`<${GenerateForm} c=${c} keys=${keys ?? []} onDone=${done} onCancel=${() => setForm('')} />`}
      ${form === 'paste' && html`<${PasteForm} c=${c} onDone=${done} onCancel=${() => setForm('')} />`}
      ${file && html`<${KeyFileForm} c=${c} pick=${file} onCancel=${() => setForm('')} onAdded=${done} />`}
      ${result && html`<div class="result" role="status">
        <p data-testid="key-result"><${Icon} name="check" />${result.text}</p>
        ${result.use && tab && html`<${Button} kind="primary" data-testid="key-use" onClick=${use}>${t('keys.use')}<//>`}
      </div>`}
      ${keys === null && html`<p class="hint"><${Spinner} />${t('common.loading')}</p>`}
      ${keys?.length === 0 && !form && html`<p class="empty">${t('keys.empty')}</p>`}
      <ul class="list">
        ${keys?.map((key) => html`
          <li class="key" key=${key.path} data-testid="key-row" data-name=${key.name} data-linked=${String(key.linked)}>
            ${renaming === key.path && html`<${RenameForm} c=${c} current=${key.name}
              rename=${(name) => rename(key, name)} onCancel=${() => setRenaming('')} />`}
            <div class="key-head">
              ${renaming !== key.path && html`<span class="key-name" title=${key.path}>${key.name}</span>`}
              ${key.type && html`<span class="chip">${key.type}</span>`}
              ${key.encrypted && html`<span class="chip">${t('keys.encrypted')}</span>`}
              ${!key.managed && html`<span class="chip">${t('keys.external')}</span>`}
              ${key.missing && html`<span class="chip chip-missing" data-testid="key-missing">${t('keys.missing')}</span>`}
            </div>
            ${!key.managed && html`<code class="fingerprint" data-testid="key-path">${key.path}</code>`}
            ${key.fingerprint && html`<code class="fingerprint">${key.fingerprint}</code>`}
            <div class="key-actions">
              <label class="check">
                <input type="checkbox" data-testid="key-default" checked=${key.default} disabled=${!key.managed && !key.linked}
                  onChange=${(e) => run(() => c.api.setKeyDefault(key.path, e.currentTarget.checked))} />
                <span>${t('keys.default')}</span>
              </label>
              <span class="key-tools">
              ${tab && html`<${Button} kind="primary" data-testid="key-install" busy=${installing === key.path}
                disabled=${installing !== '' || !key.publicLine} onClick=${() => install(key)}>${t('keys.install')}<//>`}
              <button type="button" class="icon-btn" data-testid="key-copy-public" disabled=${!key.publicLine}
                aria-label=${t('keys.copy')} title=${t('keys.copy')} onClick=${() => copy(key)}><${Icon} name="copy" /></button>
              <button type="button" class="icon-btn" data-testid="key-rename" aria-label=${t('keys.rename')}
                title=${t('keys.rename')} onClick=${() => setRenaming(key.path)}><${Icon} name="edit" /></button>
              ${(key.managed || key.linked) && html`<button type="button" class="icon-btn" data-testid="key-delete"
                aria-label=${t(key.linked ? 'keys.remove' : 'common.delete')} title=${t(key.linked ? 'keys.remove' : 'common.delete')}
                onClick=${() => remove(key)}><${Icon} name=${key.linked ? 'close' : 'trash'} /></button>`}
              </span>
            </div>
          </li>`)}
      </ul>
    <//>`;
}
