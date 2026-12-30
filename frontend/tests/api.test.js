import test from 'node:test';
import assert from 'node:assert/strict';
import { createApi, SERVICE, EVENT } from '../src/api.js';

const METHODS = ['Boot', 'SaveSettings', 'ForgetSecrets', 'Tree', 'SaveSession', 'DeleteSession', 'SaveFolder',
  'DeleteFolder', 'SetCollapsed', 'ImportSessions', 'Connect', 'OpenLocal', 'Sessions', 'Attach', 'Detach', 'DetachAll',
  'Ack', 'Write', 'Resize', 'Answer', 'CancelPrompt', 'Reconnect', 'Disconnect', 'CloseSession', 'Forwards',
  'AddForward', 'ToggleForward', 'RemoveForward', 'Keys', 'GenerateKey', 'ImportKey', 'PickKeyFile', 'AddKeyFile',
  'CancelKeyFile', 'RenameKey', 'DeleteKey',
  'SetKeyDefault', 'InstallKey', 'UseKey', 'KnownHosts', 'ForgetHost', 'SetStatusBar', 'SetSidebar', 'SetFontSize',
  'ExportBackup', 'OpenBackup', 'UnlockBackup', 'PickBackupFolder', 'ImportBackup', 'CloseBackup', 'Fonts',
  'OpenProject', 'CheckUpdate', 'InstallUpdate', 'OpenRelease', 'ClearOutput', 'SaveLog',
  'AutoCheckUpdate', 'FindFiles', 'CancelFindFiles',
  'ListFolders', 'TmuxHistory', 'OpenEditor', 'ImportSchemeFile', 'ExportScheme'];
const camel = (n) => n[0].toLowerCase() + n.slice(1);

test('names', () => {
  assert.equal(SERVICE, 'github.com/holdemlab/sshdeck-app/internal/app.Service');
  assert.equal(EVENT, 'sshdeck:session');
});

test('every bound method is called by its Go name with the arguments unchanged', async () => {
  const calls = [];
  const api = createApi({ call: async (...a) => { calls.push(a); return 'result'; }, on: () => () => {} });
  for (const m of METHODS) {
    const arg = { m };
    assert.equal(await api[camel(m)](arg, 2, false), 'result', m);
    const [name, ...args] = calls.at(-1);
    assert.equal(name, `${SERVICE}.${m}`);
    assert.equal(args[0], arg);
    assert.deepEqual(args.slice(1), [2, false]);
  }
  assert.equal(calls.length, 65);
  assert.equal(api.importKeyFile, undefined);
  await api.setStatusBar(true);
  assert.deepEqual(calls.at(-1), [`${SERVICE}.SetStatusBar`, true]);
  await api.sessions();
  assert.deepEqual(calls.at(-1), [`${SERVICE}.Sessions`]);
  await api.openProject();
  assert.deepEqual(calls.at(-1), [`${SERVICE}.OpenProject`]);
  for (const m of ['CheckUpdate', 'AutoCheckUpdate', 'InstallUpdate', 'OpenRelease']) {
    await api[camel(m)]();
    assert.deepEqual(calls.at(-1), [`${SERVICE}.${m}`], `${m} takes no argument`);
  }
});

test('a rejection becomes {code, message}', async () => {
  const api = createApi({ call: () => Promise.reject(new Error('x: [E_BUSY] busy')), on: () => () => {} });
  await assert.rejects(api.reconnect(1), (e) => { assert.deepEqual(e, { code: 'E_BUSY', message: 'busy' }); return true; });
});

test('onSession passes the event data and returns the unsubscribe function', () => {
  let subscribed;
  const off = () => {};
  const api = createApi({ call: async () => {}, on: (name, cb) => { subscribed = { name, cb }; return off; } });
  const got = [];
  assert.equal(api.onSession((d) => got.push(d)), off);
  assert.equal(subscribed.name, EVENT);
  subscribed.cb({ name: EVENT, data: { id: 1 } });
  assert.deepEqual(got, [{ id: 1 }]);
});

test('onUpdate listens to the tray event and returns the unsubscribe function', () => {
  let subscribed;
  const off = () => {};
  const api = createApi({ call: async () => {}, on: (name, cb) => { subscribed = { name, cb }; return off; } });
  let asked = 0;
  assert.equal(api.onUpdate(() => { asked += 1; }), off);
  assert.equal(subscribed.name, 'sshdeck:update');
  subscribed.cb({ name: 'sshdeck:update', data: null });
  assert.equal(asked, 1);
});
