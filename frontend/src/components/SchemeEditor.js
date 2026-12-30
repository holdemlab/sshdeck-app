// The editor of a colour scheme of the user, a window over the settings. It
// works on a draft: only what it hands back changes the form.
import { useEffect, useRef, useState } from 'preact/hooks';
import { handToAndroid } from '../handoff.js';
import { t } from '../i18n.js';
import { ANSI_NAMES, COLOR_KEYS, copyName, nextId } from '../schemes.js';
import { MAX_SCHEMES, SchemePreview } from './Appearance.js';
import { html } from './html.js';
import { Button, Field, Modal, invalid, plain } from './Modal.js';

const HEX = /^#[0-9a-f]{6}$/i;
const MAIN = COLOR_KEYS.slice(0, 7);
const ANSI = COLOR_KEYS.slice(7);

// ColorField is a colour as a picker and as text. typed is a text that is not a
// colour: value stays the last one that was.
export function ColorField({ id, label, value, typed, onText }) {
  const error = typed === undefined ? '' : t('look.badColour');
  const input = (e) => onText(e.currentTarget.value);
  return html`<${Field} id=${id} label=${label} error=${error}>
    <div class="input-row color-field">
      <input type="color" data-testid=${`${id}-pick`} aria-label=${t('look.pick', label)} value=${value} onInput=${input} />
      <input id=${id} data-testid=${id} ...${plain} maxlength="7" value=${typed ?? value} ...${invalid(id, error)}
        onInput=${input} />
    </div>
  <//>`;
}

export function SchemeEditor({ c, scheme, isNew, form, onKeep, onClose }) {
  const [draft, setDraft] = useState(scheme);
  const [typed, setTyped] = useState({}); // key → a text that is not a colour
  const [nameError, setNameError] = useState('');
  const unlisten = useRef(() => {});
  useEffect(() => () => unlisten.current(), []);

  const setColor = (key) => (text) => {
    const ok = HEX.test(text);
    setTyped((all) => ({ ...all, [key]: ok ? undefined : text }));
    if (ok) setDraft((d) => ({ ...d, colors: { ...d.colors, [key]: text.toLowerCase() } }));
  };

  // finished answers the draft as the settings take it, or shows what is wrong.
  const finished = () => {
    const name = draft.name.trim();
    const bad = name === '' || [...name].length > 40 || /\p{Cc}/u.test(name);
    setNameError(bad ? t('look.badName') : '');
    const first = bad ? 'name' : COLOR_KEYS.find((key) => typed[key] !== undefined);
    if (!first) return { ...draft, name };
    document.getElementById(`se-${first}`).focus();
    return null;
  };

  const done = () => {
    const entry = finished();
    if (entry) onKeep(entry);
  };

  const copy = () => {
    const entry = finished();
    if (!entry) return;
    const list = form.customSchemes;
    if (list.length >= MAX_SCHEMES) c.toast('info', t('look.limit', MAX_SCHEMES));
    else onKeep({ ...entry, id: nextId(list), name: copyName(entry.name, list.map((s) => s.name), t('look.copy')) });
  };

  const exportFile = async () => {
    const entry = finished();
    if (!entry) return;
    try {
      const file = await c.api.exportScheme(entry);
      if (file.fetch) {
        unlisten.current();
        const hand = handToAndroid(file);
        unlisten.current = hand.forget;
        const { ok, canceled } = await hand.result;
        if (!ok) {
          if (!canceled) c.toast('error', t('errors.E_IO'));
          return;
        }
      }
      c.toast('info', t('scheme.exported', file.name));
    } catch (err) {
      if (err.code !== 'E_CANCELED') c.fail(err);
    }
  };

  const field = (key, label) => html`
    <${ColorField} key=${key} id=${`se-${key}`} label=${label} value=${draft.colors[key]} typed=${typed[key]}
      onText=${setColor(key)} />`;
  const group = (title, from) => html`
    <div class="scheme-group">
      <h4>${title}</h4>
      ${ANSI.slice(from, from + 8).map((key, i) => field(key, `${key} ${ANSI_NAMES[i]}`))}
    </div>`;

  return html`
    <${Modal} testid="dlg-scheme-editor" form className="scheme-editor" title=${t('scheme.editorTitle')}
      onClose=${onClose} onSubmit=${done}
      footer=${html`
        <${Button} data-testid="se-cancel" onClick=${onClose}>${t('common.cancel')}<//>
        <${Button} data-testid="se-export" onClick=${exportFile}>${t('scheme.export')}<//>
        ${!isNew && html`<${Button} data-testid="se-copy" onClick=${copy}>${t('look.saveCopy')}<//>`}
        <${Button} type="submit" kind="primary" data-testid="se-done">${t('look.done')}<//>`}>
      <div class="scheme-editor-layout">
        <div class="scheme-fields">
          <div class="scheme-pair">
            <${Field} id="se-name" label=${t('look.name')} error=${nameError}>
              <input id="se-name" data-testid="se-name" ...${plain} maxlength="40" value=${draft.name}
                ...${invalid('se-name', nameError)} onInput=${(e) => {
                  const { value } = e.currentTarget;
                  setNameError('');
                  setDraft((d) => ({ ...d, name: value }));
                }} />
            <//>
            <${Field} id="se-category" label=${t('scheme.category')}>
              <select id="se-category" data-testid="se-category" value=${draft.category} onChange=${(e) => {
                const { value } = e.currentTarget;
                setDraft((d) => ({ ...d, category: value }));
              }}>
                ${['dark', 'light'].map((value) => html`
                  <option key=${value} value=${value} selected=${draft.category === value}>${t(`look.${value}`)}</option>`)}
              </select>
            <//>
          </div>
          <h3>${t('scheme.main')}</h3>
          <div class="scheme-pair">${MAIN.map((key) => field(key, t(`scheme.c.${key}`)))}</div>
          <h3>${t('scheme.ansi')}</h3>
          <div class="scheme-pair">${group(t('scheme.normal'), 0)}${group(t('scheme.bright'), 8)}</div>
        </div>
        <div class="scheme-draft">
          <${SchemePreview} scheme=${draft} name=${draft.name}
            meta=${`${draft.category === 'light' ? 'Light' : 'Dark'} · custom`}
            font=${form.fontFamily} fontSize=${form.fontSize} />
        </div>
      </div>
    <//>`;
}
