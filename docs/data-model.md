# Data model: teams, players and members

How a person, their membership and their teams relate. The schema is
`db/migrations/000001-init.sql`; the code that reads it is `internal/teams` (teams) and
`internal/team-rosters` (who is on each roster).

---

## 1. Three identities, not one

| Word | Table | Identified by | Who has one |
|---|---|---|---|
| **Account** | `users` | `id`, Google `google_sub` | Anyone who signs in: operators, captains, some players |
| **Member** | `players` | `member_id` — `xxYYaabb`, e.g. `26110042` | Everyone registered to play, whether or not they ever sign in |
| **Team** | `teams` | `team_code` — `XXyyA`, e.g. `41503` | A team, for one season: it belongs to one division |

Every table also has a UUID `id`. That is the key foreign keys and URLs use; the codes
are what people read on a scoresheet. `member_id` is unique across the whole league;
`team_code` is unique within a division, so next season's team can reuse it.

---

## 2. The relations

```mermaid
erDiagram
    users |o--o| players : "signs in as"
    players |o--o{ teams : "captains"
    venues |o--o{ teams : "hosts"
    divisions ||--o{ teams : "has"
    teams ||--o{ team_rosters : "roster of"
    players ||--o{ team_rosters : "is listed in"
    teams ||--o{ team_roster_events : "change log of"
    users |o--o{ team_roster_events : "changed by"
    players ||--o{ players_stats : "has"
    divisions ||--o{ players_stats : "per"
    member_id_sequences ||..o{ players : "numbers"

    users {
        text id PK
        text google_sub UK
        text email
    }
    players {
        uuid id PK
        text member_id UK "xxYYaabb, default next_member_id()"
        text user_id FK,UK "optional account link"
        text full_name
        smallint skill_level "2-7"
        boolean is_paid
        text status "ACTIVE or INACTIVE, validated by the API"
        boolean is_deleted "soft delete"
    }
    teams {
        uuid id PK
        uuid division_id FK "one division for good"
        text team_code UK "XXyyA, unique per division"
        text name
        uuid captain_player_id FK
        uuid venue_id FK
        text status "ACTIVE or INACTIVE, validated by the API"
        boolean is_deleted "soft delete"
    }
    team_rosters {
        uuid id PK
        uuid division_id FK
        uuid team_id FK
        uuid player_id FK
        timestamptz joined_at
        timestamptz left_at "NULL = active"
    }
    team_roster_events {
        uuid id PK
        uuid division_id FK
        uuid team_id FK
        uuid player_id FK "NULL for CONFIRMED"
        text event_type "ADDED … CONFIRMED"
        text changed_by FK
        uuid transfer_team_id "other team of a transfer"
        timestamptz created_at
    }
    divisions {
        uuid id PK
        uuid session_id FK
        text name
        smallint skill_level_cap "23-Rule, per match"
        smallint roster_min_players "default 2"
        smallint roster_max_players "default 8"
        smallint play_day "ISO weekday 1-7, NULL until set"
        text status "ACTIVE or INACTIVE, validated by the API"
    }
    players_stats {
        uuid player_id PK,FK
        uuid division_id PK,FK
        integer matches_played
        integer matches_won
        integer total_points
    }
    venues {
        uuid id PK
        text name
    }
    member_id_sequences {
        char year_month PK "YYMM"
        integer last_value "1-9999"
    }
```

Reading it:

- **A team belongs to one division.** `teams.division_id` is set at creation and never
  changes; a division has many teams. Divisions belong to a season, so next season the same
  group of players is a **new** team, which may reuse the `team_code`. Rosters, their change
  log and fixtures reference the team's `(id, division_id)`, so their division is always
  the team's.
- **A night is the division's `play_day`.** A player's league nights are the play days of
  the divisions of their active teams. A division without one blocks no night.
- **A member id is generated on insert.** `next_member_id()` returns the month as `YYMM`
  and that month's sign-up order, from `member_id_sequences`: `26120004`. Players created
  before the generator may still have `''`.
- **Deleting a team is soft first.** `DELETE /teams/{id}` sets `is_deleted` and closes its
  active roster entries; the row, its code and its history stay, so `41503` is never
  given to another team. `DELETE /teams/{id}/permanent` then removes it — never while it
  has a fixture.
- **A roster is history.** One `team_rosters` row per stint. Removing a player sets
  `left_at`; a transfer closes one row and opens another in the same transaction.
- **Every roster change is logged.** Each add, removal, transfer and confirm writes a
  `team_roster_events` row with `changed_by` (the user) and `created_at`, in the same
  transaction as the change; a transfer writes `TRANSFERRED_OUT` and `TRANSFERRED_IN`,
  linked by `transfer_team_id`. `GET /teams-roster/{id}/history` pages through it. The log
  has no `ON DELETE`: a permanent team delete deletes it first.
