package main

import (
	"context"
	"database/sql"

	"github.com/heroiclabs/nakama-common/runtime"
	"nakama-plugin/auth"
	"nakama-plugin/match"
	"nakama-plugin/rpc"
)

func InitModule(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, initializer runtime.Initializer) error {
	// Register auth hook — runs after every email login/register
	if err := initializer.RegisterAfterAuthenticateEmail(auth.AfterAuthenticateEmail); err != nil {
		return err
	}

	// Register match handler — Nakama will call NewMatchHandler when a match is created
	if err := initializer.RegisterMatch("tic_tac_toe", match.NewMatchHandler); err != nil {
		return err
	}

	// Register matchmaker hook — Nakama calls this when 2 players are paired.
	// Clients join the queue via: POST /v2/matchmaker (no custom RPC needed).
	// This avoids race conditions — Nakama handles the queue atomically.
	if err := initializer.RegisterMatchmakerMatched(rpc.MatchmakerMatched); err != nil {
		return err
	}

	// Register leaderboard RPC — returns top 10 players + caller's rank.
	if err := initializer.RegisterRpc("get_leaderboard", rpc.GetLeaderboard); err != nil {
		return err
	}

	logger.Info("Tic-Tac-Toe plugin loaded")
	return nil
}