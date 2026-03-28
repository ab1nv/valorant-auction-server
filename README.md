# Valorant Auction System

A high-performance, real-time auction management system for Valorant team drafts. Built in Go with WebSocket-based live sync, role-based dashboards, and a 1920×1080 animated HUD output for OBS.

## Quick Start

```bash
# Build
go build -o auction-server .

# Run
./auction-server
```

The server starts on `http://localhost:8080` and automatically creates a Cloudflare tunnel (if `cloudflared` is installed) for global access.

## Access URLs

| Role | URL | Password |
|------|-----|----------|
| Super Admin | `/login/super_admin` | `Th3Big3` |
| Admin | `/login/admin` | `Admin@123` |
| Stream Mod | `/login/stream_mod` | `Mod@123` |
| Bidder (×8) | `/login/bidder` | `12345678` |
| OBS HUD | `/obs` | *(no auth)* |

## OBS Setup

1. Start the server
2. In OBS, add a **Browser Source**
3. Set URL to `http://localhost:8080/obs` (or the Cloudflare tunnel URL + `/obs`)
4. Set resolution to **1920×1080**
5. Enable **"Shutdown source when not visible"** for performance
6. The background is transparent — it overlays on top of your game/camera feed

## Dashboard Roles

### Super Admin (`Th3Big3`)
- Full player CRUD (add, edit, remove, reorder)
- Photo upload for players
- Search and filter players
- Drag-and-drop player order
- Session management (view/revoke bidder sessions)
- Snapshot save/load for crash recovery
- All admin powers

### Admin (`Admin@123`)
- Navigate through players (Next Player)
- Place bids (8 club buttons)
- Sell player / Mark unsold
- Reverse last bid
- Edit club balances
- Edit sold player details
- View full color-coded transaction logs
- Reorder upcoming players

### Bidder (`12345678`)
- View current player being auctioned
- See own club balance and team roster
- View next 3 upcoming players
- Transaction history
- Personal notes (saved to browser)
- Auction strategy guide

### Stream Mod (`Mod@123`)
- **Balance Check**: All clubs ranked by balance
- **Bidding Mode**: Transparent overlay with bid boxes
- **Player View**: Hacker-themed player profile
- **Team Check**: View any club's roster
- **Intermission**: Break screen
- Live preview of OBS output

## Configuration

All settings are in `config.json`:

```json
{
  "server_port": 8080,
  "passwords": { ... },
  "clubs": [ ... ],
  "starting_balance": 125000,
  "pricing": { "Iron": 0, "Silver": 5000, ... },
  "bid_increments": { "high_tier": 3000, "low_tier": 5000 },
  "high_tier_ranks": ["Ascendant", "Immortal", "Special"],
  "snapshot_interval_seconds": 30
}
```

### Customizing
- **Club names**: Edit the `clubs` array in `config.json`
- **Bid increments**: Change `bid_increments.high_tier` and `bid_increments.low_tier`
- **Starting balance**: Change `starting_balance`
- **Pricing**: Adjust `pricing` object

## Auction Rules

| Rank | Base Price |
|------|-----------|
| Iron & Bronze | Free |
| Silver | ₹5,000 |
| Gold | ₹7,000 |
| Platinum | ₹10,000 |
| Diamond | ₹15,000 |
| Ascendant | ₹25,000 |
| Immortal | ₹30,000 |
| Special Category | ₹40,000 |

**Bid Increments:**
- Ascendant and above: minimum ₹3,000
- Diamond and below: minimum ₹5,000

**Team Rules:**
- Starting balance: ₹1,25,000
- Minimum 5 players per team (main roster)
- Maximum 6 players (5 main + 1 substitute)

## Assets You Need to Add

### Required
- `assets/sounds/hammer.mp3` — Sound effect played when a player is sold (plays on OBS HUD)
  
### Optional (Recommended)
- `assets/logos/club1.png` through `club8.png` — Club logos (displayed in HUD and dashboards)
- Player photos are uploaded via the Super Admin dashboard and saved to `assets/photos/`

> **REMINDER**: Add `hammer.mp3` to `assets/sounds/` before auction day! This plays automatically when a player is sold.

## Crash Recovery (Snapshots)

The system maintains a `snapshot.log` file that records every action. On restart, it automatically recovers the last state.

- **Automatic checkpoints** every 30 seconds (configurable)
- **Critical events** (sales, balance edits) are flushed immediately
- **Manual recovery**: Super Admin can upload a snapshot file to restore state

## Cloudflare Tunnel

If `cloudflared` is installed, the server automatically creates a quick tunnel on startup. The public URL is printed in the console.

Install cloudflared:
```bash
# Linux
curl -L https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-amd64 -o /usr/local/bin/cloudflared
chmod +x /usr/local/bin/cloudflared
```

> Note: Quick tunnel URLs change on every restart. For stable URLs, configure a proper Cloudflare tunnel with a custom domain.

## Player Data

Players are stored in `players.json`. Each player has:
1. Serial number (auto-assigned)
2. Real name
3. In-game name (IGN)
4. Age
5. Rank (Iron/Bronze/Silver/Gold/Platinum/Diamond/Ascendant/Immortal/Special)
6. Base price (auto-calculated from rank)
7. Achievements
8. Agent type (Duelist/Initiator/Controller/Sentinel/Flex)
9. Photo URL (local path, uploaded via dashboard)
10. Remarks

## Technical Notes

- **Language**: Go (single binary, minimal dependencies)
- **External deps**: Only `github.com/gorilla/websocket`
- **Real-time sync**: WebSocket hub pattern with role-based broadcasting
- **Frontend**: Vanilla HTML/CSS/JS (no frameworks, no build step)
- **HUD rendering**: Pure CSS animations (GPU-accelerated, 60fps)
- **Performance**: No server-side video encoding; browser renders the HUD
- **Bidder sessions**: Single-device enforcement (login from new device kicks old session)

## File Structure

```
├── main.go                    # Entry point
├── config.json                # All configuration
├── players.json               # Player database (auto-managed)
├── snapshot.log               # Crash recovery log (auto-managed)
├── assets/
│   ├── guide.md               # Bidder auction guide
│   ├── sounds/hammer.mp3      # ⚠ YOU MUST ADD THIS
│   ├── logos/club1-8.png      # Club logos (optional)
│   └── photos/                # Player photos (uploaded via UI)
├── internal/
│   ├── config/config.go       # Config loader
│   ├── state/                 # State manager + models
│   ├── ws/                    # WebSocket hub + client
│   ├── server/                # HTTP routes + auth
│   ├── snapshot/              # Crash recovery engine
│   └── tunnel/                # Cloudflared integration
└── web/
    ├── templates/             # HTML pages
    └── static/                # CSS + JS
```
