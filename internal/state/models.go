package state

import "time"

type Player struct {
	SerialNumber int    `json:"serial_number"`
	RealName     string `json:"real_name"`
	InGameName   string `json:"in_game_name"`
	Age          int    `json:"age"`
	Rank         string `json:"rank"`
	TrackerScore string `json:"tracker_score"`
	BasePrice    int    `json:"base_price"`
	Achievements string `json:"achievements"`
	AgentType    string `json:"agent_type"`
	PhotoURL     string `json:"photo_url"`
	Remarks      string `json:"remarks"`
	Status       string `json:"status"`     // "pending", "sold", "unsold", "bidding"
	SoldTo       int    `json:"sold_to"`    // club ID, 0 if not sold
	SoldPrice    int    `json:"sold_price"` // final sold price
}

type Club struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Logo    string `json:"logo"`
	Balance int    `json:"balance"`
	Players []int  `json:"players"` // player serial numbers
}

type Bid struct {
	ClubID    int       `json:"club_id"`
	ClubName  string    `json:"club_name"`
	Amount    int       `json:"amount"`
	Timestamp time.Time `json:"timestamp"`
}

type Session struct {
	ClubID      int       `json:"club_id"`
	IP          string    `json:"ip"`
	UserAgent   string    `json:"user_agent"`
	Token       string    `json:"token"`
	ConnectedAt time.Time `json:"connected_at"`
}

type LogEntry struct {
	Timestamp time.Time   `json:"timestamp"`
	Type      string      `json:"type"` // "bid", "sold", "unsold", "edit", "system", "error"
	Message   string      `json:"message"`
	Data      interface{} `json:"data,omitempty"`
}

// HUD scene types
const (
	SceneBalanceCheck = "balance_check"
	SceneBiddingMode  = "bidding_mode"
	ScenePlayerView   = "player_view"
	SceneTeamCheck    = "team_check"
	SceneIntermission = "intermission"
	SceneNone         = "none"
)

// Player statuses
const (
	StatusPending = "pending"
	StatusBidding = "bidding"
	StatusSold    = "sold"
	StatusUnsold  = "unsold"
)

// Auction phases
const (
	PhaseWaiting      = "waiting"
	PhaseBidding      = "bidding"
	PhaseSold         = "sold"
	PhaseUnsold       = "unsold"
	PhaseIntermission = "intermission"
)

type HUDState struct {
	Scene          string `json:"scene"`
	TeamCheckClub  int    `json:"team_check_club,omitempty"` // club ID for team check scene
	TransitionType string `json:"transition_type,omitempty"` // "enter", "exit"
}

// WebSocket message types
type WSMessage struct {
	Type string      `json:"type"`
	Data interface{} `json:"data"`
}

// State snapshot sent to different roles
type AdminState struct {
	Players       []Player   `json:"players"`
	Clubs         []Club     `json:"clubs"`
	CurrentIndex  int        `json:"current_index"`
	CurrentBids   []Bid      `json:"current_bids"`
	AuctionOrder  []int      `json:"auction_order"`
	AuctionedCount int       `json:"auctioned_count"`
	Phase         string     `json:"phase"`
	Logs          []LogEntry `json:"logs"`
	ElapsedTime   int64      `json:"elapsed_time"` // seconds
}

type BidderState struct {
	CurrentPlayer  *Player  `json:"current_player"`
	CurrentBids    []Bid    `json:"current_bids"`
	MyClub         Club     `json:"my_club"`
	Phase          string   `json:"phase"`
	NextPlayers    []Player `json:"next_players"` // next 3
	AuctionedCount int      `json:"auctioned_count"`
	TotalPlayers   int      `json:"total_players"`
}

type OBSState struct {
	HUD            HUDState  `json:"hud"`
	Phase          string    `json:"phase"`
	CurrentPlayer  *Player   `json:"current_player"`
	CurrentBids    []Bid     `json:"current_bids"`
	Clubs          []Club    `json:"clubs"`
	AuctionedCount int       `json:"auctioned_count"`
	TotalPlayers   int       `json:"total_players"`
	ElapsedTime    int64     `json:"elapsed_time"`
	TeamCheckClub  *Club     `json:"team_check_club,omitempty"`
	TeamPlayers    []Player  `json:"team_players,omitempty"`
	PlaySound      string    `json:"play_sound,omitempty"` // "hammer" etc
}

type SuperAdminState struct {
	AdminState
	BidderSessions map[int]*Session `json:"bidder_sessions"`
}
