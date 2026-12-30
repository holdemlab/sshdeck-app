import { parseError } from './errors.js';

export const SERVICE = 'github.com/holdemlab/sshdeck-app/internal/app.Service';
export const EVENT = 'sshdeck:session';
const UPDATE_EVENT = 'sshdeck:update'; // the tray asks for the known update

const METHODS = [
  'Boot', 'SaveSettings', 'ForgetSecrets', 'SetStatusBar', 'SetSidebar', 'SetFontSize',
  'Tree', 'SaveSession', 'DeleteSession', 'SaveFolder', 'DeleteFolder', 'SetCollapsed', 'ImportSessions',
  'Connect', 'OpenLocal', 'Sessions', 'Attach', 'Detach', 'DetachAll', 'Ack', 'Write', 'Resize', 'Answer',
  'CancelPrompt', 'Reconnect', 'Disconnect', 'CloseSession', 'ClearOutput', 'SaveLog', 'TmuxHistory', 'FindFiles', 'CancelFindFiles', 'ListFolders', 'OpenEditor',
  'Forwards', 'AddForward', 'ToggleForward', 'RemoveForward',
  'Keys', 'GenerateKey', 'ImportKey', 'PickKeyFile', 'AddKeyFile', 'CancelKeyFile', 'RenameKey', 'DeleteKey', 'SetKeyDefault', 'InstallKey', 'UseKey',
  'KnownHosts', 'ForgetHost',
  'ExportBackup', 'OpenBackup', 'UnlockBackup', 'PickBackupFolder', 'ImportBackup', 'CloseBackup',
  'Fonts', 'OpenProject',
  'CheckUpdate', 'AutoCheckUpdate', 'InstallUpdate', 'OpenRelease',
  'ImportSchemeFile', 'ExportScheme',
];

export function createApi({ call, on }) {
  const api = {
    onSession: (cb) => on(EVENT, (ev) => cb(ev.data)),
    onUpdate: (cb) => on(UPDATE_EVENT, () => cb()),
  };
  for (const method of METHODS) {
    api[method[0].toLowerCase() + method.slice(1)] = async (...args) => {
      try {
        return await call(`${SERVICE}.${method}`, ...args);
      } catch (err) {
        throw parseError(err);
      }
    };
  }
  return api;
}
