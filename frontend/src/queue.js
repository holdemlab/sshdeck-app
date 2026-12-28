// Bound calls are independent requests: these keep their order.

export function createWriteQueue(send, { maxChunk = 65536, onError } = {}) {
  let pending = '';
  let busy = false;

  function pump() {
    if (busy || pending === '') return;
    let n = Math.min(pending.length, maxChunk);
    const last = pending.charCodeAt(n - 1);
    if (n < pending.length && n > 1 && last >= 0xd800 && last <= 0xdbff) n--; // keep the pair together
    const chunk = pending.slice(0, n);
    pending = pending.slice(n);
    busy = true;
    Promise.resolve(send(chunk)).then(
      () => {
        busy = false;
        pump();
      },
      (err) => {
        busy = false;
        pending = '';
        onError?.(err);
      },
    );
  }

  return {
    push(data) {
      pending += data;
      pump();
    },
    idle: () => !busy && pending === '',
  };
}

export function createLatest(send) {
  let busy = false;
  let waiting = null; // { value }
  let sent;

  function run(value) {
    busy = true;
    sent = JSON.stringify(value);
    const done = () => {
      busy = false;
      const next = waiting;
      waiting = null;
      if (next && JSON.stringify(next.value) !== sent) run(next.value);
    };
    Promise.resolve(send(value)).then(done, done);
  }

  return {
    set(value) {
      if (busy) waiting = { value };
      else run(value);
    },
    // drop forgets the value that waits; the one being sent goes on.
    drop: () => { waiting = null; },
  };
}
