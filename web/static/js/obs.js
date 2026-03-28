// OBS HUD — Scene rendering and animation orchestration
let state = null;
let currentScene = 'none';
let prevScene = 'none';
let timeElapsed = 0;
let timeInterval = null;

// Connect as OBS (no auth required)
const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
const wsUrl = `${proto}//${location.host}/ws?role=obs&club_id=0&token=`;
let obsWs = null;

function connectWS() {
  obsWs = new WebSocket(wsUrl);
  obsWs.onopen = () => console.log('[OBS-WS] Connected');
  obsWs.onmessage = (event) => {
    const messages = event.data.split('\n');
    for (const msg of messages) {
      if (!msg.trim()) continue;
      try {
        const data = JSON.parse(msg);
        handleMessage(data.type, data.data);
      } catch (e) {}
    }
  };
  obsWs.onclose = () => {
    setTimeout(connectWS, 2000);
  };
}
connectWS();

function handleMessage(type, data) {
  state = data;
  
  if (state.play_sound === 'hammer') {
    playHammer();
  }

  // Update time
  if (state.elapsed_time) {
    timeElapsed = state.elapsed_time;
    if (!timeInterval) {
      timeInterval = setInterval(() => {
        timeElapsed++;
        updateTimeDisplay();
      }, 1000);
    }
  }

  // Scene transition
  const newScene = state.hud ? state.hud.scene : 'none';
  if (newScene !== currentScene) {
    transitionScene(currentScene, newScene);
  } else {
    updateScene();
  }
}

function transitionScene(from, to) {
  // Exit current scene
  const fromEl = document.getElementById('scene-' + from);
  const toEl = document.getElementById('scene-' + to);

  if (fromEl) {
    fromEl.classList.remove('active');
    fromEl.classList.add('exiting');
    setTimeout(() => {
      fromEl.classList.remove('exiting');
      fromEl.style.display = 'none';
    }, 400);
  }

  prevScene = currentScene;
  currentScene = to;

  // Enter new scene after exit
  setTimeout(() => {
    if (toEl) {
      toEl.style.display = 'block';
      // Force reflow
      toEl.offsetHeight;
      toEl.classList.add('active');
    }
    updateScene();
  }, from === 'none' ? 50 : 420);
}

function updateScene() {
  if (!state) return;

  switch (currentScene) {
    case 'balance_check':
      renderBalanceCheck();
      break;
    case 'bidding_mode':
      renderBiddingMode();
      break;
    case 'player_view':
      renderPlayerView();
      break;
    case 'team_check':
      renderTeamCheck();
      break;
    case 'intermission':
      renderIntermission();
      break;
  }
}

function getPhotoUrl(url) {
  if (!url) return '';
  if (url.startsWith('http')) return url;
  return '/' + url;
}

// ── Balance Check ──
function renderBalanceCheck() {
  if (!state.clubs) return;

  // Sort by balance descending
  const sorted = [...state.clubs].sort((a, b) => b.balance - a.balance);

  document.getElementById('balance-tbody').innerHTML = sorted.map((club, i) => `
    <tr class="balance-row">
      <td>${i + 1}</td>
      <td>
        <div class="club-name">
          <img class="club-logo" src="${getPhotoUrl(club.logo)}" alt="" onerror="this.style.display='none'">
          <span>${esc(club.name)}</span>
        </div>
      </td>
      <td><span class="purse">${fmtPrice(club.balance)}</span></td>
      <td><span class="players-count">${club.players ? club.players.length : 0}</span></td>
    </tr>
  `).join('');

  document.getElementById('bf-auctioned').textContent = state.auctioned_count || 0;
  document.getElementById('bf-remaining').textContent = (state.total_players || 0) - (state.auctioned_count || 0);
  updateTimeDisplay();
}

// ── Bidding Mode ──
function renderBiddingMode() {
  const player = state.current_player;
  const bids = state.current_bids || [];
  const phase = state.phase;

  if (!player) return;

  const leftEl = document.getElementById('bid-left');
  const centerEl = document.getElementById('bid-center');
  const rightEl = document.getElementById('bid-right');

  // Photo
  document.getElementById('bid-photo').src = getPhotoUrl(player.photo_url);

  if (phase === 'sold') {
    // SOLD state
    document.getElementById('bid-player-name').textContent = player.in_game_name;
    const lastBid = bids[bids.length - 1];
    document.getElementById('bid-base-price').innerHTML = `<span class="bid-status bid-status-sold">SOLD TO: ${esc(lastBid ? lastBid.club_name : '?')}</span>`;
    
    const amountEl = document.getElementById('bid-current-amount');
    amountEl.textContent = 'SOLD FOR ' + fmtPrice(player.sold_price || (lastBid ? lastBid.amount : 0));
    amountEl.className = 'bid-current-amount sold';
    
    rightEl.style.display = 'none';
  } else if (phase === 'unsold') {
    // UNSOLD state
    document.getElementById('bid-player-name').textContent = player.in_game_name;
    document.getElementById('bid-base-price').innerHTML = '<span class="bid-status bid-status-unsold">UNSOLD</span>';
    
    const amountEl = document.getElementById('bid-current-amount');
    amountEl.textContent = 'UNSOLD';
    amountEl.className = 'bid-current-amount unsold';
    
    rightEl.style.display = 'none';
  } else {
    // Bidding / Waiting state
    document.getElementById('bid-player-name').textContent = player.in_game_name;
    document.getElementById('bid-base-price').textContent = 'Base: ' + fmtPrice(player.base_price);
    
    const amountEl = document.getElementById('bid-current-amount');
    if (bids.length > 0) {
      const last = bids[bids.length - 1];
      amountEl.textContent = fmtPrice(last.amount);
      amountEl.className = 'bid-current-amount';
      
      document.getElementById('bid-club-name').textContent = last.club_name;
      document.getElementById('bid-club-amount').textContent = fmtPrice(last.amount);
      rightEl.style.display = 'block';
    } else {
      amountEl.textContent = fmtPrice(player.base_price);
      amountEl.className = 'bid-current-amount';
      rightEl.style.display = 'none';
    }
  }
}

