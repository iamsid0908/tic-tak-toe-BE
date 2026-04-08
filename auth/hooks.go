package auth

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/heroiclabs/nakama-common/api"
	"github.com/heroiclabs/nakama-common/runtime"
)

type PlayerStats struct {
	Wins          int `json:"wins"`
	Losses        int `json:"losses"`
	Draws         int `json:"draws"`
	CurrentStreak int `json:"current_streak"`
	BestStreak    int `json:"best_streak"`
}

// AfterAuthenticateEmail runs after every email login/register.
// Only initializes storage for newly created accounts.
func AfterAuthenticateEmail(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, out *api.Session, in *api.AuthenticateEmailRequest) error {
	if !out.Created {
		// Existing user — nothing to initialize
		return nil
	}

	userID, ok := ctx.Value(runtime.RUNTIME_CTX_USER_ID).(string)
	if !ok || userID == "" {
		return runtime.NewError("user ID not found in context", 13)
	}

	stats := PlayerStats{Wins: 0, Losses: 0, Draws: 0, CurrentStreak: 0, BestStreak: 0}
	statsJSON, err := json.Marshal(stats)
	if err != nil {
		return err
	}

	_, err = nk.StorageWrite(ctx, []*runtime.StorageWrite{
		{
			Collection:      "player_stats",
			Key:             "stats",
			UserID:          userID,
			Value:           string(statsJSON),
			PermissionRead:  runtime.STORAGE_PERMISSION_OWNER_READ,
			PermissionWrite: runtime.STORAGE_PERMISSION_NO_WRITE,
		},
	})
	if err != nil {
		logger.Error("Failed to initialize player stats for user %s: %v", userID, err)
		return err
	}

	logger.Info("New user registered, stats initialized: %s", userID)
	return nil
}
