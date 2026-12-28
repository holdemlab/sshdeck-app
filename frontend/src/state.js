// The page's state and its pure reducer.

export function initialState() {
  return { boot: null, tree: { root: null, error: '' }, tabs: [], active: null, drawer: false, dialog: null, toasts: [], query: '' };
}

function tabOf(info) {
  const { id, kind, name, configId, color, state, reason, route, prompt, parent } = info;
  return {
    id, kind, name, configId, color, state, reason, route, parent, prompt: prompt ?? null, lines: [], needsInput: false,
    wasConnected: hasConnected(info),
  };
}

// Output exists only after a connection, so it tells this after a reload too.
const hasConnected = (info) => info.state === 'connected' || info.offset > 0;

function updateTab(state, id, change) {
  if (!state.tabs.some((t) => t.id === id)) return state;
  return { ...state, tabs: state.tabs.map((t) => (t.id === id ? { ...t, ...change(t) } : t)) };
}

export function reducer(state, action) {
  switch (action.type) {
    case 'boot': {
      const tabs = action.boot.sessions.map(tabOf);
      // a later boot (after an import) stays on the shown tab
      const active = tabs.some((t) => t.id === state.active) ? state.active : tabs[0]?.id ?? null;
      for (const t of tabs) t.needsInput = t.prompt !== null && t.id !== active;
      return { ...state, boot: action.boot, tree: action.boot.tree, tabs, active };
    }
    case 'tree':
      return { ...state, tree: action.tree };
    case 'settings':
      return { ...state, boot: { ...state.boot, settings: action.settings, language: action.language } };
    case 'tab/open': {
      const { info, background } = action;
      const tabs = state.tabs.some((t) => t.id === info.id) ? state.tabs : [...state.tabs, tabOf(info)];
      const active = background ? state.active : info.id;
      return { ...state, tabs, active };
    }
    case 'tab/info': {
      const { id, name, color, state: next, reason, route, configId } = action.info;
      const prompt = action.info.prompt ?? null;
      return updateTab(state, id, (t) => ({
        name,
        color,
        state: next,
        reason,
        route,
        configId,
        prompt,
        wasConnected: t.wasConnected || hasConnected(action.info),
        lines: next === 'connecting' && t.state !== 'connecting' ? [] : t.lines,
        needsInput: prompt !== null && state.active !== id,
      }));
    }
    case 'tab/prompt':
      return updateTab(state, action.id, () => ({ prompt: action.prompt, needsInput: action.prompt !== null && state.active !== action.id }));
    case 'tab/line':
      return updateTab(state, action.id, (t) => ({ lines: [...t.lines, action.text].slice(-5) }));
    case 'tab/gone':
      return updateTab(state, action.id, () => ({ state: 'gone', prompt: null, needsInput: false }));
    case 'tab/close': {
      const i = state.tabs.findIndex((t) => t.id === action.id);
      if (i < 0) return state;
      const tabs = state.tabs.filter((t) => t.id !== action.id);
      const active = state.active === action.id ? (tabs[i] ?? tabs[i - 1])?.id ?? null : state.active;
      return { ...state, tabs, active };
    }
    case 'tab/activate':
      return { ...updateTab(state, action.id, () => ({ needsInput: false })), active: action.id, drawer: false };
    case 'drawer':
      return { ...state, drawer: action.open };
    case 'dialog':
      return { ...state, dialog: action.dialog };
    case 'toast':
      return { ...state, toasts: [...state.toasts, action.toast].slice(-4) };
    case 'toast/close':
      return { ...state, toasts: state.toasts.filter((t) => t.id !== action.id) };
    case 'query':
      return { ...state, query: action.query };
    default:
      return state;
  }
}
