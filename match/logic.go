package match

import (
	"fmt"
	"time"
)

var winLines = [8][3]int{
	{0, 1, 2}, {3, 4, 5}, {6, 7, 8}, // rows
	{0, 3, 6}, {1, 4, 7}, {2, 5, 8}, // cols
	{0, 4, 8}, {2, 4, 6}, // diagonals
}

func ValidateMove(state *GameState, pos int, mark string) error {
	if state.Status != StatusPlaying {
		return fmt.Errorf("game is not active")
	}
	if state.CurrentTurn != mark {
		return fmt.Errorf("not your turn")
	}
	if pos < 0 || pos > 8 {
		return fmt.Errorf("position out of bounds: %d", pos)
	}
	if state.Board[pos] != "" {
		return fmt.Errorf("cell %d already taken", pos)
	}
	return nil
}

func CheckWinner(board [9]string) string {
	for _, line := range winLines {
		a, b, c := line[0], line[1], line[2]
		if board[a] != "" && board[a] == board[b] && board[b] == board[c] {
			return board[a]
		}
	}
	return ""
}

func CheckDraw(board [9]string) bool {
	if CheckWinner(board) != "" {
		return false
	}
	for _, cell := range board {
		if cell == "" {
			return false
		}
	}
	return true
}

func ApplyMove(state *GameState, pos int, mark string) *GameOverMessage {
	state.Board[pos] = mark

	if winner := CheckWinner(state.Board); winner != "" {
		state.Status = StatusDone
		state.Winner = winner
		if winner == MarkX {
			state.LoserID = state.PlayerO
		} else {
			state.LoserID = state.PlayerX
		}
		return &GameOverMessage{
			Winner:  winner,
			LoserID: state.LoserID,
			Reason:  "move",
		}
	}

	if CheckDraw(state.Board) {
		state.Status = StatusDone
		state.Winner = WinnerDraw
		return &GameOverMessage{
			Winner: WinnerDraw,
			Reason: "draw",
		}
	}

	// Game continues — switch turn and reset timer
	state.CurrentTurn = state.OpponentMark()
	state.TurnStarted = time.Now()
	return nil
}

func ApplyTimeout(state *GameState) *GameOverMessage {
	loserID := state.CurrentPlayerID()

	state.Status = StatusDone
	state.Winner = state.OpponentMark()
	state.LoserID = loserID

	return &GameOverMessage{
		Winner:  state.Winner,
		LoserID: loserID,
		Reason:  "timeout",
	}
}
