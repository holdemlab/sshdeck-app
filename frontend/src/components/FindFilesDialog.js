// The search for files on the machine of a tab.
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks';
import { fitRows } from '../clipboard.js';
import { t } from '../i18n.js';
import { Text, useForm } from './fields.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { Button, Field, Modal, plain } from './Modal.js';

const TIMEOUT_SECONDS = 30; // FindTimeout of the service
const DEFAULTS = {
  dir: '~', ignoreOn: true, ignore: '/proc:/sys:/dev', name: '', recursive: true, followLinks: false, pattern: true,
  nameCase: true, nameCharsets: false, skipHidden: false, content: '', words: false, regex: false, contentCase: true,
  contentCharsets: false, firstHit: false,
};

export function FindFilesDialog({ c, dialog }) {
  const id = dialog.tabId;
  const [saved] = useState(() => c.ui.getState().fileSearch);
  const [form, bind, set] = useForm(saved?.form ?? DEFAULTS);
  const [found, setFound] = useState(saved?.tabId === id ? saved.found : null);
  const [error, setError] = useState(null);
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const running = useRef(false);
  const ended = useRef(false);
  const fromButton = useRef(false);
  const where = useRef(null);
  const results = useRef(null);
  const latest = useRef(null);
  latest.current = { form, found };
  // the row whose file was opened last: the focus comes back to it
  const opened = useRef(saved?.tabId === id ? saved.row : undefined);
  const stop = () => c.api.cancelFindFiles(id).catch(c.fail);
  // closing the window ends its search and keeps what it shows for the next
  // time; a layout effect, so that the body can still be measured
  useLayoutEffect(() => {
    const body = where.current.closest('.modal-body');
    if (saved?.tabId === id) body.scrollTop = saved.scroll;
    return () => {
      if (running.current) stop();
      c.ui.dispatch({ fileSearch: { tabId: id, ...latest.current, row: opened.current, scroll: body.scrollTop } });
    };
  }, []);
  // While a search runs, Find is disabled and Stop has its focus; afterwards a
  // field keeps the focus and the results are at the top of the window.
  useLayoutEffect(() => {
    const box = where.current.closest('.modal');
    const focus = (testid) => box.querySelector(`[data-testid=${testid}]`).focus();
    if (busy) {
      if (fromButton.current) focus('ff-stop');
      return;
    }
    if (!ended.current) return;
    ended.current = false;
    if (!document.activeElement.matches('input')) focus('ff-search');
    const body = box.querySelector('.modal-body');
    if (results.current) body.scrollTop += results.current.getBoundingClientRect().top - body.getBoundingClientRect().top;
  }, [busy]);

  const search = async () => {
    if (running.current) return;
    running.current = true;
    fromButton.current = document.activeElement?.dataset.testid === 'ff-search';
    setBusy(true);
    setFound(null);
    setError(null);
    opened.current = undefined;
    const { ignoreOn, ...query } = form;
    try {
      setFound(await c.api.findFiles(id, { ...query, ignore: ignoreOn ? query.ignore : '' }));
    } catch (err) {
      if (err.code !== 'E_CANCELED') setError(err);
    } finally {
      running.current = false;
      ended.current = true;
      setBusy(false);
    }
  };

  // closing the window meanwhile stops this as it stops a search
  const open = async (hit, row) => {
    if (running.current) return;
    running.current = true;
    opened.current = row;
    setError(null);
    try {
      await c.openEditor(id, hit);
    } catch (err) {
      opened.current = undefined;
      if (err.code !== 'E_CANCELED') setError(err);
    } finally {
      running.current = false;
    }
  };
  const rowKey = (e, hit, row) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    open(hit, row);
  };
  const shown = useMemo(() => (found ? fitRows(found.hits) : []), [found]);

  // a refusal of a value starts with the name of its field
  const refused = (field) => (error?.code === 'E_INVALID' && error.message.startsWith(`${field}: `)
    ? { 'aria-invalid': 'true' } : {});
  const check = (testid, name, label, off) => html`<label class=${off ? 'check off' : 'check'}>
    <input type="checkbox" data-testid=${testid} checked=${form[name]} disabled=${off}
      onChange=${(e) => set(name, e.currentTarget.checked)} />
    <span>${t(label)}</span>
  </label>`;
  const noName = !form.name.trim();
  const noContent = !form.content;
  const lines = busy ? [t('files.searching')] : found ? [
    found.truncated || shown.length < found.hits.length ? t('files.truncated', shown.length)
      : found.hits.length ? t('files.found', found.hits.length) : t('files.none'),
    found.timedOut && t('files.timedOut', TIMEOUT_SECONDS),
    found.partial && t('files.partial'),
  ].filter(Boolean) : [];

  const pick = (e) => {
    e.currentTarget.focus(); // the chooser gives it back
    setPicking(true);
  };

  return html`
    <${Modal} testid="dlg-find" className="find" title=${t('files.title')} form
      onClose=${c.closeDialog} onSubmit=${search} footer=${html`
        ${error && html`<p class="form-error" role="alert" data-testid="form-error">${c.describe(error)}</p>`}
        ${busy && html`<${Button} data-testid="ff-stop" onClick=${stop}>${t('files.stop')}<//>`}
        <${Button} data-testid="ff-cancel" onClick=${c.closeDialog}>${t('common.cancel')}<//>
        <${Button} type="submit" kind="primary" data-testid="ff-search" busy=${busy}>${t('files.search')}<//>`}>
      <section data-testid="ff-where" ref=${where}>
        <${Field} id="f-ff-dir" label=${t('files.dir')} hint=${t('files.dirHint')}>
          <div class="input-row">
            <input id="f-ff-dir" data-testid="ff-dir" ...${plain} ...${bind('dir')} ...${refused('dir')} />
            <button type="button" class="btn pick-btn" data-testid="ff-pick" aria-label=${t('files.pick')}
              title=${t('files.pick')} disabled=${busy} onClick=${pick}><${Icon} name="folder" /></button>
          </div>
        <//>
        ${check('ff-ignore-on', 'ignoreOn', 'files.ignore')}
        <div class="field">
          <input data-testid="ff-ignore" ...${plain} aria-label=${t('files.ignoreList')} ...${bind('ignore')}
            disabled=${!form.ignoreOn} ...${refused('ignore')} />
          <p class="hint">${t('files.ignoreHint')}</p>
        </div>
      </section>
      <section data-testid="ff-what">
        <div class="columns find-columns">
          <div class="find-group" role="group" aria-label=${t('files.nameGroup')} data-testid="ff-name-group">
            <${Text} name="ff-name" label=${t('files.name')} bind=${() => bind('name')} data-testid="ff-name"
              data-autofocus=${c.ui.getState().touch || opened.current !== undefined ? undefined : true} ...${refused('name')} />
            ${check('ff-recursive', 'recursive', 'files.recursive')}
            ${check('ff-follow', 'followLinks', 'files.followLinks')}
            ${check('ff-pattern', 'pattern', 'files.pattern', noName)}
            ${check('ff-name-case', 'nameCase', 'files.case', noName)}
            ${check('ff-name-charsets', 'nameCharsets', 'files.charsets', noName)}
            ${check('ff-hidden', 'skipHidden', 'files.skipHidden')}
          </div>
          <div class="find-group" role="group" aria-label=${t('files.contentGroup')} data-testid="ff-content-group">
            <${Text} name="ff-content" label=${t('files.content')} bind=${() => bind('content')} data-testid="ff-content"
              ...${refused('content')} />
            ${check('ff-words', 'words', 'files.words', noContent)}
            ${check('ff-regex', 'regex', 'files.regex', noContent)}
            ${check('ff-content-case', 'contentCase', 'files.case', noContent)}
            ${check('ff-content-charsets', 'contentCharsets', 'files.charsets', noContent)}
            ${check('ff-first', 'firstHit', 'files.firstHit', noContent)}
          </div>
        </div>
      </section>
      ${(busy || found) && html`<section data-testid="ff-found" ref=${results}>
        <div role="status" data-testid="ff-status">${lines.map((line) => html`<p key=${line}>${line}</p>`)}</div>
        <ul class="ff-results" data-testid="ff-results">
          ${shown.map((text, i) => html`<li key=${i} data-testid="ff-row"><span class="ff-hit" role="link" tabindex="0"
            title=${t('files.open')} data-autofocus=${i === opened.current ? true : undefined}
            onClick=${() => window.getSelection().isCollapsed && open(found.hits[i], i)}
            onKeyDown=${(e) => rowKey(e, found.hits[i], i)}>${text}</span></li>`)}
        </ul>
      </section>`}
    <//>
    ${picking && html`<${FolderPicker} c=${c} id=${id} start=${form.dir} onClose=${() => setPicking(false)}
      onChoose=${(dir) => { set('dir', dir); setPicking(false); }} />`}`;
}

// FolderPicker walks the folders of the machine to choose one.
function FolderPicker({ c, id, start, onClose, onChoose }) {
  const [list, setList] = useState(null);
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(true);
  const reading = useRef(false);
  const open = useRef(true);
  const rows = useRef(null);

  // load reads a folder; the last good list stays when it cannot. It tells
  // whether to try another one.
  const load = async (dir) => {
    reading.current = true;
    setLoading(true);
    try {
      setList(await c.api.listFolders(id, dir));
    } catch (err) {
      if (open.current) setError(err);
      return open.current;
    } finally {
      reading.current = false;
      setLoading(false);
    }
    return false;
  };
  const enter = (dir) => {
    if (reading.current) return;
    setError(null);
    load(dir);
  };
  useEffect(() => {
    load(start).then((failed) => failed && load('~'));
    return () => {
      open.current = false;
      if (reading.current) c.api.cancelFindFiles(id).catch(c.fail);
    };
  }, []);
  useLayoutEffect(() => {
    if (!list) return;
    const box = rows.current.closest('.modal');
    (box.querySelector('[data-testid=fp-row]') ?? box.querySelector('[data-testid=fp-choose]')).focus();
  }, [list]);

  const arrows = (e) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const all = [...rows.current.querySelectorAll('button')];
    all[all.indexOf(document.activeElement) + step]?.focus();
  };

  return html`
    <${Modal} testid="dlg-folder" className="chooser" title=${t('files.pick')} form onClose=${onClose} footer=${html`
      ${error && html`<p class="form-error" role="alert" data-testid="form-error">${c.describe(error)}</p>`}
      ${(loading || (list && (!list.folders.length || list.truncated))) && html`<p role="status" data-testid="fp-status">
        ${loading ? t('common.loading') : list.truncated ? t('files.foldersTruncated', list.folders.length) : t('files.noFolders')}
      </p>`}
      <${Button} data-testid="fp-cancel" data-autofocus onClick=${onClose}>${t('common.cancel')}<//>
      <${Button} kind="primary" data-testid="fp-choose" disabled=${!list || loading}
        onClick=${() => onChoose(list.dir)}>${t('files.choose')}<//>`}>
      <p class="folder-path" data-testid="fp-path">${list?.dir}</p>
      <ul class="list folder-list" data-testid="fp-list" ref=${rows} onKeyDown=${arrows}>
        ${list?.parent && html`<li key="..">
          <button type="button" class="btn" data-testid="fp-up" aria-label=${t('files.up')} onClick=${() => enter(list.parent)}>..</button>
        </li>`}
        ${list?.folders.map((name) => html`<li key=${`${list.dir}/${name}`}>
          <button type="button" class="btn" data-testid="fp-row"
            onClick=${() => enter(`${list.dir === '/' ? '' : list.dir}/${name}`)}>${name}</button>
        </li>`)}
      </ul>
    <//>`;
}
