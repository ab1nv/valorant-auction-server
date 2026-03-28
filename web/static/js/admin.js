// Admin Dashboard JS
let state = null;
const ws = new AuctionWS('admin', 0, getAuthToken());

// Club colors for bid buttons
const clubColors = [
  '#ff4655', '#3b82f6', '#10b981', '#f59e0b',
  '#8b5cf6', '#ec4899', '#06b6d4', '#f97316'
];

ws.on('initial_state', (data) => { state = data; render(); });
ws.on('state_update', (data) => { state = data; render(); });
ws.on('bid_placed', (data) => { state = data; render(); });
ws.on('player_sold', (data) => { state = data; render(); showToast('Player SOLD! 🔨', 'success'); });
ws.on('player_unsold', (data) => { state = data; render(); showToast('Player marked UNSOLD', 'error'); });

function showSection(name) {
  document.querySelectorAll('.section').forEach(s => s.classList.remove('active'));
  document.querySelectorAll('.sidebar-link').forEach(s => s.classList.remove('active'));
  document.getElementById('section-' + name).classList.add('active');
  document.getElementById('nav-' + name).classList.add('active');
}

function render() {
  if (!state) return;
  renderCurrentPlayer();
  renderClubButtons();
  renderClubBalances();
  renderPlayerOrder();
  renderLogs();
  renderEditDropdowns();
  
  // Phase badge
  const badge = document.getElementById('phase-badge');
  badge.textContent = state.phase.toUpperCase();
  badge.className = 'badge';
}

function renderCurrentPlayer() {
  const container = document.getElementById('current-player-content');
  const bidsContainer = document.getElementById('current-bids-list');
  
  // Find current player
  let player = null;
  if (state.current_index >= 0 && state.auction_order && state.current_index < state.auction_order.length) {
    const playerIdx = state.auction_order[state.current_index];
    if (state.players && playerIdx < state.players.length) {
      player = state.players[playerIdx];
    }
  }

  if (!player) {
    container.innerHTML = '<p class="text-muted">No player selected. Click "Next Player" to begin.</p>';
    bidsContainer.innerHTML = '<p class="text-muted text-sm">No bids yet</p>';
    return;
  }

  container.innerHTML = `
    <img class="player-photo large" src="${getPlayerPhotoUrl(player.photo_url)}" alt="${escapeHtml(player.in_game_name)}">
    <div class="player-info">
      <div class="player-name">${escapeHtml(player.real_name)} <span class="status status-${player.status}">${player.status}</span></div>
      <div class="player-ign">${escapeHtml(player.in_game_name)}</div>
      <div class="player-meta">
        <div class="player-meta-item"><div class="player-meta-label">Rank</div><div class="player-meta-value">${escapeHtml(player.rank)}</div></div>
        <div class="player-meta-item"><div class="player-meta-label">Base Price</div><div class="player-meta-value price">${formatPrice(player.base_price)}</div></div>
        <div class="player-meta-item"><div class="player-meta-label">Agent</div><div class="player-meta-value">${escapeHtml(player.agent_type || 'N/A')}</div></div>
        <div class="player-meta-item"><div class="player-meta-label">Age</div><div class="player-meta-value">${player.age || 'N/A'}</div></div>
        <div class="player-meta-item"><div class="player-meta-label">S/N</div><div class="player-meta-value">#${player.serial_number}</div></div>
      </div>
      ${player.achievements ? `<div class="mt-8"><span class="text-sm text-muted">Achievements:</span> <span class="text-sm">${escapeHtml(player.achievements)}</span></div>` : ''}
      ${player.remarks ? `<div class="mt-8"><span class="text-sm text-muted">Remarks:</span> <span class="text-sm">${escapeHtml(player.remarks)}</span></div>` : ''}
      ${player.status === 'sold' ? `<div class="mt-8"><span class="price-large">${formatPrice(player.sold_price)}</span> → ${getClubName(player.sold_to)}</div>` : ''}
    </div>
  `;

  // Render bids
  if (state.current_bids && state.current_bids.length > 0) {
    bidsContainer.innerHTML = state.current_bids.map((bid, i) => `
      <div class="player-mini" style="border-left: 3px solid ${clubColors[(bid.club_id - 1) % clubColors.length]}">
        <div class="player-mini-info">
          <div class="player-mini-name">${escapeHtml(bid.club_name)}</div>
          <div class="player-mini-rank">Bid #${i + 1}</div>
        </div>
        <div class="player-mini-price">${formatPrice(bid.amount)}</div>
      </div>
    `).reverse().join('');
  } else {
    bidsContainer.innerHTML = '<p class="text-muted text-sm">No bids yet</p>';
  }
}

function renderClubButtons() {
  const container = document.getElementById('club-buttons');
  if (!state.clubs) return;
  
  container.innerHTML = state.clubs.map((club, i) => `
    <button class="btn btn-club" style="background:${clubColors[i]}; border-color:${clubColors[i]}; color:#fff;"
            onclick="placeBid(${club.id})">
      ${escapeHtml(club.name)}<br>
      <span style="font-size:11px; opacity:0.8;">Balance: ${formatPrice(club.balance)}</span>
    </button>
  `).join('');
}

