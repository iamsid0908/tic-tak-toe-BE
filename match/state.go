package match

import "time"

const (
	TurnTimeLimit = 30 * time.Second // each player has 30 seconds to move

	StatusWaiting = "waiting" // waiting for second player to join
	StatusPlaying = "playing" // game in progress
	StatusDone    = "done"    // game over

	MarkX = "X"
	MarkO = "O"

	WinnerDraw    = "draw"
	WinnerTimeout = "timeout" // loser ran out of time
)

// GameState holds the full state of a single match.
// This is stored in Nakama's match loop and broadcast to both players.
type GameState struct {
	Board       [9]string // "X", "O", or "" for each cell (0–8)
	PlayerX     string    // user ID of X player
	PlayerO     string    // user ID of O player
	CurrentTurn string    // "X" or "O" — whose turn it is
	Status      string    // StatusWaiting / StatusPlaying / StatusDone
	Winner      string    // "X", "O", WinnerDraw, WinnerTimeout, or ""
	LoserID     string    // user ID of the player who lost (timeout or loss)
	TurnStarted time.Time // when the current turn started (for timeout tracking)
}

// MoveMessage is what the client sends when making a move.
type MoveMessage struct {
	Position int `json:"position"` // 0–8 board index
}

// GameOverMessage is what the server broadcasts when the game ends.
type GameOverMessage struct {
	Winner  string `json:"winner"`           // "X", "O", "draw", "timeout"
	LoserID string `json:"loser_id"`         // user ID of loser
	Reason  string `json:"reason"`           // "move", "draw", "timeout"
}

// NewGameState creates a fresh game state with two players.
// playerX and playerO are Nakama user IDs.
func NewGameState(playerX, playerO string) *GameState {
	return &GameState{
		Board:       [9]string{},
		PlayerX:     playerX,
		PlayerO:     playerO,
		CurrentTurn: MarkX, // X always goes first
		Status:      StatusPlaying,
		Winner:      "",
		LoserID:     "",
		TurnStarted: time.Now(),
	}
}

// CurrentPlayerID returns the user ID of whoever's turn it is.
func (s *GameState) CurrentPlayerID() string {
	if s.CurrentTurn == MarkX {
		return s.PlayerX
	}
	return s.PlayerO
}

// OpponentMark returns the mark of the other player.
func (s *GameState) OpponentMark() string {
	if s.CurrentTurn == MarkX {
		return MarkO
	}
	return MarkX
}

// IsTurnTimedOut returns true if the current player has exceeded 30 seconds.
func (s *GameState) IsTurnTimedOut() bool {
	return time.Since(s.TurnStarted) > TurnTimeLimit
}

// RemainingSeconds returns how many seconds the current player has left.
func (s *GameState) RemainingSeconds() int {
	remaining := TurnTimeLimit - time.Since(s.TurnStarted)
	if remaining < 0 {
		return 0
	}
	return int(remaining.Seconds())
}
