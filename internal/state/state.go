package state

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"
	"valorant-auction-server/internal/config"
)

type BroadcastFunc func(msgType string, data interface{})
type SnapshotFunc func(event SnapshotEvent)

type SnapshotEvent struct {
	Action    string      `json:"action"`
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data,omitempty"`
}

type AuctionState struct {
	mu sync.RWMutex

	cfg            *config.Config
	Players        []Player          `json:"players"`
	Clubs          []Club            `json:"clubs"`
	CurrentIndex   int               `json:"current_index"`   // index into AuctionOrder
	AuctionOrder   []int             `json:"auction_order"`   // indices into Players
	CurrentBids    []Bid             `json:"current_bids"`
	AuctionedCount int               `json:"auctioned_count"`
	AuctionStart   time.Time         `json:"auction_start"`
	Phase          string            `json:"phase"`
	HUD            HUDState          `json:"hud"`
	BidderSessions map[int]*Session  `json:"bidder_sessions"`
	Logs           []LogEntry        `json:"logs"`

	broadcastFn BroadcastFunc
	snapshotFn  SnapshotFunc
	playersFile string
}

func NewAuctionState(cfg *config.Config, playersFile string) *AuctionState {
	s := &AuctionState{
		cfg:            cfg,
		Players:        []Player{},
		Clubs:          make([]Club, len(cfg.Clubs)),
		CurrentIndex:   -1,
		AuctionOrder:   []int{},
		CurrentBids:    []Bid{},
		Phase:          PhaseWaiting,
		HUD:            HUDState{Scene: SceneNone},
		BidderSessions: make(map[int]*Session),
		Logs:           []LogEntry{},
		playersFile:    playersFile,
	}

	for i, c := range cfg.Clubs {
		s.Clubs[i] = Club{
			ID:      c.ID,
			Name:    c.Name,
			Logo:    c.Logo,
			Balance: cfg.StartingBalance,
			Players: []int{},
		}
	}

	return s
}

func (s *AuctionState) SetBroadcast(fn BroadcastFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broadcastFn = fn
}

func (s *AuctionState) SetSnapshot(fn SnapshotFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshotFn = fn
}

func (s *AuctionState) broadcast(msgType string) {
	if s.broadcastFn != nil {
		fn := s.broadcastFn
		go fn(msgType, nil)
	}
}

func (s *AuctionState) snapshot(action string, data interface{}) {
	if s.snapshotFn != nil {
		fn := s.snapshotFn
		go fn(SnapshotEvent{
			Action:    action,
			Timestamp: time.Now(),
			Data:      data,
		})
	}
}

func (s *AuctionState) addLog(logType, message string, data interface{}) {
	s.Logs = append(s.Logs, LogEntry{
		Timestamp: time.Now(),
		Type:      logType,
		Message:   message,
		Data:      data,
	})
}

// LoadPlayers reads players from the JSON file
func (s *AuctionState) LoadPlayers() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.playersFile)
	if err != nil {
		if os.IsNotExist(err) {
			s.Players = []Player{}
			return nil
		}
		return err
	}

	var players []Player
	if err := json.Unmarshal(data, &players); err != nil {
		return err
	}
	s.Players = players
	s.rebuildAuctionOrder()
	return nil
}

// ReloadPlayers reads from the JSON file again and broadcasts updates
func (s *AuctionState) ReloadPlayers() error {
	if err := s.LoadPlayers(); err != nil {
		return err
	}
	s.addLog("system", "Players reloaded from disk", nil)
	s.snapshot("reload_players", nil)
	s.broadcast("state_update")
	return nil
}

// SavePlayers writes current players to the JSON file
func (s *AuctionState) SavePlayers() error {
	data, err := json.MarshalIndent(s.Players, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.playersFile, data, 0644)
}

func (s *AuctionState) rebuildAuctionOrder() {
	s.AuctionOrder = make([]int, 0, len(s.Players))
	for i := range s.Players {
		if s.Players[i].Status == StatusPending {
			s.AuctionOrder = append(s.AuctionOrder, i)
		}
	}
}

