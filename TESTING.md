# Multiplayer Testing Guide

## Overview

This guide documents how to manually test the full multiplayer flow end-to-end: two players finding a match, playing a game, and verifying that scores and the leaderboard update correctly.

The core testing method is simple — open the frontend in **two separate browser windows** (or two different browsers), log in with **two different accounts**, and click **Find Match** in both. Nakama's matchmaker pairs them automatically.

---

## Prerequisites

- Server is running: `docker compose up -d`
- Frontend is running and pointed at `http://localhost:7350`
- Two test accounts exist (or will be created on first login)

---

## Test Accounts (Suggested)

| Account | Email | Password | Role in test |
|---------|-------|----------|--------------|
| Player 1 | `player1@test.com` | `test1234` | Browser Window 1 |
| Player 2 | `player2@test.com` | `test1234` | Browser Window 2 |

---

## Full End-to-End Test Walkthrough

### Step 1 — Open Two Browser Windows

Open the frontend URL in **two separate windows**. Use any of these combinations:

| Option | Window 1 | Window 2 |
|--------|----------|----------|
| Same browser | Normal window | Incognito/Private window |
| Two browsers | Chrome | Firefox (or Edge) |
| Same browser | Tab 1 | Tab 2 (works if sessions are independent) |

> Using a normal + incognito window in the same browser is the easiest option — they have completely separate localStorage and cookies so sessions do not bleed into each other.

---

### Step 2 — Log In with Different Accounts

In **Window 1**: log in as `player1@test.com`
In **Window 2**: log in as `player2@test.com`

Both accounts are created automatically on first login if they do not exist yet (`created: true` in the auth response). The server initializes a zeroed stats record (`wins: 0, losses: 0, draws: 0`) for each new account immediately.

**Verify:** Both windows show the logged-in state (username/avatar, etc.).

---

### Step 3 — Note Current Stats Before the Game

Before starting a match, record the current stats for both players so you can verify the update afterwards.

Check stats via the admin console or the storage API:

```
GET http://localhost:7350/v2/storage/player_stats
Authorization: Bearer <token>
```

Or in the admin console at `http://localhost:7351` → Storage → `player_stats` → `stats`.

Expected initial state (fresh accounts):
```json
{ "wins": 0, "losses": 0, "draws": 0, "current_streak": 0, "best_streak": 0 }
```

---

### Step 4 — Click "Find Match" in Both Windows

Click the **Find Match** button in **Window 1** first, then immediately in **Window 2**.

**What happens under the hood:**
1. Both clients call `POST /v2/matchmaker` with `{"min_count": 2, "max_count": 2}`
2. Nakama's matchmaker detects 2 players in the queue
3. The `MatchmakerMatched` hook fires — it calls `nk.MatchCreate("tic_tac_toe", ...)` and returns the match ID
4. Nakama sends a `matchmaker_matched` WebSocket event to both clients with the same `match_id`
5. Both clients automatically join the match
6. `MatchInit` → `MatchJoinAttempt` → `MatchJoin` fires for each player
7. When the second player joins, `NewGameState` is called — the server broadcasts the initial board state (OpCode 2) to both

**Expected result:** Both windows transition to the game board simultaneously. One player is assigned **X**, the other **O**. X always goes first.

---

### Step 5 — Play the Game

Take turns making moves. Moves must be made from the correct player's window (the one whose turn it is).

**Move flow per turn:**
1. The current player clicks a cell in their window
2. Client sends OpCode 1: `{"position": <0-8>}` (base64 encoded) over WebSocket
3. Server validates the move in `MatchLoop` (runs every 100ms)
4. If valid: `ApplyMove` updates the board, switches `CurrentTurn`, resets the 30s timer
5. Server broadcasts updated `GameState` (OpCode 2) to **both** clients
6. **Both windows update simultaneously**

**Things to verify during play:**
- [ ] The opponent's move appears on your board without refreshing
- [ ] It is impossible to click a cell when it is not your turn (client-side guard)
- [ ] Already-taken cells cannot be overwritten
- [ ] The turn indicator updates correctly after each move
- [ ] The 30-second countdown resets after each move

---

### Step 6 — Verify Game End Conditions

Test each end condition separately.

#### 6a — Win by completing a line

Make moves that result in one player completing a row, column, or diagonal.

Win lines:
```
Rows:       0-1-2,  3-4-5,  6-7-8
Columns:    0-3-6,  1-4-7,  2-5-8
Diagonals:  0-4-8,  2-4-6
```

**Expected result:**
- Server broadcasts OpCode 2 with the final board state
- Server broadcasts OpCode 3: `{"winner": "X" or "O", "loser_id": "<uuid>", "reason": "move"}`
- Both windows display the win/loss result
- Stats update: winner gets `wins++`, `current_streak++`; loser gets `losses++`, `current_streak = 0`

#### 6b — Draw

Fill the entire board with no winner.

**Expected result:**
- Server broadcasts OpCode 3: `{"winner": "draw", "loser_id": "", "reason": "draw"}`
- Both windows show "draw"
- Stats update: both players get `draws++`, both `current_streak = 0`

#### 6c — Timeout (30-second rule)

Start a game, then do nothing on one player's turn for 30 seconds.

**Expected result:**
- Server detects timeout in `MatchLoop` (within 100ms of the 30s mark)
- Server broadcasts OpCode 3: `{"winner": "X" or "O", "loser_id": "<timed_out_player_uuid>", "reason": "timeout"}`
- The player who timed out loses; the other player wins
- Stats update accordingly

#### 6d — Disconnect Mid-Game

While a game is in progress, close one browser window entirely (or kill the tab).

