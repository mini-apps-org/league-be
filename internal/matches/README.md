# Scorekeeper feature design

Status: design, 2026-12-12. Schema done for migrations `20261299-1` to `-7`; migration `-8`
(player match status, for put-up) is still to write. Logic next.

## Overview

The phone does the scorekeeping and keeps every in-progress draft itself. The backend stores
five things: who puts up first in Match 1, the two players put up for each player match, who
is the scorekeeper of each player match, a draft only while it is being handed to a new
scorekeeper, and each team's finished results.

The source is the Scorekeeping walkthrough in the design canvas (14 steps, Week 10 ·
Corner Pocket Crew vs Eight Ball Bandits). This doc covers steps 2 to 9 and step 12. Edit
mode, RESET, replay player and forfeit are draft actions on the phone, so they need no
extra backend tables.

| Part | Phone (FE) does | Backend (BE) does |
| --- | --- | --- |
| 1. Coin flip | Flips the coin at random, asks the winner who puts up first, shows the 5-match order | Saves only who puts up first in Match 1. Matches 2 to 5 alternate, so nothing else is stored |
| 2. Put-up | Shows whose turn it is, loads the team's candidates, saves the pick, waits for the other side, then opens scoring | Keeps the pairing in `player_matches` and moves its status `WAITING_FIRST` → `WAITING_SECOND` → `IN_PROGRESS`, one conditional update per step, so no phone can overwrite a pick |
| 3. In-match scoring | Lag, racks, innings, defensive shots, time-outs, edit a rack, RESET, forfeit. Keeps the draft in IndexedDB, one per player match per team. Sends the result when the match ends | Stores each finished player match in the team's submission. Compares the two teams once both captains submit |
| 4. Take-over | Request, RELEASE / DECLINE with a 20-second timer, hand the draft over, switch to view-only | Owns who scores each player match, so two phones can never both write. Holds the draft only until the new phone fetches it. Times out a request with no answer |

How the phone's screens meet the backend over one night. Each arrow is the one call that
screen makes to save something; everything between those calls stays on the phone.

```mermaid
flowchart LR
    subgraph FE["Phone (FE)"]
        direction TB
        F1["1. Coin flip<br/>random, on the phone"]
        F2["2. Put-up<br/>pick a player on your turn"]
        F3["3. Scoring<br/>draft in IndexedDB, every tap"]
        F4["4. Take-over<br/>RELEASE / DECLINE in 20 s"]
        F5["Captain submits<br/>all 5 player matches"]
        F1 --> F2 --> F3 --> F5
        F3 <--> F4
    end
    subgraph BE["Backend (internal/matches)"]
        direction TB
        T1[("team_matches<br/>first_put_up_side, status")]
        T2[("player_matches<br/>pairing, status")]
        T3[("team_match_scorekeepers<br/>team_match_takeover_requests")]
        T4[("team_match_submissions<br/>+ player matches + racks")]
    end
    F1 -- "PUT first-put-up" --> T1
    F2 -- "PUT put-up" --> T2
    F3 -- "PUT submission/player-matches/n" --> T4
    F4 -- "POST, PATCH takeover-requests" --> T3
    F5 -- "PUT submission" --> T4
```

Words used below:

- **Team match**: one night between two teams, 5 player matches. Table `team_matches`.
- **Player match**: one home player against one away player, Match 1 to 5 of a night.
  Table `player_matches` (renamed from `individual_matches`).
- **Rack**: one game inside a player match. Table `player_matches_racks`.
- **Side**: `HOME` or `AWAY` inside a team match.
- **Draft**: one team's in-progress record of one player match, on the phone only.
- **Scorekeeper**: the one user allowed to score one player match for one team. Each team
  has its own, and it can change from match to match.
- **Version**: a number on the scorekeeper row that goes up by 1 at every handover. The
  scorekeeper's writes carry it, so a phone that lost control is rejected.
- **Submission**: one team's finished version of the night, waiting to be verified.

The name "session" is already taken twice in this codebase (`league_sessions`,
`users_sessions`), so this design says **scorekeeper** and **draft** instead.

## Schema

The design renames `individual_matches` to `player_matches`, adds 3 columns to
`team_matches`, changes the status values of both `team_matches` and `player_matches`, and
adds 5 new tables. The `player_` prefix names
the level: team match, then player match, then rack. `player_matches` and its racks stay
the official, published result; put-up writes only the players, skill levels and races
(Part 2), and nothing writes the results until the League Operator publishes.

```
teams (home and away)
 └─ team_matches                        one night
     ├─ player_matches                   official result, 5 per night
     │   └─ player_matches_racks         official racks of one player match
     ├─ team_match_scorekeepers          one per team per player match
     ├─ team_match_takeover_requests     a teammate asking to score a player match
     └─ team_match_submissions           one per team, 2 per night, waiting to be verified
         └─ team_match_submission_player_matches         one per finished player match
             └─ team_match_submission_player_matches_racks
```

| Table | One row per | Why it exists |
| --- | --- | --- |
| `team_matches` (+3 columns, new status values) | team night | Who puts up first in Match 1; where the night is in its lifecycle |
| `player_matches` (renamed from `individual_matches`) | team night × match 1..5 | Official result of one player against one player |
| `player_matches_racks` | player match × rack | Official racks of that player match |
| `team_match_scorekeepers` | team night × team × match 1..5 | Who may score that player match for that team right now, and the version |
| `team_match_takeover_requests` | request | A teammate asking to score a player match, its 20-second deadline, and the draft while it is handed over |
| `team_match_submissions` | team night × team | One team's version of the night, and whether the captain has submitted it |
| `team_match_submission_player_matches` | submission × match 1..5 | Same columns as `player_matches`, so the two teams compare column by column |
| `team_match_submission_player_matches_racks` | submission player match × rack | Same columns as `player_matches_racks` |

