// Pure helpers over the Tree of the service.

export function filterTree(root, query) {
  const q = query.trim().toLowerCase();
  if (q === '') return root;
  const has = (...texts) => texts.some((t) => t && t.toLowerCase().includes(q));
  const filter = (folder, isRoot) => {
    if (!isRoot && has(folder.name)) return folder;
    const folders = folder.folders.map((f) => filter(f, false)).filter(Boolean);
    const sessions = folder.sessions.filter((s) => has(s.name, s.host, s.target, s.note));
    if (!isRoot && folders.length === 0 && sessions.length === 0) return null;
    return { ...folder, folders, sessions };
  };
  return filter(root, true);
}

export function visibleRows(root, filtering) {
  const rows = [];
  const walk = (folder, depth) => {
    for (const node of folder.folders) {
      rows.push({ type: 'folder', depth, node });
      if (filtering || !node.collapsed) walk(node, depth + 1);
    }
    for (const node of folder.sessions) rows.push({ type: 'session', depth, node });
  };
  walk(root, 0);
  return rows;
}

export function folderPaths(root) {
  return root.folders.flatMap((f) => [f.path.join('/'), ...folderPaths(f)]);
}

export function countSessions(folder) {
  return folder.folders.reduce((n, f) => n + countSessions(f), folder.sessions.length);
}
