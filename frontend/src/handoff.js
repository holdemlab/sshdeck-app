// A file the service made, handed to Android: the system's save screen fetches
// it.

// handToAndroid resolves result with what became of the file; forget stops
// listening for it.
export function handToAndroid({ name, fetch }, win = window) {
  let forget = () => {};
  const result = new Promise((resolve, reject) => {
    if (!win.sshdeckAndroid?.saveDocument) {
      reject(Object.assign(new Error(name), { code: 'E_UNSUPPORTED' }));
      return;
    }
    const heard = (e) => resolve(e.detail);
    win.addEventListener('sshdeck:saved', heard, { once: true });
    forget = () => win.removeEventListener('sshdeck:saved', heard);
    win.sshdeckAndroid.saveDocument(name, fetch);
  });
  return { result, forget };
}
