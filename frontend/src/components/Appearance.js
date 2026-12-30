// The appearance section of the settings: the theme of the app, the font of the
// terminal and its colour scheme, shown before it is saved.
import { Component } from 'preact';
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { ANSI_NAMES, AUTO, allSchemes, blankScheme, copyName, editable, filterSchemes, loadSchemes, nextId,
  ownSchemes, parseKittyConf, resolveColors, resolveScheme, schemeCounts } from '../schemes.js';
import { FLAVOURS, fontStack, isDark, mix, resolveTheme, tokensOf } from '../theme.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { Button, plain } from './Modal.js';

export const FLAVOUR_NAMES = { latte: 'Latte', frappe: 'Frappé', macchiato: 'Macchiato', mocha: 'Mocha' };
export const MAX_THEMES = 32;
export const MAX_SCHEMES = 64;
const FILTERS = [['all', 'scheme.filterAll'], ['dark', 'scheme.filterDark'], ['light', 'scheme.filterLight'],
  ['recent', 'scheme.filterRecent'], ['custom', 'scheme.filterCustom']];
// what a scheme is from, in the words of the terminal
const SOURCES = { kitty: 'kitten themes', sshdeck: 'sshdeck', user: 'custom' };

// Block is a titled group of the appearance section; its actions go to the right
// of the title.
const Block = ({ title, hint, actions, children }) => html`
  <section class="appearance-block">
    <div class="block-head">
      <h3>${title}</h3>
      <div class="toolbar">${actions}</div>
      ${hint && html`<p class="hint">${hint}</p>`}
    </div>
    ${children}
  </section>`;

function ThemeNote({ name }) {
  const [before, after] = t('appearance.themeNote', '\n').split('\n');
  return html`<p class="theme-note" data-testid="theme-note">
    <${Icon} name="check" /><span>${before}<strong>${name}</strong>${after}</span>
  </p>`;
}

// SchemePreview shows a scheme as a terminal would: every colour on every
// background, and a few lines in the chosen font.
export function SchemePreview({ scheme, name, meta, font, fontSize }) {
  // the sample takes the size of the form as soon as it is one a terminal takes
  const typed = Number(fontSize);
  const size = Number.isInteger(typed) && typed >= 8 && typed <= 32 ? typed : 14;
  const { colors } = scheme;
  const color = (i) => colors[`color${i}`];
  const family = fontStack(font);
  const line = (background, bright) => html`
    <div class="matrix-line" data-bright=${String(bright)}
      style=${{ background: background === 'default' ? colors.background : color(Number(background) + (bright ? 8 : 0)) }}>
      ${ANSI_NAMES.map((ansi, i) => {
        const fg = i + (bright ? 8 : 0);
        return [i > 0 && ' ', html`<span data-fg=${fg} style=${{ color: color(fg) }}>${bright ? `bright-${ansi}` : ansi}</span>`];
      })}
    </div>`;

  return html`<div class="scheme-preview" role="img" data-testid="scheme-preview" data-id=${scheme.id}
    aria-label=${t('scheme.preview', name)} style=${{ background: colors.background, color: colors.foreground }}>
    <div class="scheme-title">
      <span data-testid="scheme-preview-name" style=${{ color: color(2) }}>${name}</span>
      <span data-testid="scheme-preview-meta" style=${{ color: mix(colors.foreground, colors.background, 0.6) }}>${meta}</span>
    </div>
    <div class="matrix-scroll" data-testid="scheme-matrix" style=${{ fontFamily: family }}>
      ${['default', '0', '1', '2', '3', '4', '5', '6', '7'].map((bg) => html`
        <div class="matrix-block" data-bg=${bg}>${line(bg, false)}${line(bg, true)}</div>`)}
    </div>
    <div class="scheme-sample" data-testid="scheme-sample" style=${{ fontFamily: family, fontSize: `${size}px` }}>
      <div><span style=${{ color: color(2) }}>alex@prod-eu-01</span>:<span style=${{ color: color(4) }}>~/sshdeck</span><span style=${{ color: color(3) }}> (main)</span>$ git status</div>
      <div>modified: <span data-testid="scheme-sample-selection" style=${{ background: colors.selection_background, color: colors.selection_foreground || 'inherit' }}>src/settings/appearance.ts</span> <span data-testid="scheme-sample-cursor" style=${{ background: colors.cursor, color: colors.cursor_text_color }}> </span></div>
      <div><span style=${{ color: color(1) }}>error:</span> connection refused</div>
      <div><span style=${{ color: color(2) }}>ok</span> 3 passed <span class="scheme-url" style=${{ color: colors.url_color }}>https://example.org</span></div>
    </div>
  </div>`;
}

