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

// useLookDraft is the draft of an editor: a theme or a scheme of the user, with
// its name and its colours (entry[part]).
export function useLookDraft({ c, entry, part, keys, prefix, list, max, onKeep }) {
  const [draft, setDraft] = useState(entry);
  const [typed, setTyped] = useState({}); // key → a text that is not a colour
  const [nameError, setNameError] = useState('');

  const setName = (name) => {
    setNameError('');
    setDraft((d) => ({ ...d, name }));
  };
  const setColor = (key) => (text) => {
    const ok = HEX.test(text);
    setTyped((all) => ({ ...all, [key]: ok ? undefined : text }));
    if (ok) setDraft((d) => ({ ...d, [part]: { ...d[part], [key]: text.toLowerCase() } }));
  };
  const setColors = (colors) => {
    setTyped({});
    setDraft((d) => ({ ...d, [part]: colors }));
  };

  // finished answers the draft as the settings take it, or shows what is wrong.
  const finished = () => {
    const name = draft.name.trim();
    const bad = name === '' || [...name].length > 40 || /\p{Cc}/u.test(name);
    setNameError(bad ? t('look.badName') : '');
    const first = bad ? 'name' : keys.find((key) => typed[key] !== undefined);
    if (!first) return { ...draft, name };
    document.getElementById(`${prefix}-${first}`).focus();
    return null;
  };

  const done = () => {
    const made = finished();
    if (made) onKeep(made);
  };

  const copy = () => {
    const made = finished();
    if (!made) return;
    if (list.length >= max) c.toast('info', t('look.limit', max));
    else onKeep({ ...made, id: nextId(list), name: copyName(made.name, list.map((x) => x.name), t('look.copy')) });
  };

  const field = (key, label) => html`
    <${ColorField} key=${key} id=${`${prefix}-${key}`} label=${label} value=${draft[part][key]} typed=${typed[key]}
      onText=${setColor(key)} />`;

  return { draft, setDraft, setName, setColors, nameError, finished, done, copy, field };
}

export function NameField({ prefix, value, error, onInput }) {
  const id = `${prefix}-name`;
  return html`<${Field} id=${id} label=${t('look.name')} error=${error}>
    <input id=${id} data-testid=${id} ...${plain} maxlength="40" value=${value} ...${invalid(id, error)}
      onInput=${(e) => onInput(e.currentTarget.value)} />
  <//>`;
}

// The footer of an editor; only an entry that exists can be saved as a copy.
export const lookFooter = ({ prefix, isNew, onClose, onCopy, extra }) => html`
  <${Button} data-testid=${`${prefix}-cancel`} onClick=${onClose}>${t('common.cancel')}<//>
  ${extra}
  ${!isNew && html`<${Button} data-testid=${`${prefix}-copy`} onClick=${onCopy}>${t('look.saveCopy')}<//>`}
  <${Button} type="submit" kind="primary" data-testid=${`${prefix}-done`}>${t('look.done')}<//>`;

export function SchemeEditor({ c, scheme, isNew, form, onKeep, onClose }) {
  const { draft, setDraft, setName, nameError, finished, done, copy, field } = useLookDraft({
    c, entry: scheme, part: 'colors', keys: COLOR_KEYS, prefix: 'se', list: form.customSchemes, max: MAX_SCHEMES, onKeep,
  });
  const unlisten = useRef(() => {});
  useEffect(() => () => unlisten.current(), []);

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

  const group = (title, from) => html`
    <div class="scheme-group">
      <h4>${title}</h4>
      ${ANSI.slice(from, from + 8).map((key, i) => field(key, `${key} ${ANSI_NAMES[i]}`))}
    </div>`;

  return html`
    <${Modal} testid="dlg-scheme-editor" form className="scheme-editor" title=${t('scheme.editorTitle')}
      onClose=${onClose} onSubmit=${done}
      footer=${lookFooter({
        prefix: 'se', isNew, onClose, onCopy: copy,
        extra: html`<${Button} data-testid="se-export" onClick=${exportFile}>${t('scheme.export')}<//>`,
      })}>
      <div class="scheme-editor-layout">
        <div class="scheme-fields">
          <div class="scheme-pair">
            <${NameField} prefix="se" value=${draft.name} error=${nameError} onInput=${setName} />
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
