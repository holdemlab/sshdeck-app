// The safety net against lost events: compares the tabs with Sessions().
export function reconcile(tabs, infos, prev) {
  const actions = [];
  const next = {};
  const byId = new Map(tabs.map((t) => [t.id, t]));
  for (const info of infos) {
    if (!byId.has(info.id)) actions.push({ type: 'adopt', info });
  }
  for (const tab of tabs) {
    const info = infos.find((i) => i.id === tab.id);
    if (!info) {
      if (tab.state !== 'gone') actions.push({ type: 'gone', id: tab.id });
      continue;
    }
    if (tab.attaching) continue;
    if (info.att !== tab.att) {
      actions.push({ type: 'reattach', id: tab.id });
      continue;
    }
    const prompt = info.prompt?.id ?? 0;
    if (info.state === tab.state && prompt === tab.promptId && info.offset <= tab.offset) continue;
    const sig = [info.state, prompt, tab.state, tab.promptId, tab.offset].join('|');
    if (prev[tab.id] === sig) actions.push({ type: 'reattach', id: tab.id });
    next[tab.id] = sig;
  }
  return { actions, next };
}
