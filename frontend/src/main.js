import './style.css';

const power = document.getElementById('power');
const stateWord = document.getElementById('state-word');
const statIp = document.getElementById('stat-ip');
const statHs = document.getElementById('stat-hs');
const hsDot = document.getElementById('hs-dot');
const statTx = document.getElementById('stat-tx');
const modeFull = document.getElementById('mode-full');
const modeSplit = document.getElementById('mode-split');
const toast = document.getElementById('toast');
const svcBtn = document.getElementById('svc-btn');

let busy = false;
let connected = false;
let toastTimer = null;

function showError(msg) {
  if (!msg) return;
  toast.textContent = msg;
  toast.classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => toast.classList.remove('show'), 5000);
}

function fmtBytes(n) {
  if (!n) return '0';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return n.toFixed(n >= 100 || i === 0 ? 0 : 1) + ' ' + units[i];
}

function fmtAge(sec) {
  if (sec < 0) return 'no handshake';
  if (sec < 5) return 'just now';
  if (sec < 120) return sec + 's ago';
  if (sec < 7200) return Math.floor(sec / 60) + 'm ago';
  return Math.floor(sec / 3600) + 'h ago';
}

function render(s) {
  connected = s.connected;
  power.classList.toggle('on', s.connected);
  power.setAttribute('aria-label', s.connected ? 'Disconnect' : 'Connect');
  if (!busy) {
    stateWord.textContent = s.connected ? 'Protected' : 'Tap to connect';
    stateWord.classList.toggle('on', s.connected);
  }
  statIp.textContent = s.publicIP || '—';
  if (s.connected) {
    statHs.textContent = fmtAge(s.handshakeAge);
    hsDot.className = 'dot ' + (s.handshakeAge >= 0 && s.handshakeAge < 180 ? 'fresh' : 'stale');
    statTx.textContent = fmtBytes(s.rxBytes) + ' ↓ ' + fmtBytes(s.txBytes) + ' ↑';
  } else {
    statHs.textContent = 'off';
    hsDot.className = 'dot';
    statTx.textContent = '—';
  }
  for (const id of ['us', 'ams']) {
    const selected = s.tunnel === 'paw-' + id;
    const row = document.getElementById('server-' + id);
    row.classList.toggle('active', selected);
    row.setAttribute('aria-pressed', String(selected));
    row.disabled = s.connected && !selected;
    document.getElementById(id + '-badge').classList.toggle('on', selected && s.connected);
    if (selected && s.endpoint) document.getElementById(id + '-endpoint').textContent = s.endpoint.split(':')[0];
  }
  modeSplit.disabled = s.tunnel === 'paw-ams';
  modeFull.disabled = s.tunnel === 'paw-ams';
  modeFull.classList.toggle('sel', s.mode === 'full');
  modeSplit.classList.toggle('sel', s.mode === 'split');
  svcBtn.classList.toggle('hidden', s.serviceInstalled);
  if (!s.hasConfig && s.serviceInstalled) stateWord.textContent = 'Missing ' + s.tunnel + '.conf';
}

async function refresh() {
  try { render(await window.go.main.App.GetStatus()); } catch (e) { /* backend not ready yet */ }
}

function setBusy(word) {
  busy = true;
  power.classList.add('busy');
  stateWord.textContent = word;
}

function clearBusy() {
  busy = false;
  power.classList.remove('busy');
}

power.addEventListener('click', async () => {
  if (busy) return;
  setBusy(connected ? 'Disconnecting' : 'Connecting');
  try {
    const err = connected ? await window.go.main.App.Disconnect() : await window.go.main.App.Connect();
    showError(err);
  } finally {
    clearBusy();
    refresh();
  }
});

async function switchMode(mode) {
  if (busy) return;
  setBusy('Applying');
  try {
    showError(await window.go.main.App.SetMode(mode));
  } finally {
    clearBusy();
    refresh();
  }
}
for (const id of ['us', 'ams']) {
  document.getElementById('server-' + id).addEventListener('click', async () => {
    if (busy || connected) return;
    setBusy('Selecting');
    try { showError(await window.go.main.App.SelectServer('paw-' + id)); }
    finally { clearBusy(); await refresh(); }
  });
}
modeFull.addEventListener('click', () => switchMode('full'));
modeSplit.addEventListener('click', () => switchMode('split'));

let svcSetupTried = false;

async function setupService() {
  svcBtn.disabled = true;
  svcBtn.textContent = 'Waiting for approval…';
  showError(await window.go.main.App.EnableService());
  // Poll until the service pipe appears (UAC consent + service start).
  let tries = 0;
  const wait = setInterval(async () => {
    const s = await window.go.main.App.GetStatus();
    if (s.serviceInstalled || ++tries > 30) {
      clearInterval(wait);
      svcBtn.disabled = false;
      svcBtn.textContent = 'Enable background service';
      render(s);
    }
  }, 1000);
}

svcBtn.addEventListener('click', setupService);

// First-launch parity with the original app: if the manager service is
// missing, trigger the one-time elevated setup immediately instead of
// waiting for a button press. The button stays as the retry path if the
// UAC consent is declined.
async function firstRun() {
  const s = await window.go.main.App.GetStatus();
  render(s);
  if (!s.serviceInstalled && !svcSetupTried) {
    svcSetupTried = true;
    setupService();
  }
}
firstRun();

refresh();
setInterval(refresh, 2000);