// ── Player View (Hacker Style) ──
function renderPlayerView() {
  const player = state.current_player;
  if (!player) return;

  document.getElementById('pv-access').textContent = `> SUBJECT #${player.serial_number} // ACCESS GRANTED`;
  document.getElementById('pv-photo').src = getPhotoUrl(player.photo_url);
  document.getElementById('pv-ign').textContent = player.in_game_name;
  document.getElementById('pv-realname').textContent = `// ${player.real_name}`;

  const grid = document.getElementById('pv-data-grid');
  const fields = [
    { label: 'RANK', value: player.rank },
    { label: 'AGENT TYPE', value: player.agent_type || 'N/A' },
    { label: 'BASE PRICE', value: fmtPrice(player.base_price), isPrice: true },
    { label: 'AGE', value: player.age || 'N/A' },
  ];

  if (player.achievements) {
    fields.push({ label: 'ACHIEVEMENTS', value: player.achievements, wide: true });
  }
  if (player.remarks) {
    fields.push({ label: 'REMARKS', value: player.remarks, wide: true });
  }

  grid.innerHTML = fields.map(f => `
    <div class="pv-data-item ${f.wide ? 'pv-achievements' : ''}">
      <div class="pv-data-label">${f.label}</div>
      <div class="pv-data-value ${f.isPrice ? 'price' : ''}">${esc(String(f.value))}</div>
    </div>
  `).join('');
}

// ── Team Check ──
function renderTeamCheck() {
  if (!state.team_check_club) return;

  const club = state.team_check_club;
  document.getElementById('team-name').textContent = club.name;
  document.getElementById('team-logo').src = getPhotoUrl(club.logo);

  const players = state.team_players || [];
  const roster = document.getElementById('team-roster');
  
  if (players.length === 0) {
    roster.innerHTML = '<div style="text-align:center; grid-column:1/-1; color:var(--hud-muted); font-family:Orbitron; font-size:24px; padding:80px;">NO PLAYERS YET</div>';
    return;
  }

  roster.innerHTML = players.map(p => `
    <div class="team-player-card">
      <img class="tc-photo" src="${getPhotoUrl(p.photo_url)}" alt="" onerror="this.style.display='none'">
      <div class="tc-name">${esc(p.in_game_name)}</div>
      <div class="tc-price">${fmtPrice(p.sold_price || p.base_price)}</div>
      <div class="tc-agent">${esc(p.agent_type || 'N/A')}</div>
    </div>
  `).join('');
}

// ── Intermission ──
function renderIntermission() {
  // Generate particles if not already
  const container = document.getElementById('particles');
  if (container.children.length === 0) {
    for (let i = 0; i < 50; i++) {
      const p = document.createElement('div');
      p.className = 'particle';
      p.style.left = Math.random() * 100 + '%';
      p.style.animationDuration = (3 + Math.random() * 7) + 's';
      p.style.animationDelay = Math.random() * 5 + 's';
      p.style.opacity = 0.1 + Math.random() * 0.4;
      container.appendChild(p);
    }
  }
}

// ── Utils ──
function fmtPrice(amount) {
  if (amount === 0) return 'FREE';
  return '₹' + amount.toLocaleString('en-IN');
}

function esc(str) {
  const div = document.createElement('div');
  div.textContent = str || '';
  return div.innerHTML;
}

function updateTimeDisplay() {
  const el = document.getElementById('bf-time');
  if (el) {
    const m = Math.floor(timeElapsed / 60);
    const s = Math.floor(timeElapsed % 60);
    el.textContent = `${m}:${s.toString().padStart(2, '0')}`;
  }
}

function playHammer() {
  const audio = document.getElementById('hammer-sound');
  if (audio) {
    audio.currentTime = 0;
    audio.play().catch(() => {});
  }
}

// Initialize particles on load
document.addEventListener('DOMContentLoaded', () => {
  // Make sure all scenes start hidden
  document.querySelectorAll('.scene').forEach(s => {
    s.style.display = 'none';
    s.classList.remove('active');
  });
});
