package config

import (
	"encoding/json"
	"os"
)

type ClubConfig struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Logo     string `json:"logo"`
	Password string `json:"password"`
}

type BidIncrements struct {
	HighTier int `json:"high_tier"`
	LowTier  int `json:"low_tier"`
}

type Config struct {
	ServerPort              int            `json:"server_port"`
	Clubs                   []ClubConfig   `json:"clubs"`
	StartingBalance         int            `json:"starting_balance"`
	MaxPlayersPerTeam       int            `json:"max_players_per_team"`
	MinPlayersPerTeam       int            `json:"min_players_per_team"`
	MainPlayers             int            `json:"main_players"`
	SubstitutePlayers       int            `json:"substitute_players"`
	Pricing                 map[string]int `json:"pricing"`
	BidIncrements           BidIncrements  `json:"bid_increments"`
	HighTierRanks           []string       `json:"high_tier_ranks"`
	SnapshotIntervalSeconds int            `json:"snapshot_interval_seconds"`
}

func (c *Config) IsHighTier(rank string) bool {
	for _, r := range c.HighTierRanks {
		if r == rank {
			return true
		}
	}
	return false
}

func (c *Config) GetBidIncrement(rank string) int {
	if c.IsHighTier(rank) {
		return c.BidIncrements.HighTier
	}
	return c.BidIncrements.LowTier
}

func (c *Config) GetBasePrice(rank string) int {
	if price, ok := c.Pricing[rank]; ok {
		return price
	}
	return 0
}

// GetClubPassword returns the password for a specific club ID
func (c *Config) GetClubPassword(clubID int) string {
	for _, club := range c.Clubs {
		if club.ID == clubID {
			if club.Password == "" {
				return "12345678"
			}
			return club.Password
		}
	}
	return "12345678"
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
