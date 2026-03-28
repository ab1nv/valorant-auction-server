// WebSocket client with auto-reconnect
class AuctionWS {
  constructor(role, clubId, token) {
    this.role = role;
    this.clubId = clubId || 0;
    this.token = token;
    this.ws = null;
    this.handlers = {};
    this.reconnectDelay = 1000;
    this.maxReconnectDelay = 30000;
    this.statusEl = null;
    this.connect();
  }

  connect() {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const url = `${proto}//${location.host}/ws?role=${this.role}&club_id=${this.clubId}&token=${this.token}`;
    
    this.ws = new WebSocket(url);

    this.ws.onopen = () => {
      console.log('[WS] Connected');
      this.reconnectDelay = 1000;
      this.updateStatus(true);
    };

    this.ws.onmessage = (event) => {
      const messages = event.data.split('\n');
      for (const msg of messages) {
        if (!msg.trim()) continue;
        try {
          const data = JSON.parse(msg);
          this.dispatch(data.type, data.data);
        } catch (e) {
          console.error('[WS] Parse error:', e);
        }
      }
    };

    this.ws.onclose = (event) => {
      console.log('[WS] Disconnected:', event.code, event.reason);
      this.updateStatus(false);
      
      if (event.reason === 'session_revoked') {
        alert('Your session has been revoked. Please log in again.');
        window.location.href = '/login/' + this.role;
        return;
      }

      setTimeout(() => {
        this.reconnectDelay = Math.min(this.reconnectDelay * 1.5, this.maxReconnectDelay);
        this.connect();
      }, this.reconnectDelay);
    };

    this.ws.onerror = () => {
      this.updateStatus(false);
    };
  }

  on(type, handler) {
    if (!this.handlers[type]) this.handlers[type] = [];
    this.handlers[type].push(handler);
  }

  dispatch(type, data) {
    const handlers = this.handlers[type] || [];
    for (const h of handlers) h(data);
    const all = this.handlers['*'] || [];
    for (const h of all) h(type, data);
  }

  send(type, data) {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify({ type, data }));
    }
  }

  updateStatus(connected) {
    if (!this.statusEl) {
      this.statusEl = document.getElementById('ws-status');
    }
    if (this.statusEl) {
      this.statusEl.className = 'connection-status ' + (connected ? 'ws-connected' : 'ws-disconnected');
      this.statusEl.innerHTML = `<span class="dot"></span>${connected ? 'Live' : 'Reconnecting...'}`;
    }
  }
}

// Get auth token from cookie OR localStorage (fallback for tunnel)
function getAuthToken() {
  // Try cookie first
  const cookies = document.cookie.split(';');
  for (const c of cookies) {
    const [key, val] = c.trim().split('=');
    if (key === 'auth_token' && val) return val;
  }
  // Fallback to localStorage
  return localStorage.getItem('auth_token') || '';
}

function getCookie(name) {
  const cookies = document.cookie.split(';');
  for (const c of cookies) {
    const [key, val] = c.trim().split('=');
    if (key === name) return val;
  }
  return '';
}

async function apiCall(endpoint, method = 'POST', body = null) {
  const token = getAuthToken();
  // Append token as query param (fallback if extensions strip headers)
  const sep = endpoint.includes('?') ? '&' : '?';
  const url = token ? endpoint + sep + 'token=' + encodeURIComponent(token) : endpoint;
  
  const opts = {
    method,
    headers: {
      'X-Auth-Token': token,
    },
    credentials: 'include',
  };
  if (body && !(body instanceof FormData)) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  } else if (body instanceof FormData) {
    opts.body = body;
  }
  
  const res = await fetch(url, opts);
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || 'Request failed');
  }
  return data;
}

function formatPrice(amount) {
  if (amount === 0) return 'Free';
  return '₹' + amount.toLocaleString('en-IN');
}

function formatTime(seconds) {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = Math.floor(seconds % 60);
  if (h > 0) return `${h}h ${m}m ${s}s`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

function showToast(message, type = 'info') {
  let container = document.querySelector('.toast-container');
  if (!container) {
    container = document.createElement('div');
    container.className = 'toast-container';
    document.body.appendChild(container);
  }
  
  const toast = document.createElement('div');
  toast.className = `toast toast-${type}`;
  toast.textContent = message;
  container.appendChild(toast);
  
  setTimeout(() => toast.remove(), 3000);
}

function escapeHtml(str) {
  const div = document.createElement('div');
  div.textContent = str || '';
  return div.innerHTML;
}

function getPlayerPhotoUrl(photoUrl) {
  if (!photoUrl) return 'data:image/svg+xml,' + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect fill="%231a1a25" width="100" height="100"/><text fill="%23555" font-size="40" x="50" y="60" text-anchor="middle">?</text></svg>');
  if (photoUrl.startsWith('http')) return photoUrl;
  return '/' + photoUrl;
}
