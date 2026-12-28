// Entry point: the Wails runtime, the api, the store and the page.
import { Call, Events } from '@wailsio/runtime';
import { h, render } from 'preact';
import htm from 'htm';
import '@xterm/xterm/css/xterm.css';
import './styles.css';

import { createApi } from './api.js';
import { createController } from './controller.js';
import { closeTop } from './back.js';
import { App } from './components/App.js';

const html = htm.bind(h);
const api = createApi({ call: (...args) => Call.ByName(...args), on: (name, cb) => Events.On(name, cb) });
const controller = createController(api);

window.sshdeckDebug = {
  api,
  store: controller.store,
  bufferText: (id) => controller.terminals.text(id),
  terminal: (id) => controller.terminals.get(id)?.term,
  requestUpdate: controller.requestUpdate,
};
window.sshdeckBack = () => closeTop(document.querySelector('.app')); // for Android
render(html`<${App} c=${controller} />`, document.getElementById('app'));
controller.start();
