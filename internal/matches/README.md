# Scorekeeper feature design

Status: design, 2026-12-12; put-up built 2026-12-14. Schema done for migrations
`20261213-1` to `20261217-3`. First put-up, put-up and player match results (totals only) are built;
the scorekeeper lock and take-over are built (2026-12-18).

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
| 2. Put-up | One phone claims the put-up lock, picks the first side's player, then the other side's, and confirms; every other phone shows the put-up as locked | Holds the put-up lock (a 60-second lease). The Confirm checks both picks and creates the `player_matches` row, `IN_PROGRESS`, with skill levels and races |
| 3. In-match scoring | Lag, racks, innings, defensive shots, time-outs, edit a rack, RESET, forfeit. Keeps the draft in IndexedDB, one per player match per team. Sends the result when the match ends | Stores each finished player match in the team's submission. Compares the two teams once both captains submit |
| 4. Take-over | Request, RELEASE / DECLINE with a 20-second timer, hand the draft over, switch to view-only | Owns who scores each player match, so two phones can never both write. Holds the draft only until the new phone fetches it. Times out a request with no answer |

How the phone's screens meet the backend over one play day. Each arrow is the one call that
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

- **Team match**: one play day between two teams, 5 player matches. Table `team_matches`.
- **Player match**: one home player against one away player, Match 1 to 5 of a play day.
  Table `player_matches` (renamed from `individual_matches`).
- **Rack**: one game inside a player match. Table `player_matches_racks`.
- **Side**: `HOME` or `AWAY` inside a team match.
- **Draft**: one team's in-progress record of one player match, on the phone only.
- **Scorekeeper**: the one user allowed to score one player match for one team. Each team
  has its own, and it can change from match to match.
- **Version**: a number on the scorekeeper row that goes up by 1 at every handover. The
  scorekeeper's writes carry it, so a phone that lost control is rejected.
- **Submission**: one team's finished version of the play day, waiting to be verified.

The name "session" is already taken twice in this codebase (`league_sessions`,
`users_sessions`), so this design says **scorekeeper** and **draft** instead.

## Schema

The design renames `individual_matches` to `player_matches`, adds 5 columns to
`team_matches`, changes the status values of both `team_matches` and `player_matches`, and
adds 6 new tables. The `player_` prefix names
the level: team match, then player match, then rack. `player_matches` and its racks stay
the official, published result; put-up writes only the players, skill levels and races
(Part 2), and nothing writes the results until the League Operator publishes.

```
teams (home and away)
 └─ team_matches                        one play day
     ├─ player_matches                   official result, 5 per play day
     │   └─ player_matches_racks         official racks of one player match
     ├─ team_match_scorekeepers          one per team per player match
     ├─ team_match_takeover_requests     a teammate asking to score a player match
     └─ team_match_submissions           one per team, 2 per play day, waiting to be verified
         └─ team_match_submission_player_matches         one per finished player match
             └─ team_match_submission_player_matches_racks
```

| Table | One row per | Why it exists |
| --- | --- | --- |
| `team_matches` (+5 columns, new status values) | team play day | Who puts up first in Match 1; who holds the put-up lock; where the play day is in its lifecycle |
| `player_matches` (renamed from `individual_matches`) | team play day × match 1..5 | Official result of one player against one player |
| `player_matches_racks` | player match × rack | Official racks of that player match |
| `team_match_scorekeepers` | team play day × team × match 1..5 | Who may score that player match for that team right now, and the version |
| `team_match_takeover_requests` | request | A teammate asking to score a player match, its 20-second deadline, and the draft while it is handed over |
| `team_match_submissions` | team play day × team | One team's version of the play day, and whether the captain has submitted it |
| `team_match_submission_player_matches` | submission × match 1..5 | Same columns as `player_matches`, so the two teams compare column by column |
| `team_match_submission_player_matches_racks` | submission player match × rack | Same columns as `player_matches_racks` |

Every scorekeeping row carries `team_id`. That is what keeps the two teams apart: Corner
Pocket Crew and Eight Ball Bandits never share a draft, a scorekeeper or a submission.

### Migration files

Each file is wrapped in `BEGIN; … COMMIT;`, safe to run twice, and matched by the same change
in `000001-init.sql`. No foreign key uses `ON DELETE CASCADE`.

1. `db/migrations/2026/20261213-1-rename-individual-matches-to-player-matches.sql` —
   renames the table, then every constraint and index still prefixed `individual_matches_`.
2. `db/migrations/2026/20261213-2-add-player-matches-racks.sql`
3. `db/migrations/2026/20261213-3-add-first-put-up-side-for-team-matches.sql`
4. `db/migrations/2026/20261213-4-add-scorekeepers-and-takeover-requests.sql`
5. `db/migrations/2026/20261213-5-add-team-submissions.sql`
6. `db/migrations/2026/20261213-6-grant-match-permissions-for-scorekeeping.sql`
7. `db/migrations/2026/20261213-7-change-status-values-for-team-matches.sql`
8. `db/migrations/2026/20261217-1-change-status-values-for-player-matches.sql`
9. `db/migrations/2026/20261217-2-add-put-up-lock-for-team-matches.sql`
10. `db/migrations/2026/20261217-3-add-ids-for-submission-player-matches-and-racks.sql` —
    gives both submission tables an `id` primary key.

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

Four rules live in the service, not in codes:

- **Own team only**: the caller's `players.user_id` must be on that team's active roster.
- **Any roster member submits** the team's scorecard: no captain check.
- **Only an admin schedules or edits a team match**: `PLAYER` now passes the `match.create`
  and `match.update` guards, so those routes must check it.
- **A league operator acts without a roster**: holding `match.delete` makes the caller the
  league operator (`isLeagueOperator`), checked by permission code, never by role code. They
  skip the roster check and act as the home team: `viewer_side` is `HOME`, and the put-up
  list, scorekeepers, sent results and submission are the home team's. Only `SUPER_ADMIN`
  holds it today, so a League Operator role needs only that grant.

## Team match status

`team_matches.status` holds one of four values, validated by the API.

| Status | Set when | Set by |
| --- | --- | --- |
| `SCHEDULED` | The fixture is created (the default) | Admin |
| `IN_PROGRESS` | The first put-up is saved | `PUT …/first-put-up`, in the same `UPDATE` |
| `PENDING_VERIFICATION` | The second team submits; both submissions lock | `PUT …/submission`, in the same transaction |
| `PUBLISHED` | The League Operator copies the agreed version into `player_matches` | `PUT …/publish`, in the same transaction |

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

