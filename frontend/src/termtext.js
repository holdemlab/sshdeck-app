// What the terminal's buffer says about a selection and about the text it keeps.

// Where the characters on the screen do not tell how many the line editor holds:
// marks, joiners and emoji modifiers, which one backspace may take together with
// what they belong to; "^A", a control character in two cells; and several
// spaces, which a pasted tab leaves too; "<200b>", as zsh shows what it cannot
// print.
const UNCOUNTABLE = /[\p{M}\p{Cf}\p{Emoji_Modifier}\u1160-\u11ff]|\^[?-_]| {2}|<[\da-f]{4,}>|^[\da-f]+>/iu;

// xterm draws an emoji in one cell and a shell counts two: with one after the
// cursor, the cursor shown is not where the line editor has it.
const MISPLACING = /\p{Emoji_Presentation}/u;

// cutLength is how many characters a cut deletes, or 0 when the selection cannot
// be cut: only text of one command line that ends at the cursor can.
export function cutLength(term) {
  const text = term.getSelection();
  const buffer = term.buffer.active;
  if (!text || /[\r\n]/.test(text) || UNCOUNTABLE.test(text) || buffer.type !== 'normal') return 0;
  const { start, end } = term.getSelectionPosition(); // columns from 0, the end excluded
  if (end.y !== buffer.baseY + buffer.cursorY || end.x !== buffer.cursorX) return 0;
  let line = buffer.getLine(end.y);
  let after = line?.translateToString?.(true, end.x) ?? '';
  for (let y = end.y + 1; (line = buffer.getLine(y))?.isWrapped; y++) after += line.translateToString?.(true) ?? '';
  if (MISPLACING.test(after)) return 0;
  for (let y = start.y + 1; y <= end.y; y++) if (!buffer.getLine(y)?.isWrapped) return 0;
  return [...text].length;
}

function linesOf(buffer) {
  const lines = [];
  for (let i = 0; i < buffer.length; i++) {
    const line = buffer.getLine(i);
    const text = line.translateToString(true);
    if (line.isWrapped && lines.length) lines[lines.length - 1] += text;
    else lines.push(text);
  }
  while (lines.length && !lines[lines.length - 1]) lines.pop();
  return lines;
}

const MAX_LOG_BYTES = 32 << 20; // what SaveLog takes

// lastBytes is the end of a text that is longer than that.
function lastBytes(text) {
  if (text.length * 3 <= MAX_LOG_BYTES) return text;
  const bytes = new TextEncoder().encode(text);
  if (bytes.length <= MAX_LOG_BYTES) return text;
  let at = bytes.length - MAX_LOG_BYTES;
  while ((bytes[at] & 0xc0) === 0x80) at++; // not from the middle of a character
  return new TextDecoder().decode(bytes.subarray(at));
}

// logText is the retained text: the normal buffer, then the alternate screen if
// it is active, or in its place the history that tmux has of it.
export function logText(buffers, history) {
  const lines = linesOf(buffers.normal);
  if (buffers.active.type === 'alternate') {
    lines.push('');
    if (history) lines.push(history.replace(/\n$/, ''));
    else lines.push(...linesOf(buffers.alternate));
  }
  return lastBytes(`${lines.join('\n')}\n`);
}