function renderClubBalances() {
  const tbody = document.getElementById('club-balances');
  if (!state.clubs) return;
  
  tbody.innerHTML = state.clubs.map((club, i) => `
    <tr>
      <td><span style="color:${clubColors[i]}; font-weight:600;">● </span>${escapeHtml(club.name)}</td>
      <td class="mono">${formatPrice(club.balance)}</td>
      <td>${club.players ? club.players.length : 0}</td>
    </tr>
  `).join('');
}

function renderPlayerOrder() {
  const container = document.getElementById('player-order-list');
  if (!state.players) return;

  const pending = state.players.filter(p => p.status === 'pending' || p.status === 'bidding');
  if (pending.length === 0) {
    container.innerHTML = '<p class="text-muted text-sm">No pending players</p>';
    return;
  }

  container.innerHTML = pending.map(p => `
    <div class="player-mini" draggable="true" data-sn="${p.serial_number}">
      <span class="drag-handle">⠿</span>
      <img class="player-mini-photo" src="${getPlayerPhotoUrl(p.photo_url)}" alt="">
      <div class="player-mini-info">
        <div class="player-mini-name">${escapeHtml(p.in_game_name)}</div>
        <div class="player-mini-rank">${escapeHtml(p.rank)} • ${escapeHtml(p.agent_type || 'N/A')}</div>
      </div>
      <div class="player-mini-price">${formatPrice(p.base_price)}</div>
    </div>
  `).join('');

  // Enable drag and drop
  enableDragSort(container);
}

function renderLogs() {
  const container = document.getElementById('logs-container');
  if (!state.logs) return;

  container.innerHTML = state.logs.slice().reverse().map(log => {
    const time = new Date(log.timestamp).toLocaleTimeString();
    return `<div class="log-entry log-${log.type}"><span class="log-time">[${time}]</span>${escapeHtml(log.message)}</div>`;
  }).join('');
}

function renderEditDropdowns() {
  if (!state.clubs) return;
  const selects = ['edit-balance-club', 'edit-sold-club'];
  for (const id of selects) {
    const el = document.getElementById(id);
    if (el && el.children.length === 0) {
      el.innerHTML = state.clubs.map(c => `<option value="${c.id}">${escapeHtml(c.name)}</option>`).join('');
    }
  }
}

function getClubName(clubId) {
  if (!state || !state.clubs) return 'Unknown';
  const club = state.clubs.find(c => c.id === clubId);
  return club ? club.name : 'Unknown';
}

// Actions
async function nextPlayer() {
  try {
    await apiCall('/api/next-player');
    showToast('Next player loaded', 'success');
  } catch (e) { showToast(e.message, 'error'); }
}

async function placeBid(clubId) {
  try {
    await apiCall('/api/bid', 'POST', { club_id: clubId });
  } catch (e) { showToast(e.message, 'error'); }
}

async function markUnsold() {
  try {
    await apiCall('/api/mark-unsold');
  } catch (e) { showToast(e.message, 'error'); }
}

async function sellPlayer() {
  try {
    await apiCall('/api/sell-player');
  } catch (e) { showToast(e.message, 'error'); }
}

async function reverseBid() {
  try {
    await apiCall('/api/reverse-bid');
    showToast('Last bid reversed', 'info');
  } catch (e) { showToast(e.message, 'error'); }
}

async function editBalance() {
  const clubId = parseInt(document.getElementById('edit-balance-club').value);
  const balance = parseInt(document.getElementById('edit-balance-amount').value);
  try {
    await apiCall('/api/edit-balance', 'POST', { club_id: clubId, balance });
    showToast('Balance updated', 'success');
  } catch (e) { showToast(e.message, 'error'); }
}

async function editSoldTo() {
  const playerSN = parseInt(document.getElementById('edit-sold-player').value);
  const newClubId = parseInt(document.getElementById('edit-sold-club').value);
  try {
    await apiCall('/api/edit-sold', 'POST', { player_sn: playerSN, new_club_id: newClubId });
    showToast('Sold-to updated', 'success');
  } catch (e) { showToast(e.message, 'error'); }
}

async function editPrice() {
  const playerSN = parseInt(document.getElementById('edit-price-player').value);
  const newPrice = parseInt(document.getElementById('edit-price-amount').value);
  try {
    await apiCall('/api/edit-price', 'POST', { player_sn: playerSN, new_price: newPrice });
    showToast('Price updated', 'success');
  } catch (e) { showToast(e.message, 'error'); }
}

async function saveOrder() {
  const items = document.querySelectorAll('#player-order-list .player-mini');
  const order = Array.from(items).map(el => parseInt(el.dataset.sn));
  try {
    await apiCall('/api/reorder', 'POST', { order });
    showToast('Order saved', 'success');
  } catch (e) { showToast(e.message, 'error'); }
}

// Drag and drop sort
function enableDragSort(container) {
  let dragEl = null;
  container.addEventListener('dragstart', (e) => {
    dragEl = e.target.closest('.player-mini');
    if (dragEl) {
      dragEl.style.opacity = '0.4';
      e.dataTransfer.effectAllowed = 'move';
    }
  });
  container.addEventListener('dragend', () => {
    if (dragEl) dragEl.style.opacity = '1';
    dragEl = null;
  });
  container.addEventListener('dragover', (e) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    const target = e.target.closest('.player-mini');
    if (target && target !== dragEl) {
      const rect = target.getBoundingClientRect();
      const mid = rect.top + rect.height / 2;
      if (e.clientY < mid) {
        container.insertBefore(dragEl, target);
      } else {
        container.insertBefore(dragEl, target.nextSibling);
      }
    }
  });
}