**Expected result:**
- Nakama calls `MatchLeave` for the disconnected player
- Server broadcasts OpCode 3 to the **remaining** player: `{"winner": "...", "loser_id": "<disconnected_uuid>", "reason": "disconnect"}`
- The disconnected player loses; the remaining player wins
- Stats are updated for both players (the disconnected player's stats are still written)

---

### Step 7 — Verify Stats Updated

After the game ends, check that both players' stats reflect the result.

**Via storage API (for the logged-in user):**
```
GET http://localhost:7350/v2/storage/player_stats
Authorization: Bearer <token>
```

**Expected response (example — Player 1 won):**

Player 1 (winner):
```json
{
  "wins": 1,
  "losses": 0,
  "draws": 0,
  "current_streak": 1,
  "best_streak": 1
}
```

Player 2 (loser):
```json
{
  "wins": 0,
  "losses": 1,
  "draws": 0,
  "current_streak": 0,
  "best_streak": 0
}
```

**Via admin console:**
Go to `http://localhost:7351` → Storage → collection: `player_stats` → key: `stats` → find both user IDs and verify the `value` JSONB.

---

### Step 8 — Verify Leaderboard

After stats are updated, call the leaderboard RPC to confirm the ranking reflects the new data.

**Request:**
```
POST http://localhost:7350/v2/rpc/get_leaderboard
Authorization: Bearer <token for either player>
Content-Type: application/json

{}
```

**Expected response (decoded payload):**
```json
{
  "top_ten": [
    {
      "rank": 1,
      "user_id": "<player1_uuid>",
      "username": "player1",
      "wins": 1,
      "losses": 0,
      "draws": 0,
      "current_streak": 1,
      "best_streak": 1
    },
    {
      "rank": 2,
      "user_id": "<player2_uuid>",
      "username": "player2",
      "wins": 0,
      "losses": 1,
      "draws": 0,
      "current_streak": 0,
      "best_streak": 0
    }
  ],
  "my_rank": 1
}
```

**What to verify:**
- [ ] The winner appears above the loser in `top_ten`
- [ ] `wins`, `losses`, `draws` match the expected game outcome
- [ ] `my_rank` reflects the correct position for the calling player
- [ ] `current_streak` and `best_streak` are correct

---

## Test Checklist

Use this checklist for a complete regression test.

### Matchmaking
- [ ] Player 1 clicks Find Match → receives a matchmaker ticket
- [ ] Player 2 clicks Find Match → both windows receive `matchmaker_matched` event
- [ ] Both windows transition to the game board at the same time
- [ ] One player is X, the other is O
- [ ] X's turn is shown first

### Gameplay
- [ ] Moves from Window 1 appear on Window 2's board (and vice versa) without refresh
- [ ] Only the player whose turn it is can place a mark
- [ ] Cells already taken cannot be selected again
- [ ] Turn indicator switches after each accepted move
- [ ] Turn timer resets to 30s after each move

### Game End — Win
- [ ] Completing a row/column/diagonal triggers OpCode 3 with `reason: "move"`
- [ ] Correct winner and loser are identified
- [ ] Both windows display the outcome

### Game End — Draw
- [ ] Filling the board with no winner triggers OpCode 3 with `reason: "draw"` and `winner: "draw"`
- [ ] Both windows display draw

### Game End — Timeout
- [ ] Waiting 30s on your turn triggers OpCode 3 with `reason: "timeout"`
- [ ] The inactive player loses
- [ ] Both windows display the outcome

### Game End — Disconnect
- [ ] Closing a browser window mid-game triggers OpCode 3 with `reason: "disconnect"` for the remaining player
- [ ] The disconnected player loses

### Stats Persistence
- [ ] Winner's `wins` incremented by 1
- [ ] Loser's `losses` incremented by 1
- [ ] Draw: both players' `draws` incremented by 1, both `current_streak` reset to 0
- [ ] Winner's `current_streak` incremented
- [ ] Winner's `best_streak` updated if `current_streak > best_streak`
- [ ] Loser's `current_streak` reset to 0

### Leaderboard
- [ ] `get_leaderboard` RPC returns correct top 10 after stats update
- [ ] Players ranked correctly by `wins` descending
- [ ] `my_rank` returns the correct position for the caller

---

## Checking Logs During Testing

If something is not working, check Nakama's server logs for detailed output.

```bash
docker compose logs nakama --follow
```

Key log lines to look for:

| Log message | What it means |
|-------------|---------------|
| `Tic-Tac-Toe plugin loaded` | Plugin compiled and registered correctly |
| `New user registered, stats initialized: <id>` | Auth hook fired, stats record created |
| `Match created: <id>` | Matchmaker paired 2 players and created the match |
| `Both players joined — game started. X: <id>, O: <id>` | Both players in, game started |
| `Player disconnected: <id>` | A player closed their connection mid-game |
| `Player <id> timed out` | A player exceeded the 30s turn limit |
| `Game over — winner: <mark>, reason: <reason>` | Match ended |
| `Stats updated — winner: <id>, loser: <id>, draw: false` | Stats written to storage |

---

## Verified Working (Manual Test Results)

The following flows have been tested and confirmed working:

| Scenario | Result |
|----------|--------|
| Two browsers, two accounts, Find Match in both | Matched instantly |
| Playing a full game to a win | Both boards update in real time; correct winner shown |
| Playing to a draw | Draw result shown on both sides |
| Letting timer run out | Timeout triggers correctly within ~100ms |
| Closing a tab mid-game | Opponent gets disconnect win |
| Stats after win/loss | `wins`/`losses` incremented correctly |
| Leaderboard after game | Rankings and `my_rank` reflect updated stats |
| Playing multiple games | Streaks tracked correctly across games |