// Actions that combine calls of the service with changes of the state.
import { createStore } from './store.js';
import { initialState, reducer } from './state.js';
import { createTerminals } from './terminals.js';
import { reconcile } from './reconcile.js';
import { replayOf } from './stream.js';
import { applyModifiers, createModifiers, keySequence, layoutSequence } from './keys.js';
import { setLanguage, t } from './i18n.js';
import { actionOf } from './hotkeys.js';
import { openMenuAt } from './components/Menu.js';
import { cutLength, logText } from './termtext.js';
import { cssVars, loadFont, resolveTheme } from './theme.js';
import { AUTO, loadSchemes, resolveScheme, xtermTheme } from './schemes.js';
import { readClipboard, tooLongForGTK, writeClipboard } from './clipboard.js';
import { osc52Text } from './osc52.js';
import { createLatest } from './queue.js';

const PHONE_WIDTH = 720;
const POLL_MS = 3000;
const RESUME_GAP_MS = 500;
const SIZE_SAVE_MS = 400; // after the last change of the font size
const WHEEL_STEP_MS = 40;
// The distance of one step of the wheel, in pixels, and of one line. A notch is
// at least that: WebKitGTK sends height^(2/3), 58 in the lowest window.
const WHEEL_NOTCH_PX = 40;
const WHEEL_PAUSE_MS = 200; // ends a gesture
// the key with which xterm selects although a program uses the mouse
const FORCE_KEY = /^Mac/.test(globalThis.navigator?.platform) ? 'altKey' : 'shiftKey';