Every scorekeeping row carries `team_id`. That is what keeps the two teams apart: Corner
Pocket Crew and Eight Ball Bandits never share a draft, a scorekeeper or a submission.

### Migration files

Each file is wrapped in `BEGIN; … COMMIT;`, safe to run twice, and matched by the same change
in `000001-init.sql`. No foreign key uses `ON DELETE CASCADE`.

1. `db/migrations/2026/20261299-1-rename-individual-matches-to-player-matches.sql` —
   renames the table, then every constraint and index still prefixed `individual_matches_`.
2. `db/migrations/2026/20261299-2-add-player-matches-racks.sql`
3. `db/migrations/2026/20261299-3-add-first-put-up-side-for-team-matches.sql`
4. `db/migrations/2026/20261299-4-add-scorekeepers-and-takeover-requests.sql`
5. `db/migrations/2026/20261299-5-add-team-submissions.sql`
6. `db/migrations/2026/20261299-6-grant-match-permissions-for-scorekeeping.sql`
7. `db/migrations/2026/20261299-7-change-status-values-for-team-matches.sql`
8. `db/migrations/2026/20261299-8-change-status-values-for-player-matches.sql`

Code changed with the schema:

- `internal/players/repositories_write.go` and `internal/teams/repositories_write.go`: the
  error maps name the new foreign keys, so deleting a player or team with history still
  answers 409.
- `internal/sessions/repositories_write.go`, `BulkPermanentDeleteSessions`: deletes
  `player_matches`, its racks, and the scorekeeping tables in the same statement.
- `internal/sessions/repositories.go` and `repositories_query.go`: `has_submitted_results`
  and `submitted_count` count `PUBLISHED` team matches.
- `internal/platform/config/globals_permissions.go`: `PermissionFeatureMatches = "MATCH"`.

The submission tables mirror `player_matches` and `player_matches_racks` column for column.
A migration that adds, drops or renames a column on one changes the other in the same file.

### Permissions

No new feature: scorekeeping uses the existing `MATCH` feature
(`config.PermissionFeatureMatches`) and its four codes. Migration 6 updates their
descriptions and grants `PLAYER` `match.create` and `match.update`; `CAPTAIN` already holds
both, and both roles hold `match.read`. `match.delete` stays with `SUPER_ADMIN` until a
League Operator role exists.

Three rules live in the service, not in codes:

- **Own team only**: the caller's `players.user_id` must be on that team's active roster.
- **Only the captain submits**: the caller's player is `teams.captain_player_id`.
- **Only an admin schedules or edits a team match**: `PLAYER` now passes the `match.create`
  and `match.update` guards, so those routes must check it.

## Team match status

`team_matches.status` holds one of four values, validated by the API.

| Status | Set when | Set by |
| --- | --- | --- |
| `SCHEDULED` | The fixture is created (the default) | Admin |
| `IN_PROGRESS` | The first put-up is saved | `PUT …/first-put-up`, in the same `UPDATE` |
| `PENDING_VERIFICATION` | The second team submits; both submissions lock | `PUT …/submission`, in the same transaction |
| `PUBLISHED` | The League Operator copies the agreed version into `player_matches` | The publish step (later) |

```mermaid
stateDiagram-v2
    direction LR
    [*] --> SCHEDULED: admin creates the fixture
    SCHEDULED --> IN_PROGRESS: PUT first-put-up
    IN_PROGRESS --> PENDING_VERIFICATION: the second captain submits
    PENDING_VERIFICATION --> PUBLISHED: the League Operator publishes
    PUBLISHED --> [*]
```

Migration 7 turns the old `'scheduled'` into `SCHEDULED` and any `'submitted'` into
`PUBLISHED`.

## Field reference

Every new or changed column, table by table, for review. "Required" means `NOT NULL`.
`player_matches` is renamed from `individual_matches`; only its `status` and `first_put_up`
values change.

### `team_matches` (3 new columns)

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `first_put_up_side` | TEXT | No | — | Side that puts up first in Match 1: `HOME` or `AWAY`. Matches 2 to 5 alternate. NULL until it is saved |
| `first_put_up_set_by` | TEXT → `users.id` | No | — | Account that saved it. Becomes NULL if that account is deleted |
| `first_put_up_set_at` | TIMESTAMPTZ | No | — | When it was saved |

`team_matches_first_put_up_complete_check`: `first_put_up_side` and `first_put_up_set_at` are
both set or both NULL. `status` changes its values and default (see Team match status).

### `player_matches` (2 changed columns, migration 8)

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `status` | TEXT | Yes | `WAITING_FIRST` | `WAITING_FIRST`, `WAITING_SECOND`, `IN_PROGRESS` or `PUBLISHED` (see Part 2). Validated by the API, like `team_matches.status` |
| `first_put_up` | TEXT | Yes | — | Side that puts up first in this player match: `HOME` or `AWAY`, taken from `put_up_order` when the row is created |

Migration 8 drops the `status IN ('pending', 'complete')` check, turns `'complete'` into
`PUBLISHED`, `'pending'` into `IN_PROGRESS` when both players are set and `WAITING_FIRST`
otherwise, and upper-cases `first_put_up`.

