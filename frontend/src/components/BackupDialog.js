// Export and import of the encrypted backup. The passphrase lives in this
// dialog's state only and is cleared after every call that takes it.
import { useEffect, useRef, useState } from 'preact/hooks';
import { handToAndroid } from '../handoff.js';
import { t } from '../i18n.js';
import { html } from './html.js';
import { Button, Field, Modal } from './Modal.js';

const MIN_PASS = 12;
const PLATFORMS = { linux: 'Linux', android: 'Android', windows: 'Windows', darwin: 'macOS' };

function Secret({ id, label, value, onInput, error, autocomplete }) {
  return html`<${Field} id=${id} label=${label} error=${error}>
    <input id=${id} data-testid=${id} type="password" autocomplete=${autocomplete} value=${value}
      aria-invalid=${error ? 'true' : undefined} aria-describedby=${error ? `${id}-error` : undefined}
      onInput=${(e) => onInput(e.currentTarget.value)} />
  <//>`;
}

const Failure = ({ text }) => text && html`<p class="form-error" data-testid="form-error" role="alert">${text}</p>`;

function Export({ c }) {
  const [pass, setPass] = useState('');
  const [pass2, setPass2] = useState('');
  const [keys, setKeys] = useState(false);
  const [errors, setErrors] = useState({});
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);
  const unlisten = useRef(() => {});
  useEffect(() => () => unlisten.current(), []);

  const save = async () => {
    const found = {};
    // characters, as the service counts them
    if ([...pass].length < MIN_PASS) found.pass = t('backup.short');
    else if (pass !== pass2) found.pass2 = t('backup.mismatch');
    setErrors(found);
    setFailure('');
    const first = Object.keys(found)[0];
    if (first) {
      document.getElementById(`backup-${first}`)?.focus();
      return;
    }
    if (busy) return;
    setBusy(true);
    try {
      let result;
      try {
        result = await c.api.exportBackup(pass, keys);
      } finally {
        setPass('');
        setPass2('');
      }
      if (result.fetch) {
        const hand = handToAndroid(result);
        unlisten.current = hand.forget;
        const { ok, canceled } = await hand.result;
        if (!ok) {
          if (!canceled) setFailure(t('errors.E_IO'));
          setBusy(false);
          return;
        }
      }
      const lines = [t('backup.saved', result.name)];
      if (result.externalKeys > 0) lines.push(t('backup.external', result.externalKeys));
      c.toast('info', lines.join('\n'));
      c.closeDialog();
    } catch (err) {
      if (err.code !== 'E_CANCELED') setFailure(c.describe(err));
      setBusy(false);
    }
  };

  return html`
    <${Modal} testid="dlg-backup" form title=${t('backup.exportTitle')} onClose=${c.closeDialog} onSubmit=${save}
      footer=${html`
        <${Failure} text=${failure} />
        <${Button} onClick=${c.closeDialog}>${t('common.cancel')}<//>
        <${Button} type="submit" kind="primary" busy=${busy} data-testid="backup-save">${t('backup.save')}<//>`}>
      <p>${t('backup.what')}</p>
      <${Secret} id="backup-pass" label=${t('backup.pass')} value=${pass} onInput=${setPass} error=${errors.pass}
        autocomplete="new-password" />
      <${Secret} id="backup-pass2" label=${t('backup.pass2')} value=${pass2} onInput=${setPass2} error=${errors.pass2}
        autocomplete="new-password" />
      <p class="warn">${t('backup.noRecovery')}</p>
      <label class="check">
        <input type="checkbox" data-testid="backup-keys" checked=${keys} onChange=${(e) => setKeys(e.currentTarget.checked)} />
        <span>${t('backup.keys')}<span class="hint">${t('backup.keysHint')}</span></span>
      </label>
    <//>`;
}

