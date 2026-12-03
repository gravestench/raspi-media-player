const $ = selector => document.querySelector(selector);
const state = { network: null };

function csrfCookie() {
  const entry = document.cookie.split('; ').find(value => value.startsWith('jukebox_csrf='));
  return entry ? decodeURIComponent(entry.slice('jukebox_csrf='.length)) : '';
}

async function api(path, options = {}) {
  const headers = new Headers(options.headers || {});
  if (options.body) headers.set('Content-Type', 'application/json');
  const csrf = csrfCookie();
  if (csrf && !['GET', 'HEAD'].includes(options.method || 'GET')) headers.set('X-CSRF-Token', csrf);
  const response = await fetch(path, { ...options, headers });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(body.error?.message || `Request failed (${response.status})`);
  return body;
}

function showPage(id) {
  for (const page of ['wifi-loading', 'wifi-first-run', 'wifi-login', 'wifi-network']) {
    $(`#${page}`).hidden = page !== id;
  }
}

function actionError(message = '') {
  $('#wifi-action-error').textContent = message;
}

function networkButton(label, onClick) {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'button button-quiet dark-text';
  button.textContent = label;
  button.addEventListener('click', onClick);
  return button;
}

async function loadNetwork() {
  try {
    const value = await api('/api/v1/admin/network');
    state.network = value;
    $('#wifi-status').textContent = value.mode === 'hotspot'
      ? `The Pi is sharing an open network called ${value.hotspot_ssid}.`
      : value.mode === 'client' ? `Connected to ${value.ssid || 'Wi-Fi'}.` : 'The Pi is looking for a saved Wi-Fi network.';
    $('#wifi-address').textContent = `Device: ${value.hostname}.local${value.address ? ` · Address: ${value.address}` : ''}`;

    const saved = $('#wifi-saved');
    saved.replaceChildren();
    for (const profile of value.saved || []) {
      const row = document.createElement('div');
      row.className = 'network-row';
      const name = document.createElement('strong');
      name.textContent = profile.ssid;
      row.append(name, networkButton('Connect', () => connect(profile.ssid)));
      saved.append(row);
    }
    if (!value.saved?.length) saved.textContent = 'No Wi-Fi networks saved yet.';

    const pending = Boolean(value.pending_ssid && value.mode === 'client');
    $('#wifi-pending').hidden = !pending;
    if (pending) $('#wifi-pending-text').textContent = `The Pi joined ${value.pending_ssid}. Confirm that your phone can reach it to keep this connection.`;
  } catch (error) {
    $('#wifi-status').textContent = `Wi-Fi controls are unavailable: ${error.message}`;
    $('#wifi-address').textContent = '';
    $('#wifi-saved').textContent = 'Saved networks are unavailable right now.';
    $('#wifi-pending').hidden = true;
  }
}

function showHandoff(ssid) {
  const hostname = state.network?.hostname || 'jukebox';
  const hotspot = state.network?.hotspot_ssid || 'the Pi hotspot';
  const alternatives = (state.network?.saved || []).map(profile => profile.ssid).filter(name => name !== ssid);
  const box = $('#wifi-handoff');
  box.replaceChildren();
  box.hidden = false;
  const title = document.createElement('strong');
  title.textContent = `Switching the Pi to ${ssid}`;
  const instructions = document.createElement('p');
  instructions.textContent = `Your phone will disconnect from the Pi hotspot. Join ${ssid}, reopen this page, sign in again if asked, and confirm within two minutes.${alternatives.length ? ` If ${ssid} fails, the Pi will try ${alternatives.join(', ')}. Try those networks on your phone and confirm whichever opens this page.` : ''} If no network works or time runs out, reconnect to ${hotspot}.`;
  const address = document.createElement('a');
  address.href = `http://${hostname}.local:8080/wifi-setup.html`;
  address.textContent = `${hostname}.local:8080/wifi-setup.html`;
  const fallback = document.createElement('small');
  fallback.textContent = 'If the Pi hotspot returns, use http://10.42.0.1:8080/wifi-setup.html.';
  box.append(title, instructions, address, fallback);
}

async function connect(ssid) {
  actionError();
  try {
    await api('/api/v1/admin/network/connect', { method: 'POST', body: JSON.stringify({ ssid }) });
    showHandoff(ssid);
  } catch (error) {
    actionError(error.message);
  }
}

$('#wifi-login-form').addEventListener('submit', async event => {
  event.preventDefault();
  const button = event.currentTarget.querySelector('button[type=submit]');
  button.disabled = true;
  $('#wifi-login-error').textContent = '';
  try {
    const result = await api('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username: $('#wifi-login-username').value, password: $('#wifi-login-password').value }),
    });
    $('#wifi-login-password').value = '';
    if (result.status === 'account_creation_required') throw new Error('Use an existing administrator account.');
    if (!result.session?.user?.is_admin) throw new Error('This account is not an administrator. Sign in with an admin account.');
    showPage('wifi-network');
    await loadNetwork();
  } catch (error) {
    $('#wifi-login-error').textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

$('#wifi-network-form').addEventListener('submit', async event => {
  event.preventDefault();
  const button = event.currentTarget.querySelector('button[type=submit]');
  button.disabled = true;
  actionError();
  const ssid = $('#wifi-ssid').value;
  try {
    await api('/api/v1/admin/network', {
      method: 'PUT',
      body: JSON.stringify({ ssid, password: $('#wifi-password').value, hidden: false }),
    });
    $('#wifi-password').value = '';
    await connect(ssid);
  } catch (error) {
    actionError(error.message);
  } finally {
    button.disabled = false;
  }
});

$('#wifi-confirm').addEventListener('click', async () => {
  actionError();
  try {
    await api('/api/v1/admin/network/confirm', { method: 'POST' });
    $('#wifi-handoff').hidden = true;
    await loadNetwork();
    $('#wifi-status').textContent += ' Connection confirmed.';
  } catch (error) {
    actionError(error.message);
  }
});

$('#wifi-scan').addEventListener('click', async () => {
  const found = $('#wifi-found');
  found.textContent = 'Looking for nearby networks…';
  try {
    const value = await api('/api/v1/admin/network/scan');
    found.replaceChildren();
    for (const item of value.networks || []) {
      const button = networkButton(`${item.ssid} · ${item.signal}%${item.security && item.security !== '--' ? ` · ${item.security}` : ''}`, () => {
        $('#wifi-ssid').value = item.ssid;
        $('#wifi-password').focus();
      });
      button.classList.add('network-choice');
      found.append(button);
    }
    if (!value.networks?.length) found.textContent = 'No networks found. Type the name above.';
  } catch {
    found.textContent = 'Scanning is unavailable right now. Type the network name above.';
  }
});

async function boot() {
  try {
    const setup = await api('/api/v1/setup/status');
    if (!setup.installed) {
      showPage('wifi-first-run');
      return;
    }
    const session = await api('/api/v1/auth/session');
    if (!session.authenticated || !session.session?.user?.is_admin) {
      showPage('wifi-login');
      return;
    }
    showPage('wifi-network');
    await loadNetwork();
  } catch (error) {
    $('#wifi-loading').textContent = `The Pi is unavailable: ${error.message}`;
  }
}

boot();