### `player_matches_racks`

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `id` | UUID | Yes | generated | Primary key |
| `player_match_id` | UUID → `player_matches.id` | Yes | — | The player match this rack belongs to |
| `rack_no` | SMALLINT | Yes | — | 1, 2, 3 … in the order played |
| `breaker_side` | TEXT | Yes | — | Who broke: `HOME` or `AWAY` |
| `winner_side` | TEXT | Yes | — | Who won the rack: `HOME` or `AWAY` |
| `innings` | SMALLINT | Yes | 0 | Innings played in this rack |
| `home_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the home player in this rack |
| `away_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the away player in this rack |
| `created_at` | TIMESTAMPTZ | Yes | `now()` | When the row was written (at publish) |

Unique: one row per `(player_match_id, rack_no)`.

### `team_match_scorekeepers`

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `team_match_id` | UUID → `team_matches.id` | Yes | — | The team night |
| `team_id` | UUID → `teams.id` | Yes | — | Which of the two teams this scorekeeper scores for |
| `match_order` | SMALLINT | Yes | — | Which player match, 1 to 5 |
| `scorekeeper_user_id` | TEXT → `users.id` | Yes | — | Account that holds control now |
| `version` | INTEGER | Yes | 1 | Fencing token. +1 on every handover. The scorekeeper's writes must send the current value |
| `claimed_at` | TIMESTAMPTZ | Yes | `now()` | When the current scorekeeper got control |
| `last_seen_at` | TIMESTAMPTZ | Yes | `now()` | Last poll from the scorekeeper's phone. Lets teammates see whether it is still online |

Primary key `(team_match_id, team_id, match_order)`: one scorekeeper per team per player match.

There is no device column. A user has one session (`users_sessions_user_id_key`), so signing
in on a second device logs the first one out, and its requests fail with 401 before they
reach the scorekeeper check. If several sessions per user are ever allowed, add a
`device_id` here and on the take-over request.

### `team_match_takeover_requests`

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `id` | UUID | Yes | generated | Primary key, the `{requestId}` in the API |
| `team_match_id` | UUID → `team_matches.id` | Yes | — | The team night |
| `team_id` | UUID → `teams.id` | Yes | — | The team whose scoring is requested |
| `match_order` | SMALLINT | Yes | — | Which player match, 1 to 5 |
| `requested_by` | TEXT → `users.id` | Yes | — | Teammate asking for control |
| `from_version` | INTEGER | Yes | — | Scorekeeper `version` when the request was made. The handover only succeeds if it still matches |
| `status` | TEXT | Yes | `'PENDING'` | `PENDING`, `RELEASED`, `DECLINED`, `AUTO_GRANTED` or `CANCELLED` |
| `expires_at` | TIMESTAMPTZ | Yes | — | `created_at` + 20 s. After it, a pending request is auto-granted on the next poll |
| `resolved_by` | TEXT → `users.id` | No | — | Who released, declined or cancelled. NULL while pending and for `AUTO_GRANTED` |
| `resolved_at` | TIMESTAMPTZ | No | — | When it stopped being pending |
| `handoff_draft` | JSONB | No | — | The draft sent with RELEASE, stored as sent. Cleared once the requester confirms it is saved. Always NULL for `AUTO_GRANTED` |
| `handoff_schema_version` | SMALLINT | No | — | Shape of `handoff_draft`, owned by the FE |
| `handoff_delivered_at` | TIMESTAMPTZ | No | — | When the requester confirmed it saved the draft |
| `created_at` | TIMESTAMPTZ | Yes | `now()` | When it was requested |

Partial unique index: at most one `PENDING` request per `(team_match_id, team_id, match_order)`.

### `team_match_submissions`

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `id` | UUID | Yes | generated | Primary key |
| `team_match_id` | UUID → `team_matches.id` | Yes | — | The team night |
| `team_id` | UUID → `teams.id` | Yes | — | Which team this version belongs to |
| `submitted_by` | TEXT → `users.id` | No | — | Captain who submitted. NULL until then |
| `submitted_at` | TIMESTAMPTZ | No | — | When the captain submitted. NULL while player matches are still arriving |
| `is_locked` | BOOLEAN | Yes | false | Set on both submissions when the second team submits. Locked rows can no longer be replaced |
| `created_at` | TIMESTAMPTZ | Yes | `now()` | When the first player match of this team arrived |

Unique: one submission per `(team_match_id, team_id)`.

### `team_match_submission_player_matches`

The same columns as `player_matches`, holding one team's version of one finished player match.

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `team_match_submission_id` | UUID → `team_match_submissions.id` | Yes | — | The submission this belongs to |
| `match_order` | SMALLINT | Yes | — | Match 1 to 5 of the night |
| `outcome` | TEXT | Yes | `'PLAYED'` | `PLAYED`, `FORFEIT_HOME` (home could not play) or `FORFEIT_AWAY` |
| `lag_winner_side` | TEXT | No | — | Who won the lag: `HOME` or `AWAY`. NULL for a forfeit |
| `home_player_id` | UUID → `players.id` | No | — | Home player. NULL when the home side forfeits |
| `away_player_id` | UUID → `players.id` | No | — | Away player. NULL when the away side forfeits |
| `home_skill_level` | SMALLINT | No | — | Home player's skill level when the match was played |
| `away_skill_level` | SMALLINT | No | — | Away player's skill level when the match was played |
| `home_race` | SMALLINT | No | — | Racks the home player needed to win, from `race_chart` |
| `away_race` | SMALLINT | No | — | Racks the away player needed to win |
| `home_games` | SMALLINT | Yes | 0 | Racks won by the home player |
| `away_games` | SMALLINT | Yes | 0 | Racks won by the away player |
| `innings` | SMALLINT | No | — | Total innings in the match. NULL for a forfeit |
| `home_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the home player in the match |
| `away_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the away player in the match |
| `home_points` | SMALLINT | Yes | 0 | Match points the home team earned from this match |
| `away_points` | SMALLINT | Yes | 0 | Match points the away team earned from this match |
| `entered_by` | TEXT → `users.id` | No | — | Scorekeeper who sent this result |
| `updated_at` | TIMESTAMPTZ | Yes | `now()` | When it was last sent |

