// The search for files on the machine of a tab.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { Text, useForm } from './fields.js';
import { html } from './html.js';
import { Button, Field, Modal, plain } from './Modal.js';

const TIMEOUT_SECONDS = 30; // FindTimeout of the service
const DEFAULTS = {
  dir: '~', ignoreOn: true, ignore: '/proc:/sys:/dev', name: '', recursive: true, followLinks: false, pattern: true,
  nameCase: true, skipHidden: false, content: '', words: false, regex: false, contentCase: true, firstHit: false,
};

export function FindFilesDialog({ c, dialog }) {
  const id = dialog.tabId;
  const [saved] = useState(() => c.ui.getState().fileSearch);
  const [form, bind, set] = useForm(saved?.form ?? DEFAULTS);
  const [found, setFound] = useState(saved?.tabId === id ? saved.found : null);
  const [error, setError] = useState(null);
  const [busy, setBusy] = useState(false);
  const running = useRef(false);
  const ended = useRef(false);
  const where = useRef(null);
  const status = useRef(null);
  const latest = useRef(null);
  latest.current = { form, found };
  const stop = () => c.api.cancelFindFiles(id).catch(c.fail);
  // closing the window ends its search and keeps what it shows for the next
  // time; a layout effect, so that the body can still be measured
  useLayoutEffect(() => {
    const body = where.current.closest('.modal-body');
    if (saved?.tabId === id) body.scrollTop = saved.scroll;
    return () => {
      if (running.current) stop();
      c.ui.dispatch({ fileSearch: { tabId: id, ...latest.current, scroll: body.scrollTop } });
    };
  }, []);
  // on a small screen the answer is below the form
  useEffect(() => {
    if (!ended.current) return;
    ended.current = false;
    status.current?.scrollIntoView({ block: 'nearest' });
  }, [busy]);

  const search = async () => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setFound(null);
    setError(null);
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
    found.truncated ? t('files.truncated', found.hits.length)
      : found.hits.length ? t('files.found', found.hits.length) : t('files.none'),
    found.timedOut && t('files.timedOut', TIMEOUT_SECONDS),
    found.partial && t('files.partial'),
  ].filter(Boolean) : [];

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
              data-autofocus=${c.ui.getState().touch ? undefined : true} ...${refused('name')} />
            ${check('ff-recursive', 'recursive', 'files.recursive')}
            ${check('ff-follow', 'followLinks', 'files.followLinks')}
            ${check('ff-pattern', 'pattern', 'files.pattern', noName)}
            ${check('ff-name-case', 'nameCase', 'files.case', noName)}
            ${check('ff-hidden', 'skipHidden', 'files.skipHidden')}
          </div>
          <div class="find-group" role="group" aria-label=${t('files.contentGroup')} data-testid="ff-content-group">
            <${Text} name="ff-content" label=${t('files.content')} bind=${() => bind('content')} data-testid="ff-content"
              ...${refused('content')} />
            ${check('ff-words', 'words', 'files.words', noContent)}
            ${check('ff-regex', 'regex', 'files.regex', noContent)}
            ${check('ff-content-case', 'contentCase', 'files.case', noContent)}
            ${check('ff-first', 'firstHit', 'files.firstHit', noContent)}
          </div>
        </div>
      </section>
      ${(busy || found) && html`<section data-testid="ff-found">
        <div role="status" data-testid="ff-status" ref=${status}>${lines.map((line) => html`<p key=${line}>${line}</p>`)}</div>
        <ul class="ff-results" data-testid="ff-results">
          ${found?.hits.map((hit, i) => html`<li key=${i} data-testid="ff-row">${hit.line ? `${hit.path}:${hit.line}: ${hit.text}` : hit.path}</li>`)}
        </ul>
      </section>`}
    <//>`;
}
