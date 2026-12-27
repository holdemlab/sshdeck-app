// The phone key bar: modifiers, escape sequences and key repeat.
export const KEYBAR = ['esc', 'tab', 'ctrl', 'alt', 'left', 'down', 'up', 'right', 'home', 'end', 'pgup', 'pgdn',
  'slash', 'dash', 'pipe', 'tilde', 'paste'];

const CYCLE = { off: 'armed', armed: 'locked', locked: 'off' };

export function createModifiers() {
  const state = { ctrl: 'off', alt: 'off' };
  return {
    get: () => ({ ...state }),
    tap(name) {
      state[name] = CYCLE[state[name]];
    },
    active: () => ({ ctrl: state.ctrl !== 'off', alt: state.alt !== 'off' }),
    used() {
      for (const name of ['ctrl', 'alt']) if (state[name] === 'armed') state[name] = 'off';
    },
  };
}

const CTRL = { '@': '\x00', ' ': '\x00', '[': '\x1b', '\\': '\x1c', ']': '\x1d', '^': '\x1e', _: '\x1f', '?': '\x7f' };

// The Ukrainian letters by the Latin key under them, and the two that stand on
// the bracket keys. ж є б ю have no control code and ґ has no key of its own.
const LATIN = new Map([...'йцукенгшщзфівапролдячсмить'].map((letter, i) => [letter, 'qwertyuiopasdfghjklzxcvbnm'[i]]));
const BRACKETS = { х: '[', ї: ']' };

function latinKey(data, ctrl) {
  const lower = data.toLowerCase();
  const latin = LATIN.get(lower);
  if (latin) return data === lower ? latin : latin.toUpperCase();
  return (ctrl && BRACKETS[lower]) || data;
}

export function applyModifiers(data, { ctrl, alt }) {
  // A paste or an IME commit must not use up an armed modifier.
  if ((!ctrl && !alt) || [...data].length !== 1) return { data, consumed: false };
  let out = latinKey(data, ctrl);
  if (ctrl) {
    if (/^[a-z]$/i.test(out)) out = String.fromCharCode(out.charCodeAt(0) & 0x1f);
    else out = CTRL[out] ?? out;
  }
  if (alt) out = `\x1b${out}`;
  return { data: out, consumed: true };
}

const PUNCTUATION = { BracketLeft: '\x1b', Backslash: '\x1c', BracketRight: '\x1d' };

// layoutSequence is what a Ctrl or Alt combination sends when the layout gives
// no Latin letter for the key (Cyrillic, Greek): the physical key decides.
// xterm works from keyCode, which WebKitGTK does not set to a Latin one there.
// null leaves the event to xterm.
export function layoutSequence(e) {
  const { key, code, ctrlKey: ctrl, altKey: alt, shiftKey: shift } = e;
  if ((!ctrl && !alt) || (ctrl && shift) || e.metaKey || e.isComposing || e.getModifierState('AltGraph')) return null;
  const nonLatin = (key.length === 1 && key.charCodeAt(0) > 127) || (ctrl && (key === 'Unidentified' || key === 'Process'));
  if (!nonLatin) return null;
  const letter = /^Key([A-Z])$/.exec(code)?.[1];
  let out = null;
  if (letter) out = ctrl ? String.fromCharCode(letter.charCodeAt(0) - 64) : shift ? letter : letter.toLowerCase();
  else if (ctrl) out = PUNCTUATION[code] ?? null;
  if (out === null) return null;
  return alt ? `\x1b${out}` : out;
}

// isReport tells whether data is, as a whole, shaped like an answer of the
// terminal (to a query, a focus change or the mouse) and not like a key.
export function isReport(data) {
  return (/^\x1b\[[<-?]?[\d;:]*[ -/]*[@-~]$/.test(data) && !/^\x1b\[[\d;]*[A-DFHPQSZ~]$/.test(data))
    || /^\x1b\[M[\s\S]{3}$/.test(data) // X10 mouse
    || /^\x1b[\]PX^_][\s\S]*(\x07|\x1b\\)$/.test(data); // OSC, DCS and other strings
}

const CURSOR = { up: 'A', down: 'B', right: 'C', left: 'D', home: 'H', end: 'F' };
const PAGES = { pgup: 5, pgdn: 6 };
const CHARS = { slash: '/', dash: '-', pipe: '|', tilde: '~' };

export function keySequence(id, { ctrl, alt, appCursor }) {
  const m = 1 + (alt ? 2 : 0) + (ctrl ? 4 : 0);
  if (id === 'esc') return alt ? '\x1b\x1b' : '\x1b';
  if (id === 'tab') return alt ? '\x1b\t' : '\t';
  if (id in CURSOR) {
    if (m > 1) return `\x1b[1;${m}${CURSOR[id]}`;
    return `\x1b${appCursor ? 'O' : '['}${CURSOR[id]}`;
  }
  if (id in PAGES) return m > 1 ? `\x1b[${PAGES[id]};${m}~` : `\x1b[${PAGES[id]}~`;
  if (id in CHARS) return applyModifiers(CHARS[id], { ctrl, alt }).data;
  return null;
}

const realTimers = {
  setTimeout: (f, ms) => setTimeout(f, ms),
  clearTimeout: (id) => clearTimeout(id),
};

export function createRepeater(fire, { delay = 400, interval = 80, timers = realTimers } = {}) {
  let timer = null;
  function stop() {
    if (timer !== null) timers.clearTimeout(timer);
    timer = null;
  }
  function schedule(ms) {
    timer = timers.setTimeout(() => {
      schedule(interval);
      fire();
    }, ms);
  }
  return {
    start() {
      stop();
      schedule(delay);
      fire();
    },
    stop,
  };
}