### `team_matches` (5 new columns)

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `first_put_up_side` | TEXT | No | — | Side that puts up first in Match 1: `HOME` or `AWAY`. Matches 2 to 5 alternate. NULL until it is saved |
| `first_put_up_set_by` | TEXT → `users.id` | No | — | Account that saved it. Becomes NULL if that account is deleted |
| `first_put_up_set_at` | TIMESTAMPTZ | No | — | When it was saved |
| `put_up_locked_by` | TEXT → `users.id` | No | — | Who holds the put-up lock (migration 9). Becomes NULL if that account is deleted |
| `put_up_locked_until` | TIMESTAMPTZ | No | — | When the lock runs out; a lock past it is free |
| `home_bonus_points` | SMALLINT | Yes | 0 | +1 when both teams' scorecards agree on every match, else 0, written when the second captain submits (`20261223-2`) |
| `away_bonus_points` | SMALLINT | Yes | 0 | Same for the away team |
| `published_at` | TIMESTAMPTZ | No | — | When the League Operator published the result (`20261223-2`). NULL before |

`home_points` / `away_points` are the sum of the player matches' points plus the team's bonus
points, set by the publish (`UpdateTeamMatchPublished`) in the same statement that moves the
play day to `PUBLISHED`, and 0 before. The second captain's submit writes only the bonus. Only
the publish gives `player_matches` its points, so nothing else has to sum them
(`20261230-2` dropped the trigger that did).

`team_matches_first_put_up_complete_check`: `first_put_up_side` and `first_put_up_set_at` are
both set or both NULL. `team_matches_put_up_lock_complete_check`: `put_up_locked_by` is set
only with `put_up_locked_until`. `status` changes its values and default (see Team match
status).

### `player_matches` (2 changed columns, migration 8)

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `status` | TEXT | Yes | `IN_PROGRESS` | `IN_PROGRESS` (created by the put-up Confirm) or `PUBLISHED`. Validated by the API, like `team_matches.status` |
| `first_put_up_side` | TEXT | Yes | — | Side that puts up first in this player match: `HOME` or `AWAY`, taken from `put_up_order` when the row is created |
| `home_timeouts` | SMALLINT | Yes | 0 | Time-outs the home player used in the whole match, copied at publish (`20261223-3`) |
| `away_timeouts` | SMALLINT | Yes | 0 | Same for the away player |
| `lag_winner_side` | TEXT | No | — | Who won the lag on the agreed result: `HOME` or `AWAY`, copied at publish (`20261223-2`). NULL on a forfeit |

Migration 8 drops the `status IN ('pending', 'complete')` check, turns `'complete'` into
`PUBLISHED` and `'pending'` into `IN_PROGRESS`, and upper-cases `first_put_up`
(renamed `first_put_up_side` by `20261220-3`).

### `player_matches_racks`

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `id` | UUID | Yes | generated | Primary key |
| `player_match_id` | UUID → `player_matches.id` | Yes | — | The player match this rack belongs to |
| `rack_no` | SMALLINT | Yes | — | 1, 2, 3 … in the order played |
| `breaker_side` | TEXT | Yes | — | Who broke: `HOME` or `AWAY` |
| `winner_side` | TEXT | Yes | — | Who won the rack: `HOME` or `AWAY` |
| `total_innings` | SMALLINT | Yes | 0 | Innings played in this rack |
| `home_innings` | SMALLINT | Yes | 0 | Visits to the table by the home player in this rack |
| `away_innings` | SMALLINT | Yes | 0 | Visits to the table by the away player in this rack |
| `home_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the home player in this rack |
| `away_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the away player in this rack |
| `created_at` | TIMESTAMPTZ | Yes | `now()` | When the row was written (at publish) |

Unique: one row per `(player_match_id, rack_no)`.

### `team_match_scorekeepers`

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `team_match_id` | UUID → `team_matches.id` | Yes | — | The team play day |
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
| `id` | UUID | Yes | generated | Primary key, the `{request_id}` in the API |
| `team_match_id` | UUID → `team_matches.id` | Yes | — | The team play day |
| `team_id` | UUID → `teams.id` | Yes | — | The team whose scoring is requested |
| `match_order` | SMALLINT | Yes | — | Which player match, 1 to 5 |
| `requested_by` | TEXT → `users.id` | Yes | — | Teammate asking for control |
| `from_version` | INTEGER | Yes | — | Scorekeeper `version` when the request was made. The handover only succeeds if it still matches |
| `status` | TEXT | Yes | `'PENDING'` | `PENDING`, `RELEASED`, `DECLINED`, `AUTO_GRANTED` or `CANCELLED` |
| `expires_at` | TIMESTAMPTZ | Yes | — | `created_at` + 20 s. After it, a pending request is auto-granted on the next poll |
| `resolved_by` | TEXT → `users.id` | No | — | Who released, declined or cancelled. NULL while pending and for `AUTO_GRANTED` |
| `resolved_at` | TIMESTAMPTZ | No | — | When it stopped being pending |
| `handoff_draft` | JSONB | No | — | The draft sent with RELEASE, stored as sent. Kept after the requester confirms it is saved, as a snapshot of the match at the handover, never its result. Always NULL for `AUTO_GRANTED` |
| `handoff_schema_version` | SMALLINT | No | — | Shape of `handoff_draft`, owned by the FE |
| `handoff_delivered_at` | TIMESTAMPTZ | No | — | When the requester confirmed it saved the draft |
| `created_at` | TIMESTAMPTZ | Yes | `now()` | When it was requested |

Partial unique index: at most one `PENDING` request per `(team_match_id, team_id, match_order)`.

### `team_match_submissions`

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `id` | UUID | Yes | generated | Primary key |
| `team_match_id` | UUID → `team_matches.id` | Yes | — | The team play day |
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
| `id` | UUID | Yes | `uuid_generate_v4()` | Primary key |
| `team_match_submission_id` | UUID → `team_match_submissions.id` | Yes | — | The submission this belongs to |
| `match_order` | SMALLINT | Yes | — | Match 1 to 5 of the play day |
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
| `total_innings` | SMALLINT | No | — | Total innings in the match. NULL for a forfeit |
| `home_innings` | SMALLINT | Yes | 0 | Visits to the table by the home player in the match |
| `away_innings` | SMALLINT | Yes | 0 | Visits to the table by the away player in the match |
| `home_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the home player in the match |
| `away_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the away player in the match |
| `home_timeouts` | SMALLINT | Yes | 0 | Time-outs the home player used in the whole match (`20261223-3`) |
| `away_timeouts` | SMALLINT | Yes | 0 | Same for the away player |
| `home_points` | SMALLINT | Yes | 0 | Match points the home team earned from this match |
| `away_points` | SMALLINT | Yes | 0 | Match points the away team earned from this match |
| `entered_by` | TEXT → `users.id` | No | — | Scorekeeper who sent this result |
| `created_at` | TIMESTAMPTZ | Yes | `now()` | When it was first sent; a re-send keeps it (`20261230-1`) |
| `updated_at` | TIMESTAMPTZ | Yes | `now()` | When it was last sent |

