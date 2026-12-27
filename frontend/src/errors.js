// The service puts a code into the message text, which every transport keeps.
export function parseError(err) {
  const text = typeof err === 'string' ? err : (err?.message ?? String(err));
  const m = /\[(E_[A-Z_]+)\]\s*([\s\S]*)$/.exec(text);
  return m ? { code: m[1], message: m[2].trim() } : { code: 'E_INTERNAL', message: text };
}