Primary key `(team_match_submission_id, match_order)`: up to 5 rows per submission, all 5
before the captain can submit.

### `team_match_submission_player_matches_racks`

The same columns as `player_matches_racks`, holding one team's version.

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `team_match_submission_id` | UUID | Yes | — | With `match_order`, points at the submission player match |
| `match_order` | SMALLINT | Yes | — | Match 1 to 5 of the night |
| `rack_no` | SMALLINT | Yes | — | 1, 2, 3 … in the order played |
| `breaker_side` | TEXT | Yes | — | Who broke: `HOME` or `AWAY` |
| `winner_side` | TEXT | Yes | — | Who won the rack: `HOME` or `AWAY` |
| `innings` | SMALLINT | Yes | 0 | Innings played in this rack |
| `home_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the home player in this rack |
| `away_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the away player in this rack |

Primary key `(team_match_submission_id, match_order, rack_no)`. Foreign key
`(team_match_submission_id, match_order)` → `team_match_submission_player_matches`.

## Part 1: Coin flip

The coin flip happens only on the phone, at random. At the end it makes one save:
`PUT /team-matches/{id}/first-put-up` with the side that puts up first in Match 1. The coin
result is not sent. The phone may flip as often as it likes; it saves only the final choice,
once. The first save wins; a second save gets 409, so two phones cannot record two different
orders.

### Phone flow

1. The away captain opens the night and taps **Start night · coin flip**.
2. They call heads or tails; the phone flips at random.
3. The winner chooses: **We put up first** or **Let the other team go first**.
4. The phone saves the choice, then shows the order for all 5 matches: Match 1 to the
   chosen side, then alternate.
5. The other team's phone reads the same result with `GET /team-matches/{id}` and shows
   the same order.

```mermaid
sequenceDiagram
    autonumber
    actor AC as Away captain
    participant AP as Away phone
    participant API as Backend
    participant DB as Postgres
    participant HP as Home phone
    AC->>AP: Start night, call heads or tails
    AP->>AP: Flip at random (the result is not sent)
    AC->>AP: The winner chooses who puts up first
    AP->>API: PUT /team-matches/{id}/first-put-up {first_put_up_side}
    API->>DB: UPDATE team_matches ... WHERE status = SCHEDULED
    alt 1 row updated
        API->>DB: INSERT 5 player_matches as WAITING_FIRST
        API-->>AP: 200 {first_put_up_side, put_up_order}
        AP->>AP: Show the order of all 5 matches
    else 0 rows updated
        API-->>AP: 409 ErrFirstPutUpAlreadySet, or 404
        AP->>API: GET /team-matches/{id}, show the order that stands
    end
    HP->>API: GET /team-matches/{id} (poll)
    API-->>HP: first_put_up_side, put_up_order
```

### What the backend does

- Checks the caller is on the active roster of either team in this team match. An admin
  (holder of `match.delete`) may save it without being on a roster.
- Runs this update and, in the same transaction, creates the five player matches as
  `WAITING_FIRST` (Part 2; built with the put-up step, so the first slice only runs the
  update). The update has no check-then-write race, and it starts the night:

```sql
UPDATE team_matches
SET first_put_up_side   = $2,
    first_put_up_set_by = $3,
    first_put_up_set_at = now(),
    status              = 'IN_PROGRESS',
    updated_at          = now()
WHERE id = $1
  AND status = 'SCHEDULED'
  AND NOT EXISTS (
      SELECT 1 FROM player_matches
      WHERE player_matches.team_match_id = $1
        AND (player_matches.home_player_id IS NOT NULL OR player_matches.away_player_id IS NOT NULL)
  )
```

- 0 rows affected: the match is missing (404), or the first put-up is already saved or the
  night is no longer `SCHEDULED` (409, `ErrFirstPutUpAlreadySet`). Tell them apart with a
  second `SELECT`, the same way `missingOrLiveTeamError` does.
- Two phones saving at once: only one matches `status = 'SCHEDULED'`; the other gets 409 and
  reads the order that stands with `GET`.
- Returns the team match with a computed `put_up_order` list, so the FE never repeats the
  alternation rule:

```json
{
  "first_put_up_side": "HOME",
  "put_up_order": ["HOME", "AWAY", "HOME", "AWAY", "HOME"]
}
```

## Part 2: Put-up

Each player match is put up in two steps on the server: the side whose turn it is picks, then
the other side sees that pick and answers. The status of the player match is the lock, and it
only moves forward, so a second phone can never overwrite a pick. The pairing lives in
`player_matches` because both teams' scorecards start from it; its results stay empty until
the League Operator publishes.

### Player match status

Migration 8 changes `player_matches.status` from `pending` / `complete` to four values, and
`first_put_up` to `HOME` / `AWAY`.

| Status | Set when | Who writes next |
| --- | --- | --- |
| `WAITING_FIRST` | The first put-up of the night is saved: the backend creates the five rows, with `first_put_up` taken from `put_up_order` | The side in `first_put_up` |
| `WAITING_SECOND` | The first side's pick is saved | The other side |
| `IN_PROGRESS` | The second pick is saved, with both races | Each team's scorekeeper (Part 3) |
| `PUBLISHED` | The League Operator copies the agreed results in | Nobody |

```mermaid
stateDiagram-v2
    direction LR
    [*] --> WAITING_FIRST: the first put-up is saved, 5 rows created
    WAITING_FIRST --> WAITING_SECOND: the first side picks
    WAITING_SECOND --> IN_PROGRESS: the other side picks, races set
    IN_PROGRESS --> PUBLISHED: the League Operator publishes
    PUBLISHED --> [*]
```