Unique `(team_match_submission_id, match_order)`: up to 5 rows per submission, all 5 before
the captain can submit.

### `team_match_submission_player_matches_racks`

The same columns as `player_matches_racks`, holding one team's version.

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `id` | UUID | Yes | `uuid_generate_v4()` | Primary key |
| `team_match_submission_player_match_id` | UUID → `team_match_submission_player_matches.id` | Yes | — | The submission player match this rack belongs to |
| `rack_no` | SMALLINT | Yes | — | 1, 2, 3 … in the order played |
| `breaker_side` | TEXT | Yes | — | Who broke: `HOME` or `AWAY` |
| `winner_side` | TEXT | Yes | — | Who won the rack: `HOME` or `AWAY` |
| `total_innings` | SMALLINT | Yes | 0 | Innings played in this rack |
| `home_innings` | SMALLINT | Yes | 0 | Visits to the table by the home player in this rack |
| `away_innings` | SMALLINT | Yes | 0 | Visits to the table by the away player in this rack |
| `home_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the home player in this rack |
| `away_def_shots` | SMALLINT | Yes | 0 | Defensive shots by the away player in this rack |

Unique `(team_match_submission_player_match_id, rack_no)`.

## Part 1: Coin flip

The coin flip happens only on the phone, at random. At the end it makes one save:
`PUT /team-matches/{id}/first-put-up` with the side that puts up first in Match 1. The coin
result is not sent. The phone may flip as often as it likes; it saves only the final choice,
once. The first save wins; a second save gets 409, so two phones cannot record two different
orders.

### Phone flow

1. The away captain opens the play day and taps **Start play day · coin flip**.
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
    AC->>AP: Start play day, call heads or tails
    AP->>AP: Flip at random (the result is not sent)
    AC->>AP: The winner chooses who puts up first
    AP->>API: PUT /team-matches/{id}/first-put-up {first_put_up_side}
    API->>DB: UPDATE team_matches ... WHERE status = SCHEDULED
    alt 1 row updated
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
- Runs this update. It creates no player matches: the put-up Confirm creates each one (Part
  2). The update has no check-then-write race, and it starts the play day:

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
  play day is no longer `SCHEDULED` (409, `ErrFirstPutUpAlreadySet`). Tell them apart with a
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

One phone puts up both players of a match: it picks the first side's player, then the other
side's, and confirms once. The Confirm creates the `player_matches` row with both players,
their skill levels and the races from `race_chart`, already `IN_PROGRESS`. While that phone
is choosing, every other phone shows the put-up as locked. The pairing lives in
`player_matches` because both teams' scorecards start from it; its results stay empty until
the League Operator publishes.

The team match status does not change here: it is `IN_PROGRESS` from the coin flip on.

### The put-up lock

A lease on the team match, not on one player match: one person puts up at a time.

| Call | Does |
| --- | --- |
| `PUT /team-matches/{id}/put-up-lock` | Claims the lock for 60 s, or renews it for its holder. 409 while someone else holds a live one |
| `PUT /team-matches/{id}/put-up-lock/release` | Releases it if the caller holds it, as when they leave without confirming |
| `PUT /team-matches/{id}/player-matches/{match_order}/put-up` | Needs the lock; releases it in the same transaction |

- `GET /team-matches/{id}` shows `put_up_locked_by`, `put_up_locked_by_name` and
  `put_up_locked_until`, all null once the lock runs out, and the `player_matches` put up so
  far. Other phones poll it every 2 seconds and show "Locked: {name} is putting up".
- A phone that closes without releasing holds nobody up for more than 60 seconds.
- Release is a `PUT`, not a `DELETE`: the permission middleware maps `DELETE` to
  `match.delete`, which players do not hold.
- The claim is one conditional `UPDATE`, so two phones claiming at once cannot both win:

```sql
UPDATE team_matches
SET put_up_locked_by    = $2,
    put_up_locked_until = now() + $3 * interval '1 second'
WHERE id = $1
  AND status = 'IN_PROGRESS'
  AND (put_up_locked_by IS NULL OR put_up_locked_by = $2 OR put_up_locked_until <= now())
```

### Phone flow

```mermaid
sequenceDiagram
    autonumber
    participant P as Phone putting up
    participant API as Backend
    participant O as Other phones
    P->>API: PUT /team-matches/{id}/put-up-lock
    API-->>P: 200, put_up_locked_by = me
    loop every 2 s
        O->>API: GET /team-matches/{id}
        API-->>O: locked by {name}
    end
    loop every ~20 s while the screen is open
        P->>API: PUT /team-matches/{id}/put-up-lock
    end
    P->>API: GET /team-matches/{id}/put-up-candidates?team_id={first side}
    Note over P: pick the first side's player
    P->>API: GET /team-matches/{id}/put-up-candidates?team_id={other side}
    Note over P: pick the other side's player, Confirm
    P->>API: PUT …/player-matches/n/put-up {home_player_id, away_player_id}
    Note over API: lock the team match FOR UPDATE, check the lock, the order and both picks, INSERT, release the lock
    API-->>P: 200, the player match, IN_PROGRESS
    O->>API: GET /team-matches/{id}
    API-->>O: unlocked, player_matches holds Match n
    Note over P,O: Both teams open scoring (Part 3)
