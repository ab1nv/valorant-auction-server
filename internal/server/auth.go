package server

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"sync"
	"time"
	"valorant-auction-server/internal/config"
	"valorant-auction-server/internal/state"
)

type AuthManager struct {
	mu       sync.RWMutex
	cfg      *config.Config
	tokens   map[string]*TokenInfo // token -> info
	appState *state.AuctionState
}

type TokenInfo struct {
	Token     string    `json:"token"`
	Role      string    `json:"role"`
	ClubID    int       `json:"club_id,omitempty"` // only for bidders
	CreatedAt time.Time `json:"created_at"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
}

func NewAuthManager(cfg *config.Config, appState *state.AuctionState) *AuthManager {
	return &AuthManager{
		cfg:      cfg,
		tokens:   make(map[string]*TokenInfo),
		appState: appState,
	}
}

func generateToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Authenticate validates password and returns a token
func (a *AuthManager) Authenticate(role, password string, clubID int, ip, userAgent string) (string, error) {
	var validPassword string
	switch role {
	case "super_admin":
		validPassword = a.cfg.Passwords.SuperAdmin
	case "admin":
		validPassword = a.cfg.Passwords.Admin
	case "bidder":
		validPassword = a.cfg.Passwords.Bidder
	case "stream_mod":
		validPassword = a.cfg.Passwords.StreamMod
	default:
		return "", &AuthError{"invalid role"}
	}

	if password != validPassword {
		return "", &AuthError{"invalid password"}
	}

	// For bidders, enforce single device login
	if role == "bidder" {
		if clubID < 1 || clubID > len(a.cfg.Clubs) {
			return "", &AuthError{"invalid club ID"}
		}
		a.revokeBidderTokens(clubID)
	}

	token := generateToken()
	info := &TokenInfo{
		Token:     token,
		Role:      role,
		ClubID:    clubID,
		CreatedAt: time.Now(),
		IP:        ip,
		UserAgent: userAgent,
	}

	a.mu.Lock()
	a.tokens[token] = info
	a.mu.Unlock()

	// Register bidder session in state
	if role == "bidder" {
		a.appState.RegisterBidderSession(clubID, &state.Session{
			ClubID:      clubID,
			IP:          ip,
			UserAgent:   userAgent,
			Token:       token,
			ConnectedAt: time.Now(),
		})
	}

	return token, nil
}

func (a *AuthManager) revokeBidderTokens(clubID int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for token, info := range a.tokens {
		if info.Role == "bidder" && info.ClubID == clubID {
			delete(a.tokens, token)
		}
	}
	a.appState.RevokeBidderSession(clubID)
}

// ValidateToken checks if a token is valid and returns its info
func (a *AuthManager) ValidateToken(token string) *TokenInfo {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.tokens[token]
}

// RevokeSession revokes all tokens for a specific club bidder
func (a *AuthManager) RevokeSession(clubID int) {
	a.revokeBidderTokens(clubID)
}

// RevokeToken removes a specific token
func (a *AuthManager) RevokeToken(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.tokens, token)
}

// AuthMiddleware protects routes with token-based auth
func (a *AuthManager) AuthMiddleware(requiredRoles []string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Auth-Token")
		if token == "" {
			// Check cookie
			cookie, err := r.Cookie("auth_token")
			if err == nil {
				token = cookie.Value
			}
		}
		if token == "" {
			// Check query param (for WebSocket)
			token = r.URL.Query().Get("token")
		}

		if token == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		info := a.ValidateToken(token)
		if info == nil {
			http.Error(w, "invalid or expired token", http.StatusUnauthorized)
			return
		}

		// Check role
		roleAllowed := false
		for _, role := range requiredRoles {
			if info.Role == role {
				roleAllowed = true
				break
			}
		}
		if !roleAllowed {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		// Add info to context via headers (lightweight approach)
		r.Header.Set("X-Role", info.Role)
		r.Header.Set("X-Club-ID", strconv.Itoa(info.ClubID))
		r.Header.Set("X-Token", token)
		next(w, r)
	}
}

type AuthError struct {
	Message string
}

func (e *AuthError) Error() string {
	return e.Message
}
