import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { HOTKEY_ACTIONS, checkCombo, comboLabel, comboOf, conflictOf } from '../hotkeys.js';
import { BUNDLED_FONTS } from '../theme.js';
import { pushRecent } from '../schemes.js';
import { Appearance } from './Appearance.js';
import { SchemeEditor } from './SchemeEditor.js';
import { ThemeEditor } from './ThemeEditor.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { Button, Field, Modal, plain } from './Modal.js';

const NUMBERS = ['fontSize', 'scrollback', 'keepalive', 'connectTimeout'];
// each section: its id, title and icon
const SECTIONS = [['general', 'settings.general', 'settings'], ['appearance', 'settings.appearance', 'palette'],
  ['hotkeys', 'settings.hotkeys', 'keyboard'], ['connection', 'settings.connection', 'server'],
  ['security', 'settings.security', 'shield'], ['hosts', 'settings.knownHosts', 'list'], ['about', 'settings.about', 'info']];
// where each field the service may refuse is: its section and control
const FIELDS = {
  language: ['general', 's-language'],
  theme: ['appearance', 's-theme'],
  customThemes: ['appearance', 'theme-customize'],
  fontSize: ['appearance', 's-font-size'],
  fontFamily: ['appearance', 's-font'],
  scrollback: ['general', 's-scrollback'],
  connectTimeout: ['connection', 's-timeout'],
  keepalive: ['connection', 's-keepalive'],
  shell: ['connection', 's-shell'],
  editor: ['general', 's-editor'],
  hotkeys: ['hotkeys', 'hotkey-copy'],
  terminalScheme: ['appearance', 'scheme-list'],
  recentSchemes: ['appearance', 'scheme-list'],
  customSchemes: ['appearance', 'scheme-edit'],
};

// Menu is the tab list of the sections: the selection follows the focus.
function Menu({ sections, section, onSelect, horizontal }) {
  const onKeyDown = (e) => {
    const at = sections.findIndex(([id]) => id === section);
    const to = {
      ArrowDown: at + 1, ArrowRight: at + 1, ArrowUp: at - 1, ArrowLeft: at - 1, Home: 0, End: sections.length - 1,
    }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    const [id] = sections[(to + sections.length) % sections.length];
    onSelect(id);
    document.getElementById(`settings-tab-${id}`).focus();
  };
  // the strip of a phone scrolls sideways
  useLayoutEffect(() => {
    document.getElementById(`settings-tab-${section}`).scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }, [section, horizontal]);

  return html`<div class="settings-nav" data-testid="settings-nav" role="tablist" aria-label=${t('settings.sections')}
    aria-orientation=${horizontal ? 'horizontal' : 'vertical'}>
    ${sections.map(([id, label, icon]) => html`
      <button type="button" role="tab" class="settings-tab" key=${id} id=${`settings-tab-${id}`} data-testid=${`settings-tab-${id}`}
        aria-selected=${String(section === id)} aria-controls=${`settings-panel-${id}`} tabindex=${section === id ? 0 : -1}
        data-autofocus=${section === id ? true : undefined} onClick=${(e) => {
          e.currentTarget.focus(); // not every web view does that on a click
          onSelect(id);
        }} onKeyDown=${onKeyDown}><${Icon} name=${icon} />${t(label)}</button>`)}
  </div>`;
}

// All panels stay mounted: the menu's aria-controls always points at one.
// While a save runs they are inert: an edit would be lost with the dialog.
const Panel = ({ id, section, busy, children }) => html`
  <div class="settings-panel" role="tabpanel" id=${`settings-panel-${id}`} data-testid=${`settings-panel-${id}`}
    aria-labelledby=${`settings-tab-${id}`} hidden=${section !== id} inert=${busy}>${children}</div>`;