```

### What the backend does on Confirm

`PUT /team-matches/{id}/player-matches/{match_order}/put-up` with
`{"home_player_id": "…", "away_player_id": "…"}`:

- The caller is a player of either team, or an admin, and the play day is `IN_PROGRESS` with its
  first put-up saved; otherwise 403 or 409.
- In one transaction, with the team match row locked (`SELECT … FOR UPDATE`) so every put-up
  of the play day is checked against the ones before it:
  - The caller holds a live put-up lock; otherwise 409.
  - Match `match_order` is not put up yet, and every earlier match is put up; otherwise 409.
    A play day is put up in order, but a put-up never waits on results: each team scores and
    sends its matches on its own phone, and the two teams meet only at the captains' scorecard
    submit once all five matches are in.
  - Each pick is on its team's active roster (400), keeps the team within the division's
    `skill_level_cap` (409), and has not played this play day unless the team is short of players
    (409). These are the candidates' rules, below.
  - Inserts the row, `first_put_up_side` from `put_up_order`, skill levels from `players`, races
    from `race_chart`; the unique `(team_match_id, match_order)` key backs up the order check.
  - Releases the lock.
- Returns the player match with both players' names, skill levels and races.

### Put-up candidates

`GET /team-matches/{id}/put-up-candidates` returns one team's active roster for that team's
next put-up, with the player matches each player already played this play day. The phone decides
from `played_match_orders` which players to mark as playable, including the play-twice case
when the team is short of players.

- `?team_id=` picks the home or the away team: the phone putting up shows both teams' lists.
  A player of either team, or a league operator (holds `match.delete`: SUPER_ADMIN today), may
  ask for either. Without it, a player gets their own team and a league operator the home team.
  Anyone else on neither roster gets 403.
- No match order: the verdict depends only on the picks the team has already saved this play day.
- It is a `GET`, not a `POST` with the ids in a body: it reads and changes nothing, so it
  stays safe to repeat and to poll, and needs no CSRF token.

```json
{
  "is_short_of_players": false,
  "candidates": [
    {
      "player_id": "…",
      "member_id": "10234",
      "full_name": "Nguyen Van A",
      "skill_level": 5,
      "is_paid": true,
      "played_match_orders": [1]
    }
  ]
}
```

- `played_match_orders`: the player matches of this play day where this team already put the
  player up, ascending; `[]` when they have not played. It is the flag for the forfeit and
  play-twice case.
- A player is **fresh** when `played_match_orders` is empty.
- `is_short_of_players` is true when no fresh player can be put up within the division's
  `skill_level_cap` (23 by default).
- When the team is short, it either puts up a player who already played or forfeits the
  match (see Open questions). The put-up Confirm still checks the rules itself: 409 over the cap
  always, and 409 already played only while the team still has a fresh player who can be
  put up.

## Part 3: In-match scoring

Each player match is scored on its scorekeeper's phone, with the draft kept in IndexedDB and
saved after every tap. The backend keeps no live draft, only the snapshot a take-over hands
over. When the match ends, the phone sends the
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
2. Call `GET /team-matches/{id}/scorekeepers`. It returns the scorekeeper and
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
`PUT /team-matches/{id}/submission/player-matches/{match_order}`, with its
`scorekeeper_version`.

- The backend creates the team's `team_match_submissions` row on the first match, then
  writes the player match and its racks in one transaction (`db.Transactor`, see
  `docs/transactions.md`).
- The same `PUT` again replaces them, until the submission locks. That is how a correction
  is sent.
- A write with an old `scorekeeper_version` gets `409004` `ErrScorekeeperVersionStale`.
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
    UI->>API: PUT …/submission/player-matches/n {scorekeeper_version, totals, racks}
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

### Team submits

When all 5 player matches are in, a player on the team's roster reviews the scorecard, rates sportsmanship and
taps **Submit our scorecard**: `PUT /team-matches/{id}/submission`.

- Any player on the team's active roster may submit, only with all 5 player matches present.
- It sets `submitted_by` and `submitted_at`. The team may submit again to correct, until
  the other team submits.
- When the second team submits, one transaction locks both submissions, compares the five
  rows column by column and sets `team_matches.status = 'PENDING_VERIFICATION'`. Matching
  submissions earn each team +1 bonus point, written into `team_matches.home_bonus_points` /
  `away_bonus_points`; any difference earns neither. The comparison covers everything the
  scorekeeper sent: outcome, LAG winner, games, innings, defensive shots, time-outs and points
  (racks add up to the games, so they are not compared again).
- A `FOR UPDATE` lock on the team match orders the two teams' submits, so only one of them
  sees both scorecards in.
- `GET …/submissions` shows a team its own scorecard at any time and the other team's only once
  both are locked; a SUPER_ADMIN sees both. It lists `differing_match_orders` once both are in.
- No sportsmanship rating is sent yet.

### Publish

While the play day is `PENDING_VERIFICATION`, the League Operator (SUPER_ADMIN until that role
exists) reviews both scorecards and publishes: `PUT /team-matches/{id}/publish`.

- `chosen_submissions` names the side whose version is right for each match in
  `differing_match_orders` (`[{"match_order": 2, "side": "AWAY"}]`); without one for each, 409.
  Where the scorecards agree either version is the same, so the home team's is copied.
- One transaction copies each chosen row from `team_match_submission_player_matches` into
  `player_matches` (`PUBLISHED`), then sets the play day to `PUBLISHED`, `published_at` and
  `home_points` / `away_points` (the match points plus the bonus) in one statement, while it
  holds the team match's lock.
- Racks are not copied into `player_matches_racks` yet.
- Afterwards `GET /team-matches/{id}` gives everyone `result` and each match's
  `official_result`.

## Part 4: Take-over

Recommended: a server-held scorekeeper lock per player match with a version number (a fencing
token), a take-over request that expires after 20 seconds, and short polling every 2 seconds
to start. The draft moves through a mailbox on the take-over request: RELEASE carries it, the
new phone fetches it and confirms it is saved; the row keeps it as a snapshot of the handover.

### Techniques compared

| Technique | How it works | Good | Watch out | Use it |
| --- | --- | --- | --- | --- |
| Lock + version (fencing token) | One row says who scores; writes send `version`; a handover adds 1 | Two phones can never both write. An old phone coming back online is rejected | Every write path must check the version | Yes, required |
| Lazy expiry in SQL | The 20 s timeout is a column, `expires_at`. Whoever calls next after it passes triggers the auto-grant in the same statement | No cron, no timers, works on several API instances | The grant happens on the next call, up to one poll late | Yes, required |
| Server mailbox for the draft | RELEASE sends the draft; it waits on the request row until the new phone confirms it saved it | Plain REST, works on any network; the row keeps a snapshot of each handover | Nothing arrives if the old phone never answers | Yes, chosen |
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
3. **Nam taps RELEASE.** Nam's phone calls `PATCH …/takeover-requests/{request_id}` with
   `decision: RELEASE` and its current draft. In one transaction the backend stores the draft
   in `handoff_draft`, marks the request `RELEASED` and makes Linh the scorekeeper with
   `version = 4`. Nam's phone drops to view-only.
4. **Linh's phone** sees `RELEASED`, reads the draft with
   `GET …/takeover-requests/{request_id}`, saves it under the same IndexedDB key, then calls
   `PATCH …/takeover-requests/{request_id}` with `decision: HANDOFF_RECEIVED`. The backend
   sets `handoff_delivered_at` and keeps `handoff_draft`; no response sends it again. Linh has every rack, inning and
   the lag.
5. **Nam taps DECLINE.** The request becomes `DECLINED`; Linh sees "Nam is still scoring".
   Nothing else changes.
6. **Nam does not answer.** After `expires_at`, the next poll from either phone runs the
   grant: the request becomes `AUTO_GRANTED`, Linh gets `version = 4`, and no draft comes
   with it. Linh's phone says "Nam's racks didn't arrive" and Linh re-enters this match's
   racks so far.
7. **Nam's phone**, if it comes back, gets 409 `ErrScorekeeperVersionStale` on its next
   write, or sees the new scorekeeper on its next poll, and drops to view-only.

Delivery is marked only after Linh confirms the draft is saved, not when it is read, so a
lost response never loses it. After delivery the draft stays on the row as a snapshot of the
handover: it goes stale as soon as Linh scores the next rack, so it is never the match
result, which comes only from the team submission.

The same flow, phone by phone:

```mermaid
sequenceDiagram
    autonumber
    participant L as Linh's phone (requester)
    participant API as Backend
    participant N as Nam's phone (scorekeeper)
    L->>API: POST …/player-matches/3/takeover-requests
    API-->>L: 201 PENDING, from_version 3, expires_at in 20 s
    N->>API: GET …/scorekeepers (poll every 2 s)
    API-->>N: the pending request and expires_at
    N->>N: Show RELEASE or DECLINE with a countdown
    alt Nam taps RELEASE
        N->>API: PATCH …/takeover-requests/{request_id} {decision RELEASE, draft}
        Note over API: one transaction, draft into handoff_draft, request RELEASED, Linh scorekeeper with version 4
        API-->>N: 200
        N->>N: view-only
        L->>API: GET …/takeover-requests/{request_id}
        API-->>L: RELEASED and handoff_draft
        L->>L: Save the draft under the same IndexedDB key
        L->>API: PATCH …/takeover-requests/{request_id} {decision HANDOFF_RECEIVED}
        Note over API: handoff_delivered_at set, handoff_draft kept
        L->>L: Unlock scoring with version 4
    else Nam taps DECLINE
        N->>API: PATCH …/takeover-requests/{request_id} {decision DECLINE}
        L->>API: GET …/takeover-requests/{request_id}
        API-->>L: DECLINED, Nam is still scoring
    else no answer in 20 s
        L->>API: GET …/scorekeepers, after expires_at
        Note over API: lazy auto-grant, request AUTO_GRANTED, UPDATE ... WHERE version = from_version
        API-->>L: Linh is scorekeeper, version 4, no draft
        L->>L: Re-enter the racks so far
    end
    opt Nam's phone comes back with version 3
        N->>API: PUT …/submission/player-matches/3 {scorekeeper_version 3}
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
    RELEASED --> [*]: HANDOFF_RECEIVED marks the draft delivered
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
  `POST …/player-matches/{match_order}/scorekeeper/claim`. `INSERT … ON CONFLICT DO NOTHING`:
  the first one wins.
