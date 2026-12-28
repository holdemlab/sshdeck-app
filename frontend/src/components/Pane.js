import { useLayoutEffect, useRef } from 'preact/hooks';
import { t } from '../i18n.js';
import { FindBar } from './FindBar.js';
import { html } from './html.js';
import { Overlay } from './Overlay.js';
import { TunnelsPanel } from './TunnelsPanel.js';

function TerminalView({ c, tab, visible, focus }) {
  const ref = useRef(null);
  // At once, not after the next paint: a focus that comes late would take the
  // keyboard from whatever the user has turned to meanwhile.
  useLayoutEffect(() => {
    if (visible) c.terminals.mount(tab.id, ref.current);
  }, [visible]);
  useLayoutEffect(() => {
    // On a phone, focus opens the soft keyboard: that is left to a tap.
    // Help keeps the focus too, and gives it back to its button on close, so
    // it is asked for here and is no reason to focus again later.
    if (focus && !c.ui.getState().help) c.terminals.get(tab.id)?.term.focus();
  }, [focus]);
  return html`<div class="terminal" data-testid="terminal" role="group" aria-label=${t('terminal.label', tab.name)} ref=${ref}></div>`;
}

export function Pane({ c, state, ui, tab }) {
  const visible = tab.id === state.active;
  const phone = ui.layout === 'phone';
  const tunnelOnly = tab.kind === 'tunnel';
  const focus = visible && !ui.touch && tab.state === 'connected' && !state.dialog && !ui.confirm && !state.drawer;
  // another tab closes the search for good
  useLayoutEffect(() => {
    if (!visible && ui.find === tab.id) c.ui.dispatch({ find: null });
  }, [visible]);
  return html`
    <section class=${`pane ${visible ? '' : 'hidden'}`} data-testid="pane" data-id=${tab.id}>
      <div class="pane-main">
        ${tunnelOnly
          ? visible && html`<${TunnelsPanel} key=${tab.id} c=${c} ui=${ui} tab=${tab} full />`
          : html`<${TerminalView} c=${c} tab=${tab} visible=${visible} focus=${focus} />`}
        <${Overlay} c=${c} tab=${tab} />
        ${visible && !tunnelOnly && ui.find === tab.id && html`<${FindBar} c=${c} ui=${ui} tab=${tab} />`}
      </div>
      ${visible && !tunnelOnly && tab.kind !== 'local' && ui.tunnels && html`
        <${TunnelsPanel} key=${tab.id} c=${c} ui=${ui} tab=${tab} sheet=${phone} />`}
    </section>`;
}
