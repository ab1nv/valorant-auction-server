// Super Admin Dashboard JS
let state = null;
const ws = new AuctionWS('super_admin', 0, getAuthToken());

const clubColors = [
  '#ff4655', '#3b82f6', '#10b981', '#f59e0b',
  '#8b5cf6', '#ec4899', '#06b6d4', '#f97316'
];

ws.on('initial_state', (data) => { state = data; render(); });
ws.on('state_update', (data) => { state = data; render(); });
ws.on('bid_placed', (data) => { state = data; render(); });
ws.on('player_sold', (data) => { state = data; render(); });
ws.on('player_unsold', (data) => { state = data; render(); });

function showSection(name) {
  document.querySelectorAll('.section').forEach(s => s.classList.remove('active'));
  document.querySelectorAll('.sidebar-link').forEach(s => s.classList.remove('active'));
  document.getElementById('section-' + name).classList.add('active');
  document.getElementById('nav-' + name).classList.add('active');
}

function render() {
  if (!state) return;
  renderPlayerList();
  renderSessions();
  renderClubButtons();
  renderEditDropdowns();
  renderLogs();
  document.getElementById('player-count').textContent = state.players ? state.players.length : 0;
}

function renderPlayerList() {
  const container = document.getElementById('player-list');
  if (!state.players || state.players.length === 0) {
    container.innerHTML = '<p class="text-muted">No players added yet. Use "Add Player" to get started.</p>';
    return;
  }

  const search = (document.getElementById('player-search').value || '').toLowerCase();
  const filtered = state.players.filter(p => {
    if (!search) return true;
    return (p.real_name || '').toLowerCase().includes(search) ||
           (p.in_game_name || '').toLowerCase().includes(search) ||
           (p.rank || '').toLowerCase().includes(search) ||
           (p.agent_type || '').toLowerCase().includes(search);
  });

  container.innerHTML = filtered.map(p => `
    <div class="player-mini" draggable="true" data-sn="${p.serial_number}">
      <span class="drag-handle">⠿</span>
      <img class="player-mini-photo" src="${getPlayerPhotoUrl(p.photo_url)}" alt="">
      <div class="player-mini-info">
        <div class="player-mini-name">${escapeHtml(p.in_game_name)} <span class="status status-${p.status}">${p.status}</span></div>
        <div class="player-mini-rank">${escapeHtml(p.real_name)} • ${escapeHtml(p.rank)} • ${escapeHtml(p.agent_type || 'N/A')}</div>
      </div>
      <div class="player-mini-price">${formatPrice(p.base_price)}</div>
      <button class="btn btn-sm" onclick="event.stopPropagation(); editPlayer(${p.serial_number})">✏️</button>
      <button class="btn btn-sm btn-danger" onclick="event.stopPropagation(); removePlayer(${p.serial_number})">🗑</button>
    </div>
  `).join('');

  enableDragSort(container);
}

function filterPlayers() { renderPlayerList(); }

async function reloadPlayersFromDisk() {
  if (!confirm('Discard all existing players and reload directly from assets/data/players.json?')) return;
  try {
    await apiCall('/api/players/reload', 'POST');
    showToast('Players reloaded from disk!', 'success');
  } catch (err) {
    showToast('Failed to reload players: ' + err.message, 'error');
  }
}

async function addPlayer(e) {
  e.preventDefault();
  const form = document.getElementById('add-player-form');
  const fd = new FormData(form);
  
  if (!fd.get('real_name') || !fd.get('in_game_name') || !fd.get('rank')) {
    showToast('Please fill in Real Name, In-Game Name, and Rank', 'error');
    return;
  }
  
  const btn = form.querySelector('button[type="submit"]');
  const origText = btn.textContent;
  btn.disabled = true;
  btn.textContent = 'Adding...';
  
  try {
    await apiCall('/api/players', 'POST', fd);
    showToast('Player "' + fd.get('in_game_name') + '" added!', 'success');
    form.reset();
    showSection('manage');
  } catch (err) {
    showToast(err.message, 'error');
  } finally {
    btn.disabled = false;
    btn.textContent = origText;
  }
}