// AddPlayer adds a new player
func (s *AuctionState) AddPlayer(p Player) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Auto-assign serial number
	maxSN := 0
	for _, pl := range s.Players {
		if pl.SerialNumber > maxSN {
			maxSN = pl.SerialNumber
		}
	}
	p.SerialNumber = maxSN + 1
	p.Status = StatusPending
	p.BasePrice = s.cfg.GetBasePrice(p.Rank)

	s.Players = append(s.Players, p)
	s.rebuildAuctionOrder()

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("system", fmt.Sprintf("Player added: %s (%s)", p.InGameName, p.RealName), p)
	s.snapshot("add_player", p)
	s.broadcast("state_update")
	return nil
}

// UpdatePlayer updates an existing player by serial number
func (s *AuctionState) UpdatePlayer(serialNumber int, updates Player) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i, p := range s.Players {
		if p.SerialNumber == serialNumber {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("player with serial number %d not found", serialNumber)
	}

	old := s.Players[idx]
	updates.SerialNumber = serialNumber
	updates.Status = old.Status
	updates.SoldTo = old.SoldTo
	updates.SoldPrice = old.SoldPrice
	if updates.PhotoURL == "" {
		updates.PhotoURL = old.PhotoURL
	}
	updates.BasePrice = s.cfg.GetBasePrice(updates.Rank)

	s.Players[idx] = updates

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("edit", fmt.Sprintf("Player updated: %s", updates.InGameName), map[string]interface{}{
		"old": old,
		"new": updates,
	})
	s.snapshot("update_player", updates)
	s.broadcast("state_update")
	return nil
}

// RemovePlayer removes a player by serial number
func (s *AuctionState) RemovePlayer(serialNumber int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i, p := range s.Players {
		if p.SerialNumber == serialNumber {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("player with serial number %d not found", serialNumber)
	}

	removed := s.Players[idx]
	s.Players = append(s.Players[:idx], s.Players[idx+1:]...)
	s.rebuildAuctionOrder()

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("system", fmt.Sprintf("Player removed: %s", removed.InGameName), removed)
	s.snapshot("remove_player", removed)
	s.broadcast("state_update")
	return nil
}

// NextPlayer advances to the next player in auction order
func (s *AuctionState) NextPlayer() (*Player, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.AuctionStart.IsZero() {
		s.AuctionStart = time.Now()
	}

	// Find next pending player in order
	found := false
	for i, orderIdx := range s.AuctionOrder {
		if orderIdx < len(s.Players) && s.Players[orderIdx].Status == StatusPending {
			s.CurrentIndex = i
			s.Players[orderIdx].Status = StatusBidding
			s.CurrentBids = []Bid{}
			s.Phase = PhaseWaiting
			found = true
			break
		}
	}

	if !found {
		return nil, fmt.Errorf("no more players to auction")
	}

	playerIdx := s.AuctionOrder[s.CurrentIndex]
	player := &s.Players[playerIdx]

	if err := s.SavePlayers(); err != nil {
		return nil, err
	}

	s.addLog("system", fmt.Sprintf("Next player: %s (%s) - Base Price: ₹%d", player.InGameName, player.Rank, player.BasePrice), player)
	s.snapshot("next_player", player)
	s.broadcast("state_update")
	return player, nil
}

// PlaceBid places a bid for a club on the current player
func (s *AuctionState) PlaceBid(clubID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.CurrentIndex < 0 || s.CurrentIndex >= len(s.AuctionOrder) {
		return fmt.Errorf("no player currently being auctioned")
	}

	playerIdx := s.AuctionOrder[s.CurrentIndex]
	player := &s.Players[playerIdx]

	if player.Status != StatusBidding {
		return fmt.Errorf("player is not in bidding state")
	}

	// Find club
	clubIdx := -1
	for i, c := range s.Clubs {
		if c.ID == clubID {
			clubIdx = i
			break
		}
	}
	if clubIdx == -1 {
		return fmt.Errorf("club %d not found", clubID)
	}

	club := &s.Clubs[clubIdx]

	// Check team size limit
	if len(club.Players) >= s.cfg.MaxPlayersPerTeam {
		return fmt.Errorf("club %s already has maximum players (%d)", club.Name, s.cfg.MaxPlayersPerTeam)
	}

	// Calculate bid amount
	increment := s.cfg.GetBidIncrement(player.Rank)
	var bidAmount int
	if len(s.CurrentBids) == 0 {
		bidAmount = player.BasePrice
	} else {
		lastBid := s.CurrentBids[len(s.CurrentBids)-1]
		bidAmount = lastBid.Amount + increment
	}

	// Check if club can afford it
	if bidAmount > club.Balance {
		return fmt.Errorf("club %s cannot afford ₹%d (balance: ₹%d)", club.Name, bidAmount, club.Balance)
	}

	s.Phase = PhaseBidding
	bid := Bid{
		ClubID:    clubID,
		ClubName:  club.Name,
		Amount:    bidAmount,
		Timestamp: time.Now(),
	}
	s.CurrentBids = append(s.CurrentBids, bid)

	s.addLog("bid", fmt.Sprintf("%s bids ₹%d on %s", club.Name, bidAmount, player.InGameName), bid)
	s.snapshot("place_bid", bid)
	s.broadcast("bid_placed")
	return nil
}

// ReverseBid removes the last bid
func (s *AuctionState) ReverseBid() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.CurrentBids) == 0 {
		return fmt.Errorf("no bids to reverse")
	}

	removed := s.CurrentBids[len(s.CurrentBids)-1]
	s.CurrentBids = s.CurrentBids[:len(s.CurrentBids)-1]

	if len(s.CurrentBids) == 0 {
		s.Phase = PhaseWaiting
	}

	s.addLog("edit", fmt.Sprintf("Bid reversed: %s's ₹%d bid", removed.ClubName, removed.Amount), removed)
	s.snapshot("reverse_bid", removed)
	s.broadcast("state_update")
	return nil
}

