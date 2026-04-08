package match

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/heroiclabs/nakama-common/runtime"
	"nakama-plugin/storage"
)

// Op codes define the type of message being sent between client and server.
// Client sends OpCodeMove, server sends OpCodeGameState and OpCodeGameOver.
const (
	OpCodeMove      = 1 // client → server: player is making a move
	OpCodeGameState = 2 // server → clients: current board state
	OpCodeGameOver  = 3 // server → clients: game has ended
)

// MatchHandler is the struct that implements Nakama's match interface.
// Nakama calls its 7 methods at the right moments during a match lifecycle.
type MatchHandler struct{}

// NewMatchHandler is the constructor Nakama uses to create a new match handler.
// Registered in main.go via initializer.RegisterMatch("tic_tac_toe", match.NewMatchHandler)
func NewMatchHandler(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule) (runtime.Match, error) {
	return &MatchHandler{}, nil
}

// MatchInit is called once when the match is first created.
// Returns: initial state, tick rate (how often MatchLoop runs per second), and a label.
func (m *MatchHandler) MatchInit(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, params map[string]interface{}) (interface{}, int, string) {
	// Create an empty game state — no players yet, status is "waiting"
	state := NewGameState("", "")
	state.Status = StatusWaiting

	// MatchLoop will be called 10 times per second
	tickRate := 10

	// Label helps clients find this match type
	label := "tic_tac_toe"

	logger.Info("Match created, waiting for players")
	return state, tickRate, label
}

// MatchJoinAttempt is called when a player tries to join the match.
// Return (state, true, "") to accept or (state, false, "reason") to reject.
func (m *MatchHandler) MatchJoinAttempt(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, dispatcher runtime.MatchDispatcher, tick int64, state interface{}, presence runtime.Presence, metadata map[string]string) (interface{}, bool, string) {
	// Cast the generic state back to our GameState type
	gs, ok := state.(*GameState)
	if !ok {
		return state, false, "invalid state"
	}

	// Only allow joining if we are still waiting for players
	if gs.Status != StatusWaiting {
		return state, false, "match already started"
	}

	// Reject if both player slots are already filled
	if gs.PlayerX != "" && gs.PlayerO != "" {
		return state, false, "match is full"
	}

	// Accept the player
	logger.Info("Player joining: %s", presence.GetUserId())
	return state, true, ""
}

// MatchJoin is called after a player has been accepted into the match.
// This is where we assign X or O and start the game when both players are in.
func (m *MatchHandler) MatchJoin(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, dispatcher runtime.MatchDispatcher, tick int64, state interface{}, presences []runtime.Presence) interface{} {
	gs := state.(*GameState)

	for _, presence := range presences {
		userID := presence.GetUserId()

		// First player to join gets X, second gets O
		if gs.PlayerX == "" {
			gs.PlayerX = userID
			logger.Info("Player X joined: %s", userID)
		} else if gs.PlayerO == "" {
			gs.PlayerO = userID
			logger.Info("Player O joined: %s", userID)
		}
	}

	// If both players are now in, start the game
	if gs.PlayerX != "" && gs.PlayerO != "" {
		gs = NewGameState(gs.PlayerX, gs.PlayerO) // reset with both players set

		// Broadcast the initial board state to both players
		data, _ := json.Marshal(gs)
		_ = dispatcher.BroadcastMessage(OpCodeGameState, data, nil, nil, true)

		logger.Info("Both players joined — game started. X: %s, O: %s", gs.PlayerX, gs.PlayerO)
	}

	return gs
}

// MatchLeave is called when a player disconnects from the match.
// If the game is still in progress, the disconnected player loses.
func (m *MatchHandler) MatchLeave(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, dispatcher runtime.MatchDispatcher, tick int64, state interface{}, presences []runtime.Presence) interface{} {
	gs := state.(*GameState)

	// If the game was in progress, the leaver loses immediately
	if gs.Status == StatusPlaying {
		for _, presence := range presences {
			leaverID := presence.GetUserId()

			// Determine who left and who wins
			if leaverID == gs.PlayerX {
				gs.Status = StatusDone
				gs.Winner = MarkO
				gs.LoserID = gs.PlayerX
			} else if leaverID == gs.PlayerO {
				gs.Status = StatusDone
				gs.Winner = MarkX
				gs.LoserID = gs.PlayerO
			}

			// Save stats — disconnecting player loses
			_ = storage.UpdateStatsAfterGame(ctx, nk, logger, gs.Winner, gs.LoserID, gs.PlayerX, gs.PlayerO, false)

			// Broadcast game over to remaining player
			msg := &GameOverMessage{
				Winner:  gs.Winner,
				LoserID: gs.LoserID,
				Reason:  "disconnect",
			}
			data, _ := json.Marshal(msg)
			_ = dispatcher.BroadcastMessage(OpCodeGameOver, data, nil, nil, true)

			logger.Info("Player disconnected: %s — %s wins", leaverID, gs.Winner)
		}
	}

	return gs
}

