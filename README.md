# Valorant Auction System

A real-time Valorant team auction system with live OBS HUD overlay, multi-role dashboards, and Cloudflare tunnel support for global access.

## Quick Start

```bash
# 1. Build
go build -o auction-server .

# 2. Run
./auction-server
```

The server starts on `http://localhost:8080` and automatically creates a Cloudflare quick tunnel for remote access.

## Cloudflared Setup

```bash
# Install cloudflared (if not installed)
# Linux: sudo apt install cloudflared
# Mac:   brew install cloudflared
```

That's it — no account or domain needed. The server automatically creates a free quick tunnel on `trycloudflare.com` every time you start it. The URL changes each restart but is printed in the console.

> **Note:** Quick tunnels are free and don't require a Cloudflare account. The URL changes on restart, but all features work fully including cross-origin API calls.

## Access URLs

| Role | URL | Auth |
|------|-----|------|
| Admin | `/admin` | No password required |
| Super Admin | `/super-admin` | No password required |
| Stream Mod | `/stream-mod` | No password required |
| Bidder (×8) | `/login/bidder` | Club dropdown + password |
| OBS HUD | `/obs` | No auth |

**Bidder passwords** are configured per-club in `config.json`. Default: `12345678`.

## How to Add Players

### Method 1: Super Admin Dashboard
1. Go to `/super-admin` (no password needed)
2. Click **"Add Player"** in the sidebar
3. Fill in the form:
   - **Real Name** — player's real name
   - **In-Game Name (IGN)** — player's Valorant username
   - **Age** — player's age
   - **Rank** — Valorant competitive rank (determines base price)
   - **Tracker Score** — (optional) tracker.gg score
   - **Agent Type** — Duelist, Initiator, Controller, Sentinel, or Flex
   - **Photo** — player portrait with transparent background (recommended)
   - **Achievements** — tournament wins, rankings, etc.
   - **Remarks** — any notes
4. Click **"Add Player"**

### Method 2: API (for bulk import)
```bash
# Get auth token (no password needed for super_admin)
TOKEN=$(curl -s -X POST http://localhost:8080/api/auth \
  -H 'Content-Type: application/json' \
  -d '{"role":"super_admin","password":"","club_id":0}' | jq -r '.token')

# Add a player
curl -X POST http://localhost:8080/api/players \
  -H "X-Auth-Token: $TOKEN" \
  -F "real_name=Rahul Sharma" \
  -F "in_game_name=PhantomX" \
  -F "age=22" \
  -F "rank=Diamond" \
  -F "tracker_score=450" \
  -F "agent_type=Duelist" \
  -F "achievements=2x Tournament MVP" \
  -F "photo=@path/to/photo.png"
```

## Player Photos

- Place photos in `assets/photos/`
- **Recommended:** PNG with transparent background (used in OBS HUD scenes)
- Photos can also be uploaded via the Super Admin dashboard form

## Config (config.json)

```json
{
  "clubs": [
    {"id": 1, "name": "Glitch!", "logo": "assets/logos/glitch.png", "password": "12345678"},
    ...
  ],
  "starting_balance": 125000,
  "pricing": {
    "Iron": 0, "Bronze": 0, "Silver": 5000,
    "Gold": 7000, "Platinum": 10000, "Diamond": 15000,
    "Ascendant": 25000, "Immortal": 30000, "Special": 40000
  }
}
```

Each club has its own `password` field for bidder login.

## Auction Flow

1. **Super Admin** adds players with photos and details
2. **Admin** controls the auction: Next Player → Clubs Bid → Sell/Unsold
3. **Stream Mod** switches OBS scenes: Balance Check, Bidding Mode, Player View, Team Check, Intermission
4. **Bidders** view the auction live and see their team roster
5. **OBS HUD** (`/obs`) is a 1920×1080 browser source for OBS

## Print Receipt

Click **"Print Receipt"** in the Admin panel to generate a PDF-ready printout of all clubs, their picks, credits spent, and purse remaining.

## Snapshots

The system saves auction state every 2 minutes. Go to Super Admin → Snapshot to see rollback points and restore any previous state.

## Assets Directory

```
assets/
├── logos/       # Club logos (PNG)
├── photos/      # Player portraits (PNG, transparent bg)
└── sounds/
    └── hammer.mp3  # Sold sound effect
```