// SellPlayer sells the current player to the last bidding club
func (s *AuctionState) SellPlayer() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.CurrentIndex < 0 || s.CurrentIndex >= len(s.AuctionOrder) {
		return fmt.Errorf("no player currently being auctioned")
	}

	playerIdx := s.AuctionOrder[s.CurrentIndex]
	player := &s.Players[playerIdx]

	if len(s.CurrentBids) == 0 {
		return fmt.Errorf("no bids placed on this player")
	}

	lastBid := s.CurrentBids[len(s.CurrentBids)-1]

	// Find the winning club
	clubIdx := -1
	for i, c := range s.Clubs {
		if c.ID == lastBid.ClubID {
			clubIdx = i
			break
		}
	}
	if clubIdx == -1 {
		return fmt.Errorf("winning club not found")
	}

	// Deduct balance and add player
	s.Clubs[clubIdx].Balance -= lastBid.Amount
	s.Clubs[clubIdx].Players = append(s.Clubs[clubIdx].Players, player.SerialNumber)

	player.Status = StatusSold
	player.SoldTo = lastBid.ClubID
	player.SoldPrice = lastBid.Amount
	s.Phase = PhaseSold
	s.AuctionedCount++

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("sold", fmt.Sprintf("SOLD: %s → %s for ₹%d", player.InGameName, s.Clubs[clubIdx].Name, lastBid.Amount),
		map[string]interface{}{"player": player, "club": s.Clubs[clubIdx].Name, "price": lastBid.Amount})
	s.snapshot("sell_player", map[string]interface{}{
		"player_sn": player.SerialNumber,
		"club_id":   lastBid.ClubID,
		"price":     lastBid.Amount,
	})
	s.broadcast("player_sold")
	return nil
}

