// Stream Mod Dashboard JS
let state = null;
let currentScene = 'none';
const ws = new AuctionWS('stream_mod', 0, getAuthToken());

const clubColors = [
  '#ff4655', '#3b82f6', '#10b981', '#f59e0b',
  '#8b5cf6', '#ec4899', '#06b6d4', '#f97316'
];

ws.on('initial_state', (data) => { state = data; render(); });
ws.on('state_update', (data) => { state = data; render(); });
ws.on('bid_placed', (data) => { state = data; render(); });
ws.on('player_sold', (data) => { state = data; render(); });
ws.on('player_unsold', (data) => { state = data; render(); });
ws.on('scene_change', (data) => { state = data; render(); });

// Scale preview iframe
function scalePreview() {
  const iframe = document.getElementById('obs-preview');
  const container = iframe.parentElement;
  const scale = container.clientWidth / 1920;
  iframe.style.transform = `scale(${scale})`;
}
window.addEventListener('resize', scalePreview);
setTimeout(scalePreview, 500);

function render() {
  if (!state) return;

  currentScene = state.hud ? state.hud.scene : 'none';
  
  // Update scene badge
  document.getElementById('current-scene-badge').textContent = (currentScene || 'NONE').toUpperCase().replace('_', ' ');
  document.getElementById('info-scene').textContent = (currentScene || 'None').replace('_', ' ');
  document.getElementById('info-phase').textContent = (state.phase || 'Waiting');
  document.getElementById('info-auctioned').textContent = `${state.auctioned_count || 0} / ${state.total_players || 0}`;

  // Highlight active scene button
  document.querySelectorAll('.sidebar-link').forEach(el => el.classList.remove('active'));
  const activeNav = document.getElementById('scene-' + currentScene);
  if (activeNav) activeNav.classList.add('active');

  renderTeamButtons();
}

function renderTeamButtons() {
  const container = document.getElementById('team-select-buttons');
  if (!state.clubs) return;
  
  container.innerHTML = state.clubs.map((club, i) => `
    <button class="btn btn-club" style="background:${clubColors[i]}; border-color:${clubColors[i]}; color:#fff;"
            onclick="setTeamCheck(${club.id})">
      ${escapeHtml(club.name)}
    </button>
  `).join('');
}

async function setScene(scene) {
  document.getElementById('team-select-panel').style.display = 'none';
  try {
    await apiCall('/api/scene', 'POST', { scene, team_check_club: 0 });
    currentScene = scene;
  } catch (e) {
    showToast(e.message, 'error');
  }
}

function showTeamSelect() {
  document.getElementById('team-select-panel').style.display = 'block';
}

async function setTeamCheck(clubId) {
  document.getElementById('team-select-panel').style.display = 'none';
  try {
    await apiCall('/api/scene', 'POST', { scene: 'team_check', team_check_club: clubId });
  } catch (e) {
    showToast(e.message, 'error');
  }
}

async function requestIntermission() {
  try {
    await apiCall('/api/intermission');
    showToast('Intermission started', 'info');
  } catch (e) {
    showToast(e.message, 'error');
  }
}

function showSection() {} // placeholder, sidebar handles scene changes directly
