// Adding a key from a file: the file is picked, named and then added, copied
// into the app or used where it lies. Keys and the session form share it.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { validateKeyLabel } from '../validate.js';
import { html } from './html.js';
import { Button, Field, invalid, plain } from './Modal.js';

// labelError is the message key for a refused name, '' for another failure.
export function labelError(err) {
  if (err.code === 'E_EXISTS') return 'err.keyNameTaken';
  return err.code === 'E_INVALID' && err.message.startsWith('name:') ? 'err.keyLabel' : '';
}

const forget = (c) => c.api.cancelKeyFile().catch(() => {});

// usePickKeyFile asks for a key file. It returns the action and whether the
// picker is open.
export function usePickKeyFile(c, { onStart, onKnown, onPick, onBadFile }) {
  const [picking, setPicking] = useState(false);
  const gone = useRef(false);
  useEffect(() => () => {
    gone.current = true;
  }, []);

  const pick = async () => {
    setPicking(true);
    onStart?.();
    try {
      const found = await c.api.pickKeyFile();
      // nobody is left to name the file
      if (gone.current) return void forget(c);
      if (found.existing) await onKnown(found.existing);
      else onPick(found);
    } catch (err) {
      if (err.code === 'E_INVALID') onBadFile();
      else c.fail(err);
    }
    setPicking(false);
  };
  return [pick, picking];
}

// KeyFileForm is no <form>: it also stands inside the session form. That form
// gets in hold the call that points here while the file waits.
export function KeyFileForm({ c, pick, hold, onAdded, onCancel }) {
  const [name, setName] = useState(pick.name);
  const [copy, setCopy] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const input = useRef(null);
  const added = useRef(false);

  useLayoutEffect(() => {
    // on a touch screen the keyboard would cover the form
    if (!c.ui.getState().touch) input.current.focus();
    if (hold) {
      hold.current = () => {
        setError(t('err.keyWaiting'));
        input.current.focus();
      };
    }
    return () => {
      if (hold) hold.current = null;
      if (!added.current) forget(c);
    };
  }, []);

  const add = async () => {
    const bad = validateKeyLabel(name);
    setError(bad && t(bad));
    if (bad || busy) return;
    setBusy(true);
    try {
      const key = await c.api.addKeyFile(name, copy);
      added.current = true;
      await onAdded(key);
    } catch (err) {
      const found = labelError(err);
      if (found) setError(t(found));
      else c.fail(err);
      setBusy(false);
    }
  };

  // Enter adds the key and does not submit the form around.
  const onKeyDown = (e) => {
    if (e.key !== 'Enter' || e.target.tagName !== 'INPUT') return;
    e.preventDefault();
    if (!e.isComposing) add();
  };

  return html`<div class="subform" data-testid="key-file-form" onKeyDown=${onKeyDown}>
    <p class="key-file" data-testid="key-file-name">${t('keys.fileOf', pick.file)}</p>
    <${Field} id="f-key-label" label=${t('keys.name')} error=${error} hint=${t('keys.labelHint')}>
      <input id="f-key-label" data-testid="f-key-label" ...${plain} ref=${input} value=${name}
        onInput=${(e) => setName(e.currentTarget.value)} ...${invalid('f-key-label', error)} />
    <//>
    ${pick.choice && html`<label class="check"><input type="checkbox" data-testid="key-copy" checked=${copy}
      onChange=${(e) => setCopy(e.currentTarget.checked)} />
      <span>${t('keys.copyIn')}<span class="hint">${t('keys.copyInHint')}</span></span></label>`}
    <div class="actions">
      <${Button} data-testid="key-add-cancel" onClick=${onCancel}>${t('common.cancel')}<//>
      <${Button} kind="primary" busy=${busy} data-testid="key-add" onClick=${add}>${t('keys.add')}<//>
    </div>
  </div>`;
}