// KeysPlace asks where the keys of the file go; the folder comes from the
// system dialog only.
function KeysPlace({ intoFolder, setIntoFolder, folder, picking, onPick }) {
  const radio = (value, testid, label, hint) => html`
    <label class="check">
      <input type="radio" name="backup-keys-place" data-testid=${testid} checked=${intoFolder === value}
        onChange=${() => setIntoFolder(value)} />
      <span>${label}<span class="hint">${hint}</span></span>
    </label>`;
  return html`
    <div class="keys-place" role="group" aria-labelledby="backup-keys-where">
      <h3 id="backup-keys-where">${t('backup.keysWhere')}</h3>
      ${radio(false, 'backup-keys-app', t('backup.keysInApp'), t('backup.keysInAppHint'))}
      ${radio(true, 'backup-keys-folder', t('backup.keysInFolder'), t('backup.keysInFolderHint'))}
      ${intoFolder && html`<div class="keys-folder">
        <${Button} busy=${picking} data-testid="backup-folder-pick" onClick=${onPick}>${t('backup.chooseFolder')}<//>
        ${folder && html`<p data-testid="backup-folder" role="status">${t('backup.folder', folder)}</p>`}
      </div>`}
    </div>`;
}

function Preview({ preview, mode, setMode, lang }) {
  const made = new Date(preview.created);
  const radio = (value, label, hint) => html`
    <label class="check">
      <input type="radio" name="backup-mode" data-testid=${`backup-mode-${value}`} checked=${mode === value}
        onChange=${() => setMode(value)} />
      <span>${label}<span class="hint">${hint}</span></span>
    </label>`;
  return html`
    <div class="preview" data-testid="backup-preview">
      <h3>${t('backup.preview')}</h3>
      <p>${t('backup.from', Number.isNaN(made.getTime()) ? preview.created : made.toLocaleString(lang),
        PLATFORMS[preview.platform] ?? preview.platform)}</p>
      <p>${t('backup.counts', preview.folders, preview.sessions, preview.knownHosts)}</p>
      <p>${preview.keys.length ? t('backup.keysIn', preview.keys.join(', ')) : t('backup.noKeys')}</p>
      ${preview.missingKeys.length > 0 && html`<p class="warn">${t('backup.missing', preview.missingKeys.join(', '))}</p>`}
      ${preview.externalKeys > 0 && html`<p class="warn">${t('backup.external', preview.externalKeys)}</p>`}
    </div>
    ${radio('merge', t('backup.merge'), t('backup.mergeHint'))}
    ${radio('replace', t('backup.replace'), t('backup.replaceHint'))}`;
}

