// The hotkeys of the terminal. The list and the rules are the service's
// (hotkeys.go). A combination is the modifiers and the code of the physical
// key, so it does not depend on the layout; '' is an unbound action.

export const HOTKEY_ACTIONS = ['copy', 'paste', 'fontLarger', 'fontSmaller', 'find']; // display order

const MODIFIER = /^(Control|Shift|Alt|Meta)(Left|Right)$/;
const SUPPORTED = /^(Key[A-Z]|Digit\d|F([1-9]|1\d|2[0-4])|Page(Up|Down)|Home|End|Insert|Delete|Arrow(Up|Down|Left|Right)|Minus|Equal|Bracket(Left|Right)|Backslash|Semicolon|Quote|Comma|Period|Slash|Backquote|Numpad(Add|Subtract))$/;

// comboOf is the combination of a keydown, or '' when it cannot be one.
export function comboOf(e) {
  if (e.metaKey || e.isComposing || e.getModifierState('AltGraph') || MODIFIER.test(e.code)) return '';
  return `${e.ctrlKey ? 'Ctrl+' : ''}${e.altKey ? 'Alt+' : ''}${e.shiftKey ? 'Shift+' : ''}${e.code}`;
}

export function checkCombo(combo) {
  const parts = combo.split('+');
  const key = parts.pop();
  if (!SUPPORTED.test(key)) return 'unsupportedKey';
  // a function key may stand alone
  if (!parts.includes('Ctrl') && !parts.includes('Alt') && !/^F\d/.test(key)) return 'needModifier';
  return '';
}

export const conflictOf = (hotkeys, action, combo) =>
  HOTKEY_ACTIONS.find((other) => other !== action && hotkeys[other] === combo) ?? '';

export function actionOf(hotkeys, e) {
  const combo = comboOf(e);
  return (combo && HOTKEY_ACTIONS.find((action) => hotkeys[action] === combo)) || null;
}

// what a key is called where its code is not the name
const NAMES = {
  PageUp: 'PgUp', PageDown: 'PgDn', Minus: '-', Equal: '=', BracketLeft: '[', BracketRight: ']', Backslash: '\\',
  Semicolon: ';', Quote: "'", Comma: ',', Period: '.', Slash: '/', Backquote: '`', NumpadAdd: 'Num +', NumpadSubtract: 'Num -',
};

// comboLabel is a combination for display; '' for an unbound action.
export const comboLabel = (combo) => combo.replace(/[^+]+$/, (key) => NAMES[key] ?? key.replace(/^(Key|Digit)(?=.$)/, ''));
