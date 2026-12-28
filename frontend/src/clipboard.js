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
export function tooLongForGTK(text) {
  let size = 0;
  for (const byte of new TextEncoder().encode(text)) size += byte < 0x80 ? 1 : 2;
  return size > 240 << 10;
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