function Import({ c }) {
  const [stage, setStage] = useState('opening'); // opening | locked | preview | done | failed
  const [pass, setPass] = useState('');
  const [preview, setPreview] = useState(null);
  const [mode, setMode] = useState('merge');
  const [result, setResult] = useState(null);
  const [intoFolder, setIntoFolder] = useState(false);
  const [folder, setFolder] = useState('');
  const [picking, setPicking] = useState(false);
  const [wrong, setWrong] = useState('');
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);
  const shown = useRef(true);

  useEffect(() => {
    c.api.openBackup().then(
      // picked after the dialog was closed: forget it again
      () => (shown.current ? setStage('locked') : c.api.closeBackup().catch(() => {})),
      (err) => {
        if (!shown.current) return;
        if (err.code === 'E_CANCELED') {
          c.closeDialog();
          return;
        }
        setFailure(c.describe(err));
        setStage('failed');
      },
    );
    return () => {
      shown.current = false;
    };
  }, []);

  // The field appears after the dialog. On a touch screen the focus would open
  // the keyboard unasked.
  useEffect(() => {
    if (stage === 'locked' && !c.ui.getState().touch) document.getElementById('backup-pass')?.focus();
  }, [stage]);

  const unlock = async () => {
    setWrong('');
    setFailure('');
    setBusy(true);
    try {
      setPreview(await c.api.unlockBackup(pass));
      setStage('preview');
    } catch (err) {
      if (err.code === 'E_PASSPHRASE') setWrong(t('errors.E_PASSPHRASE'));
      else setFailure(c.describe(err));
    } finally {
      setPass('');
      setBusy(false);
    }
  };

  const askPlace = stage === 'preview' && preview.keys.length > 0 && c.store.getState().boot?.canPickFolder;
  const unpack = askPlace && intoFolder;

  const pickFolder = async () => {
    setFailure('');
    setPicking(true);
    try {
      setFolder((await c.api.pickBackupFolder()).path);
    } catch (err) {
      if (err.code === 'E_INVALID') setFailure(t('backup.folderInvalid'));
      else if (err.code !== 'E_CANCELED') setFailure(c.describe(err));
    }
    setPicking(false);
  };

  const apply = async () => {
    setFailure('');
    if (unpack && !folder) {
      setFailure(t('backup.folderRequired'));
      return;
    }
    if (mode === 'replace') {
      const yes = await c.confirm({
        title: t('backup.importTitle'), text: t('backup.replaceConfirm'), ok: t('backup.import'), danger: true,
      });
      if (!yes) return;
    }
    setBusy(true);
    try {
      setResult(await c.api.importBackup(mode, unpack));
      setStage('done');
      c.boot(); // the tree, the settings and the look are new
    } catch (err) {
      setFailure(c.describe(err));
    } finally {
      setBusy(false);
    }
  };

  const submit = () => {
    if (busy || picking) return;
    if (stage === 'locked') unlock();
    else if (stage === 'preview') apply();
    else if (stage === 'done') c.closeDialog();
  };

  const closing = stage === 'done' || stage === 'failed';
  return html`
    <${Modal} testid="dlg-backup" form title=${t('backup.importTitle')} onClose=${c.closeDialog} onSubmit=${submit}
      footer=${html`
        <${Failure} text=${failure} />
        ${!closing && html`<${Button} onClick=${c.closeDialog}>${t('common.cancel')}<//>`}
        ${stage === 'locked' && html`<${Button} type="submit" kind="primary" busy=${busy} data-testid="backup-unlock">${t('backup.unlock')}<//>`}
        ${stage === 'preview' && html`<${Button} type="submit" kind="primary" busy=${busy} data-testid="backup-import">${t('backup.import')}<//>`}
        ${closing && html`<${Button} kind="primary" onClick=${c.closeDialog}>${t('common.close')}<//>`}`}>
      ${stage === 'opening' && html`<p class="hint">${t('common.loading')}</p>`}
      ${stage === 'locked' && html`<${Secret} id="backup-pass" label=${t('backup.pass')} value=${pass} onInput=${setPass}
        error=${wrong} autocomplete="current-password" />`}
      ${stage === 'preview' && html`<${Preview} preview=${preview} mode=${mode} setMode=${setMode} lang=${c.ui.getState().lang} />`}
      ${askPlace && html`<${KeysPlace} intoFolder=${intoFolder} setIntoFolder=${(v) => { setIntoFolder(v); setFailure(''); }}
        folder=${folder} picking=${picking} onPick=${pickFolder} />`}
      ${stage === 'done' && html`<div class="preview" data-testid="backup-result">
        <p>${t('backup.done', result.sessions, result.renamed, result.knownHosts, result.keys)}</p>
        ${result.hostConflicts > 0 && html`<p class="warn">${t('backup.conflicts', result.hostConflicts)}</p>`}
        ${result.jumpFromDevice.length > 0 && html`<p class="warn">${t('backup.jumpFromDevice', result.jumpFromDevice.join(', '))}</p>`}
        ${result.missingKeys.length > 0 && html`<p class="warn">${t('backup.missing', result.missingKeys.join(', '))}</p>`}
        ${result.keysFolder && html`<p data-testid="backup-keys-folder-result">${t('backup.keysTo', result.keysFolder)}</p>`}
      </div>`}
    <//>`;
}

export function BackupDialog({ c, dialog }) {
  // However the dialog goes away, Go forgets the file and what was in it.
  useEffect(() => () => {
    c.api.closeBackup().catch(() => {});
  }, []);
  return dialog.mode === 'export' ? html`<${Export} c=${c} />` : html`<${Import} c=${c} />`;
}
