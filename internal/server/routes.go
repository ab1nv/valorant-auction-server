package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"valorant-auction-server/internal/config"
	snapshotpkg "valorant-auction-server/internal/snapshot"
	"valorant-auction-server/internal/state"
	"valorant-auction-server/internal/ws"

	"github.com/gorilla/websocket"
)

type Server struct {
	cfg      *config.Config
	state    *state.AuctionState
	hub      *ws.Hub
	auth     *AuthManager
	snapshot *snapshotpkg.Engine
	mux      *http.ServeMux
	upgrader websocket.Upgrader
}

func NewServer(cfg *config.Config, appState *state.AuctionState, hub *ws.Hub, snap *snapshotpkg.Engine) *Server {
	s := &Server{
		cfg:      cfg,
		state:    appState,
		hub:      hub,
		auth:     NewAuthManager(cfg, appState),
		snapshot: snap,
		mux:      http.NewServeMux(),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
	}

	appState.SetBroadcast(func(msgType string, data interface{}) {
		s.broadcastState(msgType)
	})

	appState.SetSnapshot(func(event state.SnapshotEvent) {
		if snap != nil {
			snap.AppendEvent(snapshotpkg.Event{
				Action:    event.Action,
				Timestamp: event.Timestamp,
				Data:      event.Data,
			})
		}
	})

	s.registerRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	// Static assets
	s.mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("assets"))))
	s.mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("web/static"))))

	// Pages
	s.mux.HandleFunc("/", s.handleIndex)
	s.mux.HandleFunc("/login/", s.handleLoginPage)
	s.mux.HandleFunc("/super-admin", s.requireAuth("super_admin", "web/templates/super_admin.html"))
	s.mux.HandleFunc("/admin", s.requireAuth("admin", "web/templates/admin.html"))
	s.mux.HandleFunc("/bidder/", s.handleBidderPage)
	s.mux.HandleFunc("/stream-mod", s.requireAuth("stream_mod", "web/templates/stream_mod.html"))
	s.mux.HandleFunc("/obs", s.servePage("web/templates/obs.html"))

	// Auth
	s.mux.HandleFunc("/api/auth", s.handleAuth)
	s.mux.HandleFunc("/api/clubs", s.handleClubsList)

	// WebSocket
	s.mux.HandleFunc("/ws", s.handleWebSocket)

	// API endpoints — all require auth token
	s.mux.HandleFunc("/api/state", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin", "bidder", "stream_mod"}, s.handleGetState))
	s.mux.HandleFunc("/api/players", s.handlePlayers)
	s.mux.HandleFunc("/api/players/reload", s.handleReloadPlayers)
	s.mux.HandleFunc("/api/players/", s.handlePlayerByID)
	s.mux.HandleFunc("/api/bid", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleBid))
	s.mux.HandleFunc("/api/next-player", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleNextPlayer))
	s.mux.HandleFunc("/api/sell-player", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleSellPlayer))
	s.mux.HandleFunc("/api/mark-unsold", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleMarkUnsold))
	s.mux.HandleFunc("/api/reverse-bid", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleReverseBid))
	s.mux.HandleFunc("/api/edit-balance", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleEditBalance))
	s.mux.HandleFunc("/api/edit-sold", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleEditSold))
	s.mux.HandleFunc("/api/edit-price", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleEditPrice))
	s.mux.HandleFunc("/api/reorder", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleReorder))
	s.mux.HandleFunc("/api/scene", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin", "stream_mod"}, s.handleScene))
	s.mux.HandleFunc("/api/intermission", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin", "stream_mod"}, s.handleIntermission))
	s.mux.HandleFunc("/api/revoke-session", s.auth.AuthMiddleware(
		[]string{"super_admin"}, s.handleRevokeSession))
	s.mux.HandleFunc("/api/snapshots", s.auth.AuthMiddleware(
		[]string{"super_admin"}, s.handleListSnapshots))
	s.mux.HandleFunc("/api/snapshot/restore", s.auth.AuthMiddleware(
		[]string{"super_admin"}, s.handleRestoreSnapshot))
	s.mux.HandleFunc("/api/snapshot/download", s.auth.AuthMiddleware(
		[]string{"super_admin"}, s.handleDownloadSnapshot))
	s.mux.HandleFunc("/api/receipt", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin"}, s.handleReceipt))
}

func (s *Server) broadcastState(msgType string) {
	adminState := s.state.GetAdminState()
	obsState := s.state.GetOBSState()
	superAdminState := s.state.GetSuperAdminState()

	if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: adminState}); err == nil {
		s.hub.BroadcastToRole("admin", data)
	}
	if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: superAdminState}); err == nil {
		s.hub.BroadcastToRole("super_admin", data)
	}
	if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: obsState}); err == nil {
		s.hub.BroadcastToRole("stream_mod", data)
	}
	if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: obsState}); err == nil {
		s.hub.BroadcastToRole("obs", data)
	}

	for _, club := range s.cfg.Clubs {
		bidderState := s.state.GetBidderState(club.ID)
		if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: bidderState}); err == nil {
			s.hub.BroadcastToClub(club.ID, data)
		}
	}
}

