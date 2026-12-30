import { useLayoutEffect, useRef } from 'preact/hooks';
import { t } from '../i18n.js';
import { html } from './html.js';
import { Icon } from './Icon.js';

const FOCUSABLE = 'input:not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled]), [tabindex="0"]';

// Modal is a dialog: centred on the desktop, a sheet or a full screen on a
// phone. It keeps the keyboard focus inside and gives it back on close.
export function Modal({ testid, title, icon, onClose, footer, form = false, onSubmit, children, className = '', ...attrs }) {
  const box = useRef(null);

  // At once, not after the next paint: Escape is heard only inside the dialog.
  useLayoutEffect(() => {
    const before = document.activeElement;
    const el = box.current;
    const first = el.querySelector('[data-autofocus]')
      // On a phone, focusing a field would open the keyboard over the form.
      ?? (window.matchMedia('(pointer: coarse)').matches ? el : el.querySelector('.modal-body input, .modal-body select, .modal-body textarea, .modal-footer .primary'));
    (first ?? el).focus();
    return () => {
      if (before?.isConnected) before.focus();
    };
  }, []);

  // A control that had the focus may be gone, disabled or inert: keep the focus in
  // the top dialog, or Escape and Tab stop working.
  useLayoutEffect(() => {
    const el = box.current;
    const top = [...el.closest('.app').querySelectorAll('.modal')].pop();
    if (el === top && (document.activeElement === document.body || document.activeElement?.disabled
      || document.activeElement?.closest('[inert]'))) el.focus();
  });

  const onKeyDown = (e) => {
    if (e.key === 'Escape') {
      // consumed: WebKitGTK would otherwise hand the key to the terminal that
      // takes the focus now
      e.preventDefault();
      e.stopPropagation();
      if (!e.repeat) onClose(); // a held key closes one window only
      return;
    }
    if (e.key !== 'Tab') return;
    const items = [...box.current.querySelectorAll(FOCUSABLE)].filter((x) => x.offsetParent);
    const edge = e.shiftKey ? items[0] : items[items.length - 1];
    if (document.activeElement === edge || document.activeElement === box.current) {
      e.preventDefault();
      items[e.shiftKey ? items.length - 1 : 0]?.focus();
    }
  };

  const submit = (e) => {
    e.preventDefault();
    onSubmit?.();
  };

  const content = html`
    <header class="modal-header">
      <h2 id=${`${testid}-title`}>${icon && html`<${Icon} name=${icon} />`}${title}</h2>
      <button type="button" class="icon-btn" aria-label=${t('common.close')} title=${t('common.close')} onClick=${onClose}>
        <${Icon} name="close" />
      </button>
    </header>
    <div class="modal-body">${children}</div>
    ${footer && html`<footer class="modal-footer">${footer}</footer>`}`;

  return html`
    <div class=${`backdrop ${form ? 'backdrop-form' : ''}`}>
      <div class=${`modal ${form ? 'modal-form' : ''} ${className}`} role="dialog" aria-modal="true"
        aria-labelledby=${`${testid}-title`} data-testid=${testid} tabindex="-1" ref=${box} onKeyDown=${onKeyDown} ...${attrs}>
        ${onSubmit ? html`<form class="modal-form-inner" novalidate onSubmit=${submit}>${content}</form>` : content}
      </div>
    </div>`;
}

export function Spinner() {
  return html`<span class="spinner" aria-hidden="true"></span>`;
}

// Button shows a spinner and stays disabled while busy.
export function Button({ busy, disabled, kind = '', type = 'button', children, ...attrs }) {
  return html`<button type=${type} class=${`btn ${kind}`} disabled=${busy || disabled} aria-busy=${busy ? 'true' : undefined} ...${attrs}>
    ${busy && html`<${Spinner} />`}${children}
  </button>`;
}

// HelpButton opens a help topic. The dialog gives the focus back to it, so it
// takes the focus itself: not every web view does that on a click.
export function HelpButton({ topic, label, onHelp }) {
  const name = t('help.open', label);
  return html`<button type="button" class="icon-btn help-btn" data-testid=${`help-${topic}`} aria-label=${name} title=${name}
    onClick=${(e) => {
      e.currentTarget.focus();
      onHelp(topic);
    }}><${Icon} name="info" /></button>`;
}

// Field is a labelled control with its validation message. With a help topic,
// a button beside the label opens it.
export function Field({ id, label, error, hint, help, onHelp, children }) {
  return html`<div class="field">
    ${help
      ? html`<div class="field-head"><label for=${id}>${label}</label><${HelpButton} topic=${help} label=${label} onHelp=${onHelp} /></div>`
      : html`<label for=${id}>${label}</label>`}
    ${children}
    ${hint && html`<p class="hint">${hint}</p>`}
    ${error && html`<p class="field-error" id=${`${id}-error`}>${error}</p>`}
  </div>`;
}

// inputAttrs are the attributes shared by text inputs for names and hosts.
export const plain = { type: 'text', autocomplete: 'off', autocapitalize: 'off', autocorrect: 'off', spellcheck: false };

export const invalid = (id, error) => (error ? { 'aria-invalid': 'true', 'aria-describedby': `${id}-error` } : {});
