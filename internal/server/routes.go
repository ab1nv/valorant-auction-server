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

	// Hook up state broadcasting
	appState.SetBroadcast(func(msgType string, data interface{}) {
		s.broadcastState(msgType)
	})

	// Hook up snapshot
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

	// Login pages
	s.mux.HandleFunc("/", s.handleIndex)
	s.mux.HandleFunc("/login/", s.handleLoginPage)

	// Auth API
	s.mux.HandleFunc("/api/auth", s.handleAuth)

	// Dashboard pages (cookie-based auth check in handler)
	s.mux.HandleFunc("/super-admin", s.handleDashboardPage("super_admin", "web/templates/super_admin.html"))
	s.mux.HandleFunc("/admin", s.handleDashboardPage("admin", "web/templates/admin.html"))
	s.mux.HandleFunc("/bidder/", s.handleBidderPage)
	s.mux.HandleFunc("/stream-mod", s.handleDashboardPage("stream_mod", "web/templates/stream_mod.html"))
	s.mux.HandleFunc("/obs", s.handleOBSPage)

	// WebSocket
	s.mux.HandleFunc("/ws", s.handleWebSocket)

	// API endpoints
	s.mux.HandleFunc("/api/state", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin", "bidder", "stream_mod"}, s.handleGetState))
	s.mux.HandleFunc("/api/players", s.handlePlayers)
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
		[]string{"super_admin", "stream_mod"}, s.handleScene))
	s.mux.HandleFunc("/api/intermission", s.auth.AuthMiddleware(
		[]string{"super_admin", "admin", "stream_mod"}, s.handleIntermission))
	s.mux.HandleFunc("/api/revoke-session", s.auth.AuthMiddleware(
		[]string{"super_admin"}, s.handleRevokeSession))
	s.mux.HandleFunc("/api/snapshot/load", s.auth.AuthMiddleware(
		[]string{"super_admin"}, s.handleLoadSnapshot))
	s.mux.HandleFunc("/api/snapshot/download", s.auth.AuthMiddleware(
		[]string{"super_admin"}, s.handleDownloadSnapshot))
}

// broadcastState sends updated state to all connected clients based on their role
func (s *Server) broadcastState(msgType string) {
	adminState := s.state.GetAdminState()
	obsState := s.state.GetOBSState()
	superAdminState := s.state.GetSuperAdminState()

	// Send to admins
	if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: adminState}); err == nil {
		s.hub.BroadcastToRole("admin", data)
	}

	// Send to super admins
	if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: superAdminState}); err == nil {
		s.hub.BroadcastToRole("super_admin", data)
	}

	// Send to stream mods
	if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: obsState}); err == nil {
		s.hub.BroadcastToRole("stream_mod", data)
	}

	// Send to OBS
	if msgType == "player_sold" {
		obsState.PlaySound = "hammer"
	}
	if data, err := json.Marshal(state.WSMessage{Type: msgType, Data: obsState}); err == nil {
		s.hub.BroadcastToRole("obs", data)
	}

	// Send to each bidder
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
	http.Redirect(w, r, "/login/admin", http.StatusFound)
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "web/templates/login.html")
}

func (s *Server) handleDashboardPage(role, templatePath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Check cookie auth
		cookie, err := r.Cookie("auth_token")
		if err != nil {
			http.Redirect(w, r, "/login/"+role, http.StatusFound)
			return
		}
		info := s.auth.ValidateToken(cookie.Value)
		if info == nil || info.Role != role {
			http.Redirect(w, r, "/login/"+role, http.StatusFound)
			return
		}
		http.ServeFile(w, r, templatePath)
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

func (s *Server) handleOBSPage(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "web/templates/obs.html")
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

	// If bidder, disconnect previous WebSocket connections
	if req.Role == "bidder" {
		s.hub.DisconnectClub(req.ClubID)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "auth_token",
		Value:    token,
		Path:     "/",
		HttpOnly: false, // JS needs to read it for WebSocket
		SameSite: http.SameSiteLaxMode,
		MaxAge:   86400, // 24 hours
	})

	jsonResponse(w, map[string]interface{}{
		"token":   token,
		"role":    req.Role,
		"club_id": req.ClubID,
	})
}

// WebSocket handler
func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	role := r.URL.Query().Get("role")
	clubIDStr := r.URL.Query().Get("club_id")

	// OBS doesn't need auth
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
		// Handle incoming WS messages from clients if needed
		s.handleWSMessage(c, msg)
	})

	// Send initial state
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
	// WebSocket messages from clients can be handled here for future features
	log.Printf("[WS] Received message type=%s from role=%s", wsMsg.Type, client.Role)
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
		// Add player — requires admin or super_admin
		token := r.Header.Get("X-Auth-Token")
		if token == "" {
			if c, err := r.Cookie("auth_token"); err == nil {
				token = c.Value
			}
		}
		info := s.auth.ValidateToken(token)
		if info == nil || (info.Role != "admin" && info.Role != "super_admin") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		// Handle multipart form for photo upload
		r.ParseMultipartForm(10 << 20) // 10MB max

		var player state.Player
		player.RealName = r.FormValue("real_name")
		player.InGameName = r.FormValue("in_game_name")
		player.Age, _ = strconv.Atoi(r.FormValue("age"))
		player.Rank = r.FormValue("rank")
		player.Achievements = r.FormValue("achievements")
		player.AgentType = r.FormValue("agent_type")
		player.Remarks = r.FormValue("remarks")

		// Handle photo upload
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
		token := r.Header.Get("X-Auth-Token")
		if token == "" {
			if c, err := r.Cookie("auth_token"); err == nil {
				token = c.Value
			}
		}
		info := s.auth.ValidateToken(token)
		if info == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		jsonResponse(w, s.state.GetAdminState().Players)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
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
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	// Extract ID from path /api/players/{id}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/players/"), "/")
	if len(parts) == 0 {
		http.Error(w, "missing player id", http.StatusBadRequest)
		return
	}

	// Check if this is a photo upload
	if len(parts) >= 2 && parts[1] == "photo" {
		s.handlePlayerPhoto(w, r, parts[0])
		return
	}

	id, err := strconv.Atoi(parts[0])
	if err != nil {
		http.Error(w, "invalid player id", http.StatusBadRequest)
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
		http.Error(w, "invalid player id", http.StatusBadRequest)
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

	// Update player with new photo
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

func (s *Server) handleLoadSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.ParseMultipartForm(50 << 20) // 50MB max
	file, _, err := r.FormFile("snapshot")
	if err != nil {
		jsonError(w, "no snapshot file uploaded", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Save to temp file
	tmpPath := "snapshot_upload.tmp"
	dst, err := os.Create(tmpPath)
	if err != nil {
		jsonError(w, "failed to save upload", http.StatusInternalServerError)
		return
	}
	io.Copy(dst, file)
	dst.Close()
	defer os.Remove(tmpPath)

	// Load and apply
	checkpoint, _, err := snapshotpkg.LoadSnapshot(tmpPath)
	if err != nil {
		jsonError(w, "failed to parse snapshot: "+err.Error(), http.StatusBadRequest)
		return
	}
	if checkpoint == nil {
		jsonError(w, "no checkpoint found in snapshot", http.StatusBadRequest)
		return
	}

	if err := s.state.RestoreFromSnapshot(checkpoint); err != nil {
		jsonError(w, "failed to restore: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Reset snapshot engine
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