The team match status does not change here: it is `IN_PROGRESS` from the coin flip on.

### Phone flow

1. After the coin flip, both teams open the night. While a player match is `WAITING_FIRST`
   or `WAITING_SECOND`, each phone polls `GET /team-matches/{id}` every 2 seconds.
2. The phone of the side whose turn it is shows **Put up**. It loads
   `GET …/player-matches/{matchOrder}/put-up-candidates` and saves the pick with
   `PUT …/player-matches/{matchOrder}/put-up`.
3. The other side's phone shows "Waiting for {Team}". When the status turns
   `WAITING_SECOND`, it shows the first pick with its skill level, loads its own candidates
   and saves its pick the same way.
4. When the status turns `IN_PROGRESS`, both phones reload the player match and open
   scoring. From here each team keeps score on its own (Part 3), starting its draft from the
   players, skill levels and races on the player match.
5. A phone that loses the race, because a teammate saved first, gets 409, reloads and shows
   the pick that stands.

Match `n`, with `first_put_up` on the first side:

```mermaid
sequenceDiagram
    autonumber
    participant FP as First side's phone
    participant API as Backend
    participant SP as Second side's phone
    loop every 2 s while WAITING_FIRST or WAITING_SECOND
        FP->>API: GET /team-matches/{id}
        SP->>API: GET /team-matches/{id}
    end
    FP->>API: GET …/player-matches/n/put-up-candidates
    API-->>FP: active roster, each with canPutUp and a reason
    FP->>API: PUT …/player-matches/n/put-up {playerId}
    Note over API: lock the team match FOR UPDATE, check the turn, the 23 cap and not played tonight, then UPDATE ... WHERE status = WAITING_FIRST
    API-->>FP: 200, status WAITING_SECOND
    SP->>API: GET /team-matches/{id}
    API-->>SP: WAITING_SECOND, the first pick and its skill level
    SP->>API: GET …/player-matches/n/put-up-candidates
    SP->>API: PUT …/player-matches/n/put-up {playerId}
    Note over API: races from the race chart, then UPDATE ... WHERE status = WAITING_SECOND
    API-->>SP: 200, status IN_PROGRESS
    FP->>API: GET /team-matches/{id}
    API-->>FP: IN_PROGRESS
    Note over FP,SP: Both phones open scoring (Part 3)
```

### What the backend does

- Checks that the caller is on the active roster of `{teamId}` and that it is that side's
  turn; otherwise 409 `ErrNotYourPutUpTurn`.
- Locks the team match row (`SELECT … FOR UPDATE`), so one team's put-ups on a night are
  checked one after another. In the same transaction it checks that the player has not
  played tonight and that the team stays within the skill level cap of 23.
- Saves the pick with one conditional update. The first pick:

```sql
UPDATE player_matches
SET home_player_id   = $3,
    home_skill_level = $4,
    status           = 'WAITING_SECOND',
    updated_at       = now()
WHERE team_match_id = $1
  AND match_order   = $2
  AND status        = 'WAITING_FIRST'
```

- The second pick sets the other side's player and skill level, both races from the race
  chart, and `status = 'IN_PROGRESS'`, guarded on `status = 'WAITING_SECOND'`. The service
  picks the `home_` or `away_` columns from `first_put_up`.
- 0 rows affected: that step was already saved, 409 `ErrPutUpTurnTaken`.
- No device or put-up session field is needed: the status is the lock.

## Part 3: In-match scoring

Each player match is scored on its scorekeeper's phone, with the draft kept in IndexedDB and
saved after every tap. The backend keeps no draft. When the match ends, the phone sends the
finished result to the team's submission. After all 5 matches, the captain reviews and
submits.

### Where the data lives

| Layer | What | When it is written | Survives |
| --- | --- | --- | --- |
| Memory (React state) | The live score on screen | Every tap | Nothing: gone on reload |
| IndexedDB on the phone | The full draft of one player match (event log) | Every tap, before the UI confirms it | Reload, closed tab, no signal, app restart |
| `team_match_submission_player_matches` (+ racks) | The finished player match | Once, when the match ends (again if corrected before the captain submits) | Anything: it is the team's record |

Use IndexedDB (through a small wrapper such as `idb-keyval` or Dexie), not `localStorage`:
it is not blocked by the 5 MB limit, does not freeze the page on write, and is kept longer
on iOS Safari. Call `navigator.storage.persist()` once, so the browser does not evict it.

A phone that dies mid-match loses that match's racks since its last handover. That is the
price of keeping drafts off the server; the new scorekeeper re-enters them (Part 4).

### The storage key keeps teams and matches apart

```
scorekeeper:v1:{teamMatchId}:{teamId}:{matchOrder}
```

- `teamId` separates Corner Pocket Crew's draft from Eight Ball Bandits' draft, even on one
  shared tablet.
- `matchOrder` separates the five player matches: one phone can score Match 1 and later
  Match 3 without mixing them.
- `v1` is the shape of the stored JSON. A new shape gets `v2` and a one-time upgrade
  function.
- The user id is stored inside the value, not in the key: a teammate who signs in on the
  same phone after a take-over still finds the draft.

### The draft is a list of events, not a score

Store what happened, and compute the score from it. Then edit mode, RESET and undo are just
more events, and the score can never drift from the racks.