// Page handlers
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/admin", http.StatusFound)
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "web/templates/login.html")
}

func (s *Server) servePage(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, path)
	}
}

// requireAuth checks for a valid token cookie. If missing, redirects to login.
// The login page auto-submits for non-bidder roles (no password needed).
func (s *Server) requireAuth(role, pagePath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("auth_token")
		if err == nil {
			info := s.auth.ValidateToken(cookie.Value)
			if info != nil {
				http.ServeFile(w, r, pagePath)
				return
			}
		}
		// No valid token — redirect to login (which auto-submits for non-bidder)
		http.Redirect(w, r, "/login/"+role, http.StatusFound)
	}
}

func (s *Server) handleBidderPage(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("auth_token")
	if err != nil {
		http.Redirect(w, r, "/login/bidder", http.StatusFound)
		return
	}
	info := s.auth.ValidateToken(cookie.Value)
	if info == nil || info.Role != "bidder" {
		http.Redirect(w, r, "/login/bidder", http.StatusFound)
		return
	}
	http.ServeFile(w, r, "web/templates/bidder.html")
}

// Auth handler
func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Role     string `json:"role"`
		Password string `json:"password"`
		ClubID   int    `json:"club_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	ip := r.RemoteAddr
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		ip = strings.Split(fwd, ",")[0]
	}

	token, err := s.auth.Authenticate(req.Role, req.Password, req.ClubID, ip, r.UserAgent())
	if err != nil {
		jsonError(w, err.Error(), http.StatusUnauthorized)
		return
	}

	if req.Role == "bidder" {
		s.hub.DisconnectClub(req.ClubID)
	}

	// Same-origin cookie (page + API are both on same trycloudflare.com domain)
	http.SetCookie(w, &http.Cookie{
		Name:     "auth_token",
		Value:    token,
		Path:     "/",
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   86400,
	})

	jsonResponse(w, map[string]interface{}{
		"token":   token,
		"role":    req.Role,
		"club_id": req.ClubID,
	})
}

// Clubs list (no auth — used for login page dropdown)
func (s *Server) handleClubsList(w http.ResponseWriter, r *http.Request) {
	type clubInfo struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	clubs := make([]clubInfo, len(s.cfg.Clubs))
	for i, c := range s.cfg.Clubs {
		clubs[i] = clubInfo{ID: c.ID, Name: c.Name}
	}
	jsonResponse(w, clubs)
}

// WebSocket handler
func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	role := r.URL.Query().Get("role")
	clubIDStr := r.URL.Query().Get("club_id")

	if role != "obs" {
		if token == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		info := s.auth.ValidateToken(token)
		if info == nil {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		role = info.Role
		clubIDStr = strconv.Itoa(info.ClubID)
	}

	clubID, _ := strconv.Atoi(clubIDStr)

	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[WS] Upgrade error: %v", err)
		return
	}

	ip := r.RemoteAddr
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		ip = strings.Split(fwd, ",")[0]
	}

	client := ws.NewClient(s.hub, conn, role, clubID, token, ip)
	s.hub.Register(client)

	go client.WritePump()
	go client.ReadPump(func(c *ws.Client, msg []byte) {
		s.handleWSMessage(c, msg)
	})

	s.sendInitialState(client)
}

func (s *Server) sendInitialState(client *ws.Client) {
	var data interface{}
	switch client.Role {
	case "super_admin":
		data = s.state.GetSuperAdminState()
	case "admin":
		data = s.state.GetAdminState()
	case "bidder":
		data = s.state.GetBidderState(client.ClubID)
	case "stream_mod":
		data = s.state.GetOBSState()
	case "obs":
		data = s.state.GetOBSState()
	}

	if msg, err := json.Marshal(state.WSMessage{Type: "initial_state", Data: data}); err == nil {
		client.Send(msg)
	}
}

func (s *Server) handleWSMessage(client *ws.Client, msg []byte) {
	var wsMsg state.WSMessage
	if err := json.Unmarshal(msg, &wsMsg); err != nil {
		return
	}
}

// API handlers
func (s *Server) handleGetState(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("X-Role")
	clubIDStr := r.Header.Get("X-Club-ID")
	clubID, _ := strconv.Atoi(clubIDStr)

	var data interface{}
	switch role {
	case "super_admin":
		data = s.state.GetSuperAdminState()
	case "admin":
		data = s.state.GetAdminState()
	case "bidder":
		data = s.state.GetBidderState(clubID)
	case "stream_mod":
		data = s.state.GetOBSState()
	}
	jsonResponse(w, data)
}


func (s *Server) handlePlayers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		info, _ := s.auth.GetValidTokenInfo(r)
		if info == nil || (info.Role != "admin" && info.Role != "super_admin") {
			jsonError(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		r.ParseMultipartForm(10 << 20)

		var player state.Player
		player.RealName = r.FormValue("real_name")
		player.InGameName = r.FormValue("in_game_name")
		player.Age, _ = strconv.Atoi(r.FormValue("age"))
		player.Rank = r.FormValue("rank")
		player.TrackerScore = r.FormValue("tracker_score")
		player.Achievements = r.FormValue("achievements")
		player.AgentType = r.FormValue("agent_type")
		player.Remarks = r.FormValue("remarks")

		file, header, err := r.FormFile("photo")
		if err == nil {
			defer file.Close()
			ext := filepath.Ext(header.Filename)
			photoName := fmt.Sprintf("player_%d_%d%s", time.Now().UnixNano(), player.Age, ext)
			photoPath := filepath.Join("assets", "photos", photoName)
			dst, err := os.Create(photoPath)
			if err != nil {
				jsonError(w, "failed to save photo", http.StatusInternalServerError)
				return
			}
			defer dst.Close()
			io.Copy(dst, file)
			player.PhotoURL = photoPath
		}

		if err := s.state.AddPlayer(player); err != nil {
			jsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
		jsonResponse(w, map[string]string{"status": "ok"})

	case http.MethodGet:
		info, _ := s.auth.GetValidTokenInfo(r)
		if info == nil {
			jsonError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		jsonResponse(w, s.state.GetAdminState().Players)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleReloadPlayers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	info, _ := s.auth.GetValidTokenInfo(r)
	if info == nil || (info.Role != "admin" && info.Role != "super_admin") {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := s.state.ReloadPlayers(); err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handlePlayerByID(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-Auth-Token")
	if token == "" {
		if c, err := r.Cookie("auth_token"); err == nil {
			token = c.Value
		}
	}
	info := s.auth.ValidateToken(token)
	if info == nil || (info.Role != "admin" && info.Role != "super_admin") {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/players/"), "/")
	if len(parts) == 0 {
		jsonError(w, "missing player id", http.StatusBadRequest)
		return
	}

	if len(parts) >= 2 && parts[1] == "photo" {
		s.handlePlayerPhoto(w, r, parts[0])
		return
	}

	id, err := strconv.Atoi(parts[0])
	if err != nil {
		jsonError(w, "invalid player id", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case http.MethodPut:
		var player state.Player
		if err := json.NewDecoder(r.Body).Decode(&player); err != nil {
			jsonError(w, "invalid request body", http.StatusBadRequest)
			return
		}
		if err := s.state.UpdatePlayer(id, player); err != nil {
			jsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
		jsonResponse(w, map[string]string{"status": "ok"})

	case http.MethodDelete:
		if err := s.state.RemovePlayer(id); err != nil {
			jsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
		jsonResponse(w, map[string]string{"status": "ok"})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handlePlayerPhoto(w http.ResponseWriter, r *http.Request, idStr string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id, err := strconv.Atoi(idStr)
	if err != nil {
		jsonError(w, "invalid player id", http.StatusBadRequest)
		return
	}

	r.ParseMultipartForm(10 << 20)
	file, header, err := r.FormFile("photo")
	if err != nil {
		jsonError(w, "no photo uploaded", http.StatusBadRequest)
		return
	}
	defer file.Close()

	ext := filepath.Ext(header.Filename)
	photoName := fmt.Sprintf("player_%d_%d%s", id, time.Now().UnixNano(), ext)
	photoPath := filepath.Join("assets", "photos", photoName)
	dst, err := os.Create(photoPath)
	if err != nil {
		jsonError(w, "failed to save photo", http.StatusInternalServerError)
		return
	}
	defer dst.Close()
	io.Copy(dst, file)

	adminState := s.state.GetAdminState()
	for _, p := range adminState.Players {
		if p.SerialNumber == id {
			p.PhotoURL = photoPath
			s.state.UpdatePlayer(id, p)
			break
		}
	}

	jsonResponse(w, map[string]string{"status": "ok", "photo_url": photoPath})
}

func (s *Server) handleBid(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ClubID int `json:"club_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := s.state.PlaceBid(req.ClubID); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleNextPlayer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	player, err := s.state.NextPlayer()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, player)
}

