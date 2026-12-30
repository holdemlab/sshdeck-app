// Form checks before the service is asked; values are message keys.

function checkName(name, errors) {
  if (name.trim() === '') errors.name = 'err.nameRequired';
  else if (name.includes('/')) errors.name = 'err.nameSlash';
}

function checkPort(port, errors) {
  const text = String(port ?? '').trim();
  if (text !== '' && !(/^\d+$/.test(text) && Number(text) <= 65535)) errors.port = 'err.port';
}

export function validateSession(form) {
  const errors = {};
  checkName(form.name, errors);
  if (form.host.trim() === '') errors.host = 'err.hostRequired';
  checkPort(form.port, errors);
  return errors;
}

// A folder's name is its path from the top level.
export function validateFolder(form) {
  return form.name.split('/').some((part) => part.trim() !== '') ? {} : { name: 'err.nameRequired' };
}

export function validateKeyName(name) {
  if (name === '') return '';
  return /^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$/.test(name) && !name.endsWith('.pub') ? '' : 'err.keyName';
}

// The shown name of a key, a label: up to 64 characters, none of them a control
// or invisible one, no space but the plain one.
export function validateKeyLabel(name) {
  const label = name.trim();
  if (label === '') return 'err.keyNameRequired';
  return [...label].length > 64 || /[\p{C}\p{Z}]/u.test(label.replaceAll(' ', '')) ? 'err.keyLabel' : '';
}