```json
{
  "schemaVersion": 1,
  "teamMatchId": "…",
  "teamId": "…",
  "matchOrder": 1,
  "ownerUserId": "…",
  "scorekeeperVersion": 3,
  "updatedAt": "2026-11-10T20:41:07Z",
  "homePlayerId": "…", "awayPlayerId": "…",
  "homeSkillLevel": 5, "awaySkillLevel": 4,
  "homeRace": 4, "awayRace": 3,
  "events": [
    { "id": "uuid", "type": "LAG_WON", "side": "HOME", "at": "…" },
    { "id": "uuid", "type": "INNING", "at": "…" },
    { "id": "uuid", "type": "DEFENSIVE_SHOT", "side": "AWAY", "at": "…" },
    { "id": "uuid", "type": "RACK_WON", "side": "HOME", "at": "…" },
    { "id": "uuid", "type": "RACK_EDITED", "rack": 3, "winnerSide": "AWAY", "at": "…" }
  ]
}
```

One pure function, `computeMatch(events)`, returns games, innings, defensive shots,
hill-hill, points and the rack list. Write unit tests for it first; it is the whole scoring
engine.

- **Edit a past rack**: append `RACK_EDITED`. The function replays and everything
  recalculates.
- **RESET**: append `MATCH_RESET`. The function ignores everything before it, and the match
  starts again from the lag with the same players. RESET cannot change a player: the pairing
  is on the server (Part 2), see Open questions.
- **Forfeit** and **replay player**: events with the reason, so the League Operator sees
  them on the scorecard.

### Reload after a disconnect

1. Read `scorekeeper:v1:{teamMatchId}:{teamId}:{matchOrder}` from IndexedDB and draw it at
   once, read-only, so the screen is never blank.
2. Call `GET /team-matches/{id}/teams/{teamId}/scorekeepers`. It returns the scorekeeper and
   `version` of all 5 player matches, and any pending take-over request.
3. Decide:
    1. This user is the scorekeeper and its `version` matches: unlock the buttons.
    2. Someone else took over while this phone was offline: stay view-only. Keep the local
       draft as "unsent racks" so its owner can read them out to the new scorekeeper, then
       delete it.
4. With no signal at all, keep scoring locally. The phone shows "Offline · saved on this
   phone". Nothing needs uploading until the match ends.

```mermaid
flowchart TD
    A["The app reopens on match n"] --> B["Draw the draft from IndexedDB, read-only"]
    B --> C{"GET …/scorekeepers"}
    C -- "I am the scorekeeper, version matches" --> D["Unlock the buttons, keep scoring"]
    C -- "someone else took over" --> E["View-only, show the draft as unsent racks, then delete it"]
    C -- "no signal" --> F["Keep scoring locally: Offline, saved on this phone"]
```

### Sending a finished player match

When the match ends, the scorekeeper taps **Confirm result**. The phone sends the totals and
racks from `computeMatch` to
`PUT /team-matches/{id}/teams/{teamId}/submission/player-matches/{matchOrder}`, with its
`scorekeeperVersion`.

- The backend creates the team's `team_match_submissions` row on the first match, then
  writes the player match and its racks in one transaction (`db.Transactor`, see
  `docs/transactions.md`).
- The same `PUT` again replaces them, until the submission locks. That is how a correction
  is sent.
- A write with an old `scorekeeperVersion` gets 409 `ErrScorekeeperVersionStale`.
- After a successful send the phone deletes that match's local draft.

From opening match `n` to the captain's submit:

```mermaid
sequenceDiagram
    autonumber
    actor SK as Scorekeeper
    participant UI as Phone
    participant IDB as IndexedDB
    participant API as Backend
    actor CAP as Captain
    UI->>API: GET …/scorekeepers
    opt nobody holds match n
        UI->>API: POST …/player-matches/n/scorekeeper/claim
        API-->>UI: 200, version 1
    end
    loop every tap
        SK->>UI: lag, inning, defensive shot, rack won, edit, RESET
        UI->>IDB: append the event to this match's draft
        UI->>UI: computeMatch(events)
    end
    Note over UI,IDB: Offline is fine, nothing is sent until the match ends
    SK->>UI: Confirm result
    UI->>API: PUT …/submission/player-matches/n {scorekeeperVersion, totals, racks}
    alt version matches
        API-->>UI: 200
        UI->>IDB: delete the draft
    else version is old
        API-->>UI: 409 ErrScorekeeperVersionStale
        UI->>UI: view-only
    end
    CAP->>API: PUT …/submission, once all 5 are in
    alt the other team has already submitted
        API-->>CAP: 200, the differing match numbers, team match PENDING_VERIFICATION
    else first team to submit
        API-->>CAP: 200, waiting for the other team
    end
```

### Captain submits

When all 5 player matches are in, the captain reviews the scorecard, rates sportsmanship and
taps **Submit our scorecard**: `PUT /team-matches/{id}/teams/{teamId}/submission`.

- Only the team captain may submit, and only with all 5 player matches present.
- It sets `submitted_by` and `submitted_at`. The captain may submit again to correct, until
  the other team submits.
- When the second team submits, one transaction locks both submissions, compares the five
  rows column by column and sets `team_matches.status = 'PENDING_VERIFICATION'`. Matching
  submissions earn each team +1 bonus point; the response lists the match numbers that
  differ.

## Part 4: Take-over

Recommended: a server-held scorekeeper lock per player match with a version number (a fencing
token), a take-over request that expires after 20 seconds, and short polling every 2 seconds
to start. The draft moves through a mailbox on the take-over request: RELEASE carries it, the
new phone fetches it, then it is cleared.

### Techniques compared

