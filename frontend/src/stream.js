// The output of one session as the page follows it across attachments.
import { decodeBase64 } from './b64.js';

export const ACK_EVERY = 64 * 1024;

// replayOf tells whether ev starts a replay into an empty terminal (a new page,
// or one that is reset): where it ends, and where the newest connection begins,
// if inside it (else 0). offset is what the terminal has so far.
export function replayOf(offset, ev) {
  if (ev.kind !== 'state' || typeof ev.replayFrom !== 'number') return null;
  if (offset !== 0 && ev.replayFrom === offset) return null;
  const connFrom = ev.info.connFrom ?? 0;
  return { end: ev.info.offset, clearAt: connFrom > ev.replayFrom ? connFrom : 0 };
}

// cutAt counts the leading bytes of data, which ends at offset end, that lie
// below offset at.
export function cutAt(data, end, at) {
  return Math.max(0, Math.min(data.length, at - (end - data.length)));
}

export function createStream(id) {
  let broken = false; // a gap was seen: drop output until a newer attachment
  let acknowledged = 0;

  const newer = (stream, att) => {
    if (att > stream.att) {
      stream.att = att;
      broken = false;
    }
  };

  return {
    id,
    offset: 0, // next expected byte
    att: 0,

    attached({ att }) {
      newer(this, att);
    },

    handle(ev) {
      if (ev.id !== id || ev.att < this.att) return [];
      newer(this, ev.att);
      switch (ev.kind) {
        case 'state': {
          const actions = [];
          if (typeof ev.replayFrom === 'number' && ev.replayFrom !== this.offset) {
            actions.push({ type: 'reset' });
            this.offset = acknowledged = ev.replayFrom;
          }
          actions.push({ type: 'state', info: ev.info });
          return actions;
        }
        case 'output': {
          if (broken) return [];
          let data = decodeBase64(ev.data ?? '');
          if (ev.offset > this.offset) {
            broken = true;
            return [{ type: 'reattach' }];
          }
          if (ev.offset < this.offset) data = data.subarray(Math.min(data.length, this.offset - ev.offset));
          if (data.length === 0) return [];
          this.offset += data.length;
          return [{ type: 'write', data, end: this.offset }];
        }
        case 'info':
          return [{ type: 'info', text: ev.text }];
        case 'prompt':
          return [{ type: 'prompt', prompt: ev.prompt }];
        case 'forward':
          return [{ type: 'forward', spec: ev.spec, text: ev.text, failed: ev.failed }];
        default:
          return [];
      }
    },

    // consumed is called once the terminal has processed the bytes before end.
    consumed(end) {
      if (end - acknowledged < ACK_EVERY) return [];
      acknowledged = end;
      return [{ type: 'ack', att: this.att, offset: end }];
    },
  };
}