func (s *Server) handleSellPlayer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.state.SellPlayer(); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleMarkUnsold(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.state.MarkUnsold(); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleReverseBid(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.state.ReverseBid(); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleEditBalance(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ClubID  int `json:"club_id"`
		Balance int `json:"balance"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := s.state.EditBalance(req.ClubID, req.Balance); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleEditSold(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		PlayerSN  int `json:"player_sn"`
		NewClubID int `json:"new_club_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := s.state.EditPlayerSoldTo(req.PlayerSN, req.NewClubID); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleEditPrice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		PlayerSN int `json:"player_sn"`
		NewPrice int `json:"new_price"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := s.state.EditPlayerPrice(req.PlayerSN, req.NewPrice); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleReorder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Order []int `json:"order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := s.state.ReorderPlayers(req.Order); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleScene(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Scene         string `json:"scene"`
		TeamCheckClub int    `json:"team_check_club"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}
	s.state.SetHUDScene(req.Scene, req.TeamCheckClub)
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleIntermission(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.state.SetIntermission()
	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ClubID int `json:"club_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}
	s.auth.RevokeSession(req.ClubID)
	s.hub.DisconnectClub(req.ClubID)
	jsonResponse(w, map[string]string{"status": "ok"})
}

// Snapshot endpoints
func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	checkpoints, _, err := snapshotpkg.LoadAllCheckpoints("snapshot.log")
	if err != nil {
		jsonError(w, "failed to load snapshots: "+err.Error(), http.StatusInternalServerError)
		return
	}
	jsonResponse(w, checkpoints)
}

func (s *Server) handleRestoreSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Index int `json:"index"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	data, err := snapshotpkg.RestoreCheckpoint("snapshot.log", req.Index)
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := s.state.RestoreFromSnapshot(data); err != nil {
		jsonError(w, "failed to restore: "+err.Error(), http.StatusInternalServerError)
		return
	}

	if s.snapshot != nil {
		s.snapshot.Reset()
	}

	jsonResponse(w, map[string]string{"status": "ok"})
}

func (s *Server) handleDownloadSnapshot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=snapshot.log")
	http.ServeFile(w, r, "snapshot.log")
}

// Receipt endpoint — returns structured data for print
func (s *Server) handleReceipt(w http.ResponseWriter, r *http.Request) {
	adminState := s.state.GetAdminState()

	type PickedPlayer struct {
		IGN       string `json:"ign"`
		RealName  string `json:"real_name"`
		Rank      string `json:"rank"`
		SoldPrice int    `json:"sold_price"`
	}
	type ClubReceipt struct {
		Name          string         `json:"name"`
		Logo          string         `json:"logo"`
		Players       []PickedPlayer `json:"players"`
		TotalSpent    int            `json:"total_spent"`
		PurseRemaining int           `json:"purse_remaining"`
		PlayerCount   int            `json:"player_count"`
	}

	var receipts []ClubReceipt
	for _, club := range adminState.Clubs {
		cr := ClubReceipt{
			Name:           club.Name,
			Logo:           club.Logo,
			PurseRemaining: club.Balance,
		}
		for _, sn := range club.Players {
			for _, p := range adminState.Players {
				if p.SerialNumber == sn {
					cr.Players = append(cr.Players, PickedPlayer{
						IGN:       p.InGameName,
						RealName:  p.RealName,
						Rank:      p.Rank,
						SoldPrice: p.SoldPrice,
					})
					cr.TotalSpent += p.SoldPrice
					break
				}
			}
		}
		cr.PlayerCount = len(cr.Players)
		receipts = append(receipts, cr)
	}

	jsonResponse(w, receipts)
}

// Helpers
func jsonResponse(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func jsonError(w http.ResponseWriter, message string, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