// MatchLoop is the game engine — called 10 times per second by Nakama.
// This is where we: check timeouts, process incoming moves, and broadcast state.
func (m *MatchHandler) MatchLoop(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, dispatcher runtime.MatchDispatcher, tick int64, state interface{}, messages []runtime.MatchData) interface{} {
	gs := state.(*GameState)

	// If game is over, return nil to tell Nakama to end the match
	if gs.Status == StatusDone {
		return nil
	}

	// Only check timeout if game is actively playing (not waiting for second player)
	if gs.Status == StatusPlaying {
		// Check if current player has exceeded 30 seconds
		if gs.IsTurnTimedOut() {
			logger.Info("Player %s timed out", gs.CurrentPlayerID())

			// Apply timeout — current player loses immediately
			msg := ApplyTimeout(gs)

			// Save stats — loser is the timed-out player
			_ = storage.UpdateStatsAfterGame(ctx, nk, logger, msg.Winner, msg.LoserID, gs.PlayerX, gs.PlayerO, false)

			// Broadcast game over to both players
			data, _ := json.Marshal(msg)
			_ = dispatcher.BroadcastMessage(OpCodeGameOver, data, nil, nil, true)

			return gs
		}
	}

	// Process all incoming messages (moves) from clients
	for _, message := range messages {
		// Only process move messages
		if message.GetOpCode() != OpCodeMove {
			continue
		}

		senderID := message.GetUserId()

		// Figure out which mark (X or O) this sender is
		var mark string
		if senderID == gs.PlayerX {
			mark = MarkX
		} else if senderID == gs.PlayerO {
			mark = MarkO
		} else {
			// Unknown sender — ignore
			continue
		}

		// Decode the move message from JSON
		var move MoveMessage
		if err := json.Unmarshal(message.GetData(), &move); err != nil {
			logger.Warn("Invalid move message from %s: %v", senderID, err)
			continue
		}

		// Validate the move — wrong turn, out of bounds, cell taken etc.
		if err := ValidateMove(gs, move.Position, mark); err != nil {
			logger.Warn("Invalid move from %s: %v", senderID, err)
			continue // ignore bad moves, don't crash
		}

		// Apply the move to the board
		gameOver := ApplyMove(gs, move.Position, mark)

		if gameOver != nil {
			// Save stats — draw has no winner/loser IDs
			isDraw := gameOver.Winner == WinnerDraw
			_ = storage.UpdateStatsAfterGame(ctx, nk, logger, gameOver.Winner, gameOver.LoserID, gs.PlayerX, gs.PlayerO, isDraw)

			// Broadcast the final board state first so both clients see the winning move
			stateData, _ := json.Marshal(gs)
			_ = dispatcher.BroadcastMessage(OpCodeGameState, stateData, nil, nil, true)

			// Then broadcast game over
			overData, _ := json.Marshal(gameOver)
			_ = dispatcher.BroadcastMessage(OpCodeGameOver, overData, nil, nil, true)
			logger.Info("Game over — winner: %s, reason: %s", gameOver.Winner, gameOver.Reason)
		} else {
			// Game continues — broadcast updated board state
			data, _ := json.Marshal(gs)
			_ = dispatcher.BroadcastMessage(OpCodeGameState, data, nil, nil, true)
		}
	}

	return gs
}

// MatchTerminate is called when Nakama is shutting down the match forcefully.
// We broadcast a notice so clients know the match ended unexpectedly.
func (m *MatchHandler) MatchTerminate(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, dispatcher runtime.MatchDispatcher, tick int64, state interface{}, graceSeconds int) interface{} {
	logger.Warn("Match is being terminated by server")

	msg := &GameOverMessage{
		Winner: "",
		Reason: "server_shutdown",
	}
	data, _ := json.Marshal(msg)
	_ = dispatcher.BroadcastMessage(OpCodeGameOver, data, nil, nil, true)

	return state
}

// MatchSignal is called when an admin sends a signal to the match.
// Not used in this game — just return state unchanged.
func (m *MatchHandler) MatchSignal(ctx context.Context, logger runtime.Logger, db *sql.DB, nk runtime.NakamaModule, dispatcher runtime.MatchDispatcher, tick int64, state interface{}, data string) (interface{}, string) {
	return state, ""
}