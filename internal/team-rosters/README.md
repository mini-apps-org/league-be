# Team Rosters

> **Goal:** Know who played for which team, in which division, and who changed it — and freeze
> that once a session is over.
> **Stack:** Go, `gorilla/mux`, Postgres (`pgx/v5`).
>
> **This file describes the package as it actually is.** It is the context to read before changing
> anything under `internal/team-rosters/`. The original plan is in
> `plans/20261127-1457-roster-management-p1/`; where the two disagree, the code wins.

---

## 1. Overview

A **roster** is the set of players on one team in one division. A team belongs to exactly one
division (`teams.division_id`), so in practice the pair `(division_id, team_id)` names a roster,
and every route takes both: the team in the path, the division in `?division_id=`.

- **Membership** — `team_rosters`. A row is *active* while `left_at IS NULL`. Removing or
  transferring a player **closes** the row (`left_at = now()`); rows are never deleted, so match
  history keeps the team a player was on.
- **Change log** — `team_roster_events`, append-only: `ADDED`, `REMOVED`, `TRANSFERRED_OUT`,
  `TRANSFERRED_IN`, `CONFIRMED`, each with who made it (`changed_by`) and when.
- **Rules** — per division: `divisions.roster_min_players` (default 2) and
  `roster_max_players` (default 8), plus "every player has paid" (`players.is_paid`).
- **Confirmation** — there is **no confirmation column**. A roster is confirmed while its latest
  event is `CONFIRMED`; any later add, remove or transfer writes a newer event and so unconfirms it
  without extra code.

### Code layout

```
internal/team-rosters/
  services.go              Service: list, add, remove, transfer, history, get/confirm; the rules,
                           authorizeRosterWrite, lockOrder, cursor validation
  repositories.go          Repository interface + constructor
  repositories_query.go    reads: roster list/count, one player, history, summary, confirmation
  repositories_write.go    writes: add, remove, transfer, LockRosterRules, CreateRosterEvent,
                           constraintErrors (constraint name → sentinel)
  handlers.go              HTTP + swagger annotations
  models.go                RosterPlayer, RosterEvent, RosterRules, RosterSummary, sort fields
  model_handlers.go        request/response JSON shapes, mapped with common.CopyFieldsByName
  errors.go                sentinels + rosterErrorMappings (code and message per sentinel)
internal/platform/router/roster.go   routes and guards
```

Dependencies: `router → roster → {teams, platform/*, common}`. `roster` reads teams through
`TeamReader` (a slice of `teams.Repository`) and permissions through `PermissionReader`, both
interfaces so `services_test.go` runs without a database.

---

## 2. Routes

All under `/api/v1`, all behind `RequireSession` + `RequirePermission(ROSTER)`, all need
`?division_id=<uuid>`.

| Method | Path | Permission | Does |
|---|---|---|---|
| GET | `/teams-roster/{id}` | `roster.read` | active players with division stats; `q`, `sort`, `limit`, `cursor` |
| POST | `/teams-roster/{id}` | `roster.create` | add `{ "player_id" }` → 201 |
| GET | `/teams-roster/{id}/history` | `roster.read` | change log, newest first, paged |
| GET | `/teams-roster/{id}/confirm` | `roster.read` | `roster_confirmed_at` / `_by`, null when unconfirmed |
| PATCH | `/teams-roster/{id}/confirm` | `roster.update` | check every rule, then log `CONFIRMED` |
| PATCH | `/teams-roster/{id}/{player_id}` | `roster.update` | transfer `{ "team_id" }` to another team |
| DELETE | `/teams-roster/{id}/{player_id}` | `roster.delete` | close the player's active row → 204 |

**Route order matters:** `/history` and `/confirm` are registered before `/{player_id}`, because
mux matches in order and `…/confirm` would otherwise reach the transfer handler.
`router/roster_test.go` pins this.

---

## 3. Who may change a roster

The route permission (`roster.*`) only lets a user *try*. `authorizeRosterWrite` then decides
scope — a service rule, not a fifth permission (`.claude/rules/permissions.md` §2):

| Actor | May change | Extra limits |
|---|---|---|
| holds `team.update` (league operator) | any roster | none |
| captain (`teams.captain_player_id` = their player) | only teams they captain; a transfer needs **both** teams | may add only paid players (`players.is_paid`) |
| anyone else | nothing | `403 403005` |

And for everyone: the **captain cannot be removed or transferred** (`rejectCaptain`) — assign
another captain first — so `teams.captain_player_id` always points at a player on the roster.

---

## 4. Rules and where each is enforced

| Rule | Enforced by | Error |
|---|---|---|
| one active team per player per division | unique index `team_rosters_player_id_division_id_active_key` | 409 `ErrPlayerAlreadyInDivision` |
| the team is in the division and not soft-deleted | FK `team_rosters_division_team_fkey` (team, division) + `NOT is_deleted` in SQL | 404 `ErrTeamNotInDivision` / `ErrTeamNotFound` |
| no writes once the session is `COMPLETE` or `CANCELLED` | `LockRosterRules` | 409 `ErrRosterSessionClosed` |
| at most `roster_max_players` | `checkRosterRulesOnAdd`, after the insert, inside the tx | 409, rolled back |
| at least `roster_min_players` | only on **confirm** | 400, lists every broken rule |
| every player paid | only on **confirm** (captains also on add, see §3) | 400 on confirm |