// A row renders again only when its scheme or its selection changes: there are
// hundreds of them.
class SchemeRow extends Component {
  shouldComponentUpdate(next) {
    return next.scheme !== this.props.scheme || next.selected !== this.props.selected;
  }

  render({ scheme, selected }) {
    const { id, name, source, colors } = scheme;
    return html`<div class="scheme-row" role="option" id=${`scheme-opt-${id}`} data-testid="scheme-row" data-id=${id}
      title=${name} data-source=${source} aria-selected=${String(selected)}>
      <span class="scheme-name">${name}</span>
      <span class="scheme-dots" aria-hidden="true">
        ${[colors.background, colors.color1, colors.color2, colors.color4].map((background) => html`<span style=${{ background }}></span>`)}
      </span>
    </div>`;
  }
}

// importedScheme reads a picked .conf file into an entry of the settings, or
// null when it has no colour of kitty.
function importedScheme(file, id, taken) {
  const { name: header, raw } = parseKittyConf(file.text);
  if (Object.keys(raw).length === 0) return null;
  const clean = (text) => [...text.replace(/\p{Cc}/gu, '').trim()].slice(0, 40).join('').trim();
  const name = clean(header) || clean(file.name.replace(/\.[^.]*$/, '')) || t('scheme.newName');
  const { colors } = resolveColors(raw);
  return editable({ category: isDark(colors.background) ? 'dark' : 'light', colors },
    id, taken.includes(name) ? copyName(name, taken, t('look.copy')) : name);
}

