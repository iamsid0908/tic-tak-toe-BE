# API & Server Configuration

## Table of Contents
1. [Server Ports](#server-ports)
2. [Server Configuration](#server-configuration)
3. [Authentication](#authentication)
4. [Matchmaking](#matchmaking)
5. [Real-Time Match (WebSocket)](#real-time-match-websocket)
6. [RPC Endpoints](#rpc-endpoints)
7. [Storage Permissions](#storage-permissions)
8. [Error Codes](#error-codes)

---

## Server Ports

| Port | Protocol | Purpose |
|------|----------|---------|
| `7349` | TCP / WebSocket | Real-time client connections (match play) |
| `7350` | HTTP | REST API (auth, matchmaker, RPC) |
| `7351` | HTTP | Nakama admin console |

All client traffic goes through **7350** (HTTP) for setup and **7349** (WebSocket) for live match communication.

---

## Server Configuration

Set via docker-compose `entrypoint` flags and the `.env` file.

| Parameter | Value | Description |
|-----------|-------|-------------|
| `--name` | `nakama1` | Node name |
| `--database.address` | `$DB_ADDRESS` (from `.env`) | PostgreSQL connection string |
| `--logger.level` | `DEBUG` | Log verbosity |
| `--session.token_expiry_sec` | `7200` | JWT session tokens expire after 2 hours |
| `--runtime.path` | `/nakama/data/modules` | Where Nakama loads the compiled `.so` plugin |

### `.env` format

```
DB_ADDRESS=<user>:<password>@<host>:<port>/<dbname>?sslmode=require
```

> Never commit `.env` to version control — it contains live database credentials.

---

## Authentication

Nakama's built-in email/password auth is used. No custom auth RPC is needed.

### Register or Login

```
POST http://<host>:7350/v2/account/authenticate/email?create=true
```

**Headers:**
```
Authorization: Basic <base64("defaultkey:")>
Content-Type: application/json
```

> `defaultkey` is Nakama's default server key. Replace in production.

**Request body:**
```json
{
  "email": "player@example.com",
  "password": "secret123",
  "username": "PlayerOne"
}
```

**Response (200):**
```json
{
  "token": "<JWT>",
  "refresh_token": "<refresh_JWT>",
  "created": true
}
```

| Field | Description |
|-------|-------------|
| `token` | Bearer JWT — pass in `Authorization` header for all subsequent requests |
| `refresh_token` | Use to get a new token after expiry |
| `created` | `true` if this was a new registration; `false` if existing login |

**Token expiry:** 7200 seconds (2 hours), configured via `--session.token_expiry_sec`.

**Side effect on `created: true`:** The `AfterAuthenticateEmail` hook fires and initializes a zeroed `player_stats` record in storage for the new user.

### Refresh Token

```
POST http://<host>:7350/v2/session/refresh
```

**Headers:**
```
Content-Type: application/json
```

**Request body:**
```json
{
  "token": "<refresh_JWT>"
}
```

**Response (200):** Same shape as the authenticate response with a new `token` and `refresh_token`.

---

## Matchmaking

Clients join a global queue. When Nakama pairs exactly 2 players, it automatically creates the match and notifies both via the WebSocket event `matchmaker_matched`.

### Join the Matchmaker Queue

```
POST http://<host>:7350/v2/matchmaker
```

**Headers:**
```
Authorization: Bearer <JWT>
Content-Type: application/json
```

**Request body:**
```json
{
  "min_count": 2,
  "max_count": 2
}
```

**Response (200):**
```json
{
  "ticket": "<matchmaker_ticket>"
}
```

The client holds the ticket while waiting. When paired, the server sends a `matchmaker_matched` message over the WebSocket connection containing the `match_id`.

### Leave the Matchmaker Queue

```
DELETE http://<host>:7350/v2/matchmaker/<ticket>
```

**Headers:**
```
Authorization: Bearer <JWT>
```

**Response (200):** Empty body.

---

## Real-Time Match (WebSocket)

After receiving a `match_id` from the matchmaker, the client connects via WebSocket and joins the match.

### Connect

```
ws://<host>:7349/ws?token=<JWT>&status=true
```

Once connected, all messages use Nakama's envelope format over the socket. For match messages specifically, the client sends and receives `MatchData` payloads.

### Join a Match

Send a `match_join` message over the socket:

```json
{
  "match_join": {
    "match_id": "<match_id from matchmaker_matched>"
  }
}
```

### Opcode Reference

All match data uses integer opcodes to identify message type.

| OpCode | Sender | Payload Schema | Description |
|--------|--------|----------------|-------------|
| `1` | Client → Server | `MoveMessage` | Player submits a move |
| `2` | Server → Clients | `GameState` | Current board state (broadcast after each move or on join) |
| `3` | Server → Clients | `GameOverMessage` | Game has ended |

---

### OpCode 1 — Move (Client → Server)

Sent when the local player places their mark.

```json
{
  "position": 4
}
```

| Field | Type | Description |
|-------|------|-------------|
| `position` | `int` (0–8) | Board cell index (row-major, 0 = top-left, 8 = bottom-right) |

**Board index layout:**
```
0 │ 1 │ 2
──┼───┼──
3 │ 4 │ 5
──┼───┼──
6 │ 7 │ 8
```

**Validation rules (server-side — invalid moves are silently dropped):**
- Game must be in `playing` status
- `position` must be 0–8
- Cell at `position` must be empty
- It must be the sender's turn

---

### OpCode 2 — Game State (Server → Clients)

Broadcast after every accepted move and when the match starts.

```json
{
  "Board":        ["X", "", "", "", "O", "", "", "", ""],
  "PlayerX":      "<user_id>",
  "PlayerO":      "<user_id>",
  "CurrentTurn":  "X",
  "Status":       "playing",
  "Winner":       "",
  "LoserID":      "",
  "TurnStarted":  "2024-01-01T12:00:00Z"
}
```

| Field | Type | Values | Description |
|-------|------|--------|-------------|
| `Board` | `[9]string` | `"X"`, `"O"`, `""` | Current state of each cell |
| `PlayerX` | `string` | user ID | The player assigned mark X |
| `PlayerO` | `string` | user ID | The player assigned mark O |
| `CurrentTurn` | `string` | `"X"`, `"O"` | Whose turn it currently is |
| `Status` | `string` | `"waiting"`, `"playing"`, `"done"` | Match phase |
| `Winner` | `string` | `"X"`, `"O"`, `"draw"`, `"timeout"`, `""` | Set when game ends |
| `LoserID` | `string` | user ID or `""` | Set when game ends (empty on draw) |
| `TurnStarted` | `time.Time` | RFC3339 timestamp | When the current turn began (used for 30s timeout) |

---

### OpCode 3 — Game Over (Server → Clients)

Broadcast when the game ends for any reason.

```json
{
  "winner":   "X",
  "loser_id": "<user_id>",
  "reason":   "move"
}
```

| Field | Type | Values | Description |
|-------|------|--------|-------------|
| `winner` | `string` | `"X"`, `"O"`, `"draw"`, `"timeout"`, `""` | The winning mark, or `"draw"` / `""` on server shutdown |
| `loser_id` | `string` | user ID or `""` | ID of the losing player; empty on draw or server shutdown |
| `reason` | `string` | see table below | Why the game ended |

**Reason values:**

| Reason | Trigger |
|--------|---------|
| `"move"` | A player completed a winning line |
| `"draw"` | Board is full with no winner |
| `"timeout"` | Current player exceeded 30-second turn limit |
| `"disconnect"` | A player closed the connection mid-game |
| `"server_shutdown"` | Nakama is shutting down (`MatchTerminate` called) |

**After receiving OpCode 3:** The server returns `nil` from `MatchLoop` on the next tick, which terminates the match. No further messages will arrive.

---

### Turn Timer

Each player has **30 seconds** per turn. The timer resets after every accepted move.

- The server checks `time.Since(TurnStarted) > 30s` on every `MatchLoop` tick (every 100ms).
- If the timer expires, the current player loses immediately (`reason: "timeout"`).
- The client can derive the remaining time from `TurnStarted` in the OpCode 2 payload.

---

## RPC Endpoints

Custom RPCs are called via HTTP. All RPCs require authentication.

### `get_leaderboard`

Returns the top 10 players ranked by wins and the calling user's rank.

```
POST http://<host>:7350/v2/rpc/get_leaderboard
```

**Headers:**
```
Authorization: Bearer <JWT>
Content-Type: application/json
```

**Request body:** Empty string or `{}`

**Response (200):**
```json
{
  "payload": "{\"top_ten\": [...], \"my_rank\": 4}"
}
```

> Nakama wraps RPC responses in a `payload` string field. The value is a JSON-encoded string — parse it separately.

**Decoded `payload`:**
```json
{
  "top_ten": [
    {
      "rank":           1,
      "user_id":        "<uuid>",
      "username":       "PlayerOne",
      "wins":           42,
      "losses":         10,
      "draws":          3,
      "current_streak": 5,
      "best_streak":    8
    }
  ],
  "my_rank": 4
}
```

| Field | Type | Description |
|-------|------|-------------|
| `top_ten` | `LeaderboardEntry[]` | Up to 10 entries ordered by wins descending |
| `my_rank` | `int` | Caller's global rank; `0` if rank could not be determined |

**`LeaderboardEntry` fields:**

| Field | Type | Description |
|-------|------|-------------|
| `rank` | `int` | Position in global rankings (1 = best) |
| `user_id` | `string` | Nakama user UUID |
| `username` | `string` | Display name, falls back to username if no display name set |
| `wins` | `int` | Total wins |
| `losses` | `int` | Total losses |
| `draws` | `int` | Total draws |
| `current_streak` | `int` | Current consecutive win streak |
| `best_streak` | `int` | All-time best win streak |

**Ranking method:** `my_rank` = count of players with strictly more wins than the caller + 1. Ties in win count share the same rank.

---

## Storage Permissions

Player stats are stored in Nakama's storage engine with the following permission model:

| Collection | Key | Read Permission | Write Permission |
|------------|-----|-----------------|------------------|
| `player_stats` | `stats` | Owner only (`1`) | No client write (`0`) |

- Clients **cannot** read other players' stats directly via the storage API (owner-only read).
- Clients **cannot** write stats at all — only the server plugin can update them.
- Leaderboard data is exposed exclusively through the `get_leaderboard` RPC, which runs server-side SQL.

---

## Error Codes

Nakama uses gRPC status codes for RPC errors.

| Code | gRPC Status | Meaning in this project |
|------|-------------|-------------------------|
| `13` | `INTERNAL` | Server-side failure (DB error, marshal error, match creation failed) |
| `16` | `UNAUTHENTICATED` | RPC called without a valid JWT (`get_leaderboard` requires auth) |

Match validation errors (wrong turn, cell taken, out of bounds) are **not** returned as errors — invalid move messages are silently dropped and the client receives no response. The client should enforce move validity locally before sending.