export function createController(api, { win = window, doc = document } = {}) {
  const store = createStore(reducer, initialState());
  const dark = win.matchMedia('(prefers-color-scheme: dark)');
  const coarse = win.matchMedia('(pointer: coarse)');
  const layoutOf = () => (win.innerWidth < PHONE_WIDTH ? 'phone' : 'desktop');
  const system = resolveTheme('auto', dark.matches); // before the settings are known
  // What only the views care about.
  const ui = createStore((s, change) => ({ ...s, ...change }), {
    layout: layoutOf(),
    width: win.innerWidth,
    touch: coarse.matches,
    theme: system.id,
    palette: system.palette,
    scheme: resolveScheme(AUTO, { prefersDark: dark.matches }),
    lang: String(navigator.language).toLowerCase().startsWith('uk') ? 'uk' : 'en',
    connecting: {}, // configId → true while a connect call runs
    menu: null,
    find: null, // the tab whose history is searched
    confirm: null,
    help: null, // the open help topic
    tunnels: false,
    forwardTick: 0,
    mods: { ctrl: 'off', alt: 'off' },
    // busy: '', 'checking', 'installing' or 'restarting'; found: the last answer
    update: { busy: '', found: null },
    bootError: '',
  });
  const modifiers = createModifiers();
  const answered = new Set(); // prompt ids this page has dealt with
  const closed = new Set(); // session ids this page has closed
  let toastSeq = 0;
  let previous = {};
  let resumedAt = 0;
  let pasting = false;
  let terminalFont = ''; // the family the terminals use: loaded, or none
  let builtin = null; // the colour schemes, once a terminal needs the collection
  let fontTurn = 0; // the newest start or save that loads a font
  let sizeTimer = 0; // a font size that is not saved yet
  let wheeled = 0; // when the wheel last changed the size
  const wheel = { sum: 0, at: 0 }; // the distance of the gesture so far
  let written = Promise.resolve(); // the writes of the settings so far

  const tab = (id) => store.getState().tabs.find((x) => x.id === id);
  const activeTab = () => tab(store.getState().active);
  const dispatch = (action) => store.dispatch(action);

  // ---- messages ----

  function toast(kind, text) {
    const id = ++toastSeq;
    dispatch({ type: 'toast', toast: { id, kind, text } });
    if (kind === 'info') setTimeout(() => dispatch({ type: 'toast/close', id }), 5000);
  }

  function describe(err) {
    const key = `errors.${err.code}`;
    const label = t(key);
    const message = err.message ?? String(err);
    return label === key ? message : `${label}: ${message}`;
  }

  function fail(err) {
    if (err?.code === 'E_CANCELED') return;
    toast('error', describe(err));
  }

  // confirm asks in a dialog and resolves with the answer.
  function confirm({ title, text, ok, danger = false }) {
    return new Promise((resolve) => {
      ui.getState().confirm?.resolve(false);
      ui.dispatch({
        confirm: {
          title: title ?? t('confirm.title'),
          text,
          ok: ok ?? t('common.ok'),
          danger,
          resolve: (yes) => {
            ui.dispatch({ confirm: null });
            resolve(yes);
          },
        },
      });
    });
  }

  const confirmPublic = (message) =>
    confirm({ title: t('public.title'), text: t('public.text', message), ok: t('public.ok'), danger: true });

  // ---- terminals and streams ----

  // What programs copy: one write at a time for the page, then only the newest,
  // so that a flood of them neither piles up nor ends with an older text.
  const programCopy = createLatest(writeClipboard);

  // What the user copies is newer than any text of a program that still waits.
  async function userCopy(text) {
    if (store.getState().boot?.platform === 'linux' && tooLongForGTK(text)) throw new Error(t('ctx.copyTooLong'));
    programCopy.drop();
    return writeClipboard(text);
  }

  const terminals = createTerminals({
    api,
    onError: fail,
    onInput(entry, data) {
      if (tab(entry.id)?.state !== 'connected') return;
      if (!pasting) {
        const result = applyModifiers(data, modifiers.active());
        if (result.consumed) useModifiers();
        data = result.data;
      }
      entry.input.push(data);
    },
    // false keeps xterm from handling the event.
    onKey(entry, e) {
      if (e.type === 'keyup') return true;
      const action = e.type === 'keydown' && actionOf(store.getState().boot?.settings.hotkeys ?? {}, e);
      if (action && actions[action](entry) !== false) {
        e.preventDefault();
        return false;
      }
      const data = layoutSequence(e);
      if (data !== null) {
        e.preventDefault(); // so no keypress or text follows
        if (e.type === 'keydown') entry.term.input(data);
        return false;
      }
      return true;
    },
    onPointer(entry, e) {
      if (e.type === 'pointerdown') entry.pointer = e.pointerType;
      // The pointer of the click decides, not the device: a finger keeps the
      // long press. WebKitGTK does not name it on the contextmenu event.
      if (e.type === 'pointerdown' || (e.pointerType || entry.pointer) === 'touch') return;
      if (e.type === 'mousedown' && e.button !== 2) return;
      const { term } = entry;
      // a program that uses the mouse keeps the plain right click
      const ours = term.modes.mouseTrackingMode === 'none' || term.hasSelection() || e[FORCE_KEY];
      if (e.type === 'contextmenu') {
        e.preventDefault();
        e.stopPropagation();
        if (ours) openTerminalMenu(entry, { x: e.clientX, y: e.clientY });
      } else if (ours) {
        e.stopPropagation(); // neither reported nor taken as typing, which drops the selection
      }
    },
    onCopy: (entry) => copySelection(entry).catch(fail),
    onClipboard(entry, data) {
      if (!store.getState().boot?.settings.programClipboard) return;
      // a window in use: the active tab of a visible window that has the keyboard
      if (store.getState().active !== entry.id || doc.visibilityState !== 'visible' || !doc.hasFocus()) return;
      const text = osc52Text(data);
      if (text !== null) programCopy.set(text); // a failure is silent
    },
    onWheel(e) {
      if (!e.ctrlKey || !store.getState().boot?.settings.wheelZoom) return;
      e.preventDefault(); // no scroll, no zoom of the page
      e.stopPropagation();
      const delta = e.deltaY * [1, WHEEL_NOTCH_PX, WHEEL_NOTCH_PX][e.deltaMode]; // pixels, lines, pages
      if (e.timeStamp - wheel.at > WHEEL_PAUSE_MS || delta * wheel.sum < 0) wheel.sum = 0;
      wheel.at = e.timeStamp;
      wheel.sum += delta;
      if (Math.abs(wheel.sum) < WHEEL_NOTCH_PX) return;
      wheel.sum = 0;
      if (e.timeStamp - wheeled < WHEEL_STEP_MS) return;
      wheeled = e.timeStamp;
      zoom(delta < 0 ? 1 : -1);
    },
  });

  function useModifiers() {
    modifiers.used();
    ui.dispatch({ mods: modifiers.get() });
  }

  function applyInfo(info) {
    if (info.prompt && answered.has(info.prompt.id)) info = { ...info, prompt: null };
    // Only a new connection follows "closed": a reattach to a live session
    // must leave the modes of a running vim or tmux alone.
    if (tab(info.id)?.state === 'closed' && info.state !== 'closed') terminals.newConnection(info.id);
    dispatch({ type: 'tab/info', info });
    // quit as it should be: nothing is left to read in its tab
    if (info.state === 'closed' && !info.reason && tab(info.id)?.kind === 'editor') editorEnded(info.id);
  }

  function perform(entry, action) {
    const { id } = entry;
    switch (action.type) {
      case 'reset':
        terminals.reset(entry);
        break;
      case 'write':
        terminals.write(entry, action.data, action.end, () => {
          for (const next of entry.stream.consumed(action.end)) perform(entry, next);
        });
        break;
      case 'ack':
        api.ack(id, action.att, action.offset).catch(() => {}); // a later one covers it
        break;
      case 'reattach':
        attach(id);
        break;
      case 'state':
        applyInfo(action.info);
        break;
      case 'info':
        dispatch({ type: 'tab/line', id, text: action.text });
        break;
      case 'prompt':
        if (!answered.has(action.prompt.id)) dispatch({ type: 'tab/prompt', id, prompt: action.prompt });
        break;
      case 'forward':
        if (store.getState().active === id) ui.dispatch({ forwardTick: ui.getState().forwardTick + 1 });
        break;
    }
  }

  function onEvent(ev) {
    const entry = terminals.get(ev.id);
    if (!entry || ev.att < entry.stream.att) return;
    entry.eventAtt = ev.att;
    // An empty terminal replays the retained output of an older one.
    const replay = replayOf(entry.stream.offset, ev);
    if (replay) {
      entry.replayEnd = replay.end;
      entry.clearAt = replay.clearAt;
    }
    // Every attachment begins with what there was already: at least a replay.
    if (ev.kind === 'state' && typeof ev.replayFrom === 'number') entry.liveFrom = ev.info.offset;
    for (const action of entry.stream.handle(ev)) perform(entry, action);
  }

  async function attach(id) {
    const entry = terminals.ensure(id);
    if (entry.attaching) {
      entry.again = true;
      return;
    }
    entry.attaching = true;
    try {
      do {
        entry.again = false;
        const { liveFrom } = entry;
        entry.liveFrom = Infinity; // until the new attachment says where it begins
        const result = await api.attach(id, entry.stream.offset).catch((err) => {
          if (entry.liveFrom === Infinity) entry.liveFrom = liveFrom; // the old one goes on
          throw err;
        });
        if (terminals.get(id) !== entry) return;
        entry.stream.attached(result);
        // Events of this attachment are newer than the result.
        if (entry.eventAtt < result.att) applyInfo(result.info);
      } while (entry.again);
    } catch (err) {
      if (err.code === 'E_NOT_FOUND') dispatch({ type: 'tab/gone', id });
      else fail(err);
    } finally {
      entry.attaching = false;
    }
  }

  // ---- sessions ----

  function openSession(info, background = false) {
    closed.delete(info.id);
    terminals.ensure(info.id);
    dispatch({ type: 'tab/open', info, background });
    if (!background) {
      dispatch({ type: 'tab/activate', id: info.id });
      ui.dispatch({ tunnels: false });
    }
    return attach(info.id);
  }

  // focusTerminal hands the keyboard back to the shell. On a touch screen the
  // focus opens the soft keyboard: that is left to a tap.
  function focusTerminal() {
    const target = activeTab();
    if (ui.getState().touch || target?.state !== 'connected' || store.getState().dialog || ui.getState().confirm) return;
    terminals.get(target.id)?.term.focus();
  }

  function activate(id) {
    const again = store.getState().active === id;
    if (!again) ui.dispatch({ tunnels: false });
    dispatch({ type: 'tab/activate', id });
    if (again) focusTerminal(); // a newly shown pane takes the focus itself
  }

  function toggleTunnels(e) {
    const opening = !ui.getState().tunnels;
    ui.dispatch({ tunnels: opening });
    // A panel opened from the keyboard (a click without a count) keeps the
    // focus reachable; on a phone the panel covers the terminal.
    if (ui.getState().layout === 'desktop' && !(opening && e?.detail === 0)) focusTerminal();
  }

  async function connect(configId, tunnelOnly = false) {
    if (ui.getState().connecting[configId]) return;
    const busy = (value) => ui.dispatch({ connecting: { ...ui.getState().connecting, [configId]: value } });
    busy(true);
    try {
      let info;
      try {
        info = await api.connect(configId, tunnelOnly, false);
      } catch (err) {
        if (err.code !== 'E_CONFIRM_PUBLIC') throw err;
        if (!(await confirmPublic(err.message))) return;
        info = await api.connect(configId, tunnelOnly, true);
      }
      dispatch({ type: 'drawer', open: false });
      await openSession(info);
    } catch (err) {
      fail(err);
    } finally {
      busy(false);
    }
  }

  // openEntry goes back to the newest tab of a tree entry, or connects.
  function openEntry(configId) {
    const tabs = store.getState().tabs.filter((x) => x.configId === configId && x.state !== 'gone');
    if (tabs.length === 0) return connect(configId);
    return activate(Math.max(...tabs.map((x) => x.id)));
  }

  async function openLocal() {
    try {
      const info = await api.openLocal();
      dispatch({ type: 'drawer', open: false });
      await openSession(info);
    } catch (err) {
      fail(err);
    }
  }

  const editorsOf = (id) => store.getState().tabs.filter((x) => x.parent === id);
  const isEditing = (id) => editorsOf(id).some((x) => x.state === 'connected');
  // the service closes and forgets the editors of a session it disconnects
  async function disconnect(id) {
    if (isEditing(id) && !await confirm({
      title: t('action.disconnect'), text: t('edit.parentText', tab(id).name), ok: t('action.disconnect'), danger: true,
    })) return;
    try {
      applyInfo(await api.disconnect(id));
    } catch (err) {
      fail(err);
      return;
    }
    for (const editor of editorsOf(id)) await dropTab(editor.id);
  }

  // The found file opens in an editor of its machine, in a tab of its own.
  async function openEditor(id, hit) {
    const { term } = terminals.get(id);
    const info = await api.openEditor(id, hit.path, hit.line, term.cols, term.rows);
    if (store.getState().dialog?.type === 'findFiles') dispatch({ type: 'dialog', dialog: null });
    openSession(info);
  }

  // afterEditor goes back to the tab an editor was opened from, and to its
  // results unless something else waits for an answer there.
  function afterEditor(parent) {
    const shell = tab(parent);
    if (!shell) return;
    activate(parent);
    const { confirm: asked, help, fileSearch } = ui.getState();
    if (shell.state !== 'connected' || store.getState().dialog || asked || help || shell.prompt) return;
    if (fileSearch?.tabId === parent) openDialog({ type: 'findFiles', tabId: parent });
  }

  async function editorEnded(id) {
    const { parent } = tab(id);
    if (!closed.has(id) && await dropTab(id)) afterEditor(parent);
  }
  // The result may be older than the events that follow it: attaching again
  // brings the current state.
  const reconnect = (id) => api.reconnect(id).then(() => attach(id), fail);

  async function closeTab(id) {
    const target = tab(id);
    if (!target) return;
    const editor = target.kind === 'editor';
    if (target.state === 'connecting' || target.state === 'connected') {
      const text = editor ? 'edit.closeText' : isEditing(id) ? 'edit.parentText' : 'close.text';
      const yes = await confirm({
        title: t('close.title'), text: t(text, target.name), ok: t('close.ok'), danger: true,
      });
      if (!yes) return;
    }
    for (const x of editorsOf(id)) await dropTab(x.id);
    if (await dropTab(id) && editor) afterEditor(target.parent);
  }

  // dropTab forgets a session and its tab; false when there was none to drop.
  async function dropTab(id) {
    const target = tab(id);
    if (!target) return false;
    closed.add(id);
    if (target.state !== 'gone') {
      try {
        await api.closeSession(id);
      } catch (err) {
        if (err.code !== 'E_NOT_FOUND') {
          fail(err);
          return false;
        }
      }
    }
    if (store.getState().active === id) ui.dispatch({ tunnels: false });
    dispatch({ type: 'tab/close', id });
    terminals.dispose(id);
    return true;
  }

  async function reply(id, prompt, call) {
    answered.add(prompt.id);
    dispatch({ type: 'tab/prompt', id, prompt: null });
    try {
      await call();
    } catch (err) {
      if (err.code === 'E_NO_PROMPT') return; // the question was stale
      answered.delete(prompt.id);
      fail(err);
    }
  }

  const answer = (id, prompt, text) => reply(id, prompt, () => api.answer(id, prompt.id, text));
  const cancelPrompt = (id, prompt) => reply(id, prompt, () => api.cancelPrompt(id, prompt.id));

  // ---- keys ----

  // What the hotkeys do, by the ids of HOTKEY_ACTIONS. false leaves the key to
  // the program.
  const actions = {
    copy(entry) {
      if (!entry.term.getSelection()) return false;
      copySelection(entry).catch(fail);
    },
    paste: (entry) => paste(entry.id),
    fontLarger: () => zoom(1),
    fontSmaller: () => zoom(-1),
    find: (entry) => openFind(entry.id),
  };

  // The selection goes once the text is in the clipboard.
  async function copySelection(entry) {
    const text = entry.term.getSelection();
    await userCopy(text);
    if (entry.term.getSelection() === text) entry.term.clearSelection();
  }

  async function cut(entry) {
    const text = entry.term.getSelection();
    const length = cutLength(entry.term);
    if (!length) return;
    await userCopy(text);
    // output may have moved the cursor meanwhile
    if (tab(entry.id)?.state !== 'connected' || entry.term.getSelection() !== text || cutLength(entry.term) !== length) return;
    entry.term.clearSelection();
    entry.input.push('\x7f'.repeat(length));
    entry.term.scrollToBottom();
  }

  const savingLog = new Set(); // tab ids

  async function saveLog(entry) {
    if (savingLog.has(entry.id)) return;
    savingLog.add(entry.id);
    try {
      const { buffer } = entry.term;
      // a full-screen program has no history here; tmux has its own
      const history = buffer.active.type === 'alternate' ? await api.tmuxHistory(entry.id).catch(() => '') : '';
      const full = buffer.active.type === 'alternate';
      const name = await api.saveLog(entry.id, logText(buffer, history));
      toast('info', t(!full ? 'log.saved' : history ? 'log.savedTmux' : 'log.savedScreen', name));
    } finally {
      savingLog.delete(entry.id);
    }
  }

  function openFind(id) {
    ui.dispatch({ find: id });
    doc.querySelector('[data-testid=find-input]')?.select(); // open already
  }

  function closeFind(id) {
    ui.dispatch({ find: null });
    terminals.get(id)?.term.focus();
  }

  function openTerminalMenu(entry, at) {
    const { id, term } = entry;
    const connected = tab(id)?.state === 'connected';
    const item = (testid, label, icon, rest) => ({ id: testid, label: t(label), icon, ...rest });
    openMenuAt({ ui }, at, [
      item('ctx-copy', 'ctx.copy', 'copy',
        { disabled: !term.hasSelection(), onSelect: () => copySelection(entry).catch(fail) }),
      item('ctx-paste', 'ctx.paste', 'paste', { disabled: !connected, onSelect: () => paste(id) }),
      item('ctx-cut', 'ctx.cut', 'cut',
        { disabled: !connected || !cutLength(term), onSelect: () => cut(entry).catch(fail) }),
      item('ctx-find', 'ctx.find', 'search', {
        items: [
          item('ctx-find-history', 'ctx.findHistory', 'search', { onSelect: () => openFind(id) }),
          item('ctx-find-files', 'ctx.findFiles', 'search',
            { disabled: !connected || tab(id).kind === 'editor', onSelect: () => openDialog({ type: 'findFiles', tabId: id }) }),
        ],
      }),
      item('ctx-terminal', 'ctx.terminal', 'terminal', {
        items: [
          item('ctx-reset', 'ctx.reset', 'refresh', { onSelect: () => terminals.resetModes(id) }),
          item('ctx-reset-clear', 'ctx.resetClear', 'trash', {
            onSelect: () => terminals.clear(id, (offset) => api.clearOutput(id, offset).catch(fail)),
          }),
        ],
      }),
      item('ctx-save-log', 'ctx.saveLog', 'import', { onSelect: () => saveLog(entry).catch(fail) }),
    ], () => term.focus());
  }

  async function paste(id) {
    const entry = terminals.get(id);
    if (!entry) return;
    try {
      const text = await readClipboard();
      if (!text) {
        toast('info', t('keybar.pasteEmpty'));
        return;
      }
      pasting = true; // a paste does not use up an armed modifier
      try {
        entry.term.paste(text);
      } finally {
        pasting = false;
      }
    } catch {
      toast('error', t('keybar.pasteFailed'));
    }
  }

  // pressKey handles one press of the key bar.
  function pressKey(key) {
    if (key === 'ctrl' || key === 'alt') {
      modifiers.tap(key);
      ui.dispatch({ mods: modifiers.get() });
      return;
    }
    const target = activeTab();
    const entry = target && terminals.get(target.id);
    if (!entry || target.state !== 'connected') return;
    if (key === 'paste') {
      paste(target.id);
      return;
    }
    const data = keySequence(key, { ...modifiers.active(), appCursor: entry.term.modes.applicationCursorKeysMode });
    entry.input.push(data);
    entry.term.scrollToBottom();
    useModifiers();
  }

  // ---- resume and the safety net ----

  function resume() {
    if (doc.visibilityState !== 'visible' || Date.now() - resumedAt < RESUME_GAP_MS) return;
    resumedAt = Date.now();
    for (const x of store.getState().tabs) if (x.state !== 'gone') attach(x.id);
  }

  async function poll() {
    if (doc.visibilityState !== 'visible' || store.getState().tabs.length === 0) return;
    let infos;
    try {
      infos = await api.sessions();
    } catch {
      return; // the next poll tries again
    }
    const view = store.getState().tabs.map((x) => {
      const entry = terminals.ensure(x.id);
      return {
        id: x.id, att: entry.stream.att, state: x.state, promptId: x.prompt?.id ?? 0,
        offset: entry.stream.offset, attaching: entry.attaching,
      };
    });
    const { actions, next } = reconcile(view, infos.filter((i) => !closed.has(i.id)), previous);
    previous = next;
    for (const action of actions) {
      if (action.type === 'adopt') openSession(action.info, true);
      else if (action.type === 'gone') dispatch({ type: 'tab/gone', id: action.id });
      else attach(action.id);
    }
  }

  // ---- settings and appearance ----

  function appearance() {
    const settings = store.getState().boot?.settings;
    const lang = store.getState().boot?.language ?? ui.getState().lang;
    const theme = resolveTheme(settings?.theme ?? 'auto', dark.matches, settings?.customThemes);
    const scheme = resolveScheme(settings?.terminalScheme ?? AUTO,
      { custom: settings?.customSchemes, builtin, prefersDark: dark.matches });
    setLanguage(lang);
    doc.documentElement.lang = lang;
    doc.documentElement.style.colorScheme = theme.dark ? 'dark' : 'light';
    for (const [name, value] of Object.entries(cssVars(theme.palette))) doc.documentElement.style.setProperty(name, value);
    if (settings) terminals.configure({
      fontSize: settings.fontSize, fontFamily: terminalFont, scrollback: settings.scrollback,
      theme: xtermTheme(scheme.colors),
    });
    // the status bar of a phone needs dark icons on the light theme
    if (store.getState().boot) api.setStatusBar(!theme.dark).catch(() => {});
    ui.dispatch({ theme: theme.id, palette: theme.palette, lang, scheme });
  }

  // useScheme has a scheme of the collection ready before a terminal takes it,
  // and answers false when the collection does not arrive.
  async function useScheme(id = AUTO) {
    // the others are known without it
    if (builtin || /^(auto$|sshdeck-|user-)/.test(id)) return true;
    try {
      builtin = await loadSchemes();
      return true;
    } catch {
      return false;
    }
  }

  // useLook loads the font and the colour scheme of the settings before
  // anything is measured or painted with them. It returns null when a newer
  // call has taken over meanwhile, else the report of a failure, to show once
  // the language is applied.
  async function useLook({ fontFamily: name, terminalScheme }) {
    const turn = ++fontTurn;
    const [ok, loaded] = await Promise.all([loadFont(name), useScheme(terminalScheme)]);
    if (turn !== fontTurn) return null;
    terminalFont = ok ? name : '';
    return () => {
      if (!ok) toast('error', t('settings.fontFailed', name));
      if (!loaded) toast('error', t('scheme.loadFailed'));
    };
  }

  // inTurn runs the writes one after another: the last choice stays.
  function inTurn(write) {
    const done = written.then(write);
    written = done.catch(() => {});
    return done;
  }

  // zoom changes the font size of every terminal at once and saves it later.
  function zoom(step) {
    const { settings, language } = store.getState().boot;
    const fontSize = Math.min(32, Math.max(8, settings.fontSize + step));
    if (fontSize === settings.fontSize) return;
    dispatch({ type: 'settings', settings: { ...settings, fontSize }, language });
    appearance();
    clearTimeout(sizeTimer);
    sizeTimer = setTimeout(flushFontSize, SIZE_SAVE_MS);
  }

  function flushFontSize() {
    if (!sizeTimer) return;
    clearTimeout(sizeTimer);
    sizeTimer = 0;
    const size = store.getState().boot.settings.fontSize;
    inTurn(() => api.setFontSize(size)).catch(fail);
  }

  async function saveSettings(form) {
    flushFontSize(); // before the form, whose size is the one that stays
    const saved = await inTurn(async () => {
      // The default keys may have changed since the page started.
      const { settings } = await api.boot(navigator.language);
      return api.saveSettings({ ...settings, ...form }, navigator.language);
    });
    // Saved: the page knows at once, only the terminals wait for the font.
    dispatch({ type: 'settings', settings: saved.settings, language: saved.language });
    const report = await useLook(saved.settings);
    if (!report) return; // a newer save applies its own
    appearance();
    report();
  }

  function setSidebar(width, collapsed) {
    const { settings, language } = store.getState().boot;
    dispatch({ type: 'settings', settings: { ...settings, sidebarWidth: width, sidebarCollapsed: collapsed }, language });
    inTurn(() => api.setSidebar(width, collapsed)).catch(fail);
  }

  // ---- updates ----

  const setUpdate = (change) => ui.dispatch({ update: { ...ui.getState().update, ...change } });

  // A refused update is not E_BUSY's usual case, a session.
  const updateFailed = (err) => (err.code === 'E_BUSY' ? toast('error', t('update.busy')) : fail(err));

  async function checkUpdate() {
    setUpdate({ busy: 'checking' });
    try {
      setUpdate({ busy: '', found: await api.checkUpdate() });
    } catch (err) {
      setUpdate({ busy: '', found: null });
      updateFailed(err);
    }
  }

  async function installUpdate() {
    const { found } = ui.getState().update;
    const yes = await confirm({
      title: t('update.confirmTitle'),
      text: t(found.package ? 'update.confirmTextPackage' : 'update.confirmText', found.version),
      ok: t('update.install'), danger: true,
    });
    if (!yes) return;
    setUpdate({ busy: 'installing' });
    try {
      await api.installUpdate();
      setUpdate({ busy: 'restarting' }); // the buttons stay disabled: the app is going
    } catch (err) {
      setUpdate({ busy: '' });
      updateFailed(err);
    }
  }

  function openDialog(dialog) {
    ui.dispatch({ menu: null, help: null });
    dispatch({ type: 'dialog', dialog });
  }

  // The tray's item: About, and the same question as its button when the page
  // knows the version. An open form or question is left alone.
  function requestUpdate() {
    const { busy, found } = ui.getState().update;
    const { boot, dialog } = store.getState();
    if (!boot) return;
    const { confirm: asked, help } = ui.getState();
    if (dialog || asked || help || activeTab()?.prompt) {
      toast('info', found?.available ? t('update.fromTray', found.version) : t('update.closeWindow'));
      return;
    }
    openDialog({ type: 'settings', section: 'about' });
    if (found?.available && found.inPlace && !busy) installUpdate();
  }

  async function boot() {
    ui.dispatch({ bootError: '' });
    try {
      const snapshot = await api.boot(navigator.language);
      // At the start no size may be sent before the font is known. Later (after
      // an import) the snapshot would be stale after the wait: it goes first.
      const first = !store.getState().boot;
      const font = useLook(snapshot.settings);
      let report = first ? await font : null;
      dispatch({ type: 'boot', boot: snapshot });
      appearance();
      // The check at start: nothing waits for it, and it says nothing.
      if (first && snapshot.canUpdate) {
        api.autoCheckUpdate().then((found) => { if (found.available) setUpdate({ found }); }, () => {});
      }
      for (const warning of snapshot.warnings) toast('error', warning);
      const attached = Promise.all(snapshot.sessions.map((s) => attach(s.id)));
      if (!first) {
        report = await font;
        if (report) appearance();
      }
      report?.();
      await attached;
    } catch (err) {
      ui.dispatch({ bootError: describe(err) });
    }
  }

  function start() {
    api.onSession(onEvent);
    api.onUpdate(requestUpdate);
    appearance();
    dark.addEventListener('change', appearance);
    coarse.addEventListener('change', () => ui.dispatch({ touch: coarse.matches }));
    win.addEventListener('resize', () => ui.dispatch({ layout: layoutOf(), width: win.innerWidth }));
    win.addEventListener('pageshow', resume);
    win.addEventListener('pagehide', flushFontSize);
    doc.addEventListener('visibilitychange', resume);
    setInterval(poll, POLL_MS);
    // A page that went away with the backup dialog open left the file in Go.
    api.closeBackup().catch(() => {});
    boot();
  }

  return {
    api, store, ui, terminals, start, toast, fail, describe, confirm, confirmPublic,
    connect, openEntry, openLocal, activate, disconnect, reconnect, closeTab, answer, cancelPrompt,
    pressKey, saveSettings, setSidebar, boot, toggleTunnels, closeFind,
    checkUpdate, installUpdate, requestUpdate, openDialog, openEditor,
    setTree: (tree) => dispatch({ type: 'tree', tree }),
    closeDialog: () => dispatch({ type: 'dialog', dialog: null }),
    openHelp: (help) => ui.dispatch({ help }),
    closeHelp: () => ui.dispatch({ help: null }),
    copy: userCopy,
  };
}
