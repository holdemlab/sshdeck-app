// The system clipboard through Wails, with the browser's as a fallback.
import { Clipboard } from '@wailsio/runtime';

export async function readClipboard() {
  try {
    const text = await Clipboard.Text();
    if (text) return text;
  } catch {
    // fall through to the browser's clipboard
  }
  return navigator.clipboard.readText();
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