// Hotkeys changes the keys in the form. A click on a row records the next
// combination.
function Hotkeys({ form, set, defaults }) {
  const [recording, setRecording] = useState(''); // the action
  const [error, setError] = useState('');

  const onKeyDown = (action) => (e) => {
    if (recording !== action) return;
    e.preventDefault();
    e.stopPropagation(); // Escape must not close the dialog
    if (e.key === 'Escape') {
      setRecording('');
      return;
    }
    const combo = comboOf(e);
    if (!combo) return; // a modifier alone
    setRecording('');
    const refused = checkCombo(combo);
    const other = conflictOf(form.hotkeys, action, combo);
    if (refused) setError(t(`hotkeys.${refused}`));
    else if (other) setError(t('hotkeys.conflict', comboLabel(combo), t(`hotkeys.${other}`)));
    else set('hotkeys', { ...form.hotkeys, [action]: combo });
  };

  const reset = () => {
    setError('');
    set('hotkeys', defaults.hotkeys);
    set('wheelZoom', defaults.wheelZoom);
  };

  return html`
    <label class="check">
      <input data-testid="s-wheel-zoom" type="checkbox" checked=${form.wheelZoom}
        onChange=${(e) => set('wheelZoom', e.currentTarget.checked)} />
      <span>${t('settings.wheelZoom')}</span>
    </label>
    <p class="hint">${t('hotkeys.hint')}</p>
    ${HOTKEY_ACTIONS.map((action) => {
      const active = recording === action;
      const name = t(`hotkeys.${action}`);
      const keys = comboLabel(form.hotkeys[action]) || t('hotkeys.unset');
      return html`<div class="hotkey" key=${action}>
        <span>${name}</span>
        <${Button} id=${`hotkey-${action}`} data-testid=${`hotkey-${action}`} data-combo=${form.hotkeys[action]}
          data-recording=${active ? 'true' : undefined} aria-label=${active ? undefined : t('hotkeys.change', name, keys)}
          onClick=${(e) => {
            e.currentTarget.focus(); // not every web view does that on a click
            setError('');
            setRecording(action);
          }} onKeyDown=${onKeyDown(action)} onBlur=${() => setRecording('')}>${active ? t('hotkeys.press') : keys}<//>
      </div>`;
    })}
    ${error && html`<p class="form-error" data-testid="hotkey-error" role="alert">${error}</p>`}
    <${Button} data-testid="hotkeys-reset" onClick=${reset}>${t('hotkeys.reset')}<//>`;
}

function KnownHosts({ c }) {
  const [hosts, setHosts] = useState(null);
  useEffect(() => {
    c.api.knownHosts().then(setHosts, c.fail);
  }, []);

  const forget = async (host) => {
    const yes = await c.confirm({ title: t('forget.title'), text: t('forget.text', host), ok: t('settings.forgetHost'), danger: true });
    if (!yes) return;
    try {
      setHosts(await c.api.forgetHost(host));
    } catch (err) {
      c.fail(err);
    }
  };

  return html`
    ${hosts?.length === 0 && html`<p class="empty">${t('settings.noHosts')}</p>`}
    <ul class="list">
      ${hosts?.map((h) => html`
        <li class="host" key=${`${h.host} ${h.fingerprint}`} data-testid="known-host-row" data-host=${h.host}>
          <div class="host-info">
            <span class="key-name">${h.host}</span>
            <code class="fingerprint">${h.type} ${h.fingerprint}</code>
          </div>
          <${Button} data-testid="known-host-forget" onClick=${() => forget(h.host)}>${t('settings.forgetHost')}<//>
        </li>`)}
    </ul>`;
}

// The answer lives with the controller: the check at start and the tray use it
// too. Installing happens only after a confirmation.
function Update({ c }) {
  const { busy, found } = c.ui.getState().update;

  const status = () => {
    if (busy === 'checking') return t('update.checking');
    if (busy === 'installing') return t('update.installing');
    if (busy === 'restarting') return t('update.restarting');
    if (!found) return '';
    if (!found.available) return t('update.latest');
    const available = t('update.available', found.version);
    return found.inPlace ? available : `${available} ${t('update.manual')}`;
  };

  return html`
    <div class="toolbar">
      <${Button} data-testid="about-update-check" busy=${busy === 'checking'} disabled=${busy !== ''}
        onClick=${c.checkUpdate}>${t('update.check')}<//>
      ${found?.available && found.inPlace && html`
        <${Button} data-testid="about-update-install" busy=${busy === 'installing'} disabled=${busy !== ''}
          onClick=${c.installUpdate}>${t('update.install')}<//>`}
      ${found?.available && (!found.inPlace || found.package) && html`
        <${Button} data-testid="about-update-open" disabled=${busy !== ''}
          onClick=${() => c.api.openRelease().catch(c.fail)}>${t('update.open')}<//>`}
    </div>
    <p role="status" data-testid="about-update-status">${status()}</p>`;
}

// Nothing here is a setting: its buttons neither submit nor change the form.
function About({ c, boot }) {
  return html`
    <dl class="facts about">
      <dt>${t('about.developer')}</dt><dd data-testid="about-developer">${boot.developer}</dd>
      <dt>${t('about.version')}</dt><dd data-testid="about-version">v${boot.version}</dd>
      <dt>${t('about.source')}</dt>
      <dd><button type="button" class="link" role="link" data-testid="about-link" title=${t('about.open')}
        onClick=${() => c.api.openProject().catch(c.fail)}>${boot.projectUrl}</button></dd>
    </dl>
    ${boot.canUpdate && html`<${Update} c=${c} />`}
    <${Button} data-testid="about-guide" onClick=${(e) => {
      e.currentTarget.focus(); // the guide gives the focus back to it
      c.openHelp('guide');
    }}>${t('guide.open')}<//>`;
}

