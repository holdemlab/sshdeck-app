// The fields that sessions and folders share.
import { useEffect, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { markColor } from '../theme.js';
import { folderPaths } from '../tree.js';
import { html } from './html.js';
import { KeyFileForm, usePickKeyFile } from './KeyFileForm.js';
import { Field, invalid, plain } from './Modal.js';

const COLORS = ['rosewater', 'flamingo', 'pink', 'mauve', 'red', 'maroon', 'peach', 'yellow', 'green', 'teal', 'sky',
  'sapphire', 'blue', 'lavender'];

export function useForm(initial) {
  const [form, setForm] = useState(initial);
  const bind = (name) => ({
    value: form[name],
    onInput: (e) => {
      const { value } = e.currentTarget;
      setForm((f) => ({ ...f, [name]: value }));
    },
  });
  const set = (name, value) => setForm((f) => ({ ...f, [name]: value }));
  return [form, bind, set];
}

export function Text({ name, label, bind, error, hint, help, onHelp, list, ...attrs }) {
  const id = `f-${name}`;
  return html`<${Field} id=${id} label=${label} error=${error} hint=${hint} help=${help} onHelp=${onHelp}>
    <input id=${id} data-testid=${id} ...${plain} list=${list} ...${bind(name)} ...${invalid(id, error)} ...${attrs} />
  <//>`;
}

// Color is the colour mark of a session or a folder.
export function Color({ c, bind, form }) {
  const color = markColor(form.color, c.ui.getState().palette);
  return html`
    <${Field} id="f-color" label=${t('form.color')}>
      <div class="input-row">
        <span class="swatch" style=${{ background: color || 'transparent' }} aria-hidden="true"></span>
        <select id="f-color" data-testid="f-color" ...${bind('color')}>
          <option value="">${t('common.none')}</option>
          ${COLORS.map((name) => html`<option key=${name} value=${name}>${name}</option>`)}
          ${form.color && !COLORS.includes(form.color) && html`<option value=${form.color}>${form.color}</option>`}
        </select>
      </div>
    <//>`;
}

// Identity is the private key: a listed key chosen by name, a typed path, or a
// file, which is then added to Keys.
function Identity({ c, state, bind, set, hold }) {
  const [keys, setKeys] = useState(null);
  const [other, setOther] = useState(false); // a typed path
  const [file, setFile] = useState(null); // the picked file that waits for its name
  const [error, setError] = useState('');
  const loadKeys = () => c.api.keys().then(setKeys, () => setKeys([]));
  useEffect(() => {
    loadKeys();
  }, []);
  const typed = bind('identity');
  const { value } = typed;
  const shown = other || (keys !== null && value !== '' && !keys.some((k) => k.path === value)) ? 'other' : value;

  const choose = (path) => {
    setError('');
    setOther(false);
    set('identity', path);
  };
  const [pick, picking] = usePickKeyFile(c, {
    onStart: () => setError(''),
    onKnown: async (key) => {
      await loadKeys();
      choose(key.path);
      c.toast('info', t('form.keyKnown', key.name));
    },
    onPick: setFile,
    onBadFile: () => setError(t('err.keyFile')),
  });
  const added = async (key) => {
    await loadKeys();
    setFile(null);
    choose(key.path);
    c.toast('info', t('form.keyPicked', key.name));
  };

  return html`
    <${Field} id="f-identity-key" label=${t('form.identity')} error=${error}>
      <div class="input-row">
        <select id="f-identity-key" data-testid="f-identity-key" value=${shown} ...${invalid('f-identity-key', error)}
          onChange=${(e) => {
            const path = e.currentTarget.value;
            if (path === 'other') setOther(true);
            else choose(path);
          }}>
          <option value="">${t('common.default')}</option>
          ${keys?.map((k) => html`<option key=${k.path} value=${k.path}>${k.missing ? t('keys.missingOption', k.name) : k.name}</option>`)}
          <option value="other">${t('form.identityOther')}</option>
        </select>
        ${state.boot.canPickFile && html`<button type="button" class="btn pick-btn" data-testid="identity-pick"
          aria-label=${t('form.pickKey')} title=${t('form.pickKey')} disabled=${picking || file !== null} onClick=${pick}>…</button>`}
      </div>
      ${shown === 'other' && html`<input id="f-identity" data-testid="f-identity" ...${plain} aria-label=${t('form.identityPath')}
        value=${value} onInput=${(e) => {
          setOther(true);
          typed.onInput(e);
        }} />`}
    <//>
    ${file && html`<${KeyFileForm} c=${c} pick=${file} hold=${hold} onAdded=${added} onCancel=${() => setFile(null)} />`}`;
}

// Common is user, port, jump host, key and colour of a session.
export function Common({ c, state, bind, set, form, errors, hold }) {
  const sessions = [];
  const walk = (folder) => {
    folder.sessions.forEach((s) => sessions.push(s.id));
    folder.folders.forEach(walk);
  };
  if (state.tree.root) walk(state.tree.root);

  return html`
    <div class="columns">
      <${Text} name="user" label=${t('form.user')} bind=${bind} placeholder=${t('form.inherit')} />
      <${Text} name="port" label=${t('form.port')} bind=${bind} error=${errors.port} inputmode="numeric" placeholder="22" />
    </div>
    <${Text} name="jump" label=${t('form.jump')} bind=${bind} list="jumps" placeholder="user@host:port" />
    <datalist id="jumps">${sessions.map((id) => html`<option key=${id} value=${id} />`)}</datalist>
    <${Identity} c=${c} state=${state} bind=${bind} set=${set} hold=${hold} />
    <${Color} c=${c} bind=${bind} form=${form} />`;
}

export function FolderList({ state }) {
  return html`<datalist id="folders">
    ${state.tree.root && folderPaths(state.tree.root).map((p) => html`<option key=${p} value=${p} />`)}
  </datalist>`;
}
