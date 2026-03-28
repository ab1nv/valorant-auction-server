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
	tokens   map[string]*TokenInfo
	appState *state.AuctionState
}

type TokenInfo struct {
	Token     string    `json:"token"`
	Role      string    `json:"role"`
	ClubID    int       `json:"club_id,omitempty"`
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

// Authenticate validates password (only for bidders) and returns a token
func (a *AuthManager) Authenticate(role, password string, clubID int, ip, userAgent string) (string, error) {
	switch role {
	case "super_admin", "admin", "stream_mod":
		// No password required for these roles
	case "bidder":
		if clubID < 1 || clubID > len(a.cfg.Clubs) {
			return "", &AuthError{"invalid club ID"}
		}
		// Check per-club password
		expected := a.cfg.GetClubPassword(clubID)
		if password != expected {
			return "", &AuthError{"invalid password"}
		}
		// Enforce single device login for bidders
		a.revokeBidderTokens(clubID)
	default:
		return "", &AuthError{"invalid role"}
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

// ValidateToken checks if a token is valid
func (a *AuthManager) ValidateToken(token string) *TokenInfo {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.tokens[token]
}

// RevokeSession revokes all tokens for a specific club bidder
func (a *AuthManager) RevokeSession(clubID int) {
	a.revokeBidderTokens(clubID)
}

// GetValidTokenInfo checks query, header, and cookie for any valid token.
// It returns the TokenInfo and the string token that successfully validated.
func (a *AuthManager) GetValidTokenInfo(r *http.Request) (*TokenInfo, string) {
	check := func(t string) *TokenInfo {
		if t != "" && t != "null" && t != "undefined" {
			if info := a.ValidateToken(t); info != nil {
				return info
			}
		}
		return nil
	}

	if t := r.URL.Query().Get("token"); t != "" {
		if info := check(t); info != nil {
			return info, t
		}
	}
	if t := r.Header.Get("X-Auth-Token"); t != "" {
		if info := check(t); info != nil {
			return info, t
		}
	}
	if c, err := r.Cookie("auth_token"); err == nil {
		if info := check(c.Value); info != nil {
			return info, c.Value
		}
	}
	return nil, ""
}

// AuthMiddleware protects routes with token-based auth
func (a *AuthManager) AuthMiddleware(requiredRoles []string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info, token := a.GetValidTokenInfo(r)
		if info == nil {
			jsonError(w, "invalid or expired token", http.StatusUnauthorized)
			return
		}

		roleAllowed := false
		for _, role := range requiredRoles {
			if info.Role == role {
				roleAllowed = true
				break
			}
		}
		if !roleAllowed {
			jsonError(w, "forbidden", http.StatusForbidden)
			return
		}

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
