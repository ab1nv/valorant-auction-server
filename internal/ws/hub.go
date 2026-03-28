package ws

import (
	"log"
	"sync"

	"github.com/gorilla/websocket"
)

type Hub struct {
	mu         sync.RWMutex
	clients    map[*Client]bool
	broadcast  chan []byte
	register   chan *Client
	unregister chan *Client
}

func NewHub() *Hub {
	return &Hub{
		clients:    make(map[*Client]bool),
		broadcast:  make(chan []byte, 256),
		register:   make(chan *Client),
		unregister: make(chan *Client),
	}
}

func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			h.mu.Unlock()
			log.Printf("[WS] Client connected: role=%s club=%d", client.Role, client.ClubID)

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				close(client.send)
			}
			h.mu.Unlock()
			log.Printf("[WS] Client disconnected: role=%s club=%d", client.Role, client.ClubID)

		case message := <-h.broadcast:
			h.mu.RLock()
			for client := range h.clients {
				select {
				case client.send <- message:
				default:
					close(client.send)
					delete(h.clients, client)
				}
			}
			h.mu.RUnlock()
		}
	}
}

// BroadcastToRole sends a message to all clients with a specific role
func (h *Hub) BroadcastToRole(role string, message []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.Role == role {
			select {
			case client.send <- message:
			default:
				close(client.send)
				delete(h.clients, client)
			}
		}
	}
}

// BroadcastToClub sends a message to a specific club's bidder
func (h *Hub) BroadcastToClub(clubID int, message []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.Role == "bidder" && client.ClubID == clubID {
			select {
			case client.send <- message:
			default:
				close(client.send)
				delete(h.clients, client)
			}
		}
	}
}

// BroadcastAll sends a message to all connected clients
func (h *Hub) BroadcastAll(message []byte) {
	h.broadcast <- message
}

// DisconnectClub disconnects all WebSocket clients for a specific club
func (h *Hub) DisconnectClub(clubID int) {
	h.mu.RLock()
	var toDisconnect []*Client
	for client := range h.clients {
		if client.Role == "bidder" && client.ClubID == clubID {
			toDisconnect = append(toDisconnect, client)
		}
	}
	h.mu.RUnlock()

	for _, client := range toDisconnect {
		client.conn.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, "session_revoked"))
		h.unregister <- client
	}
}

// GetClients returns a list of connected client info
func (h *Hub) GetClients() []ClientInfo {
	h.mu.RLock()
	defer h.mu.RUnlock()

	var infos []ClientInfo
	for client := range h.clients {
		infos = append(infos, ClientInfo{
			Role:   client.Role,
			ClubID: client.ClubID,
			IP:     client.IP,
		})
	}
	return infos
}

type ClientInfo struct {
	Role   string `json:"role"`
	ClubID int    `json:"club_id"`
	IP     string `json:"ip"`
}

func (h *Hub) Register(c *Client) {
	h.register <- c
}

func (h *Hub) Unregister(c *Client) {
	h.unregister <- c
}