// MarkUnsold marks the current player as unsold
func (s *AuctionState) MarkUnsold() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.CurrentIndex < 0 || s.CurrentIndex >= len(s.AuctionOrder) {
		return fmt.Errorf("no player currently being auctioned")
	}

	playerIdx := s.AuctionOrder[s.CurrentIndex]
	player := &s.Players[playerIdx]
	player.Status = StatusUnsold
	s.Phase = PhaseUnsold
	s.AuctionedCount++
	s.CurrentBids = []Bid{}

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("unsold", fmt.Sprintf("UNSOLD: %s", player.InGameName), player)
	s.snapshot("mark_unsold", player.SerialNumber)
	s.broadcast("player_unsold")
	return nil
}

// EditBalance changes a club's balance
func (s *AuctionState) EditBalance(clubID, newBalance int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, c := range s.Clubs {
		if c.ID == clubID {
			oldBalance := c.Balance
			s.Clubs[i].Balance = newBalance
			s.addLog("edit", fmt.Sprintf("Balance changed: %s ₹%d → ₹%d", c.Name, oldBalance, newBalance), nil)
			s.snapshot("edit_balance", map[string]interface{}{
				"club_id":     clubID,
				"old_balance": oldBalance,
				"new_balance": newBalance,
			})
			s.broadcast("state_update")
			return nil
		}
	}
	return fmt.Errorf("club %d not found", clubID)
}

// EditPlayerSoldTo changes which club a player was sold to
func (s *AuctionState) EditPlayerSoldTo(serialNumber, newClubID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var player *Player
	for i, p := range s.Players {
		if p.SerialNumber == serialNumber {
			player = &s.Players[i]
			break
		}
	}
	if player == nil {
		return fmt.Errorf("player %d not found", serialNumber)
	}
	if player.Status != StatusSold {
		return fmt.Errorf("player is not sold")
	}

	oldClubID := player.SoldTo

	// Remove from old club
	for i, c := range s.Clubs {
		if c.ID == oldClubID {
			for j, sn := range c.Players {
				if sn == serialNumber {
					s.Clubs[i].Players = append(c.Players[:j], c.Players[j+1:]...)
					s.Clubs[i].Balance += player.SoldPrice
					break
				}
			}
			break
		}
	}

	// Add to new club
	for i, c := range s.Clubs {
		if c.ID == newClubID {
			s.Clubs[i].Players = append(s.Clubs[i].Players, serialNumber)
			s.Clubs[i].Balance -= player.SoldPrice
			break
		}
	}

	player.SoldTo = newClubID

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("edit", fmt.Sprintf("Player %s sold-to changed: club %d → club %d", player.InGameName, oldClubID, newClubID), nil)
	s.snapshot("edit_sold_to", map[string]interface{}{
		"player_sn":   serialNumber,
		"old_club_id": oldClubID,
		"new_club_id": newClubID,
	})
	s.broadcast("state_update")
	return nil
}

// EditPlayerPrice changes the sold price of a player
func (s *AuctionState) EditPlayerPrice(serialNumber, newPrice int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var player *Player
	for i, p := range s.Players {
		if p.SerialNumber == serialNumber {
			player = &s.Players[i]
			break
		}
	}
	if player == nil {
		return fmt.Errorf("player %d not found", serialNumber)
	}
	if player.Status != StatusSold {
		return fmt.Errorf("player is not sold")
	}

	oldPrice := player.SoldPrice
	diff := newPrice - oldPrice

	// Adjust club balance
	for i, c := range s.Clubs {
		if c.ID == player.SoldTo {
			s.Clubs[i].Balance -= diff
			break
		}
	}

	player.SoldPrice = newPrice

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("edit", fmt.Sprintf("Player %s price changed: ₹%d → ₹%d", player.InGameName, oldPrice, newPrice), nil)
	s.snapshot("edit_price", map[string]interface{}{
		"player_sn": serialNumber,
		"old_price": oldPrice,
		"new_price": newPrice,
	})
	s.broadcast("state_update")
	return nil
}

