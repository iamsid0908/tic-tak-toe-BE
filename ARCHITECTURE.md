# Architecture & Design Decisions

## Table of Contents
1. [System Overview](#system-overview)
2. [Technology Stack](#technology-stack)
3. [Directory Structure](#directory-structure)
4. [Architecture Diagram](#architecture-diagram)
5. [ER Diagram](#er-diagram)
6. [Component Breakdown](#component-breakdown)
7. [Match Lifecycle](#match-lifecycle)
8. [Message Protocol](#message-protocol)
9. [Design Decisions](#design-decisions)

---

## System Overview

This is the backend for a real-time 1v1 Tic-Tac-Toe game, built as a **Nakama server plugin** written in Go. The entire backend runs as a compiled `.so` shared library that Nakama loads at runtime. Nakama provides the infrastructure: WebSocket connections, matchmaking queue, persistent storage, and user authentication. The plugin only implements game-specific logic.

---

## Technology Stack

| Layer | Technology | Reason |
|---|---|---|
| Language | Go 1.26 | Required by Nakama plugin system (compiled `.so`) |
| Game Server | Nakama (heroiclabs) | Provides matchmaking, real-time sockets, storage, auth out of the box |
| Database | PostgreSQL (via Nakama) | Used directly for leaderboard queries via `database/sql` |
| Containerization | Docker Compose | Two-stage build: plugin compiler + Nakama server |
| Auth | Nakama Email Auth + post-hook | Simple email/password; hook initializes stats on first login |

---

## Directory Structure

```
tic-tac-toe-BE/
├── main.go                  # Plugin entry point — registers all hooks and handlers
├── auth/
│   └── hooks.go             # AfterAuthenticateEmail: initializes player stats for new users
├── match/
│   ├── match.go             # MatchHandler: implements Nakama's 7-method match interface
│   ├── state.go             # GameState, MoveMessage, GameOverMessage structs + constants
│   └── logic.go             # Pure game logic: ValidateMove, ApplyMove, CheckWinner, ApplyTimeout
├── rpc/
│   ├── find_match.go        # MatchmakerMatched hook: creates a match when 2 players are paired
│   └── leaderboard.go       # get_leaderboard RPC: top 10 + caller's rank
├── storage/
│   └── game_storage.go      # UpdateStatsAfterGame: read-modify-write player stats
├── docker-compose.yml       # plugin-builder + nakama services
└── build/
    └── nakama-plugin.so     # Compiled plugin (loaded by Nakama at startup)
```

---

## Architecture Diagram

```
┌────────────────────────────────────────────────────────────────────┐
│                          CLIENT (Unity / Web)                      │
│                                                                    │
│  POST /v2/account/authenticate/email   ──► Auth (email+password)  │
│  POST /v2/matchmaker                   ──► Join matchmaker queue   │
│  WS   /ws?token=...                    ──► Real-time match socket  │
│  RPC  get_leaderboard                  ──► Leaderboard fetch       │
└───────────────┬────────────────────────────────────┬──────────────┘
                │ HTTP / WebSocket                   │ RPC
                ▼                                    ▼
┌──────────────────────────────────────────────────────────────────┐
│                        NAKAMA SERVER                             │
│                                                                  │
│  ┌─────────────┐   ┌──────────────────┐   ┌──────────────────┐  │
│  │  Auth Layer │   │   Matchmaker     │   │   RPC Router     │  │
│  │             │   │   Queue          │   │                  │  │
│  │  Email Auth │   │  (min/max: 2)    │   │ get_leaderboard  │  │
│  │  + AfterHook│   │                  │   │                  │  │
│  └──────┬──────┘   └────────┬─────────┘   └────────┬─────────┘  │
│         │                   │ 2 players matched     │            │
│         ▼                   ▼                       │            │
│  ┌──────────────┐   ┌──────────────────┐            │            │
│  │  Storage     │   │  Match Engine    │            │            │
│  │  (JSONB)     │◄──│  (tic_tac_toe)   │            │            │
│  │              │   │  10 ticks/sec    │◄───────────┘            │
│  │  player_stats│   │ ```
tic-tac-toe-BE/
├── main.go                  # Plugin entry point — registers all hooks and handlers
├── auth/
│   └── hooks.go             # AfterAuthenticateEmail: initializes player stats for new users
├── match/
│   ├── match.go             # MatchHandler: implements Nakama's 7-method match interface
│   ├── state.go             # GameState, MoveMessage, GameOverMessage structs + constants
│   └── logic.go             # Pure game logic: ValidateMove, ApplyMove, CheckWinner, ApplyTimeout
├── rpc/
│   ├── find_match.go        # MatchmakerMatched hook: creates a match when 2 players are paired
│   └── leaderboard.go       # get_leaderboard RPC: top 10 + caller's rank
├── storage/
│   └── game_storage.go      # UpdateStatsAfterGame: read-modify-write player stats
├── docker-compose.yml       # plugin-builder + nakama services
└── build/
    └── nakama-plugin.so     # Compiled plugin (loaded by Nakama at startup)
```

                 │                         │
│  └──────────────┘   └──────────┬───────┘                         │
│                                │                                  │
└────────────────────────────────┼──────────────────────────────────┘
                                 │
              ┌──────────────────┴──────────────────┐
              │     PLUGIN (.so) — Go Code           │
              │                                      │
              │  auth/hooks.go                       │
              │  match/match.go  (lifecycle)         │
              │  match/logic.go  (pure game logic)   │
              │  match/state.go  (data types)        │
              │  rpc/find_match.go                   │
              │  rpc/leaderboard.go                  │
              │  storage/game_storage.go             │
              └──────────────────────────────────────┘
                                 │
              ┌──────────────────┴──────────────────┐
              │           PostgreSQL                 │
              │                                      │
              │  users            (Nakama managed)   │
              │  storage          (JSONB key-value)  │
              └──────────────────────────────────────┘
```

---

## ER Diagram

> Note: Nakama manages the schema. The plugin writes to `storage` (JSONB) and reads `users`. No custom tables are created.

```
┌─────────────────────────────────┐
│             users               │
│  (Nakama-managed table)         │
├─────────────────────────────────┤
│ PK  id           uuid           │
│     username     text           │
│     display_name text           │
│     email        text           │
│     created_at   timestamptz    │
└──────────────┬──────────────────┘
               │ 1
               │
               │ has many
               ▼
┌─────────────────────────────────────────────────────────┐
│                        storage                          │
│  (Nakama's generic key-value store — values are JSONB)  │
├─────────────────────────────────────────────────────────┤
│ PK  (collection, key, user_id)                          │
│     collection   text  = "player_stats"                 │
│     key          text  = "stats"                        │
│ FK  user_id      uuid  ──► users.id                     │
│     value        jsonb                                  │
│     version      text  (ETag for OCC)                   │
│     read         int   (0=no read, 1=owner, 2=public)   │
│     write        int   (0=no write, 1=owner)            │
│     create_time  timestamptz                            │
│     update_time  timestamptz                            │
└─────────────────────────────────────────────────────────┘

              value (JSONB) schema for player_stats/stats:
              ┌──────────────────────────────┐
              │  {                           │
              │    "wins":           int,    │
              │    "losses":         int,    │
              │    "draws":          int,    │
              │    "current_streak": int,    │
              │    "best_streak":    int     │
              │  }                           │
              └──────────────────────────────┘

              (Match state is held in-memory inside Nakama's
               match loop and is never written to the DB)
```

---

## Component Breakdown

### `main.go` — Plugin Entry Point
Nakama calls `InitModule` once on startup. This function registers:
- `AfterAuthenticateEmail` — runs after every email login to seed stats for new accounts
- `RegisterMatch("tic_tac_toe", ...)` — declares the match handler Nakama will instantiate
- `RegisterMatchmakerMatched` — hook that fires when the matchmaker pairs 2 players
- `RegisterRpc("get_leaderboard", ...)` — exposes a callable RPC endpoint

### `auth/hooks.go` — New User Initialization
Runs after every email authentication. Checks `out.Created` — if the account is new, writes a zeroed `PlayerStats` record to Nakama storage. Idempotent for existing users (early return).

### `match/state.go` — Data Types & Constants
Defines:
- `GameState` — the single source of truth for a live match (board, players, turn, status, timer)
- `MoveMessage` — JSON payload sent from client to server (just `position: int`)
- `GameOverMessage` — JSON payload broadcast when a game ends (winner, loser_id, reason)
- Constants for statuses (`waiting`, `playing`, `done`), marks (`X`, `O`), and turn time limit (30s)

### `match/logic.go` — Pure Game Logic
Stateless functions with no Nakama dependencies — easy to unit test in isolation:
- `ValidateMove` — checks turn ownership, bounds, and cell availability
- `CheckWinner` — checks all 8 win lines against the board
- `CheckDraw` — full board + no winner
- `ApplyMove` — writes mark, checks end condition, switches turn and resets timer
- `ApplyTimeout` — marks the current player as loser

### `match/match.go` — Match Lifecycle Handler
Implements Nakama's `runtime.Match` interface (7 methods):

| Method | When called | What it does |
|---|---|---|
| `MatchInit` | Match created | Returns empty GameState, sets 10 tick/sec rate |
| `MatchJoinAttempt` | Player tries to join | Rejects if match is full or started |
| `MatchJoin` | Player accepted | Assigns X/O; starts game when both players are in |
| `MatchLeave` | Player disconnects | Opponent wins; updates stats; broadcasts game over |
| `MatchLoop` | Every 100ms | Checks timeout; processes move messages; broadcasts state |
| `MatchTerminate` | Server shutdown | Broadcasts `server_shutdown` game over |
| `MatchSignal` | Admin signal | No-op |

### `rpc/find_match.go` — Matchmaker Hook
Called automatically by Nakama when 2 players are paired from the matchmaker queue. Creates the match via `nk.MatchCreate` and returns the match ID. Nakama delivers the ID to both clients via the `matchmaker_matched` socket event — no custom RPC needed on the client side.

### `rpc/leaderboard.go` — Leaderboard RPC
Authenticated endpoint called as `get_leaderboard`. Runs two raw SQL queries directly against Nakama's PostgreSQL:
1. Top 10 players ordered by win count (joined with `users` for display names)
2. Caller's rank using a count-of-players-with-more-wins approach

### `storage/game_storage.go` — Stats Persistence
`UpdateStatsAfterGame` performs a read-modify-write on both players' stats records:
1. Batch-read both players' stats via `nk.StorageRead`
2. Apply win/loss/draw + streak logic
3. Batch-write both records via `nk.StorageWrite`

Called from `MatchLoop` (timeout, move win, draw) and `MatchLeave` (disconnect).

---

## Match Lifecycle

```
Client A                    Nakama                     Client B
   │                           │                           │
   │  POST /v2/matchmaker       │                           │
   │──────────────────────────►│                           │
   │                           │  POST /v2/matchmaker       │
   │                           │◄──────────────────────────│
   │                           │                           │
   │          MatchmakerMatched fires (2 players paired)   │
   │                           │                           │
   │                    MatchCreate("tic_tac_toe")         │
   │                           │──► MatchInit()            │
   │                           │    state = {waiting}      │
   │                           │                           │
   │◄── matchmaker_matched ────│──── matchmaker_matched ──►│
   │    {match_id}             │    {match_id}             │
   │                           │                           │
   │  WS connect + join match  │                           │
   │──────────────────────────►│──► MatchJoinAttempt()     │
   │                           │──► MatchJoin()            │
   │                           │    PlayerX = A            │
   │                           │                           │
   │                           │◄── WS connect + join match│
   │                           │    MatchJoinAttempt()     │
   │                           │    MatchJoin()            │
   │                           │    PlayerO = B            │
   │                           │    NewGameState()         │
   │◄── OpCodeGameState ───────│──────────────────────────►│
   │    {board, turn: X}       │                           │
   │                           │                           │
   │  OpCodeMove {pos: 4}      │                           │
   │──────────────────────────►│                           │
   │                           │ MatchLoop() tick          │
   │                           │  ValidateMove ✓           │
   │                           │  ApplyMove                │
   │◄── OpCodeGameState ───────│──────────────────────────►│
   │    {board updated}        │                           │
   │           ...             │          ...              │
   │                           │                           │
   │                    (win / draw / timeout)             │
   │◄── OpCodeGameState ───────│──────────────────────────►│
   │◄── OpCodeGameOver  ───────│──────────────────────────►│
   │    {winner, reason}       │  UpdateStatsAfterGame()   │
   │                           │  return nil → match ends  │
```

---

## Message Protocol

All messages are JSON over WebSocket, identified by an integer opcode.

| OpCode | Direction | Payload | Description |
|---|---|---|---|
| `1` | Client → Server | `{"position": 0-8}` | Player makes a move |
| `2` | Server → Clients | `GameState` (full struct) | Board state update |
| `3` | Server → Clients | `{"winner":"X\|O\|draw\|timeout", "loser_id":"...", "reason":"move\|draw\|timeout\|disconnect\|server_shutdown"}` | Game over notification |

---

## Design Decisions

### 1. Nakama Plugin vs. Custom Server
**Decision:** Use Nakama as the game server and write logic as a compiled Go plugin.

**Why:** Nakama provides WebSocket session management, matchmaking queue with atomic pairing, persistent key-value storage, JWT auth, and an admin console — all infrastructure that would otherwise need to be built from scratch. The plugin model means only game-specific logic lives in this codebase.

---

### 2. Matchmaker Queue Over a Custom Find-Match RPC
**Decision:** Clients call the standard `POST /v2/matchmaker` endpoint. No custom "find match" RPC is written.

**Why:** Nakama's matchmaker queue is atomic — it eliminates race conditions where two clients could each create a separate match for themselves. A custom RPC (`nk.MatchList` + `nk.MatchJoin`) would require a distributed lock or optimistic retry loop to be safe. The built-in queue handles this correctly out of the box.

---

### 3. In-Memory Match State (No DB Writes During Play)
**Decision:** `GameState` lives entirely in Nakama's match loop memory. It is never written to the database mid-game.

**Why:** Tic-Tac-Toe games are short (< 2 minutes). Persisting every board state to PostgreSQL would add unnecessary latency to each move and create write contention. Stats are written exactly once at game end. The trade-off is that a server crash mid-game loses the game state, but for this game type that is an acceptable outcome (clients receive `server_shutdown`).

---

### 4. 10 Ticks Per Second
**Decision:** `MatchInit` returns a tick rate of 10 (MatchLoop called every 100ms).

**Why:** Tic-Tac-Toe is turn-based; moves arrive at human speed. A 100ms polling interval is fast enough to detect timeouts within 100ms of expiry and process moves with imperceptible lag, without wasting CPU on unnecessary ticks.

---

### 5. Turn Timeout in MatchLoop, Not a Timer Goroutine
**Decision:** Timeout is detected by checking `time.Since(TurnStarted) > 30s` inside `MatchLoop`.

**Why:** Spawning goroutines inside Nakama's match handler is unsafe — goroutines outlive the match and can cause data races on `GameState`. The tick-based check is safe, idiomatic in Nakama, and accurate to within one tick (100ms).

---

### 6. Disconnect = Immediate Loss
**Decision:** When a player disconnects mid-game (`MatchLeave`), the opponent wins immediately.

**Why:** Reconnection support would require persisting match state to storage, generating a rejoin token, and handling the re-join window — significant complexity for a fast casual game. The simpler contract (leave = forfeit) is common in casual games and avoids "timeout farming" where a losing player closes the app to avoid a loss being recorded.

---

### 7. Stats Storage as JSONB in Nakama's `storage` Table
**Decision:** Player stats (`wins`, `losses`, `draws`, `current_streak`, `best_streak`) are stored as a JSONB blob in Nakama's generic `storage` table rather than a custom schema table.

**Why:** Nakama's storage API (`StorageRead`/`StorageWrite`) provides optimistic concurrency control via version ETags and permission flags for free. Adding a custom table would require writing SQL migrations managed outside of Nakama's migration system. The JSONB approach integrates cleanly with Nakama's ecosystem and the stats shape is simple enough that schema-less storage has no downside.

---

### 8. Raw SQL for Leaderboard
**Decision:** The leaderboard RPC uses `db.QueryContext` with raw SQL rather than Nakama's storage list API.

**Why:** Nakama's `StorageList` API can paginate records but cannot sort by a field inside the JSONB value. Computing rank requires `ROW_NUMBER() OVER (ORDER BY wins DESC)` — a SQL window function. The direct `database/sql` access Nakama provides to plugins makes this straightforward without needing an ORM or a custom table.

---

### 9. Stats Initialized at Registration, Not Lazily
**Decision:** `AfterAuthenticateEmail` writes a zeroed stats record when a new account is created.

**Why:** Lazy initialization (creating the record on first game end) would require `UpdateStatsAfterGame` to handle the case where a record doesn't exist yet — adding conditional logic to a hot path. Eager initialization keeps the stats update path simple (always read-modify-write) and ensures every user always has a stats record.

---

### 10. Separation of Logic from Lifecycle (`logic.go` vs `match.go`)
**Decision:** Pure game functions (`ValidateMove`, `ApplyMove`, `CheckWinner`, `CheckDraw`, `ApplyTimeout`) are in `logic.go`, separate from the Nakama lifecycle methods in `match.go`.

**Why:** Functions in `logic.go` have no Nakama dependencies — they only operate on `*GameState` and primitives. This makes them straightforward to unit test without mocking any Nakama interfaces. The lifecycle handler in `match.go` is harder to test directly, so keeping it thin (orchestration only) reduces the untestable surface area.