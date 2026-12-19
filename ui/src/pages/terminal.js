// Device terminal: a login shell on an edge device. flightctl mode: flightctl's
// remote console (no SSH). Standalone mode: the device owner's maintenance path
// (SSH, relayed by the gateway). Either way the gateway relays a WebSocket whose
// frames use the Kubernetes v5.channel.k8s.io protocol (first byte = channel).
import { html, nothing } from 'lit';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import xtermCSS from '@xterm/xterm/css/xterm.css';
import { api, state, go, pageHeader, specNote, icon, empty, stateTag, profileKeyTag, osBadge, isFctl, byMode, sysInfo } from '../lib.js';
import { tr } from '../i18n.js';

const CH = { stdin: 0, stdout: 1, stderr: 2, error: 3, resize: 4, close: 255 };
const KUBECTL = 'sudo kubectl --kubeconfig /var/lib/microshift/resources/kubeadmin/kubeconfig';
const enc = new TextEncoder();

// <margo-terminal client="edge-01"> owns one console session for its lifetime.
class MargoTerminal extends HTMLElement {
  connectedCallback() {
    if (this.term) return;
    const root = this.shadowRoot || this.attachShadow({ mode: 'open' });
    this.status = 'connecting';
    root.innerHTML = `<style>${xtermCSS}
      :host{display:block;position:relative;background:#151515;border-radius:6px;padding:10px 0 6px 12px;min-height:420px}
      .xterm{height:100%} .host{height:min(62vh,640px)}
      .xterm .xterm-viewport{scrollbar-color:#4d4d4d #151515}</style><div class="host"></div>`;
    this.term = new Terminal({
      cursorBlink: true, fontSize: 13, scrollback: 5000, convertEol: false,
      fontFamily: '"Red Hat Mono", ui-monospace, monospace',
      theme: { background: '#151515', foreground: '#e0e0e0', cursor: '#73bcf7', selectionBackground: '#004d99',
        green: '#63993d', brightGreen: '#87bb62', blue: '#4394e5', brightBlue: '#73bcf7', red: '#f0561d', yellow: '#dca614' },
    });
    this.fit = new FitAddon();
    this.term.loadAddon(this.fit);
    this.term.open(root.querySelector('.host'));
    this.ro = new ResizeObserver(() => { try { this.fit.fit(); } catch { /* hidden */ } });
    this.ro.observe(this);
    this.term.onData(d => this.send(CH.stdin, d));
    this.term.onResize(({ cols, rows }) => this.send(CH.resize, JSON.stringify({ Width: cols, Height: rows })));
    requestAnimationFrame(() => { try { this.fit.fit(); } catch { /* */ } this.connect(); });
  }
  disconnectedCallback() {
    this.queue = [];
    this.closeSocket();
    this.ro?.disconnect();
    this.term?.dispose();
    this.term = null;
  }
  setStatus(s, msg = '') {
    this.status = s; this.message = msg;
    this.dispatchEvent(new CustomEvent('status', { detail: { status: s, message: msg } }));
  }
  connect() {
    this.closeSocket();
    const id = this.getAttribute('client');
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const url = `${proto}://${location.host}/wfm/v1/clients/${encodeURIComponent(id)}/console?cols=${this.term.cols}&rows=${this.term.rows}`;
    this.term.reset();
    this.term.write(`\x1b[90m${byMode(tr('flightctl のリモートコンソールで', 'Opening a flightctl remote console to'), tr('SSH（デバイス所有者の保守経路）で', 'Opening an SSH session (device owner maintenance path) to'))} ${id} ${tr('に接続しています…', '…')}\x1b[0m\r\n`);
    this.setStatus('connecting');
    const ws = this.ws = new WebSocket(url);
    ws.binaryType = 'arraybuffer';
    const dec = new TextDecoder();
    ws.onmessage = ev => {
      if (typeof ev.data === 'string') {
        let m = {};
        try { m = JSON.parse(ev.data); } catch { /* */ }
        if (m.status === 'connected') {
          this.term.write(`\x1b[90m${byMode(tr('接続しました（エージェントの応答まで', 'Connected (agent answered in'), tr('接続しました（', 'Connected ('))} ${m.message}s）\x1b[0m\r\n`);
          this.setStatus('connected');
          this.term.focus();
          this.ready = false; this.tail = '';
        } else if (m.status === 'error') {
          this.term.write(`\r\n\x1b[31m${tr('接続できませんでした', 'Could not connect')}: ${m.message}\x1b[0m\r\n`);
          this.setStatus('error', m.message);
        } else if (m.status === 'closed') {
          this.setStatus('closed');
        }
        return;
      }
      const b = new Uint8Array(ev.data);
      if (!b.length) return;
      const ch = b[0];
      if (ch === CH.stdout || ch === CH.stderr) {
        this.term.write(b.subarray(1));
        // watch for the shell prompt so queued commands go in one at a time
        this.tail = (this.tail + dec.decode(b.subarray(1), { stream: true })).slice(-300);
        const plain = this.tail.replace(/\x1b\][^\x07\x1b]*(\x07|\x1b\\)/g, '').replace(/\x1b\[[0-9;?]*[ -\/]*[@-~]/g, '');
        if (/[$#] $/.test(plain)) { this.ready = true; this.pump(); }
      }
      else if (ch === CH.error) {
        let st = {};
        try { st = JSON.parse(dec.decode(b.subarray(1))); } catch { /* */ }
        if (st.status && st.status !== 'Success') this.term.write(`\r\n\x1b[33m[${st.reason || st.status}: ${st.message || st.code || ''}]\x1b[0m`);
      }
    };
    ws.onclose = () => {
      if (this.ws !== ws) return;
      if (this.status !== 'error') {
        this.term?.write(`\r\n\x1b[90m${tr('セッションが終了しました。「再接続」で新しいセッションを開けます。', 'Session ended. Use Reconnect to open a new one.')}\x1b[0m\r\n`);
        this.setStatus('closed');
      }
    };
    ws.onerror = () => { if (this.status === 'connecting') this.setStatus('error', tr('WebSocket を開けませんでした', 'WebSocket failed')); };
  }
  closeSocket() {
    const ws = this.ws;
    this.ws = null;
    if (ws && ws.readyState <= 1) {
      try { if (ws.readyState === 1) ws.send(new Uint8Array([CH.close, CH.stdin])); } catch { /* */ }
      ws.close();
    }
  }
  send(ch, data) {
    if (!this.ws || this.ws.readyState !== 1) return;
    const body = typeof data === 'string' ? enc.encode(data) : data;
    const f = new Uint8Array(body.length + 1);
    f[0] = ch; f.set(body, 1);
    this.ws.send(f);
  }
  // Types a command into the shell (as if the user had typed it).
  // Queued until the shell shows its prompt, then typed one per prompt.
  run(...cmds) {
    (this.queue ||= []).push(...cmds);
    if (this.status === 'connected') this.pump();
    else if (this.status !== 'connecting') this.connect();
    this.term?.focus();
  }
  pump() {
    if (!this.ready || !this.queue?.length || this.status !== 'connected') return;
    this.ready = false; this.tail = '';
    this.send(CH.stdin, this.queue.shift() + '\r');
  }
}
if (!customElements.get('margo-terminal')) customElements.define('margo-terminal', MargoTerminal);

// ---- command suggestions -------------------------------------------------

function portParams(d) {
  return Object.entries(d.doc?.spec?.parameters || {})
    .filter(([n, p]) => /port/i.test(n) && Number.isInteger(Number(p?.value)) && Number(p.value) > 0)
    .map(([n, p]) => [n, Number(p.value)]);
}

function depChecks(d) {
  const id8 = d.id.slice(0, 8);
  const ports = portParams(d);
  const out = [];
  if (d.profileKey?.endsWith('/helm')) {
    const ns = 'margo-' + id8;
    out.push({ label: tr('Pod が Running か', 'Pods running?'), cmd: `${KUBECTL} -n ${ns} get pods,svc -o wide` });
    out.push({ label: tr('アプリのログ（最新 20 行）', 'App logs (last 20)'), cmd: `${KUBECTL} -n ${ns} logs --tail=20 --all-containers --prefix -l '!job-name'` });
    ports.forEach(([n, p]) => out.push({ label: tr(`HTTP で応答するか（${n} ${p}）`, `Answers HTTP? (${n} ${p})`), cmd: httpCheck(p) }));
  } else {
    out.push({ label: tr('コンテナが Up か', 'Container up?'), cmd: `sudo podman ps -a --filter name=${id8} --format 'table {{.Names}}\\t{{.Status}}\\t{{.Ports}}'` });
    out.push({ label: tr('アプリのログ（最新 20 行）', 'App logs (last 20)'), cmd: `for c in $(sudo podman ps -q --filter name=${id8}); do sudo podman logs --tail 20 $c; done` });
    ports.forEach(([n, p]) => out.push({ label: tr(`HTTP で応答するか（${n} ${p}）`, `Answers HTTP? (${n} ${p})`), cmd: httpCheck(p) }));
  }
  return out;
}
const httpCheck = p => `curl -s -w '\\nHTTP %{http_code}\\n' http://localhost:${p}/ | grep -E -o '<title>[^<]*</title>|HTTP [0-9]+'`;

function deviceChecks(c) {
  const k8s = c.labels?.['margo.org/k8s'] === 'true';
  const out = [
    { label: tr('動いているコンテナ一覧', 'Running containers'), cmd: `sudo podman ps --format 'table {{.Names}}\\t{{.Status}}\\t{{.Ports}}'` },
    isFctl() ? { label: tr('flightctl エージェントの状態', 'flightctl agent status'), cmd: 'systemctl status flightctl-agent --no-pager -n 5' }
      : { label: tr('Margo クライアントのサービス', 'Margo client service'), cmd: 'systemctl status margo-wfm-client --no-pager -n 5' },
    isFctl() ? { label: tr('flightctl エージェントのログ', 'flightctl agent logs'), cmd: 'sudo journalctl -u flightctl-agent --no-pager -n 15' }
      : { label: tr('Margo クライアントのログ', 'Margo client logs'), cmd: `sudo podman logs --tail 15 $(sudo podman ps -q --filter name=margo-wfm-client)` },
  ];
  if (k8s) {
    out.push({ label: tr('MicroShift の Pod 一覧', 'MicroShift pods'), cmd: `${KUBECTL} get pods -A` });
    out.push({ label: tr('Helm リリース一覧', 'Helm releases'), cmd: `sudo helm --kubeconfig /var/lib/microshift/resources/kubeadmin/kubeconfig list -A` });
  }
  out.push({ label: tr('OS とリソース', 'OS & resources'), cmd: 'hostnamectl --no-pager | grep -E "hostname|Operating|Kernel"; free -h | head -2; df -h / | tail -1' });
  return out;
}

// ---- page ----------------------------------------------------------------

let session = { status: 'connecting', message: '' };
let autoRan = '';

export const page = {
  async load([id, query]) {
    const [devices, deps] = await Promise.all([api('/devices'), api('/deployments')]);
    const real = devices.filter(d => d.role !== 'virtual' && (isFctl() ? d.flightctlDevice : (d.address || d.host?.address)));
    return { real, all: devices, deps: deps.filter(d => d.phase === 'active'), id, dep: new URLSearchParams(query || '').get('dep') };
  },
  view({ real, all, deps, id, dep }) {
    const head = pageHeader(tr('デバイスのターミナル', 'Device terminal'),
      byMode(tr('エッジデバイスにログインして、アプリが本当に動いているかを自分の目で確かめます。SSH は使わず、flightctl のリモートコンソール機能で接続します。',
        'Log in to an edge device and see for yourself that the application really runs. No SSH: the connection uses flightctl\'s remote console.'),
        tr('エッジデバイスにログインして、アプリが本当に動いているかを自分の目で確かめます。デバイス所有者の保守用の経路（SSH）で、Margo ゲートウェイが中継します。',
        'Log in to an edge device and see for yourself that the application really runs, over the device owner\'s maintenance path (SSH) relayed by the Margo Gateway.')));
    const note = isFctl() ? specNote(html`<p>${tr('Margo 仕様にはリモートでシェルを開く API はありません。Margo が決めているのは「何を動かすか」（指示書）と「どうなったか」（状態報告）のやり取りだけです。ここでは、その下で動いているフリート管理（flightctl）の機能を使っています。デバイスのエージェントが flightctl へ向けて接続を張るので、NAT やファイアウォールの内側のデバイスにも届きます。',
      'The Margo specification defines no remote-shell API: it covers what should run (the State Manifest) and what happened (Deployment Status). This page uses the fleet manager underneath (flightctl). The device agent dials out to flightctl, so devices behind NAT or a firewall are reachable too.')}</p>
      <p class="small muted">${tr('経路', 'Path')}: ${tr('ブラウザ', 'Browser')} ⇄ ${tr('Margo ゲートウェイ', 'Margo Gateway')} ⇄ flightctl API（/ws/v1/devices/{name}/console） ⇄ ${tr('デバイスの flightctl エージェント（gRPC）', 'device flightctl agent (gRPC)')} ⇄ bash</p>`,
      [], tr('Margo 仕様との関係', 'Relation to the Margo specification'))
      : specNote(html`<p>${tr('Margo 仕様にはリモートでシェルを開く API はありません。Margo が決めているのは「何を動かすか」（指示書）と「どうなったか」（状態報告）のやり取りだけです。フリート管理ソフトを使わないこの構成では、デバイス所有者の保守用の経路（SSH と所有者の鍵）で接続し、Margo ゲートウェイがブラウザとの間を中継します。デバイスに SSH で届くネットワークが必要です。',
      'The Margo specification defines no remote-shell API: it covers what should run (the State Manifest) and what happened (Deployment Status). Without a fleet manager, this page uses the device owner\'s maintenance path (SSH with the owner\'s key), relayed by the Margo Gateway. The device must be reachable over SSH.')}</p>
      <p class="small muted">${tr('経路', 'Path')}: ${tr('ブラウザ', 'Browser')} ⇄ ${tr('Margo ゲートウェイ', 'Margo Gateway')}（WebSocket） ⇄ SSH ⇄ ${tr('デバイスのログインシェル', 'device login shell')}</p>`,
      [], tr('Margo 仕様との関係', 'Relation to the Margo specification'));
    if (!real.length) return html`${head}${empty(tr('接続できるデバイスがまだありません。', 'No devices yet.'))}`;
    if (!id) {
      return html`${head}${note}
        <div class="grid cols-3">${real.map(c => html`<a class="panel term-pick" href=${'#/terminal/' + c.clientId}>
          ${osBadge(sysInfo(c), c.role)}
          <div><h3 style="margin:0">${c.clientId}</h3>
          <div class="small muted">${tr('動いているアプリ', 'Running apps')}: ${deps.filter(d => d.clientId === c.clientId).length}</div></div>
          <span class="grow"></span>${icon('terminal')}</a>`)}</div>`;
    }
    const c = real.find(x => x.clientId === id);
    if (!c) {
      const d = all.find(x => x.clientId === id);
      const why = !d ? tr('このデバイスは登録されていません。', 'This device is not registered.')
        : d.labels?.['margo.org/simulated'] === 'true'
          ? html`${tr('軽量シミュレーターのデバイスは、通信だけを模擬するプログラムで、OS もシェルもないためログインできません。ログインできるデバイスが必要なときは、ゼロタッチ登録の画面で「コンテナデバイス」を追加してください。', 'Devices of the lightweight simulator only simulate the protocol: there is no OS or shell to log in to. Add a container device on the Zero-touch onboarding page instead.')} <a href="#/onboarding">${tr('ゼロタッチ登録へ →', 'Zero-touch onboarding →')}</a>`
          : d.role === 'virtual'
            ? tr('ゲートウェイ配下の機器（仮想デバイス）には直接ログインできません。親のゲートウェイを選んでください。', 'Devices behind a gateway have no agent of their own: open the gateway instead.')
            : isFctl() ? tr('このデバイスは flightctl の管理対象になっていません。登録申請が承認されるまでお待ちください。', 'This device is not managed by flightctl yet: wait until its enrollment request is approved.')
              : tr('このデバイスの接続先アドレスがまだ届いていません。デバイスが最初の状態報告を送ると接続できるようになります。', 'The device has not reported its address yet: it becomes reachable after its first status report.');
      return html`${head}<rh-alert state="warning"><h3 slot="header">${tr('このデバイスには接続できません', 'Not available')}</h3><p>${why}</p></rh-alert>`;
    }
    const mine = deps.filter(d => d.clientId === id);
    const term = () => document.querySelector('margo-terminal');
    const run = x => term()?.run(`# ── ${x.label}`, x.cmd);
    // deep link from a deployment: run its first check once
    const focus = mine.find(d => d.id === dep);
    if (focus && autoRan !== focus.id + id) { autoRan = focus.id + id; queueMicrotask(() => term()?.run(...depChecks(focus).flatMap(x => [`# ── ${x.label}`, x.cmd]))); }
    const st = session.status;
    return html`
      <nav class="breadcrumb"><a href="#/terminal">${tr('ターミナル', 'Terminal')}</a><span class="sep">›</span>${id}</nav>
      <div class="page-header"><div class="grow"><h1>${id} ${tr('のターミナル', 'terminal')}</h1>
        <div class="row">
          ${st === 'connected' ? html`<rh-tag color="green" compact>${tr('接続中', 'Connected')}</rh-tag>`
            : st === 'connecting' ? html`<rh-tag color="blue" compact>${tr('接続しています…', 'Connecting…')}</rh-tag>`
            : st === 'error' ? html`<rh-tag color="red" compact>${tr('接続エラー', 'Error')}</rh-tag>`
            : html`<rh-tag compact>${tr('切断', 'Closed')}</rh-tag>`}
          <span class="small muted">${isFctl() ? html`${tr('ユーザー flightctl-console（sudo 可）でログインします', 'Logs in as flightctl-console (sudo allowed)')} · flightctl device <span class="mono">${c.flightctlDevice.slice(0, 12)}…</span>`
            : html`${tr('ユーザー margo（sudo 可）で SSH ログインします', 'Logs in over SSH as margo (sudo allowed)')} · <span class="mono">${c.address || c.host?.address}</span>`}</span></div></div>
        <div class="row">
          <div class="seg">${real.map(x => html`<button type="button" class=${x.clientId === id ? 'on' : ''} @click=${() => go('#/terminal/' + x.clientId)}>${x.clientId}</button>`)}</div>
          <rh-button variant="secondary" icon="refresh" icon-set="ui" @click=${() => term()?.connect()}>${tr('再接続', 'Reconnect')}</rh-button>
          <rh-button variant="link" @click=${() => go('#/devices/' + id)}>${tr('デバイスの詳細', 'Device details')}</rh-button></div>
      </div>
      <div class="term-layout">
        <div>${keyed(id)}
          <p class="tiny muted" style="margin:6px 2px">${tr('右のボタンを押すとコマンドがターミナルに入力されます。自分で自由に打つこともできます。exit で終了します。', 'Buttons on the right type a command into the shell. You can also type freely; exit ends the session.')}</p></div>
        <aside class="term-side">
          <div class="panel">
            <h4>${icon('cubes')} ${tr('このデバイスのアプリ', 'Apps on this device')}</h4>
            ${!mine.length ? html`<p class="small muted">${tr('いまはありません。アプリカタログからデプロイすると、ここに確認用のコマンドが出ます。', 'None. Deploy one from the catalog to get checks here.')}</p>` : mine.map(d => html`
              <div class="term-dep ${d.id === dep ? 'focus' : ''}">
                <div class="row" style="gap:6px"><b>${d.doc.metadata.name}</b>${stateTag(d.status?.status?.state, { compact: true })}</div>
                <div class="tiny muted">${d.workloadTargetId} · ${profileKeyTag(d.profileKey)}</div>
                <div class="term-cmds">${depChecks(d).map(x => cmdButton(x, run))}</div>
                <a class="tiny" href=${'#/deployments/' + d.id}>${tr('デプロイメントを開く →', 'Open deployment →')}</a>
              </div>`)}
          </div>
          <div class="panel">
            <h4>${icon('server')} ${tr('デバイス全体', 'Whole device')}</h4>
            <div class="term-cmds">${deviceChecks(c).map(x => cmdButton(x, run))}</div>
          </div>
        </aside>
      </div>
      ${note}`;
  },
};

function cmdButton(x, run) {
  return html`<button type="button" class="term-cmd" title=${x.cmd} @click=${() => run(x)}>
    <span class="l">${icon('play')} ${x.label}</span><code>${x.cmd.length > 70 ? x.cmd.slice(0, 68) + '…' : x.cmd}</code></button>`;
}

// One <margo-terminal> per device: re-created only when the device changes.
let termEl = null;
function keyed(id) {
  if (!termEl || termEl.getAttribute('client') !== id) {
    termEl = document.createElement('margo-terminal');
    termEl.setAttribute('client', id);
    session = { status: 'connecting', message: '' };
    termEl.addEventListener('status', e => { session = e.detail; state.rerender(); });
  }
  return termEl;
}