function editPlayer(sn) {
  const player = state.players.find(p => p.serial_number === sn);
  if (!player) return;
  
  document.getElementById('edit-sn').value = sn;
  document.getElementById('edit-real-name').value = player.real_name || '';
  document.getElementById('edit-ign').value = player.in_game_name || '';
  document.getElementById('edit-age').value = player.age || '';
  document.getElementById('edit-rank').value = player.rank || 'Iron';
  document.getElementById('edit-agent').value = player.agent_type || 'Duelist';
  document.getElementById('edit-achievements').value = player.achievements || '';
  document.getElementById('edit-remarks').value = player.remarks || '';
  
  document.getElementById('edit-modal').classList.add('active');
}

function closeEditModal() {
  document.getElementById('edit-modal').classList.remove('active');
}

async function savePlayerEdit(e) {
  e.preventDefault();
  const sn = parseInt(document.getElementById('edit-sn').value);
  const data = {
    real_name: document.getElementById('edit-real-name').value,
    in_game_name: document.getElementById('edit-ign').value,
    age: parseInt(document.getElementById('edit-age').value) || 0,
    rank: document.getElementById('edit-rank').value,
    agent_type: document.getElementById('edit-agent').value,
    achievements: document.getElementById('edit-achievements').value,
    remarks: document.getElementById('edit-remarks').value,
  };
  
  try {
    await apiCall(`/api/players/${sn}`, 'PUT', data);
    showToast('Player updated', 'success');
    closeEditModal();
  } catch (e) {
    showToast(e.message, 'error');
  }
}

async function removePlayer(sn) {
  if (!confirm('Remove this player?')) return;
  try {
    await apiCall(`/api/players/${sn}`, 'DELETE');
    showToast('Player removed', 'success');
  } catch (e) {
    showToast(e.message, 'error');
  }
}

function renderSessions() {
  const tbody = document.getElementById('sessions-table');
  if (!state.bidder_sessions) {
    tbody.innerHTML = '<tr><td colspan="5" class="text-muted">No active sessions</td></tr>';
    return;
  }

  const clubs = state.clubs || [];
  let rows = '';
  for (const club of clubs) {
    const session = state.bidder_sessions[club.id];
    if (session) {
      const connTime = new Date(session.connected_at).toLocaleTimeString();
      rows += `<tr>
        <td style="font-weight:600">${escapeHtml(club.name)}</td>
        <td class="mono text-sm">${escapeHtml(session.ip)}</td>
        <td>${connTime}</td>
        <td class="text-sm">${escapeHtml((session.user_agent || '').substring(0, 40))}...</td>
        <td><button class="btn btn-sm btn-danger" onclick="revokeSession(${club.id})">Revoke</button></td>
      </tr>`;
    } else {
      rows += `<tr>
        <td>${escapeHtml(club.name)}</td>
        <td class="text-muted" colspan="3">Not connected</td>
        <td></td>
      </tr>`;
    }
  }
  tbody.innerHTML = rows;
}

async function revokeSession(clubId) {
  try {
    await apiCall('/api/revoke-session', 'POST', { club_id: clubId });
    showToast('Session revoked', 'success');
  } catch (e) { showToast(e.message, 'error'); }
}

// Snapshot management
async function loadSnapshots() {
  try {
    const checkpoints = await apiCall('/api/snapshots', 'GET');
    const container = document.getElementById('snapshot-list');
    if (!container) return;
    
    if (!checkpoints || checkpoints.length === 0) {
      container.innerHTML = '<p class="text-muted">No snapshots available yet. Snapshots are created every 2 minutes.</p>';
      return;
    }

    container.innerHTML = checkpoints.map(cp => {
      const time = new Date(cp.timestamp).toLocaleString();
      return `<div class="player-mini" style="cursor:pointer;" onclick="restoreSnapshot(${cp.index})">
        <div class="player-mini-info">
          <div class="player-mini-name">Snapshot #${cp.index + 1}</div>
          <div class="player-mini-rank">${time}</div>
        </div>
        <button class="btn btn-sm btn-warning" onclick="event.stopPropagation(); restoreSnapshot(${cp.index})">Restore</button>
      </div>`;
    }).join('');
  } catch (e) {
    showToast('Failed to load snapshots: ' + e.message, 'error');
  }
}

async function restoreSnapshot(index) {
  if (!confirm(`Restore snapshot #${index + 1}? This will REPLACE all current auction data.`)) return;
  try {
    await apiCall('/api/snapshot/restore', 'POST', { index });
    showToast('Snapshot restored!', 'success');
  } catch (e) {
    showToast(e.message, 'error');
  }
}