Minimum players and all-paid are checked only on confirm on purpose: a roster is built up one
player at a time and would fail both while it is being filled.

History stays readable after a session ends; only writes are refused.

---

## 5. How a write runs

Every add, remove, transfer and confirm follows the same shape, in one transaction
(`db.Transactor`, see `docs/transactions.md`):

```mermaid
sequenceDiagram
    participant H as handler
    participant S as service
    participant D as Postgres

    H->>S: AddRosterPlayer(actor, division, team, player)
    S->>D: permissions + captain check (outside the tx)
    Note over S,D: BEGIN
    S->>D: LockRosterRules: team FOR UPDATE, session FOR SHARE
    S->>D: INSERT team_rosters (… WHERE team NOT is_deleted)
    S->>D: roster summary → max-players check
    S->>D: INSERT team_roster_events (ADDED, changed_by, clock_timestamp())
    Note over S,D: COMMIT — or ROLLBACK on any failure
    S->>D: GetRosterPlayer (the response)
```

Why it is built this way:

- **Insert, then check.** The summary counts the new row, so the max-players check sees the
  roster as it would be; a failure rolls the insert back. No check-then-insert race.
- **`LockRosterRules` serializes writes to one roster.** It locks the `teams` row `FOR UPDATE`,
  so two adds to the same roster run one after the other and each count sees the other's row.
  The session is locked `FOR SHARE`, so it cannot be closed mid-write.
- **A transfer locks two rosters in a fixed order** (`lockOrder`, sorted by division+team id), so
  two opposite transfers cannot deadlock. It closes the source row first, which frees the
  player's place in the division before the target row is inserted. It writes two events:
  `TRANSFERRED_OUT` on the old team and `TRANSFERRED_IN` on the new one, each naming the other in
  `transfer_team_id`.
- **The event is written in the same tx** (`logRosterChanges` takes `txCtx`), so a failed log
  rolls the roster change back — no change without its history.
- **`created_at = clock_timestamp()`, not `now()`.** `now()` is the transaction start, taken
  before the roster lock; two waiting transactions could stamp out of order. With the lock held,
  `clock_timestamp()` orders a roster's events in lock order — which "latest event is
  `CONFIRMED`" depends on.

---

## 6. Lists and paging

- **Roster list** — keyset-paged on the chosen sort column plus `player_id`; `metadata.total` only
  on the first page (`model.CountOnFirstPage`). Stats come from a `LEFT JOIN players_stats`, so a
  player is 0 before the first match. `q` matches `full_name` (`ILIKE`) or `member_id` (`LIKE`,
  so case-sensitive — see §8), with LIKE metacharacters escaped.
- **History** — one fixed order, `created_at DESC, id DESC`, served by
  `team_roster_events_division_id_team_id_created_at_idx`.
- **Cursor checks** — `normalisePage` / `normaliseRosterEventPage` reject a cursor whose values do
  not parse as the sort column's type, so an edited cursor is a 400, not a failed cast and a 500.
  `rosterSortValue` (services.go) and `rosterSortColumn` (repositories_query.go) must stay in step.

---

## 7. Tests

`services_test.go` uses fakes for the repository, `TeamReader`, `PermissionReader` and the
transactor. What they pin: captain scope on every write and on confirm, the captain cannot leave,
paid-only adds for captains, a failed event or a rule over the limit rolls the write back, closed
sessions refuse writes, transfers lock in a fixed order, confirm reports every broken rule, cursor
and search validation. `model_handlers_test.go` catches a response field that no longer copies by
name.

Nothing here runs SQL — the locking, the constraint mapping and `clock_timestamp()` ordering are
only exercised against a real database (`docs/local-testing.md`).

---

## 8. Known trade-offs

- **Confirmation is derived, not stored.** Reading it is a `LATERAL … LIMIT 1` over the log per
  team — cheap with the index, but a list of many teams' confirmation states would need a
  different query.
- **`RosterRules` fields are pointers and `checkRosterRules` skips a nil rule**, but both columns
  are `NOT NULL DEFAULT` today, so the nil branch never runs. It stays in case a division is ever
  allowed "no limit".
- **Removing below the minimum is allowed.** The minimum is only checked on confirm; a confirmed
  roster that drops below it is simply unconfirmed by the `REMOVED` event.
- **An operator can add an unpaid player; a captain cannot.** The roster then cannot be confirmed
  until the player pays.
- **`TransferRosterPlayer` opens its own `pgx.BeginFunc`.** Inside the service transaction that
  becomes a savepoint, so it is harmless — but the service tx is what makes the transfer atomic.
- **`transfer_team_id` has no foreign key**, on purpose: a permanent delete of the other team
  keeps this team's history.
- **`q` on `member_id` is case-sensitive** (`LIKE`), while the `ListRosterPlayersServiceParams`
  comment and the swagger text say "case-insensitive". Harmless while member ids are digits; use
  `ILIKE` there too if they ever carry letters.
- `normalisePage` carries a `TODO` to generalise it; `sessions` has a similar function.