// ReorderPlayers changes the auction order
func (s *AuctionState) ReorderPlayers(newOrder []int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// newOrder is a list of serial numbers in the desired order
	// Reorder the Players slice
	orderMap := make(map[int]int)
	for i, sn := range newOrder {
		orderMap[sn] = i
	}

	sort.SliceStable(s.Players, func(i, j int) bool {
		oi, okI := orderMap[s.Players[i].SerialNumber]
		oj, okJ := orderMap[s.Players[j].SerialNumber]
		if okI && okJ {
			return oi < oj
		}
		if okI {
			return true
		}
		return false
	})

	s.rebuildAuctionOrder()

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("edit", "Player order changed", newOrder)
	s.snapshot("reorder_players", newOrder)
	s.broadcast("state_update")
	return nil
}

// SetHUDScene changes the OBS HUD scene
func (s *AuctionState) SetHUDScene(scene string, teamCheckClub int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.HUD = HUDState{
		Scene:         scene,
		TeamCheckClub: teamCheckClub,
	}
	s.broadcast("scene_change")
}

// SetIntermission triggers intermission mode
func (s *AuctionState) SetIntermission() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.Phase = PhaseIntermission
	s.HUD = HUDState{Scene: SceneIntermission}
	s.addLog("system", "Intermission started", nil)
	s.snapshot("intermission", nil)
	s.broadcast("state_update")
}

// RegisterBidderSession registers a bidder's session
func (s *AuctionState) RegisterBidderSession(clubID int, session *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.BidderSessions[clubID] = session
}

// RevokeBidderSession revokes a bidder's session
func (s *AuctionState) RevokeBidderSession(clubID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.BidderSessions, clubID)
}

// GetBidderSession gets a bidder's session
func (s *AuctionState) GetBidderSession(clubID int) *Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.BidderSessions[clubID]
}

// GetCurrentPlayer returns the current player being auctioned
func (s *AuctionState) GetCurrentPlayer() *Player {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.CurrentIndex < 0 || s.CurrentIndex >= len(s.AuctionOrder) {
		return nil
	}
	idx := s.AuctionOrder[s.CurrentIndex]
	if idx >= len(s.Players) {
		return nil
	}
	p := s.Players[idx]
	return &p
}

// GetAdminState returns state snapshot for admin
func (s *AuctionState) GetAdminState() AdminState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var elapsed int64
	if !s.AuctionStart.IsZero() {
		elapsed = int64(time.Since(s.AuctionStart).Seconds())
	}

	return AdminState{
		Players:        s.Players,
		Clubs:          s.Clubs,
		CurrentIndex:   s.CurrentIndex,
		CurrentBids:    s.CurrentBids,
		AuctionOrder:   s.AuctionOrder,
		AuctionedCount: s.AuctionedCount,
		Phase:          s.Phase,
		Logs:           s.Logs,
		ElapsedTime:    elapsed,
	}
}

// GetBidderState returns state snapshot for a specific bidder
func (s *AuctionState) GetBidderState(clubID int) BidderState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var currentPlayer *Player
	if s.CurrentIndex >= 0 && s.CurrentIndex < len(s.AuctionOrder) {
		idx := s.AuctionOrder[s.CurrentIndex]
		if idx < len(s.Players) {
			p := s.Players[idx]
			currentPlayer = &p
		}
	}

	var myClub Club
	for _, c := range s.Clubs {
		if c.ID == clubID {
			myClub = c
			break
		}
	}

	// Next 3 players
	var nextPlayers []Player
	count := 0
	if s.CurrentIndex >= 0 {
		for i := s.CurrentIndex + 1; i < len(s.AuctionOrder) && count < 3; i++ {
			idx := s.AuctionOrder[i]
			if idx < len(s.Players) && s.Players[idx].Status == StatusPending {
				nextPlayers = append(nextPlayers, s.Players[idx])
				count++
			}
		}
	}

	return BidderState{
		CurrentPlayer:  currentPlayer,
		CurrentBids:    s.CurrentBids,
		MyClub:         myClub,
		Phase:          s.Phase,
		NextPlayers:    nextPlayers,
		AuctionedCount: s.AuctionedCount,
		TotalPlayers:   len(s.Players),
	}
}

