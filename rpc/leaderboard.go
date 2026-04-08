package rpc

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/heroiclabs/nakama-common/runtime"
)

type LeaderboardEntry struct {
	Rank          int    `json:"rank"`
	UserID        string `json:"user_id"`
	Username      string `json:"username"`
	Wins          int    `json:"wins"`
	Losses        int    `json:"losses"`
	Draws         int    `json:"draws"`
	CurrentStreak int    `json:"current_streak"`
	BestStreak    int    `json:"best_streak"`
}

type LeaderboardResponse struct {
	TopTen []LeaderboardEntry `json:"top_ten"`
	MyRank int                `json:"my_rank"`
}

// GetLeaderboard is an authenticated RPC that returns:
//   - top 10 players ranked by win count
//   - the calling user's rank (even if outside top 10)
func GetLeaderboard(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, payload string) (string, error) {
	callerID, ok := ctx.Value(runtime.RUNTIME_CTX_USER_ID).(string)
	if !ok || callerID == "" {
		return "", runtime.NewError("unauthenticated", 16)
	}

	// ── Top 10 ───────────────────────────────────────────────────────────────
	//
	// Join storage with users to get display names in a single query.
	// value is JSONB in Nakama's postgres schema, so ->>'field' extracts text.
	rows, err := db.QueryContext(ctx, `
		SELECT
			ROW_NUMBER() OVER (ORDER BY (s.value->>'wins')::int DESC) AS rank,
			s.user_id::text,
			COALESCE(NULLIF(u.display_name, ''), u.username) AS username,
			(s.value->>'wins')::int,
			COALESCE((s.value->>'losses')::int, 0),
			COALESCE((s.value->>'draws')::int, 0),
			COALESCE((s.value->>'current_streak')::int, 0),
			COALESCE((s.value->>'best_streak')::int, 0)
		FROM storage s
		JOIN users u ON u.id = s.user_id
		WHERE s.collection = 'player_stats' AND s.key = 'stats'
		ORDER BY (s.value->>'wins')::int DESC
		LIMIT 10
	`)
	if err != nil {
		logger.Error("Leaderboard query failed: %v", err)
		return "", runtime.NewError("failed to fetch leaderboard", 13)
	}
	defer rows.Close()

	topTen := make([]LeaderboardEntry, 0, 10)
	for rows.Next() {
		var e LeaderboardEntry
		if err := rows.Scan(&e.Rank, &e.UserID, &e.Username, &e.Wins, &e.Losses, &e.Draws, &e.CurrentStreak, &e.BestStreak); err != nil {
			logger.Warn("Leaderboard row scan error: %v", err)
			continue
		}
		topTen = append(topTen, e)
	}
	if err := rows.Err(); err != nil {
		logger.Error("Leaderboard rows error: %v", err)
		return "", runtime.NewError("failed to read leaderboard", 13)
	}

	// ── Caller's rank ─────────────────────────────────────────────────────────
	//
	// Count how many players have strictly more wins than the caller.
	// Rank = that count + 1.
	var myRank int
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*) + 1
		FROM storage
		WHERE collection = 'player_stats' AND key = 'stats'
		  AND (value->>'wins')::int > COALESCE(
			(SELECT (value->>'wins')::int FROM storage
			 WHERE collection = 'player_stats' AND key = 'stats' AND user_id = $1::uuid),
			0
		  )
	`, callerID).Scan(&myRank)
	if err != nil {
		logger.Warn("Could not fetch caller rank: %v", err)
		myRank = 0 // 0 = unknown
	}

	// ── Response ─────────────────────────────────────────────────────────────
	resp := LeaderboardResponse{
		TopTen: topTen,
		MyRank: myRank,
	}
	out, err := json.Marshal(resp)
	if err != nil {
		return "", runtime.NewError("failed to encode response", 13)
	}
	return string(out), nil
}