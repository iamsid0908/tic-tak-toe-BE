package rpc

import (
	"context"
	"database/sql"

	"github.com/heroiclabs/nakama-common/runtime"
)

// MatchmakerMatched is called automatically by Nakama when 2 players are paired
// via the matchmaker queue. Clients add themselves to the queue by calling:
//
//	POST /v2/matchmaker   with body: {"min_count": 2, "max_count": 2}
//
// Nakama handles the queuing atomically — no race condition possible.
// When exactly 2 players are in the queue, Nakama calls this function.
// We create the match here and return the match ID.
// Nakama then notifies both players with the match ID automatically.
func MatchmakerMatched(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, entries []runtime.MatchmakerEntry) (string, error) {
	// entries contains exactly 2 matched players
	for _, entry := range entries {
		logger.Info("Matched player: %s", entry.GetPresence().GetUserId())
	}

	// Create the tic_tac_toe match — this triggers MatchInit in match/match.go
	matchID, err := nk.MatchCreate(ctx, "tic_tac_toe", map[string]interface{}{})
	if err != nil {
		logger.Error("Failed to create match: %v", err)
		return "", runtime.NewError("failed to create match", 13)
	}

	logger.Info("Match created: %s — both players will be notified", matchID)

	// Returning matchID tells Nakama to send it to both matched players.
	// Clients receive a matchmaker_matched socket event and connect via WebSocket.
	return matchID, nil
}