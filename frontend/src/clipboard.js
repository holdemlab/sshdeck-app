// The system clipboard through Wails, with the browser's as a fallback.
import { Clipboard } from '@wailsio/runtime';

// An empty clipboard is "": it fails only when neither of the two can be read.
export async function readClipboard() {
  let empty = false;
  try {
    const text = await Clipboard.Text();
    if (text) return text;
    empty = true;
  } catch {
    // fall through to the browser's clipboard
  }
  try {
    return await navigator.clipboard.readText();
  } catch (err) {
    if (empty) return ''; // WebKitGTK refuses, and there is nothing to read
    throw err;
  }
}

// On X11 GTK hands over 256 KiB and more in pieces, and can stop the whole app
// when another program asks for the text. It also offers older forms of the
// text, in which every byte beyond ASCII takes two.
const GTK_LIMIT = 240 << 10;

function gtkSize(text) {
  let size = 0;
  for (const byte of new TextEncoder().encode(text)) size += byte < 0x80 ? 1 : 2;
  return size;
}

export const tooLongForGTK = (text) => gtkSize(text) > GTK_LIMIT;

// fitRows is the rows of a search as they are shown: the whole list can be
// selected and copied. Long lines are cut first, then rows are left out.
export function fitRows(hits) {
  const rows = (cut) => hits.map((h) => (h.line ? `${h.path}:${h.line}: ${cut(h.text)}` : h.path));
  const all = rows((text) => text);
  if (!tooLongForGTK(all.join('\n'))) return all;
  const short = rows((text) => {
    const chars = [...text];
    return chars.length > 100 ? `${chars.slice(0, 100).join('')}…` : text;
  });
  let size = -1; // no line break before the first
  let n = 0;
  while (n < short.length && (size += gtkSize(short[n]) + 1) <= GTK_LIMIT) n++;
  return short.slice(0, n);
}

export async function writeClipboard(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    await Clipboard.SetText(text);
    return;
  }
  // Android's WebView and WebKitGTK may only fill their own clipboard.
  await Clipboard.SetText(text).catch(() => {});
}
