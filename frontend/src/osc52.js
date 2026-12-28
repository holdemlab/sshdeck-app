// OSC 52, with which a program puts text into the clipboard.
import { decodeBase64 } from './b64.js';

// Far below 256 KiB: on X11 GTK hands over a larger text in pieces, and can
// stop the whole app when another program asks for it.
const MAX_BYTES = 128 << 10;

// osc52Text is the text of "<targets>;<base64 of UTF-8>", or null when there is
// nothing to copy. A question for the clipboard ("?") is nothing too: it is
// never answered. Every target means the system clipboard.
export function osc52Text(data) {
  const payload = /^[cpqs0-7]*;([A-Za-z0-9+/]+={0,2})$/.exec(data)?.[1];
  if (!payload || payload.length > Math.ceil(MAX_BYTES / 3) * 4) return null;
  try {
    const bytes = decodeBase64(payload);
    if (bytes.length > MAX_BYTES) return null;
    return new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes) || null;
  } catch {
    return null; // not base64, or not UTF-8
  }
}
