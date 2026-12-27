import { useEffect, useRef, useState } from 'preact/hooks';
import { t } from '../i18n.js';
import { html } from './html.js';
import { Icon } from './Icon.js';
import { Button, HelpButton, plain } from './Modal.js';

const REFRESH_MS = 2000;

function size(bytes) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let i = 0;
  while (bytes >= 1024 && i < units.length - 1) {
    bytes /= 1024;
    i++;
  }
  return `${i === 0 ? bytes : bytes.toFixed(1)} ${units[i]}`;
}

export function TunnelsPanel({ c, ui, tab, full = false, sheet = false }) {
  const [list, setList] = useState(null);
  const [spec, setSpec] = useState('');
  const [busy, setBusy] = useState(false);
  const loading = useRef(false);

  // The service may take a while on a dead connection: one request at a time.
  const refresh = async () => {
    if (loading.current) return;
    loading.current = true;
    try {
      setList(await c.api.forwards(tab.id));
    } catch (err) {
      if (err.code !== 'E_NOT_FOUND') c.fail(err);
    } finally {
      loading.current = false;
    }
  };

  useEffect(() => {
    refresh();
    const timer = setInterval(refresh, REFRESH_MS);
    return () => clearInterval(timer);
  }, [tab.id]);
  useEffect(() => {
    refresh();
  }, [ui.forwardTick, tab.state]);

  const change = async (call) => {
    try {
      setList(await call());
      return true;
    } catch (err) {
      c.fail(err);
      return false;
    }
  };

  const add = async (e) => {
    e.preventDefault();
    const value = spec.trim();
    if (!value || busy) return;
    setBusy(true);
    try {
      try {
        setList(await c.api.addForward(tab.id, value, false));
      } catch (err) {
        if (err.code !== 'E_CONFIRM_PUBLIC') throw err;
        if (!(await c.confirmPublic(err.message))) return;
        setList(await c.api.addForward(tab.id, value, true));
      }
      setSpec('');
    } catch (err) {
      c.fail(err);
    } finally {
      setBusy(false);
    }
  };

  // The sheet of a phone covers the pane: Escape, and so Back, closes it.
  const escape = (e) => {
    if (e.key !== 'Escape') return;
    e.preventDefault();
    e.stopPropagation();
    c.toggleTunnels();
  };

  return html`
    <div class=${`tunnels ${full ? 'full' : ''} ${sheet ? 'sheet' : ''}`} data-testid="panel-tunnels"
      onKeyDown=${sheet ? escape : undefined}>
      <header class="tunnels-header">
        <h2>${t('tunnels.title')}${full && html`<span class="route">${tab.route}</span>`}</h2>
        ${!full && html`<button type="button" class="icon-btn" aria-label=${t('common.close')}
          onClick=${c.toggleTunnels}><${Icon} name="close" /></button>`}
      </header>
      <div class="tunnels-list">
        ${list === null && html`<p class="hint">${t('common.loading')}</p>`}
        ${list?.length === 0 && html`<p class="hint">${t('tunnels.empty')}</p>`}
        ${list?.map((f) => html`
          <div class="tunnel" key=${f.spec} data-testid="tunnel-row" data-spec=${f.spec} data-state=${f.state}>
            <div class="tunnel-info">
              <p class="tunnel-title"><span class="chip">${f.kind}</span>${f.describe}</p>
              <p class=${`tunnel-state ${f.state}`}>
                <span class=${`dot ${f.state}`}></span>${t(`tunnels.${f.state}`)}
                ${f.state === 'listening' && html`<span class="hint">${t('tunnels.stats', f.active, f.total, size(f.bytes))}</span>`}
              </p>
              ${f.error && html`<p class="tunnel-error">${f.error}</p>`}
              ${f.public && html`<p class="tunnel-public"><${Icon} name="warning" size=${14} />${t('tunnels.public')}</p>`}
            </div>
            <button type="button" class=${`icon-btn ${f.state === 'listening' ? 'pressed' : ''}`} data-testid="tunnel-toggle"
              aria-label=${f.state === 'listening' ? t('tunnels.turnOff') : t('tunnels.turnOn')}
              title=${f.state === 'listening' ? t('tunnels.turnOff') : t('tunnels.turnOn')}
              onClick=${() => change(() => c.api.toggleForward(tab.id, f.spec))}><${Icon} name="power" /></button>
            <button type="button" class="icon-btn" data-testid="tunnel-remove" aria-label=${t('tunnels.remove')} title=${t('tunnels.remove')}
              onClick=${() => change(() => c.api.removeForward(tab.id, f.spec))}><${Icon} name="trash" /></button>
          </div>`)}
      </div>
      <form class="tunnels-add" onSubmit=${add}>
        <div class="field-head">
          <label for="f-tunnel">${t('tunnels.spec')}</label>
          <${HelpButton} topic="tunnels" label=${t('tunnels.spec')} onHelp=${c.openHelp} />
        </div>
        <div class="input-row">
          <input id="f-tunnel" data-testid="f-tunnel" ...${plain} placeholder="L 8080:localhost:80" value=${spec}
            onInput=${(e) => setSpec(e.currentTarget.value)} />
          <${Button} type="submit" kind="primary" busy=${busy} data-testid="tunnel-add">${t('tunnels.add')}<//>
        </div>
        <p class="hint">${t('tunnels.help')}</p>
      </form>
    </div>`;
}