export function SettingsDialog({ c, state, dialog }) {
  const { settings, platform } = state.boot;
  const [initial] = useState(() => ({
    ...settings, ...Object.fromEntries(NUMBERS.map((n) => [n, String(settings[n])])),
  }));
  const [form, setForm] = useState(initial);
  // a phone has no hotkeys to change
  const sections = platform === 'android' ? SECTIONS.filter(([id]) => id !== 'hotkeys') : SECTIONS;
  const [section, setSection] = useState(() => (sections.some(([id]) => id === dialog.section) ? dialog.section : 'general'));
  // the appearance section loads its schemes when it is first shown
  const seen = useRef(false);
  seen.current ||= section === 'appearance';
  const [fonts, setFonts] = useState(null);
  const [failure, setFailure] = useState('');
  const [editor, setEditor] = useState(null); // { scheme or theme, isNew }
  const [refused, setRefused] = useState(null); // { field } of the last save
  const [busy, setBusy] = useState(false);
  // a save waits for its font, and the dialog may be closed meanwhile
  const open = useRef(true);
  useEffect(() => () => { open.current = false; }, []);

  useEffect(() => {
    c.api.fonts().then(setFonts, () => setFonts([])); // without a list the value is kept
  }, []);
  // After the dialog's own effect, which holds the focus inside it.
  useLayoutEffect(() => {
    if (refused) document.getElementById(FIELDS[refused.field][1]).focus();
  }, [refused?.at]);

  const set = (name, value) => {
    setForm((f) => ({ ...f, [name]: value }));
    if (refused?.field === name) setRefused(null);
  };
  const marks = (name) => ({
    'aria-invalid': refused?.field === name ? 'true' : undefined,
    'aria-describedby': refused?.field === name ? 'settings-error' : undefined,
  });
  const select = (name, id, label, options, hint) => html`
    <${Field} id=${id} label=${label} hint=${hint}>
      <select id=${id} data-testid=${id} value=${form[name]} ...${marks(name)} onChange=${(e) => set(name, e.currentTarget.value)}>
        ${options.map(([value, text]) => html`<option key=${value} value=${value} selected=${form[name] === value}>${text}</option>`)}
      </select>
    <//>`;
  const number = (name, id, label) => html`
    <${Field} id=${id} label=${label}>
      <input id=${id} data-testid=${id} type="number" inputmode="numeric" value=${form[name]} ...${marks(name)}
        onInput=${(e) => set(name, e.currentTarget.value)} />
    <//>`;
  const check = (name, id, label) => html`
    <label class="check">
      <input data-testid=${id} type="checkbox" checked=${form[name]} onChange=${(e) => set(name, e.currentTarget.checked)} />
      <span>${label}</span>
    </label>`;

  // what an editor gives back goes into the form, and is selected
  const keep = (field, chosen) => (entry) => {
    const list = form[field];
    set(field, list.some((x) => x.id === entry.id)
      ? list.map((x) => (x.id === entry.id ? entry : x)) : [...list, entry]);
    set(chosen, entry.id);
    setEditor(null);
  };

  // While the file picker is out the settings wait, as for a save: its answer
  // is for the form as it was. One that comes after they were left is dropped.
  const picking = async (pick, use) => {
    setBusy(true);
    try {
      const file = await pick();
      if (open.current) use(file);
    } catch (err) {
      if (open.current && err.code !== 'E_CANCELED') c.fail(err);
    } finally {
      setBusy(false);
    }
  };

  const fontOptions = () => {
    // a bundled name stands for the bundled font, whatever is installed
    const list = (fonts ?? []).filter((name) => !BUNDLED_FONTS.includes(name));
    const saved = settings.fontFamily;
    const extra = saved && !BUNDLED_FONTS.includes(saved) && !list.includes(saved)
      ? [[saved, fonts ? t('settings.fontMissing', saved) : saved]] : [];
    return [['', t('settings.fontDefault')], ...extra, ...[...BUNDLED_FONTS, ...list].map((name) => [name, name])];
  };

  const save = async () => {
    setFailure('');
    setRefused(null);
    setBusy(true);
    // the keys dialog and the session list save these themselves
    const { identities, sidebarWidth, sidebarCollapsed, ...rest } = form;
    rest.recentSchemes = pushRecent(rest.recentSchemes, rest.terminalScheme);
    for (const n of NUMBERS) rest[n] = Number.isInteger(Number(rest[n])) && rest[n] !== '' ? Number(rest[n]) : -1;
    try {
      await c.saveSettings(rest);
      if (open.current) c.closeDialog();
    } catch (err) {
      setFailure(c.describe(err));
      setBusy(false);
      // the message of a refused value is "<field>: <text>"
      const field = err.code === 'E_INVALID' && Object.keys(FIELDS).find((f) => err.message.startsWith(`${f}: `));
      if (field) {
        setSection(FIELDS[field][0]);
        setRefused({ field, at: Date.now() });
      }
    }
  };

  const forget = async () => {
    try {
      await c.api.forgetSecrets();
      c.toast('info', t('settings.forgotten'));
    } catch (err) {
      c.fail(err);
    }
  };

  // Export and import leave the dialog: what was not saved would be lost.
  const backup = async (mode) => {
    if (JSON.stringify(form) !== JSON.stringify(initial)) {
      const yes = await c.confirm({
        title: t('settings.unsavedTitle'), text: t('settings.unsavedText'), ok: t('settings.discard'), danger: true,
      });
      if (!yes) return;
    }
    c.openDialog({ type: 'backup', mode });
  };

  return html`
    <${Modal} testid="dlg-settings" form className="settings" data-section=${section} title=${t('settings.title')} icon="gear"
      onClose=${c.closeDialog} onSubmit=${save}
      footer=${html`
        ${failure && html`<p class="form-error" id="settings-error" data-testid="form-error" role="alert">${failure}</p>`}
        <${Button} onClick=${c.closeDialog}>${t('common.cancel')}<//>
        <${Button} type="submit" kind="primary" busy=${busy} data-testid="settings-save">${t('common.save')}<//>`}>
      <div class="settings-layout">
        <${Menu} sections=${sections} section=${section} onSelect=${setSection} horizontal=${c.ui.getState().layout === 'phone'} />
        <${Panel} id="general" section=${section} busy=${busy}>
          ${select('language', 's-language', t('settings.language'), [['auto', t('settings.auto')], ['en', 'English'], ['uk', 'Українська']])}
          ${number('scrollback', 's-scrollback', t('settings.scrollback'))}
          <${Field} id="s-editor" label=${t('settings.editor')} hint=${t('settings.editorHint')}>
            <input id="s-editor" data-testid="s-editor" ...${plain} value=${form.editor} ...${marks('editor')}
              onInput=${(e) => set('editor', e.currentTarget.value)} />
          <//>
          ${check('programClipboard', 's-program-clipboard', t('settings.programClipboard'))}
          ${state.boot.canUpdate && check('checkUpdates', 's-check-updates', t('settings.checkUpdates'))}
        <//>
        <${Panel} id="appearance" section=${section} busy=${busy}>
          <${Appearance} c=${c} state=${state} form=${form} set=${set} marks=${marks} select=${select} number=${number}
            fontOptions=${fontOptions()} fontHint=${fonts?.length === 0 ? t('settings.fontNone') : undefined}
            shown=${seen.current} openEditor=${setEditor} picking=${picking} />
        <//>
        ${platform !== 'android' && html`<${Panel} id="hotkeys" section=${section} busy=${busy}>
          <${Hotkeys} form=${form} set=${set} defaults=${state.boot.defaults} />
        <//>`}
        <${Panel} id="connection" section=${section} busy=${busy}>
          <div class="columns">
            ${number('connectTimeout', 's-timeout', t('settings.timeout'))}
            ${number('keepalive', 's-keepalive', t('settings.keepalive'))}
          </div>
          ${platform === 'linux' && check('useAgent', 's-agent', t('settings.agent'))}
          ${state.boot.localShell && select('shell', 's-shell', t('settings.shell'),
            [['auto', t('settings.auto')], ['bash', 'bash'], ['zsh', 'zsh'], ['sh', 'sh']], t('settings.shellHint'))}
        <//>
        <${Panel} id="security" section=${section} busy=${busy}>
          ${check('rememberPasswords', 's-remember', t('settings.remember'))}
          <${Button} data-testid="s-forget-secrets" onClick=${forget}>${t('settings.forget')}<//>
          <section>
            <h3>${t('settings.backup')}</h3>
            <div class="toolbar">
              <${Button} data-testid="s-export" onClick=${() => backup('export')}>${t('settings.export')}<//>
              <${Button} data-testid="s-import" onClick=${() => backup('import')}>${t('settings.import')}<//>
            </div>
          </section>
        <//>
        <${Panel} id="hosts" section=${section} busy=${busy}><${KnownHosts} c=${c} /><//>
        <${Panel} id="about" section=${section} busy=${busy}><${About} c=${c} boot=${state.boot} /><//>
      </div>
    <//>
    ${editor?.scheme && html`<${SchemeEditor} c=${c} ...${editor} form=${form}
      onKeep=${keep('customSchemes', 'terminalScheme')} onClose=${() => setEditor(null)} />`}
    ${editor?.theme && html`<${ThemeEditor} c=${c} ...${editor} form=${form}
      onKeep=${keep('customThemes', 'theme')} onClose=${() => setEditor(null)} />`}`;
}