- **The captain wants a match back.** They make a normal take-over request; there is no
  special path.
- **Who may request.** Only a user whose player is on that team's active roster. The other
  team can never take over your scoring.

## API contracts and build order

Twenty endpoints in the new package `internal/matches`, all under the `MATCH` permission. `…`
is short for `/team-matches/{id}`. The team is always the caller's own, read from its active
roster as the built submission route does, so no path carries a `{teamId}`.

| Method and path | Who | Body | Success | Errors |
| --- | --- | --- | --- | --- |
| `GET /team-matches/{id}` | Anyone with `match.read` | — | 200: the play day, `first_put_up_side`, `put_up_order`, the put-up lock, `player_matches` (each with `outcome`, `is_home_result_submitted` / `is_away_result_submitted`, `viewer_team_points` and `official_result`: the agreed games, points, `total_innings` and `lag_winner_side`, the same for every caller, null until that player match is `PUBLISHED`), `viewer_side` (the caller's team: `HOME` for a league operator, null on neither roster), `last_reset`, `replay_requests`, `published_at` and `result` (`home/away_subtotal`, `home/away_bonus`, `home/away_total`; total = subtotal + bonus; both null until the team match is `PUBLISHED`) | 404 |
| `PUT /team-matches/{id}/first-put-up` | Either team's roster, or an admin | `first_put_up_side` | 200 + `put_up_order` | 404, 403 not on a roster, 409 already saved |
| `GET /team-matches/{id}/put-up-candidates` | Either team's roster, or a SUPER_ADMIN; `?team_id=` picks the team | — | 200: `is_short_of_players`, `skill_level_used`, `skill_level_cap` and the active roster, each player with `played_match_orders` | 400 bad `team_id`, 404, 403 not on a roster |
| `PUT /team-matches/{id}/put-up-lock` | Either team's roster, or an admin | — | 200 + the team match, locked by the caller | 404, 403, `409007` held by someone else, 409 put-up not open |
| `PUT /team-matches/{id}/put-up-lock/release` | The holder | — | 200 + the team match | 404 |
| `PUT /team-matches/{id}/player-matches/{match_order}/put-up` | The put-up lock holder | `home_player_id`, `away_player_id` | 200 + the player match, `IN_PROGRESS` | 400 not on that roster, 404, 403, `409008` lock not held, `409010` over the cap, `409011` already played, `409015` replay player has not agreed, 409 already put up or earlier match not put up |
| `GET …/scorekeepers` | Team roster | — | 200: scorekeeper and `version` of matches 1..5, pending requests, `server_time` | 403, 404 |
| `POST …/player-matches/{match_order}/scorekeeper/claim` | Team roster | — | 200 + the scorekeeper, `version` 1 | 403, 404 not put up, `409002` held, 409 locked |
| `POST …/player-matches/{match_order}/takeover-requests` | Team roster, not the scorekeeper | — | 201 + the request, `expires_at` | 400, 403, 404 not put up, `409003` nobody holds it, `409005` one pending, 409 locked |
| `GET …/takeover-requests/{request_id}` | Requester, scorekeeper | — | 200: the request, and `handoff_draft` for the requester while it waits | 403, 404 |
| `PATCH …/takeover-requests/{request_id}` | Scorekeeper (`RELEASE` + draft, `DECLINE`), requester (`CANCEL`, `HANDOFF_RECEIVED`) | `decision`, `draft`, `schema_version` | 200 + the request | 400, 403 not allowed for that decision, 404, `409004`, `409006` not pending or expired |
| `PUT /team-matches/{id}/submission/player-matches/{match_order}` | The match's scorekeeper for the caller's team | `home_games`, `away_games`, `total_innings`, `home_innings`, `away_innings`, `home_def_shots`, `away_def_shots`, `scorekeeper_version`, optional `home_timeouts` / `away_timeouts` (whole match, >= 0), `lag_winner_side` and `racks[]` | 200 + the player match | 400 result does not fit the races, a negative count, racks do not add up to the games, or no `scorekeeper_version`, 403, 404 not put up, `409003` nobody holds it, `409004` stale version, `409012` locked |
| `GET /team-matches/{id}/submission/player-matches/{match_order}` | Team roster | — | 200: the team's sent version with `lag_winner_side`, time-outs and `racks[]` | 403, 404 not sent |
| `PUT …/player-matches/{match_order}/reset` | The team's scorekeeper of the match (anyone on the team while unclaimed) | — | 200 + the team match, the match and its replay requests gone, `last_reset` set | 403, 404, `409014` a team has sent its result |
| `PUT …/player-matches/{match_order}/forfeit` | The put-up lock holder | `forfeiting_side`, `winner_player_id` | 200 + the player match, `outcome` `FORFEIT_HOME`/`FORFEIT_AWAY`, both submissions written (2–0 points) | 400, 403, 404, `409008`, `409010`, `409011`, `409013` the team still has a fresh player or an unasked replay player |
| `PUT …/player-matches/{match_order}/replay-request` | The put-up lock holder | `player_id`, `is_agreed` | 200 + the team match, the player's answer upserted in `replay_requests` (`AGREED`/`DECLINED`) | 400 not on a roster, 403, 404, `409008`, `409010`, 409 player has not played or team not short |
| `PUT …/submission` | Team roster, or a league operator (the home team's) | — (sportsmanship rating later) | 200 + the scorecards the caller may see; once both are in, `differing_match_orders` and the bonus | 403 not on a roster, 404, 409 matches missing, 409 both already in |
| `GET /team-matches/{id}/submissions` | Either team's roster (the other team's scorecard once both are locked), SUPER_ADMIN | — | 200: `home_submission`, `away_submission` (player matches without racks), `differing_match_orders` (null until both are in), the bonus | 403, 404 |
| `PUT …/publish` | SUPER_ADMIN | `chosen_submissions`: `[{match_order, side}]` for each differing match | 200 + the team match, `PUBLISHED`, with `result` and each `official_result` | 400 bad `match_order` or `side`, or one chosen twice, 403, 404, 409 not `PENDING_VERIFICATION` or a differing match not chosen |

`GET …/scorekeepers` is the endpoint that runs the lazy auto-grant, so it is a read with one
possible write. Keep it in the service, inside one transaction. The full shapes of the
take-over rows are in [Take-over contract](#take-over-contract).

### Take-over contract

The scorekeeper lock and take-over, request by request. It follows the built routes: JSON in
snake_case, every success wrapped in `{"data": …}`, every failure in
`{"error": {"code", "message"}}`, and the team is the caller's own.

#### Rules every endpoint shares

- **Who.** The caller's player must be on the active roster of one of the two teams, else 403
  `403005` (`ErrNotOnTeamMatchRoster`). The other team can never read or take your
  scorekeepers. A SUPER_ADMIN bypasses the roster check and gets the home team, as on the
  submission route (`getSubmissionTeamID`).
- **Which match.** `match_order` is 1 to 5, else 400 `400001`. The player match must be put up,
  else 404 (`ErrPlayerMatchNotFound`).
- **Locked.** Once the caller's team submission is locked, every write gets 409
  (`ErrSubmissionLocked`). Reads still work.
- **Lazy auto-grant.** Every endpoint below except the `PATCH` first settles the caller's team's `PENDING`
  requests whose `expires_at` has passed, in the same transaction as the rest of the call:
  1. `SELECT … FOR UPDATE` the expired `PENDING` rows.
  2. Run [the one statement that hands over control](#the-one-statement-that-hands-over-control)
     with the requester and `from_version`.
  3. One row updated: the request becomes `AUTO_GRANTED`, `resolved_at = now()`. Zero rows (the
     version already moved): it becomes `CANCELLED`.

  This must run before the `INSERT` of a new request, or an expired `PENDING` row would block
  it through the partial unique index. The `PATCH` skips it so that a late `RELEASE` still
  carries its draft; a late `DECLINE` or `CANCEL` is refused instead (see the `PATCH`).

- **Time.** Countdowns use `expires_at` and the response's `server_time`, never the phone's
  clock: the phone shows `expires_at - server_time` and counts down from there.
- **Names.** `*_name` fields are `users.name` of that account, for "{name} is scoring".

#### New error codes

The FE must tell these cases apart (a stale version means "drop to view-only", a held match
means "request a take-over"), so they get their own codes instead of the shared `409001`.
Add them to `internal/platform/handler/error.go`, and to `ERROR_CODE` with en and vi copy in
league-fe, in the same change.

| Code | Reason | Sentinel | When |
| --- | --- | --- | --- |
| `409002` | `SCOREKEEPER_HELD` | `ErrScorekeeperHeld` | Claim, while another teammate holds the match |
| `409003` | `SCOREKEEPER_NOT_HELD` | `ErrScorekeeperNotHeld` | A take-over request for a match nobody holds yet: claim it instead |
| `409004` | `SCOREKEEPER_VERSION_STALE` | `ErrScorekeeperVersionStale` | A scorekeeper write whose `scorekeeper_version` is not the current one, or from a user who no longer holds the match; a `RELEASE` whose request's `from_version` is no longer current |
| `409005` | `TAKEOVER_PENDING` | `ErrTakeoverPending` | A second request while one is pending for that match |
| `409006` | `TAKEOVER_NOT_PENDING` | `ErrTakeoverNotPending`, `ErrTakeoverNotReleased` | A decision on a request that is no longer `PENDING`, or a `DECLINE` / `CANCEL` after `expires_at` (`ErrTakeoverNotPending`); a `HANDOFF_RECEIVED` on a request that is not `RELEASED` (`ErrTakeoverNotReleased`, message "the scorekeeper has not released this match yet") |

#### Shared shapes

`ScorekeeperResponse`, one per player match of the caller's team:

```json
{
  "match_order": 3,
  "scorekeeper_user_id": "u_nam",
  "scorekeeper_name": "Nam Pham",
  "version": 3,
  "claimed_at": "2026-12-18T20:41:07Z",
  "last_seen_at": "2026-12-18T20:52:31Z",
  "pending_takeover": {
    "id": "6f1c…",
    "requested_by": "u_linh",
    "requested_by_name": "Linh Vo",
    "from_version": 3,
    "expires_at": "2026-12-18T20:52:51Z"
  }
}
```

- A match nobody has claimed: `scorekeeper_user_id`, `scorekeeper_name`, `version`,
  `claimed_at` and `last_seen_at` are `null`. A match not put up yet is listed the same way.
- `pending_takeover` is `null` when there is none.

`TakeoverRequestResponse`:

```json
{
  "id": "6f1c…",
  "match_order": 3,
  "requested_by": "u_linh",
  "requested_by_name": "Linh Vo",
  "from_version": 3,
  "status": "RELEASED",
  "expires_at": "2026-12-18T20:52:51Z",
  "resolved_by": "u_nam",
  "resolved_at": "2026-12-18T20:52:40Z",
  "created_at": "2026-12-18T20:52:31Z",
  "scorekeeper_version": 4,
  "handoff_draft": { "…": "the draft as the old phone sent it" },
  "handoff_schema_version": 1,
  "handoff_delivered_at": null,
  "server_time": "2026-12-18T20:52:41Z"
}
```

- `status`: `PENDING`, `RELEASED`, `DECLINED`, `AUTO_GRANTED` or `CANCELLED`.
- `scorekeeper_version` is the match's current version. After `RELEASED` or `AUTO_GRANTED` the
  requester scores with it.
- `handoff_draft` and `handoff_schema_version` are sent only to the requester, only while the
  request is `RELEASED` and not yet delivered. Everyone else, and every other moment, gets
  `null`.

#### `GET /team-matches/{id}/scorekeepers`

The poll. Every phone with a match page open calls it every 2 seconds.

- Runs the lazy auto-grant first.
- When the caller holds a match, sets that row's `last_seen_at = now()`.
- 200:

```jsonc
{
  "data": {
    "team_id": "b2a0…",
    "server_time": "2026-12-18T20:52:41Z",
    "scorekeepers": [ /* ScorekeeperResponse × 5, in match order */ ]
  }
}
```

- Errors: 403 not on a roster, 404 (`ErrTeamMatchNotFound`).

#### `POST /team-matches/{id}/player-matches/{match_order}/scorekeeper/claim`

The first teammate to open a match takes it. No body.

- `INSERT … ON CONFLICT (team_match_id, team_id, match_order) DO NOTHING`, version 1.
- The caller already holds it: 200 with the row unchanged, so a retry is safe.
- 200: `{"data": ScorekeeperResponse}`.
- Errors: 400 bad `match_order`, 403, 404 not put up, `409002` held by someone else, 409
  locked.

#### `POST /team-matches/{id}/player-matches/{match_order}/takeover-requests`

A teammate asks for control. No body.

- Runs the lazy auto-grant first, then inserts a `PENDING` row with
  `from_version = ` the current version and `expires_at = now() + 20 s`.
- A request is allowed after the match's result is sent, so a teammate can take over a
  correction; it stops once the submission locks.
- 201: `{"data": TakeoverRequestResponse}`, `status` `PENDING`, the draft fields `null`.
- Errors:
  - 400 bad `match_order`, or the caller already holds the match.
  - 403 not on a roster.
  - 404 team match not found, or the player match not put up.
  - 409 locked.
  - `409003` nobody holds the match.
  - `409005` a request is pending. The partial unique index enforces it: map its
    unique-violation to this sentinel.

#### `GET /team-matches/{id}/takeover-requests/{request_id}`

The requester polls this every 2 seconds while its request is open. The scorekeeper may read
it too.

- Runs the lazy auto-grant first.
- 200: `{"data": TakeoverRequestResponse}`, with the draft for the requester as described
  above.
- Errors: 403 the caller is neither the requester nor the match's current scorekeeper, 404
  no such request on this team match and the caller's team.

#### `PATCH /team-matches/{id}/takeover-requests/{request_id}`

Answers a request. Body:

```json
{
  "decision": "RELEASE",
  "draft": { "…": "the phone's draft, opaque to the backend" },
  "schema_version": 1
}
```

| `decision` | Who | Body | Allowed when | Does |
| --- | --- | --- | --- | --- |
| `RELEASE` | The current scorekeeper | `draft` and `schema_version` required | `PENDING`, even after `expires_at`: the result is the same new scorekeeper, and the draft comes along | One transaction: the handover statement with `from_version`, the request `RELEASED`, `resolved_by`, `resolved_at`, `handoff_draft`, `handoff_schema_version` |
| `DECLINE` | The current scorekeeper | — | `PENDING` and before `expires_at` | The request `DECLINED`; the scorekeeper is unchanged |
| `CANCEL` | The requester | — | `PENDING` and before `expires_at` | The request `CANCELLED` |
| `HANDOFF_RECEIVED` | The requester | — | `RELEASED` and not yet delivered | Sets `handoff_delivered_at`; `handoff_draft` is kept. Sending it again after delivery is 200 and changes nothing |

- Without the expiry rule on `DECLINE` and `CANCEL`, a late answer could undo an auto-grant
  the other phone has already seen. So past `expires_at` they get `409006`, and the lazy
  auto-grant runs.
- `draft` must be a JSON object of at most 256 KiB, and `schema_version` a positive integer;
  otherwise 400. They are stored as sent.
- `draft` or `schema_version` sent with any other decision: 400.
- The handover statement updates 0 rows (the version moved on): `409004`, and nothing changes.
- 200: `{"data": TakeoverRequestResponse}`. The draft is not echoed back.
- Errors: 400 bad body or decision, 403 the caller may not send that decision, 404, `409004`,
  `409006`, 409 locked.

#### Change to `PUT /team-matches/{id}/submission/player-matches/{match_order}`

The built route gains the version check that makes a take-over safe. Body: the five totals as
today, plus:

| Field | Type | Required | Meaning |
| --- | --- | --- | --- |
| `scorekeeper_version` | integer | Yes | The version the phone scores with, from the claim or the take-over |

- The caller must be the match's scorekeeper and `scorekeeper_version` must equal its
  `version`. Otherwise `409004`, and the phone drops to view-only; `409003` when nobody holds
  the match yet. Checked with `SELECT … FOR UPDATE` on the scorekeeper row in the same
  transaction as the upsert.
- Missing `scorekeeper_version`: 400. The FE's current send has none, so the FE change ships in
  the same release.
- `lag_winner_side` and `racks[]` are not part of take-over; they stay in their own build step.

#### Phone flow against this contract

| Moment | Call | Then |
| --- | --- | --- |
| Open match n | `GET …/scorekeepers` | Nobody holds it: claim. I hold it: score. Someone else: show **Take over** |
| Tap Take over | `POST …/player-matches/n/takeover-requests` | Requesting view; poll `GET …/takeover-requests/{request_id}` |
| Scorekeeper's poll shows `pending_takeover` | — | RELEASE / DECLINE sheet, countdown from `expires_at - server_time` |
| Tap RELEASE | `PATCH` `RELEASE` with the draft | View-only |
| Requester sees `RELEASED` | Save `handoff_draft` to IndexedDB, then `PATCH` `HANDOFF_RECEIVED` | Score with `scorekeeper_version` |
| Requester sees `AUTO_GRANTED` | — | "{name}'s racks didn't arrive"; score with `scorekeeper_version` from an empty draft |
| Requester sees `DECLINED` | — | "{name} is still scoring" |
| Requester taps Cancel | `PATCH` `CANCEL` | Back to view-only |
| Any write gets `409004` | `GET …/scorekeepers` | View-only; keep the local draft as unsent racks |

### Reset, forfeit and replay player

Added 2026-12-21 for the scorekeeping screens (walkthrough steps 9–11).

- **Reset.** A wrong player was put up and players can't be swapped mid-match. The team's
  scorekeeper deletes the player match (with both teams' scorekeepers and its take-over
  requests) before either team has sent a result; both players go back to the pool and the
  match is put up again. `team_matches.last_reset_*` records which match and which team, so
  the other phone can say "{team} reset Match N" and drop its draft.
- **Forfeit.** A team short of players with no one able or willing to replay records a
  forfeit from the put-up phone. The player match is created with only the winning side's
  player and `outcome` `FORFEIT_HOME` or `FORFEIT_AWAY` (the side that forfeited), and both
  teams' submissions get it at once with 2 points to the winner and 0 to the forfeiting team,
  so the next put-up opens. Refused (`409013`) while the forfeiting team still has a player who
  has not played within the cap, or a player who already played, fits, and has not declined
  (a `DECLINED` row in `team_match_replay_requests` for that match).
- **Replay player.** `team_match_replay_requests`: one row per player per match (the player
  match does not exist until Confirm, so the row hangs off the team match and the match order).
  The put-up phone picks a player who already played (team short, within the cap), asks them in
  person, and records the answer in one call: `PUT …/player-matches/{order}/replay-request`
  with `is_agreed`, upserted as `AGREED` or `DECLINED`. Answering for another player keeps the
  earlier rows; answering again for the same player replaces theirs. There is no request left
  waiting and no screen on the player's phone. Confirm accepts a player who already played only
  with an `AGREED` row for that match (`409015`). Rows stay as the record of who replayed; a
  reset of the match deletes its rows. Open: whether a player may replay more than once a play day
  (nothing stops it today).

Migrations: `20261221-1-add-outcome-for-player-matches-and-racks.sql`,
`20261221-2-add-last-reset-and-replay-request-for-team-matches.sql`,
`20261221-3-add-team-match-replay-requests.sql`.

### Build order

- [x] **Schema.** Done: migrations `20261213-1` to `20261217-2` and `000001-init.sql`. Test init
  alone, and the old init plus the migrations twice.
- [x] **First put-up.** `GET /team-matches/{id}` and `PUT …/first-put-up` in
  `internal/matches` and `internal/platform/router/match.go`; table tests in
  `services_test.go` for 409, the status change and the `put_up_order` rule.
- [x] **Put-up.** Candidates, the put-up lock, and the Confirm that creates the player
  match; table tests for the lock, the match order, the cap and the played-this play day rule.
- [x] **Scorekeeper lock.** Claim, list, the version check as a helper every write uses.
  Built 2026-12-18 (`*_scorekeeper.go`), with the version check on the submission `PUT`.
- [x] **Take-over.** Request, release with draft, decline, cancel, handoff received, lazy
  auto-grant. Built 2026-12-18. Release and expiry serialize on the request row
  (`FOR UPDATE` in both), so only one wins; a `RELEASE` that loses gets `409006`.
- [x] **Player match results, totals only.** `PUT /team-matches/{id}/submission/player-matches/{match_order}`
  with games, innings and defensive shots; points computed; gates the next put-up.
- [ ] **Player match results, racks.** The version check and the racks, once the scorekeeper
  sends them, in one transaction with the row.
- [ ] **Submit and compare.** Captain only, all 5 present; lock both and set
  `PENDING_VERIFICATION` when the second arrives.
- [ ] **FE, in parallel from step 2:** `computeMatch` with unit tests, the IndexedDB store,
  the reload decision, the handoff, then the screens.
- [ ] **Phase 2:** SSE stream `GET …/scorekeepers/events` if 2-second polling feels slow.

## Open questions

- [ ] **Forfeit at put-up.** When `is_short_of_players` is true the team may forfeit instead
  of playing someone twice. How is it saved: a `forfeit: true` body on `PUT …/put-up`, or its
  own endpoint, and does the player match then skip `IN_PROGRESS`? Also: may the same player
  play twice more than once a play day?
- [ ] **Changing a pick.** Recommended: no, since the other side has already answered it. An
  admin endpoint could delete one match's player match before any result
  is sent; RESET on the phone no longer can.
- [ ] **Who may put up.** Any roster member, as written here, or only the captain, as the old
  plan had it?
- [ ] **Scorekeeper after put-up.** Does the user who saved a team's pick become its
  scorekeeper for that match, or does the first teammate to open it claim it (Part 4, Edge
  cases)?
- [ ] **Next put-up.** Can Match 2 be put up while Match 1 is still being played, or only
  after it ends?
