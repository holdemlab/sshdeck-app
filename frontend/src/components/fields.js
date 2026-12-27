// The fields that sessions and folders share.
import { useEffect, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { markColor } from '../theme.js';
import { folderPaths } from '../tree.js';
import { html } from './html.js';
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
  const color = markColor(form.color, c.ui.getState().flavour);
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

// Identity is the private key: typed, picked from the list of keys, or chosen
// as a file, which is then kept in Keys.
function Identity({ c, state, bind, set }) {
  const [keys, setKeys] = useState([]);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const loadKeys = () => c.api.keys().then(setKeys, () => {});
  useEffect(() => {
    loadKeys();
  }, []);

  const pick = async () => {
    setBusy(true);
    try {
      const key = await c.api.importKeyFile();
      setError('');
      set('identity', key.path);
      loadKeys();
      c.toast('info', t('form.keyPicked', key.name));
    } catch (err) {
      if (err.code === 'E_INVALID') setError(t('err.keyFile'));
      else c.fail(err);
    } finally {
      setBusy(false);
    }
  };
  const typed = bind('identity');

  return html`
    <${Field} id="f-identity" label=${t('form.identity')} error=${error}>
      <div class="input-row">
        <input id="f-identity" data-testid="f-identity" ...${plain} list="identities" placeholder=${t('common.default')}
          value=${typed.value} ...${invalid('f-identity', error)} onInput=${(e) => {
            setError('');
            typed.onInput(e);
          }} />
        ${state.boot.canPickFile && html`<button type="button" class="btn pick-btn" data-testid="identity-pick"
          aria-label=${t('form.pickKey')} title=${t('form.pickKey')} disabled=${busy} onClick=${pick}>…</button>`}
      </div>
    <//>
    <datalist id="identities">${keys.map((k) => html`<option key=${k.path} value=${k.path}>${k.name}</option>`)}</datalist>`;
}

// Common is user, port, jump host, key and colour of a session.
export function Common({ c, state, bind, set, form, errors }) {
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
    <${Identity} c=${c} state=${state} bind=${bind} set=${set} />
    <${Color} c=${c} bind=${bind} form=${form} />`;
}

export function FolderList({ state }) {
  return html`<datalist id="folders">
    ${state.tree.root && folderPaths(state.tree.root).map((p) => html`<option key=${p} value=${p} />`)}
  </datalist>`;
}
