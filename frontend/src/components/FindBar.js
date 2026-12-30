// The search in the history of a terminal.
import { useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { searchColours } from '../schemes.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { plain } from './Modal.js';

export function FindBar({ c, ui, tab }) {
  const input = useRef(null);
  const [query, setQuery] = useState('');
  const [matchCase, setMatchCase] = useState(false);
  const [found, setFound] = useState({ resultIndex: -1, resultCount: 0 });

  useLayoutEffect(() => {
    const { el } = c.terminals.get(tab.id);
    // What the user selects with the mouse stays: the search follows the output
    // again from its next step.
    const selecting = (e) => {
      if (e.button === 0 && !e.target.closest('.scrollbar')) c.terminals.endSearch(tab.id);
    };
    el.addEventListener('mousedown', selecting, true);
    input.current.focus();
    return () => {
      el.removeEventListener('mousedown', selecting, true);
      c.terminals.endSearch(tab.id);
    };
  }, []);

  const search = () => c.terminals.search(tab.id, setFound);
  const find = (back, { text = query, caseSensitive = matchCase, incremental = false } = {}) =>
    search()[back ? 'findPrevious' : 'findNext'](text,
      { caseSensitive, incremental, decorations: searchColours(ui.scheme.colors) });

  const toggleCase = () => {
    setMatchCase(!matchCase);
    // the addon does not see a change of the options alone
    search().clearDecorations();
    find(false, { caseSensitive: !matchCase, incremental: true });
  };

  const onKeyDown = (e) => {
    if (e.key === 'Escape') c.closeFind(tab.id);
    else if (e.key === 'Enter' && e.target === input.current) find(e.shiftKey);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };

  const { resultIndex, resultCount } = found;
  // the addon marks at most 1000 matches and then may not know which one is shown
  const count = !query ? '' : resultCount === 0 ? t('find.none')
    : t('find.count', resultIndex < 0 ? '–' : resultIndex + 1, resultCount < 1000 ? resultCount : `${resultCount}+`);
  const button = (id, label, icon, onClick) => html`
    <button type="button" class="icon-btn" data-testid=${id} aria-label=${t(label)} title=${t(label)} onClick=${onClick}>
      <${Icon} name=${icon} />
    </button>`;

  return html`<div class="find-bar" role="search" data-testid="find-bar" onKeyDown=${onKeyDown}>
    <input ref=${input} data-testid="find-input" ...${plain} placeholder=${t('find.placeholder')}
      aria-label=${t('find.placeholder')} value=${query} onInput=${(e) => {
        const { value } = e.currentTarget;
        setQuery(value);
        find(false, { text: value, incremental: true });
      }} />
    <span class="find-count" data-testid="find-count" role="status">${count}</span>
    ${button('find-prev', 'find.prev', 'up', () => find(true))}
    ${button('find-next', 'find.next', 'down', () => find(false))}
    <button type="button" class=${`icon-btn ${matchCase ? 'pressed' : ''}`} data-testid="find-case" aria-pressed=${String(matchCase)}
      aria-label=${t('find.case')} title=${t('find.case')} onClick=${toggleCase}>Aa</button>
    ${button('find-close', 'common.close', 'close', () => c.closeFind(tab.id))}
  </div>`;
}