| Technique | How it works | Good | Watch out | Use it |
| --- | --- | --- | --- | --- |
| Lock + version (fencing token) | One row says who scores; writes send `version`; a handover adds 1 | Two phones can never both write. An old phone coming back online is rejected | Every write path must check the version | Yes, required |
| Lazy expiry in SQL | The 20 s timeout is a column, `expires_at`. Whoever calls next after it passes triggers the auto-grant in the same statement | No cron, no timers, works on several API instances | The grant happens on the next call, up to one poll late | Yes, required |
| Server mailbox for the draft | RELEASE sends the draft; it waits on the request row until the new phone confirms it saved it | Plain REST, works on any network, the draft is kept only for seconds | Nothing arrives if the old phone never answers | Yes, chosen |
| Short polling (every 2 s) | Both phones call `GET …/scorekeepers` | Simplest; works through any proxy | About 30 small requests a minute per phone, only while a match is open | Yes, phase 1 |
| Server-Sent Events (SSE) | One open HTTP response; the server pushes `takeover_requested`, `released` | Instant; easy in Go with `http.Flusher`; reconnects on its own | Needs proxy timeouts raised; with several instances, add Postgres `LISTEN/NOTIFY` | Phase 2 |
| Live relay (SSE/WebSocket) for the draft | The backend forwards the draft between two open connections without saving it | No copy at all on the server | Fails if the new phone is offline at that moment | No |
| Peer to peer (WebRTC, QR code, Bluetooth) | Phones connect directly | No server copy | Complex, often blocked on venue Wi-Fi, fails when the old phone is dead | No |

### The flow

The example from the walkthrough: Nam Pham is scoring Match 3 and has to play; Linh Vo takes
over.

1. **Linh taps Take over.**
   `POST …/player-matches/3/takeover-requests` creates a `PENDING` row with
   `from_version = 3` and `expires_at = now() + 20 s`. A second request for the same match
   while one is pending gets 409 (the partial unique index).
2. **Nam's phone sees it** on its next poll and shows RELEASE or DECLINE with a 20-second
   countdown taken from `expires_at`, not from the phone clock.
3. **Nam taps RELEASE.** Nam's phone calls `PATCH …/takeover-requests/{requestId}` with
   `decision: RELEASE` and its current draft. In one transaction the backend stores the draft
   in `handoff_draft`, marks the request `RELEASED` and makes Linh the scorekeeper with
   `version = 4`. Nam's phone drops to view-only.
4. **Linh's phone** sees `RELEASED`, reads the draft with
   `GET …/takeover-requests/{requestId}`, saves it under the same IndexedDB key, then calls
   `PATCH …/takeover-requests/{requestId}` with `decision: HANDOFF_RECEIVED`. The backend
   clears `handoff_draft` and sets `handoff_delivered_at`. Linh has every rack, inning and
   the lag.
5. **Nam taps DECLINE.** The request becomes `DECLINED`; Linh sees "Nam is still scoring".
   Nothing else changes.
6. **Nam does not answer.** After `expires_at`, the next poll from either phone runs the
   grant: the request becomes `AUTO_GRANTED`, Linh gets `version = 4`, and no draft comes
   with it. Linh's phone says "Nam's racks didn't arrive" and Linh re-enters this match's
   racks so far.
7. **Nam's phone**, if it comes back, gets 409 `ErrScorekeeperVersionStale` on its next
   write, or sees the new scorekeeper on its next poll, and drops to view-only.

The draft is cleared only after Linh confirms it is saved, not when it is read, so a lost
response never loses it.

The same flow, phone by phone:

```mermaid
sequenceDiagram
    autonumber
    participant L as Linh's phone (requester)
    participant API as Backend
    participant N as Nam's phone (scorekeeper)
    L->>API: POST …/player-matches/3/takeover-requests
    API-->>L: 201 PENDING, from_version 3, expiresAt in 20 s
    N->>API: GET …/scorekeepers (poll every 2 s)
    API-->>N: the pending request and expiresAt
    N->>N: Show RELEASE or DECLINE with a countdown
    alt Nam taps RELEASE
        N->>API: PATCH …/takeover-requests/{requestId} {decision RELEASE, draft}
        Note over API: one transaction, draft into handoff_draft, request RELEASED, Linh scorekeeper with version 4
        API-->>N: 200
        N->>N: view-only
        L->>API: GET …/takeover-requests/{requestId}
        API-->>L: RELEASED and handoffDraft
        L->>L: Save the draft under the same IndexedDB key
        L->>API: PATCH …/takeover-requests/{requestId} {decision HANDOFF_RECEIVED}
        Note over API: handoff_draft cleared, handoff_delivered_at set
        L->>L: Unlock scoring with version 4
    else Nam taps DECLINE
        N->>API: PATCH …/takeover-requests/{requestId} {decision DECLINE}
        L->>API: GET …/takeover-requests/{requestId}
        API-->>L: DECLINED, Nam is still scoring
    else no answer in 20 s
        L->>API: GET …/scorekeepers, after expiresAt
        Note over API: lazy auto-grant, request AUTO_GRANTED, UPDATE ... WHERE version = from_version
        API-->>L: Linh is scorekeeper, version 4, no draft
        L->>L: Re-enter the racks so far
    end
    opt Nam's phone comes back with version 3
        N->>API: PUT …/submission/player-matches/3 {scorekeeperVersion 3}
        API-->>N: 409 ErrScorekeeperVersionStale, view-only
    end
```

```mermaid
stateDiagram-v2
    direction LR
    [*] --> PENDING: POST takeover-requests
    PENDING --> RELEASED: the scorekeeper releases, with the draft
    PENDING --> DECLINED: the scorekeeper declines
    PENDING --> AUTO_GRANTED: no answer by expires_at
    PENDING --> CANCELLED: the requester cancels
    RELEASED --> [*]: HANDOFF_RECEIVED clears the draft
    DECLINED --> [*]
    AUTO_GRANTED --> [*]
    CANCELLED --> [*]
```