- **A finished session's rosters are read-only.** When the division's session is
  `COMPLETE` or `CANCELLED`, every roster write and confirm is a 409; the roster and its
  history stay readable. `status` decides, not `ends_on`.
- **Rosters follow the division's rules.** Every division has a player range, 2 to 8
  unless set otherwise. `roster_max_players` is checked when a player joins; a confirm
  (`PATCH /teams-roster/{id}/confirm`) also checks `roster_min_players` and that every
  player has paid, and logs `CONFIRMED`. A roster is confirmed while its latest
  `team_roster_events` row is `CONFIRMED`, so any later roster change unconfirms it.
- **One active team per player per division**, enforced by the partial unique index
  `team_rosters (player_id, division_id) WHERE left_at IS NULL`. The same player can be on
  a 8-Ball team and a 9-Ball team at once — those are different divisions.
- **The captain is a member of the team.** `teams.captain_player_id` must be on the
  team's active roster when set, and cannot be removed or transferred while captain.
- **The account link is optional, both ways.** Most players never sign in; operators sign
  in without being players. A captain needs the link: it is how the service knows which
  team a signed-in user captains.

---

## 3. One member across two seasons

Member `26110042` registers in November 2026, plays Fall 2026 for `41503`, is transferred
to `41504` mid-season, and plays Spring 2027 for that group again — a new `41504`.

```mermaid
flowchart LR
    m["players<br/>member_id 26110042"]

    subgraph fall["division: Fall 2026 · 8-Ball Open"]
        r1["team_rosters<br/>41503 · joined Sep · left Oct"]
        r2["team_rosters<br/>41504 · joined Oct · active"]
    end

    subgraph spring["division: Spring 2027 · 8-Ball Open"]
        r3["team_rosters<br/>41504 · joined Feb · active"]
    end

    m --> r1
    m --> r2
    m --> r3
    r1 -. "transfer: one transaction" .-> r2
```

The two `41504`s are two `teams` rows, one per division: Spring's is created for the new
season, with its own captain and roster. The member is one `players` row throughout, and
their MW/MP on the roster screen come from `players_stats` for that division, so each
season starts from zero.

---

## 4. Who may change a roster

`roster.create/update/delete` say *what* a user may do. *Whose* roster is decided by the
service from existing permissions: a user who may update any team (`team.update`) may
change any roster; anyone else only the rosters of teams they captain. No extra
permission code is needed — see `.claude/rules/permissions.md`.

```mermaid
flowchart TD
    req["POST / PATCH / DELETE /teams-roster/…"] --> perm{"roster.create / update / delete?<br/>(RequirePermission)"}
    perm -- no --> deny["403 403005"]
    perm -- yes --> any{"team.update?<br/>(SUPER_ADMIN)"}
    any -- yes --> ok["allowed"]
    any -- no --> link{"account linked<br/>to a player?"}
    link -- no --> deny
    link -- yes --> cap{"captain of every team<br/>involved?"}
    cap -- no --> deny
    cap -- yes --> paid{"adding an<br/>unpaid member?"}
    paid -- yes --> deny
    paid -- no --> ok
```

A transfer involves two teams, so a captain can only move players between teams they
captain both of; moving a player to another captain's team is an operator's job.

---

## 5. A division's schedule

One `division_schedules` row per scheduled division, `DRAFT` then `PUBLISHED`; no row means not
scheduled. The code is `internal/schedules`.

| Table | Holds |
|---|---|
| `division_schedules` | The settings the season was generated from, and `version`, which every write must send back |
| `schedule_weeks` | Every league night: a `REGULAR` week with its `week_no`, or a `NO_PLAY` night with a reason |
| `team_matches` | The matches. `DRAFT` until published, then `SCHEDULED`; a `BYE` has no away team and no venue |
| `session_no_play_dates`, `division_no_play_dates` | Nights without play. A division adds its own, or opts out of one of the session's |
| `schedule_changes` | The log of what was done to a published season, by whom and why |

- **Any query on `team_matches` must decide about `DRAFT` and `BYE`.** Players never see a draft,
  not even that one exists, and a bye has a NULL `away_team_id`.
- A draft keeps the venues its teams had when it was generated (`team_venue_ids`). A team's new venue
  gives it a blocking `SETTINGS_CHANGED` issue until it is regenerated.
- Changing a no-play date moves nothing: the schedule gets a `NO_PLAY_CHANGED` issue. Issues are
  worked out on each read (`internal/schedules/checks.go`), never stored.
- A published season changes match by match (`edits.go`) or all its later weeks at once
  (`changes.go`). Both plan the change from the rows read under the lock, then write only the rows
  that differ, so an untouched match keeps its `id`. A match that has started never changes.
- A change to the later weeks is previewed first. Applying it works it out again and compares the
  hash, so nothing is saved that wasn't on screen.
- `play_date` is a date in the league's time zone (`leagues.timezone`); `scheduled_at` is an instant.
- Every schedule write locks the `divisions` row first. Adding a team waits for the same lock.