// SchemePicker is the block of the colour scheme: the list of the schemes with
// its filters, the preview of the selected one and what can be done with it.
// Moving in the list selects.
function SchemePicker({ c, form, set, marks, shown, openEditor, picking }) {
  const [builtin, setBuiltin] = useState(null);
  const [filter, setFilter] = useState('all');
  const [query, setQuery] = useState('');
  const list = useRef(null);
  const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches;

  useEffect(() => {
    if (shown) {
      loadSchemes().then(setBuiltin, () => {
        c.toast('error', t('scheme.loadFailed'));
        setBuiltin(ownSchemes());
      });
    }
  }, [shown]);

  const { customSchemes: custom, recentSchemes: recent, terminalScheme } = form;
  const all = useMemo(() => (builtin ? allSchemes(builtin, custom) : []), [builtin, custom]);
  const counts = useMemo(() => schemeCounts(all, recent), [all, recent]);
  const matches = useMemo(() => filterSchemes(all, { filter, query, recent }), [all, filter, query, recent]);
  const auto = useMemo(() => ({
    ...resolveScheme(AUTO, { prefersDark }), id: AUTO, name: t('scheme.auto'), source: AUTO,
  }), [prefersDark]);

  const rows = builtin && filter === 'all' && auto.name.toLowerCase().includes(query.trim().toLowerCase())
    ? [auto, ...matches] : matches;
  const current = resolveScheme(terminalScheme, { custom, builtin, prefersDark });
  // an id that is not known is shown as the automatic one
  const selected = current.id === terminalScheme ? terminalScheme : AUTO;
  const automatic = selected === AUTO;
  const shownRow = rows.some((s) => s.id === selected);
  const option = (id) => document.getElementById(`scheme-opt-${id}`);

  // the list opens at the selected scheme, and shows one just made
  useLayoutEffect(() => {
    const row = builtin && option(selected);
    if (row) list.current.scrollTop = row.offsetTop - (list.current.clientHeight - row.offsetHeight) / 2;
  }, [builtin, custom]);

  const mine = custom.find((s) => s.id === selected);
  const full = () => {
    if (custom.length < MAX_SCHEMES) return false;
    c.toast('info', t('look.limit', MAX_SCHEMES));
    return true;
  };
  const add = (make) => {
    if (!full()) openEditor({ scheme: make(nextId(custom)), isNew: true });
  };
  const importFile = () => {
    if (full()) return;
    picking(c.api.importSchemeFile, (file) => {
      const entry = importedScheme(file, nextId(custom), all.map((s) => s.name));
      if (entry) openEditor({ scheme: entry, isNew: true });
      else c.toast('error', t('scheme.notConf'));
    });
  };
  const edit = () => {
    if (mine) openEditor({ scheme: mine, isNew: false });
    else add((id) => editable(current, id, copyName(current.name, custom.map((s) => s.name), t('look.copy'))));
  };
  const remove = async () => {
    const yes = await c.confirm({
      title: t('scheme.deleteTitle'), text: t('scheme.deleteText', mine.name), ok: t('common.delete'), danger: true,
    });
    if (!yes) return;
    set('customSchemes', custom.filter((s) => s.id !== mine.id));
    set('recentSchemes', recent.filter((id) => id !== mine.id));
    set('terminalScheme', AUTO);
  };
  const actions = html`
    <${Button} id="scheme-edit" data-testid="scheme-edit" disabled=${!builtin} ...${marks('customSchemes')} onClick=${edit}>
      <${Icon} name="edit" size=${16} />${t(mine ? 'scheme.edit' : 'scheme.editCopy')}<//>
    <${Button} data-testid="scheme-new" onClick=${() => add((id) => blankScheme(id, t('scheme.newName')))}>
      <${Icon} name="plus" size=${16} />${t('scheme.new')}<//>
    ${mine && html`<${Button} data-testid="scheme-delete" onClick=${remove}>
      <${Icon} name="trash" size=${16} />${t('common.delete')}<//>`}
    ${c.store.getState().boot.canPickFile && html`<${Button} data-testid="scheme-import" disabled=${!builtin}
      onClick=${importFile}><${Icon} name="import" size=${16} />${t('scheme.import')}<//>`}`;

  const onKeyDown = (e) => {
    const inSearch = e.target !== list.current;
    if (e.key === 'Enter') {
      e.preventDefault();
      if (inSearch) list.current.focus();
      else list.current.closest('form').requestSubmit();
      return;
    }
    const at = rows.findIndex((s) => s.id === selected);
    const to = {
      ArrowDown: at + 1, ArrowUp: at < 0 ? rows.length - 1 : at - 1,
      // in the search field these move the cursor
      ...(!inSearch && { Home: 0, End: rows.length - 1, PageDown: at + 10, PageUp: at - 10 }),
    }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    const next = rows[Math.max(0, Math.min(rows.length - 1, to))];
    if (!next) return;
    set('terminalScheme', next.id);
    option(next.id).scrollIntoView({ block: 'nearest' });
  };

  return html`<${Block} title=${t('appearance.scheme')} hint=${t('appearance.schemeHint')} actions=${actions}>
    <div class="scheme-tools">
      <div class="scheme-filters" role="group" aria-label=${t('scheme.filter')} data-testid="scheme-filters">
        ${FILTERS.map(([name, label]) => html`
          <button type="button" key=${name} data-testid=${`scheme-filter-${name}`} aria-pressed=${String(filter === name)}
            data-count=${counts[name]} onClick=${() => setFilter(name)}>${t(label)}${name === 'all' && ` #${counts.all}`}</button>`)}
      </div>
      <div class="scheme-search">
        <${Icon} name="search" size=${16} />
        <input data-testid="scheme-search" ...${plain} value=${query} placeholder=${t('scheme.search', counts.all)}
          aria-label=${t('scheme.search', counts.all)} onKeyDown=${onKeyDown} onInput=${(e) => setQuery(e.currentTarget.value)} />
      </div>
    </div>
    <div class="scheme-panel" data-testid="scheme-panel">
      <div class="scheme-list" id="scheme-list" data-testid="scheme-list" role="listbox" tabindex="0" ref=${list}
        aria-label=${t('scheme.list')} aria-activedescendant=${shownRow ? `scheme-opt-${selected}` : undefined}
        ...${marks('terminalScheme')} onKeyDown=${onKeyDown} onClick=${(e) => {
          const row = e.target.closest('[role=option]');
          if (row) set('terminalScheme', row.dataset.id);
        }}>
        ${!builtin && html`<p class="empty" data-testid="scheme-loading">${t('common.loading')}</p>`}
        ${builtin && rows.length === 0 && html`<p class="empty" data-testid="scheme-empty">${t('scheme.none')}</p>`}
        ${rows.map((s) => html`<${SchemeRow} key=${s.id} scheme=${s} selected=${s.id === selected} />`)}
      </div>
      <${SchemePreview} scheme=${current} name=${automatic ? auto.name : current.name}
        meta=${`${current.category === 'light' ? 'Light' : 'Dark'} · ${automatic ? current.name : SOURCES[current.source]}`}
        font=${form.fontFamily} fontSize=${form.fontSize} />
    </div>
  <//>`;
}

// ThemeBlock chooses the theme of the app, and makes, edits and deletes the
// user's own.
function ThemeBlock({ c, form, set, marks, select, openEditor }) {
  const own = form.customThemes;
  const mine = own.find((x) => x.id === form.theme);
  const name = mine?.name ?? FLAVOUR_NAMES[form.theme] ?? t('settings.auto');

  const customize = () => {
    if (mine) openEditor({ theme: mine, isNew: false });
    else if (own.length >= MAX_THEMES) c.toast('info', t('look.limit', MAX_THEMES));
    else {
      const base = resolveTheme(form.theme, window.matchMedia('(prefers-color-scheme: dark)').matches).id;
      const copy = copyName(FLAVOUR_NAMES[base], own.map((x) => x.name), t('look.copy'));
      openEditor({ theme: { id: nextId(own), name: copy, base, tokens: tokensOf(base) }, isNew: true });
    }
  };
  const remove = async () => {
    const yes = await c.confirm({
      title: t('theme.deleteTitle'), text: t('theme.deleteText', mine.name), ok: t('common.delete'), danger: true,
    });
    if (!yes) return;
    set('customThemes', own.filter((x) => x.id !== mine.id));
    set('theme', mine.base);
  };
  const actions = html`
    <${Button} id="theme-customize" data-testid="theme-customize" ...${marks('customThemes')} onClick=${customize}>
      <${Icon} name="settings" size=${16} />${t('theme.customize')}<//>
    ${mine && html`<${Button} data-testid="theme-delete" onClick=${remove}>
      <${Icon} name="trash" size=${16} />${t('common.delete')}<//>`}`;

  return html`<${Block} title=${t('appearance.theme')} hint=${t('appearance.themeHint')} actions=${actions}>
    <div class="appearance-theme">
      ${select('theme', 's-theme', t('settings.theme'), [['auto', t('settings.auto')],
        ...FLAVOURS.map((f) => [f, `${FLAVOUR_NAMES[f]} (${t(f === 'latte' ? 'look.light' : 'look.dark')})`]),
        ...[...own].sort((a, b) => a.name.localeCompare(b.name)).map((x) => [x.id, x.name])])}
      <${ThemeNote} name=${name} />
    </div>
  <//>`;
}

export function Appearance({ c, form, set, marks, select, number, fontOptions, fontHint, shown, openEditor, picking }) {
  return html`
    <${ThemeBlock} c=${c} form=${form} set=${set} marks=${marks} select=${select} openEditor=${openEditor} />
    <${Block} title=${t('settings.font')}>
      <div class="appearance-font">
        ${select('fontFamily', 's-font', t('settings.font'), fontOptions, fontHint)}
        ${number('fontSize', 's-font-size', t('settings.fontSize'))}
      </div>
    <//>
    <${SchemePicker} c=${c} form=${form} set=${set} marks=${marks} shown=${shown} openEditor=${openEditor} picking=${picking} />`;
}