// Load snapshots when switching to snapshot section
const origShowSection = showSection;
showSection = function(name) {
  origShowSection(name);
  if (name === 'snapshot') loadSnapshots();
};

function renderClubButtons() {
  const container = document.getElementById('sa-club-buttons');
  if (!container || !state.clubs) return;
  container.innerHTML = state.clubs.map((club, i) => `
    <button class="btn btn-club" style="background:${clubColors[i]}; border-color:${clubColors[i]}; color:#fff;"
            onclick="placeBid(${club.id})">
      ${escapeHtml(club.name)}<br><span style="font-size:11px;opacity:0.8;">${formatPrice(club.balance)}</span>
    </button>
  `).join('');
}

function renderEditDropdowns() {
  if (!state.clubs) return;
  ['sa-edit-balance-club', 'sa-edit-sold-club'].forEach(id => {
    const el = document.getElementById(id);
    if (el && el.children.length === 0) {
      el.innerHTML = state.clubs.map(c => `<option value="${c.id}">${escapeHtml(c.name)}</option>`).join('');
    }
  });
}

function renderLogs() {
  const container = document.getElementById('sa-logs-container');
  if (!container || !state.logs) return;
  container.innerHTML = state.logs.slice().reverse().map(log => {
    const time = new Date(log.timestamp).toLocaleTimeString();
    return `<div class="log-entry log-${log.type}"><span class="log-time">[${time}]</span>${escapeHtml(log.message)}</div>`;
  }).join('');
}

// Admin power actions
async function nextPlayer() {
  try { await apiCall('/api/next-player'); showToast('Next player', 'success'); } catch (e) { showToast(e.message, 'error'); }
}
async function placeBid(clubId) {
  try { await apiCall('/api/bid', 'POST', { club_id: clubId }); } catch (e) { showToast(e.message, 'error'); }
}
async function markUnsold() {
  try { await apiCall('/api/mark-unsold'); } catch (e) { showToast(e.message, 'error'); }
}
async function sellPlayer() {
  try { await apiCall('/api/sell-player'); } catch (e) { showToast(e.message, 'error'); }
}
async function reverseBid() {
  try { await apiCall('/api/reverse-bid'); showToast('Reversed', 'info'); } catch (e) { showToast(e.message, 'error'); }
}
async function saEditBalance() {
  const clubId = parseInt(document.getElementById('sa-edit-balance-club').value);
  const balance = parseInt(document.getElementById('sa-edit-balance-amount').value);
  try { await apiCall('/api/edit-balance', 'POST', { club_id: clubId, balance }); showToast('Updated', 'success'); } catch (e) { showToast(e.message, 'error'); }
}
async function saEditSoldTo() {
  const playerSN = parseInt(document.getElementById('sa-edit-sold-player').value);
  const newClubId = parseInt(document.getElementById('sa-edit-sold-club').value);
  try { await apiCall('/api/edit-sold', 'POST', { player_sn: playerSN, new_club_id: newClubId }); showToast('Updated', 'success'); } catch (e) { showToast(e.message, 'error'); }
}

function enableDragSort(container) {
  let dragEl = null;
  container.addEventListener('dragstart', (e) => {
    dragEl = e.target.closest('.player-mini');
    if (dragEl) dragEl.style.opacity = '0.4';
  });
  container.addEventListener('dragend', () => {
    if (dragEl) dragEl.style.opacity = '1';
    dragEl = null;
  });
  container.addEventListener('dragover', (e) => {
    e.preventDefault();
    const target = e.target.closest('.player-mini');
    if (target && target !== dragEl) {
      const rect = target.getBoundingClientRect();
      if (e.clientY < rect.top + rect.height / 2) {
        container.insertBefore(dragEl, target);
      } else {
        container.insertBefore(dragEl, target.nextSibling);
      }
    }
  });
  container.addEventListener('drop', async () => {
    const items = container.querySelectorAll('.player-mini');
    const order = Array.from(items).map(el => parseInt(el.dataset.sn));
    try { await apiCall('/api/reorder', 'POST', { order }); } catch (e) { showToast(e.message, 'error'); }
  });
}