### The one statement that hands over control

RELEASE and auto-grant use the same update. The `version = from_version` check makes it
safe: if two things race, only one matches.

```sql
UPDATE team_match_scorekeepers
SET scorekeeper_user_id = $4,
    version             = version + 1,
    claimed_at          = now(),
    last_seen_at        = now()
WHERE team_match_id = $1
  AND team_id       = $2
  AND match_order   = $3
  AND version       = $5  -- the request's from_version
```

0 rows affected means someone else already took control: answer 409 and let the phone
re-read.

### Edge cases

- **The scorekeeper's phone dies mid-match.** A teammate requests a take-over; it is
  auto-granted after 20 s with no draft, and they re-enter the racks so far.
- **The phone dies after the match ended but before Confirm result.** Same as above: a
  teammate takes over that match, re-enters it and sends it.
- **Nobody holds a match yet.** The first teammate who opens it calls
  `POST …/player-matches/{matchOrder}/scorekeeper/claim`. `INSERT … ON CONFLICT DO NOTHING`:
  the first one wins.
- **The captain wants a match back.** They make a normal take-over request; there is no
  special path.
- **Who may request.** Only a user whose player is on that team's active roster. The other
  team can never take over your scoring.

## API contracts and build order

Twelve endpoints in the new package `internal/matches`, all under the `MATCH` permission. `…`
below is short for `/team-matches/{id}/teams/{teamId}`.

| Method and path | Who | Body | Success | Errors |
| --- | --- | --- | --- | --- |
| `GET /team-matches/{id}` | Anyone with `match.read` | — | 200: the night, `first_put_up_side` and `put_up_order` | 404 |
| `PUT /team-matches/{id}/first-put-up` | Either team's roster, or an admin | `first_put_up_side` | 200 + `put_up_order` | 404, 403 not on a roster, 409 already saved |
| `GET …/player-matches/{matchOrder}/put-up-candidates` | Team roster | — | 200: the active roster, each player with `canPutUp` and a reason | 404 |
| `PUT …/player-matches/{matchOrder}/put-up` | Team roster, on that side's turn | `playerId` | 200 + the player match | 409 not your turn, 409 turn taken, 409 would break 23, 409 already playing |
| `GET …/scorekeepers` | Team roster | — | 200: scorekeeper and `version` of matches 1..5, pending requests | 404 |
| `POST …/player-matches/{matchOrder}/scorekeeper/claim` | Team roster | — | 200 | 409 already held |
| `POST …/player-matches/{matchOrder}/takeover-requests` | Team roster | — | 201 + `expiresAt` | 409 one pending |
| `GET …/takeover-requests/{requestId}` | Requester, scorekeeper | — | 200: status, and `handoffDraft` while it waits | 404 |
| `PATCH …/takeover-requests/{requestId}` | Scorekeeper (`RELEASE` + draft, `DECLINE`), requester (`CANCEL`, `HANDOFF_RECEIVED`) | `decision`, `draft`, `schemaVersion` | 200 | 403 not allowed for that decision, 409 expired or not pending |
| `PUT …/submission/player-matches/{matchOrder}` | That match's scorekeeper | `scorekeeperVersion`, totals, `racks[]` | 200 | 409 stale version, 409 locked |
| `PUT …/submission` | Team captain | sportsmanship rating (see Open questions) | 200 + comparison once both are in | 409 matches missing, 409 locked |
| `GET /team-matches/{id}/submissions` | Both teams, admin | — | 200 both submissions + differing match numbers | 404 |

`GET …/scorekeepers` is the endpoint that runs the lazy auto-grant, so it is a read with one
possible write. Keep it in the service, inside one transaction.

### Build order

- [ ] **Schema.** Done: migrations `20261299-1` to `-7` and `000001-init.sql`. Test init
  alone, and the old init plus the migrations twice.
- [x] **First put-up.** `GET /team-matches/{id}` and `PUT …/first-put-up` in
  `internal/matches` and `internal/platform/router/match.go`; table tests in
  `services_test.go` for 409, the status change and the `put_up_order` rule. Creating the
  five player matches waits for the put-up step.
- [ ] **Put-up.** Create the five player matches with the first put-up, then candidates and
  the pick; table tests for the turn check, the 409 race on each step and the 23 cap.
- [ ] **Scorekeeper lock.** Claim, list, the version check as a helper every write uses.
- [ ] **Take-over.** Request, release with draft, decline, cancel, handoff received, lazy
  auto-grant. Test the race: release and expiry at the same moment, only one wins.
- [ ] **Player match results.** `PUT …/player-matches/{matchOrder}`: version check, one
  transaction for the row and its racks.
- [ ] **Submit and compare.** Captain only, all 5 present; lock both and set
  `PENDING_VERIFICATION` when the second arrives.
- [ ] **FE, in parallel from step 2:** `computeMatch` with unit tests, the IndexedDB store,
  the reload decision, the handoff, then the screens.
- [ ] **Phase 2:** SSE stream `GET …/scorekeepers/events` if 2-second polling feels slow.

## Open questions

- [ ] **Changing a pick.** Recommended: no, since the other side has already answered it. An
  admin endpoint could reopen one match's put-up (back to `WAITING_FIRST`) before any result
  is sent; RESET on the phone no longer can.
- [ ] **Who may put up.** Any roster member, as written here, or only the captain, as the old
  plan had it?
- [ ] **Scorekeeper after put-up.** Does the user who saved a team's pick become its
  scorekeeper for that match, or does the first teammate to open it claim it (Part 4, Edge
  cases)?
- [ ] **Next put-up.** Can Match 2 be put up while Match 1 is still being played, or only
  after it ends?
