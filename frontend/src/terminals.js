// One xterm per tab, with the stream that feeds it and the senders for input
// and size. An xterm lives as long as its tab, not as long as a view.
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { SearchAddon } from '@xterm/addon-search';
import { createStream, cutAt } from './stream.js';
import { isReport } from './keys.js';
import { createLatest, createWriteQueue } from './queue.js';
import { FONT, fontStack } from './theme.js';
import { AUTO, resolveScheme, xtermTheme } from './schemes.js';

// Modes a full-screen program of a lost connection may have left on: a partial
// escape sequence, the alternate screen (?1047 keeps the cursor, ?1049 would
// move it), soft reset, mouse and focus reports, bracketed paste, cursor and
// keypad application modes.
const NEW_CONNECTION = '\x18\x1b[?1047l\x1b[!p\x1b[?9l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1004l\x1b[?1006l\x1b[?1016l'
  + '\x1b[?2004l\x1b[?1l\x1b>';

export function createTerminals({ api, onInput, onKey, onPointer, onWheel, onCopy, onClipboard, onError }) {
  const entries = new Map();
  let options = {
    fontSize: 14, fontFamily: FONT, scrollback: 5000,
    theme: xtermTheme(resolveScheme(AUTO, { prefersDark: true }).colors),
  };

  function ensure(id) {
    let entry = entries.get(id);
    if (entry) return entry;
    const term = new Terminal({
      ...options,
      cursorBlink: true,
      allowProposedApi: true, // the decorations of the search
      // Links printed by a server must not open anything.
      linkHandler: { activate() {} },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    const el = document.createElement('div');
    el.className = 'term-host';
    entry = {
      id,
      term,
      fit,
      el,
      stream: createStream(id),
      input: createWriteQueue((data) => api.write(id, data), { onError }),
      size: createLatest(({ cols, rows }) => api.resize(id, cols, rows)),
      attaching: false,
      again: false,
      eventAtt: 0, // newest attachment an event was handled of
      replayEnd: 0, // output below this is a replay for a fresh page
      rendered: 0,
      clearAt: 0, // where a replay reaches the newest connection; 0 is none
      liveFrom: Infinity, // output below this was there before the attachment
      live: false, // the output being parsed is not a replay
    };
    term.parser.registerOscHandler(52, (data) => {
      if (entry.live) onClipboard(entry, data);
      return true; // consumed, answered or not
    });
    term.onData((data) => {
      // Old output in a replay must not make the terminal report to the session.
      if (entry.rendered < entry.replayEnd && isReport(data)) return;
      onInput(entry, data);
    });
    term.attachCustomKeyEventHandler((e) => onKey(entry, e));
    touchScroll(entry);
    // before xterm, which would report the click to the program
    for (const type of ['pointerdown', 'mousedown', 'contextmenu']) el.addEventListener(type, (e) => onPointer(entry, e), true);
    // xterm drops the selection on anything it sends, so a move with no button
    // pressed, which a program may ask to hear of, stays here.
    el.addEventListener('mousemove', (e) => { if (!e.buttons && term.hasSelection()) e.stopPropagation(); }, true);
    // Ctrl+Insert and the like: the browser would let xterm copy on its own.
    el.addEventListener('copy', (e) => {
      if (!term.hasSelection()) return;
      e.preventDefault();
      e.stopPropagation();
      onCopy(entry);
    }, true);
    // before xterm, which would scroll
    el.addEventListener('wheel', onWheel, { capture: true, passive: false });
    new ResizeObserver(() => requestAnimationFrame(() => refit(entry))).observe(el);
    entries.set(id, entry);
    return entry;
  }

  // resetModes is what a new connection resets, but for bracketed paste, which
  // the program at the prompt still expects.
  function resetModes(entry, done) {
    const { term } = entry;
    term.write('', () => { // the mode is read after the output already queued
      term.write(NEW_CONNECTION + (term.modes.bracketedPasteMode ? '\x1b[?2004h' : ''), done);
    });
  }

  function refit(entry) {
    if (!entry.term.element || !entry.el.clientWidth || !entry.el.clientHeight) return;
    entry.fit.fit();
    entry.size.set({ cols: entry.term.cols, rows: entry.term.rows });
  }

  // xterm has no touch scrolling of its own.
  function touchScroll(entry) {
    let y = null;
    entry.el.addEventListener('touchstart', (e) => { y = e.touches.length === 1 ? e.touches[0].clientY : null; }, { passive: true });
    entry.el.addEventListener('touchmove', (e) => {
      if (y === null) return;
      const line = entry.el.clientHeight / entry.term.rows || 16;
      const lines = Math.trunc((y - e.touches[0].clientY) / line);
      if (lines === 0) return;
      entry.term.scrollLines(lines);
      y -= lines * line;
    }, { passive: true });
  }

  return {
    ensure,
    get: (id) => entries.get(id),
    ids: () => [...entries.keys()],

    // mount shows the terminal inside container.
    mount(id, container) {
      const entry = ensure(id);
      if (entry.el.parentNode !== container) container.append(entry.el);
      if (!entry.term.element) entry.term.open(entry.el);
      refit(entry);
    },

    write(entry, data, end, done) {
      if (entry.clearAt > 0 && end >= entry.clearAt) {
        // The modes of the connection before end here.
        const n = cutAt(data, end, entry.clearAt);
        entry.clearAt = 0;
        if (n > 0) entry.term.write(data.subarray(0, n));
        entry.term.write(NEW_CONNECTION);
        data = data.subarray(n);
      }
      // In the order of the queue: whether what follows may use the clipboard.
      const old = cutAt(data, end, entry.liveFrom);
      entry.term.write('', () => { entry.live = false; });
      entry.term.write(data.subarray(0, old));
      entry.term.write('', () => { entry.live = true; });
      entry.term.write(data.subarray(old), () => {
        entry.rendered = end;
        done();
      });
    },

    // newConnection clears the modes of the old one, before its output.
    newConnection(id) {
      entries.get(id)?.term.write(NEW_CONNECTION);
    },

    resetModes(id) {
      const entry = entries.get(id);
      if (entry) resetModes(entry);
    },

    // clear resets the modes and drops the scrollback, after what is queued, and
    // tells how much of the output is gone.
    clear(id, done) {
      const entry = entries.get(id);
      if (!entry) return;
      resetModes(entry, () => {
        entry.term.clear();
        done(entry.rendered);
      });
    },

    // search is the search of the history; onResults hears of the matches.
    search(id, onResults) {
      const entry = entries.get(id);
      if (!entry.search) {
        entry.search = new SearchAddon();
        entry.term.loadAddon(entry.search);
        entry.search.onDidChangeResults(onResults);
      }
      return entry.search;
    },

    // endSearch drops the highlights and ends the following of output, which
    // would select a match again. Only disposing cancels a pending one.
    endSearch(id) {
      const entry = entries.get(id);
      entry?.search?.dispose();
      if (entry) entry.search = null;
    },

    // reset in the order of the writes already queued.
    reset(entry) {
      entry.rendered = 0;
      entry.term.write('', () => entry.term.reset());
    },

    configure({ fontSize, fontFamily, scrollback, theme }) {
      options = { fontSize, fontFamily: fontStack(fontFamily), scrollback, theme };
      for (const entry of entries.values()) {
        Object.assign(entry.term.options, options);
        refit(entry);
      }
    },

    dispose(id) {
      const entry = entries.get(id);
      if (!entry) return;
      entries.delete(id);
      entry.el.remove();
      entry.term.dispose();
    },

    text(id) {
      const buffer = entries.get(id)?.term.buffer.active;
      if (!buffer) return '';
      const lines = [];
      for (let i = 0; i < buffer.length; i++) lines.push(buffer.getLine(i)?.translateToString(true) ?? '');
      return lines.join('\n').replace(/\s+$/, '');
    },
  };
}
