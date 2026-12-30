// The editor of a theme of the user, a window over the settings. It is drawn in
// the colours of its draft; nothing outside it changes before a save.
import { t } from '../i18n.js';
import { TOKENS, cssVars, isDark, themePalette, tokensOf } from '../theme.js';
import { FLAVOUR_NAMES, MAX_THEMES } from './Appearance.js';
import { html } from './html.js';
import { Button, Modal } from './Modal.js';
import { NameField, lookFooter, useLookDraft } from './SchemeEditor.js';

export function ThemeEditor({ c, theme, isNew, form, onKeep, onClose }) {
  const { draft, setName, setColors, nameError, done, copy, field } = useLookDraft({
    c, entry: theme, part: 'tokens', keys: TOKENS, prefix: 'te', list: form.customThemes, max: MAX_THEMES, onKeep,
  });
  const palette = themePalette(draft);
  const base = FLAVOUR_NAMES[draft.base];

  return html`
    <${Modal} testid="dlg-theme-editor" form className="theme-editor" title=${t('appearance.theme')}
      style=${{ ...cssVars(palette), colorScheme: isDark(palette.base) ? 'dark' : 'light' }}
      onClose=${onClose} onSubmit=${done} footer=${lookFooter({ prefix: 'te', isNew, onClose, onCopy: copy })}>
      <${NameField} prefix="te" value=${draft.name} error=${nameError} onInput=${setName} />
      <p class="hint">${t('theme.base', base)}</p>
      <div class="scheme-pair">${TOKENS.map((token) => field(token, t(`theme.t.${token}`)))}</div>
      <${Button} data-testid="te-reset" onClick=${() => setColors(tokensOf(draft.base))}>${t('theme.reset', base)}<//>
    <//>`;
}
