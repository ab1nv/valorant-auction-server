// Bidder Dashboard JS
let state = null;

// Get club ID from URL path /bidder/X
const pathParts = window.location.pathname.split('/');
const clubId = parseInt(pathParts[pathParts.length - 1]) || 1;

const ws = new AuctionWS('bidder', clubId, getAuthToken());

ws.on('initial_state', (data) => { state = data; render(); });
ws.on('state_update', (data) => { state = data; render(); });
ws.on('bid_placed', (data) => { state = data; render(); });
ws.on('player_sold', (data) => { state = data; render(); showToast('Player SOLD! 🔨', 'success'); });
ws.on('player_unsold', (data) => { state = data; render(); showToast('Player UNSOLD', 'info'); });

// Load notes from localStorage
document.addEventListener('DOMContentLoaded', () => {
  const notes = localStorage.getItem('bidder_notes_' + clubId);
  if (notes) document.getElementById('bidder-notes').value = notes;
  loadGuide();
});

function showSection(name) {
  document.querySelectorAll('.section').forEach(s => s.classList.remove('active'));
  document.querySelectorAll('.sidebar-link').forEach(s => s.classList.remove('active'));
  document.getElementById('section-' + name).classList.add('active');
  document.getElementById('nav-' + name).classList.add('active');
}

function render() {
  if (!state) return;

  // Club name
  document.getElementById('club-name-label').textContent = state.my_club ? state.my_club.name : 'Bidder';
  
  // Phase
  document.getElementById('bidder-phase').textContent = (state.phase || 'WAITING').toUpperCase();
  
  // Balance
  document.getElementById('bidder-balance').textContent = formatPrice(state.my_club ? state.my_club.balance : 0);
  
  // Progress
  document.getElementById('bidder-auctioned').textContent = state.auctioned_count || 0;
  document.getElementById('bidder-total').textContent = state.total_players || 0;

  renderCurrentPlayer();
  renderCurrentBids();
  renderUpcoming();
  renderTeam();
  renderTransactions();
}

function renderCurrentPlayer() {
  const container = document.getElementById('bidder-current-player');
  const player = state.current_player;

  if (!player) {
    container.innerHTML = '<p class="text-muted">Waiting for auction to start...</p>';
    return;
  }

  container.innerHTML = `
    <div class="player-card">
      <img class="player-photo large" src="${getPlayerPhotoUrl(player.photo_url)}" alt="">
      <div class="player-info">
        <div class="player-name">${escapeHtml(player.real_name)} <span class="status status-${player.status}">${player.status}</span></div>
        <div class="player-ign">${escapeHtml(player.in_game_name)}</div>
        <div class="player-meta">
          <div class="player-meta-item"><div class="player-meta-label">Rank</div><div class="player-meta-value">${escapeHtml(player.rank)}</div></div>
          <div class="player-meta-item"><div class="player-meta-label">Base Price</div><div class="player-meta-value price">${formatPrice(player.base_price)}</div></div>
          <div class="player-meta-item"><div class="player-meta-label">Agent</div><div class="player-meta-value">${escapeHtml(player.agent_type || 'N/A')}</div></div>
          <div class="player-meta-item"><div class="player-meta-label">Age</div><div class="player-meta-value">${player.age || 'N/A'}</div></div>
        </div>
        ${player.achievements ? `<div class="mt-8 text-sm">${escapeHtml(player.achievements)}</div>` : ''}
        ${player.status === 'sold' ? `<div class="mt-8 price-large">${formatPrice(player.sold_price)}</div>` : ''}
      </div>
    </div>
  `;
}

function renderCurrentBids() {
  const container = document.getElementById('bidder-current-bids');
  if (!state.current_bids || state.current_bids.length === 0) {
    container.innerHTML = '<p class="text-muted text-sm">No bids yet</p>';
    return;
  }

  container.innerHTML = state.current_bids.slice().reverse().map((bid, i) => `
    <div class="player-mini" style="border-left:3px solid var(--accent)">
      <div class="player-mini-info">
        <div class="player-mini-name">${escapeHtml(bid.club_name)}</div>
      </div>
      <div class="player-mini-price">${formatPrice(bid.amount)}</div>
    </div>
  `).join('');
}

function renderUpcoming() {
  const container = document.getElementById('bidder-upcoming');
  if (!state.next_players || state.next_players.length === 0) {
    container.innerHTML = '<p class="text-muted text-sm">No upcoming players</p>';
    return;
  }

  container.innerHTML = state.next_players.map(p => `
    <div class="player-mini">
      <img class="player-mini-photo" src="${getPlayerPhotoUrl(p.photo_url)}" alt="">
      <div class="player-mini-info">
        <div class="player-mini-name">${escapeHtml(p.in_game_name)}</div>
        <div class="player-mini-rank">${escapeHtml(p.rank)} • ${escapeHtml(p.agent_type || 'N/A')}</div>
      </div>
      <div class="player-mini-price">${formatPrice(p.base_price)}</div>
    </div>
  `).join('');
}

function renderTeam() {
  const container = document.getElementById('bidder-team-list');
  if (!state.my_club || !state.my_club.players || state.my_club.players.length === 0) {
    container.innerHTML = '<p class="text-muted">No players bought yet.</p>';
    return;
  }

  // We need player details — get from current_player or approximate
  container.innerHTML = `
    <div class="card">
      <div class="card-title">Your Roster (${state.my_club.players.length} players)</div>
      <div class="text-sm text-muted mt-8">Player serial numbers: ${state.my_club.players.join(', ')}</div>
    </div>
  `;
}

function renderTransactions() {
  const tbody = document.getElementById('bidder-transactions');
  if (!state.my_club || !state.my_club.players || state.my_club.players.length === 0) {
    tbody.innerHTML = '<tr><td colspan="4" class="text-muted">No transactions yet</td></tr>';
    return;
  }
  tbody.innerHTML = state.my_club.players.map(sn => `
    <tr><td>Player #${sn}</td><td>-</td><td>-</td><td>-</td></tr>
  `).join('');
}

function saveNotes() {
  const notes = document.getElementById('bidder-notes').value;
  localStorage.setItem('bidder_notes_' + clubId, notes);
}

async function loadGuide() {
  try {
    const res = await fetch('/assets/guide.md');
    const text = await res.text();
    // Simple markdown-ish rendering
    const html = text
      .replace(/^### (.+)$/gm, '<h3>$1</h3>')
      .replace(/^## (.+)$/gm, '<h2 style="margin-top:20px;color:var(--accent)">$1</h2>')
      .replace(/^# (.+)$/gm, '<h1 style="color:var(--accent)">$1</h1>')
      .replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
      .replace(/^\- \[ \] (.+)$/gm, '<div>☐ $1</div>')
      .replace(/^\- (.+)$/gm, '<div style="margin-left:16px;">• $1</div>')
      .replace(/\|(.+)\|/g, '<code>$1</code>')
      .replace(/\n\n/g, '<br><br>')
      .replace(/\n/g, '<br>');
    document.getElementById('guide-content').innerHTML = `<div style="line-height:1.8">${html}</div>`;
  } catch (e) {
    document.getElementById('guide-content').innerHTML = '<p class="text-muted">Failed to load guide.</p>';
  }
}