// GetOBSState returns state snapshot for OBS HUD
func (s *AuctionState) GetOBSState() OBSState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var elapsed int64
	if !s.AuctionStart.IsZero() {
		elapsed = int64(time.Since(s.AuctionStart).Seconds())
	}

	var currentPlayer *Player
	if s.CurrentIndex >= 0 && s.CurrentIndex < len(s.AuctionOrder) {
		idx := s.AuctionOrder[s.CurrentIndex]
		if idx < len(s.Players) {
			p := s.Players[idx]
			currentPlayer = &p
		}
	}

	obs := OBSState{
		HUD:            s.HUD,
		Phase:          s.Phase,
		CurrentPlayer:  currentPlayer,
		CurrentBids:    s.CurrentBids,
		Clubs:          s.Clubs,
		AuctionedCount: s.AuctionedCount,
		TotalPlayers:   len(s.Players),
		ElapsedTime:    elapsed,
	}

	// If team check, include team details
	if s.HUD.Scene == SceneTeamCheck && s.HUD.TeamCheckClub > 0 {
		for _, c := range s.Clubs {
			if c.ID == s.HUD.TeamCheckClub {
				cc := c
				obs.TeamCheckClub = &cc
				for _, sn := range c.Players {
					for _, p := range s.Players {
						if p.SerialNumber == sn {
							obs.TeamPlayers = append(obs.TeamPlayers, p)
							break
						}
					}
				}
				break
			}
		}
	}

	return obs
}

// GetSuperAdminState returns state for super admin
func (s *AuctionState) GetSuperAdminState() SuperAdminState {
	admin := s.GetAdminState()
	s.mu.RLock()
	defer s.mu.RUnlock()

	sessions := make(map[int]*Session)
	for k, v := range s.BidderSessions {
		sessions[k] = v
	}

	return SuperAdminState{
		AdminState:     admin,
		BidderSessions: sessions,
	}
}

// GetFullSnapshot returns complete state for snapshot
func (s *AuctionState) GetFullSnapshot() map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()

	clubsCopy := make([]Club, len(s.Clubs))
	copy(clubsCopy, s.Clubs)

	return map[string]interface{}{
		"players":         s.Players,
		"clubs":           clubsCopy,
		"current_index":   s.CurrentIndex,
		"auction_order":   s.AuctionOrder,
		"current_bids":    s.CurrentBids,
		"auctioned_count": s.AuctionedCount,
		"auction_start":   s.AuctionStart,
		"phase":           s.Phase,
		"hud":             s.HUD,
		"logs":            s.Logs,
	}
}

// RestoreFromSnapshot restores state from a snapshot
func (s *AuctionState) RestoreFromSnapshot(data map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}

	type snapshotData struct {
		Players        []Player   `json:"players"`
		Clubs          []Club     `json:"clubs"`
		CurrentIndex   int        `json:"current_index"`
		AuctionOrder   []int      `json:"auction_order"`
		CurrentBids    []Bid      `json:"current_bids"`
		AuctionedCount int        `json:"auctioned_count"`
		AuctionStart   time.Time  `json:"auction_start"`
		Phase          string     `json:"phase"`
		HUD            HUDState   `json:"hud"`
		Logs           []LogEntry `json:"logs"`
	}

	var sd snapshotData
	if err := json.Unmarshal(raw, &sd); err != nil {
		return err
	}

	s.Players = sd.Players
	if len(sd.Clubs) == len(s.Clubs) {
		s.Clubs = sd.Clubs
	}
	s.CurrentIndex = sd.CurrentIndex
	s.AuctionOrder = sd.AuctionOrder
	s.CurrentBids = sd.CurrentBids
	s.AuctionedCount = sd.AuctionedCount
	s.AuctionStart = sd.AuctionStart
	s.Phase = sd.Phase
	s.HUD = sd.HUD
	s.Logs = sd.Logs

	if err := s.SavePlayers(); err != nil {
		return err
	}

	s.addLog("system", "State restored from snapshot", nil)
	s.broadcast("state_update")
	return nil
}
