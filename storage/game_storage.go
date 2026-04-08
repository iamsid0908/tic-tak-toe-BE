package storage

import (
	"context"
	"encoding/json"

	"github.com/heroiclabs/nakama-common/runtime"
)

const (
	collection = "player_stats"
	key        = "stats"
)

// PlayerStats mirrors the struct in auth/hooks.go.
// Stored per user in Nakama storage under collection "player_stats", key "stats".
type PlayerStats struct {
	Wins          int `json:"wins"`
	Losses        int `json:"losses"`
	Draws         int `json:"draws"`
	CurrentStreak int `json:"current_streak"`
	BestStreak    int `json:"best_streak"`
}

// UpdateStatsAfterGame updates win/loss/draw counts for both players after a game ends.
// Call this from MatchLoop or MatchLeave when the game reaches StatusDone.
//
//	winnerMark — "X" or "O" mark of the winner ("" or "draw" if draw)
//	loserID    — user ID of the loser  ("" if draw)
//	playerX    — user ID of player X
//	playerO    — user ID of player O
//	isDraw     — true if the game ended in a draw
func UpdateStatsAfterGame(ctx context.Context, nk runtime.NakamaModule, logger runtime.Logger, winnerMark, loserID, playerX, playerO string, isDraw bool) error {
	// Derive the winner's user ID from their mark
	var winnerID string
	if !isDraw {
		if winnerMark == "X" {
			winnerID = playerX
		} else {
			winnerID = playerO
		}
	}
	// Collect both user IDs to read their current stats in one batch call
	userIDs := []string{playerX, playerO}

	// Read current stats for both players from Nakama storage
	records, err := nk.StorageRead(ctx, []*runtime.StorageRead{
		{Collection: collection, Key: key, UserID: playerX},
		{Collection: collection, Key: key, UserID: playerO},
	})
	if err != nil {
		logger.Error("Failed to read player stats: %v", err)
		return err
	}

	// Build a map of userID → stats so we can update each player
	statsMap := make(map[string]*PlayerStats)
	for _, record := range records {
		var s PlayerStats
		if err := json.Unmarshal([]byte(record.Value), &s); err != nil {
			logger.Error("Failed to decode stats for user %s: %v", record.UserId, err)
			continue
		}
		statsMap[record.UserId] = &s
	}

	// If a player has no stats record yet (shouldn't happen, but just in case),
	// initialize them with zeroes
	for _, userID := range userIDs {
		if _, exists := statsMap[userID]; !exists {
			statsMap[userID] = &PlayerStats{}
		}
	}

	// Apply the result to each player's stats
	if isDraw {
		// Both players get a draw and lose their streak
		statsMap[playerX].Draws++
		statsMap[playerX].CurrentStreak = 0
		statsMap[playerO].Draws++
		statsMap[playerO].CurrentStreak = 0
	} else {
		// Winner gets a win and streak increment
		if s, ok := statsMap[winnerID]; ok {
			s.Wins++
			s.CurrentStreak++
			if s.CurrentStreak > s.BestStreak {
				s.BestStreak = s.CurrentStreak
			}
		}
		// Loser gets a loss and streak reset
		if s, ok := statsMap[loserID]; ok {
			s.Losses++
			s.CurrentStreak = 0
		}
	}

	// Write updated stats back for both players in one batch call
	writes := make([]*runtime.StorageWrite, 0, 2)
	for _, userID := range userIDs {
		data, err := json.Marshal(statsMap[userID])
		if err != nil {
			logger.Error("Failed to encode stats for user %s: %v", userID, err)
			continue
		}
		writes = append(writes, &runtime.StorageWrite{
			Collection:      collection,
			Key:             key,
			UserID:          userID,
			Value:           string(data),
			PermissionRead:  runtime.STORAGE_PERMISSION_OWNER_READ,
			PermissionWrite: runtime.STORAGE_PERMISSION_NO_WRITE,
		})
	}

	if _, err := nk.StorageWrite(ctx, writes); err != nil {
		logger.Error("Failed to write updated player stats: %v", err)
		return err
	}

	logger.Info("Stats updated — winner: %s, loser: %s, draw: %v", winnerID, loserID, isDraw)
	return nil
}