# Changelog

## [TBD](https://github.com/mini-apps-org/league-be/releases/tag/TBD) - 2027-01-XX

- [#PR24](https://github.com/mini-apps-org/league-be/pull/24)
  - feat(migration): add `division_schedules`, `schedule_weeks`, `session_no_play_dates`, `division_no_play_dates`, `schedule_changes`, byes and drafts in `team_matches`, `divisions.bye_points`, `venues.matches_per_night` and the `schedule.*` permissions
  - feat(schedule): generate, read, discard and publish a division's season (`/divisions/{id}/schedule`), and `GET /sessions/{id}/schedules`
  - feat(schedule): no-play dates for a session and a division (`/sessions/{id}/no-play-dates`, `/divisions/{id}/no-play-dates`)
  - feat(schedule): `GET /me/schedule` and `GET /divisions/{id}/team-matches` for players
  - feat(schedule): add, change, check and delete a match in a published season (`/divisions/{id}/schedule/matches`)
  - feat(schedule): preview and apply a rebuild, or a team leaving, joining or changing venue (`/divisions/{id}/schedule/change-previews`, `/divisions/{id}/schedule/changes`)
  - feat(schedule): `GET /divisions/{id}/schedule/changes` lists who changed what, and why
  - feat(schedule): add validate tags to the schedule request structs
  - feat(schedule): block publishing a draft when a team's venue changed after it was generated, and add `division_schedules.team_venue_ids`
  - feat(venue): `PATCH /venues/{id}` sets `matches_per_night`
  - feat(match): refuse the first put-up before the match's date, except for an admin (409024)
  - feat(division): add `bye_points`
  - feat(division, team): refuse a new night, start time or venue, and a team delete, while the schedule is published (409023)
  - fix(match, session): hide draft matches and byes from existing reads

## [0.17.0](https://github.com/mini-apps-org/league-be/releases/tag/0.17.0) - 2026-01-X2

- [#PR26](https://github.com/mini-apps-org/league-be/pull/26)
  - feat(validation): add validate tags to every request struct
  - feat(handler): inject the logger and validate request bodies in `DecodeJSON`
  - chore(deps): add go-playground validator and bump golang.org/x modules

## [0.16.0](https://github.com/mini-apps-org/league-be/releases/tag/0.16.0) - 2026-01-02

- [#PR25](https://github.com/mini-apps-org/league-be/pull/25)
  - refactor(db): rebind the query for the database layer instead using "?" placeholders

## [0.15.0](https://github.com/mini-apps-org/league-be/releases/tag/0.15.0) - 2026-01-01

- [#PR23](https://github.com/mini-apps-org/league-be/pull/23)
  - feat(match): scorecards — each captain submits (`PUT submission`), both read them (`GET submissions`), the league operator publishes (`PUT publish`)
  - feat(match): +1 bonus point to each team when both scorecards agree; team totals are summed at publish
  - feat(match): add `home_timeouts` / `away_timeouts` to sent player matches
  - feat(match): store when a submitted player match result was first sent (`created_at`)
  - fix(match): put up the next match without waiting for the earlier match's results
  - refactor(match): check the league operator by permission, and default their `viewer_side` to `HOME`
  - refactor(router): group the match routes by step

- [#PR22](https://github.com/mini-apps-org/league-be/pull/22)
  - refactor(match): split `services.go` and `services_test.go` by feature
  - feat(match): add `forfeit` function at put-up
  - feat(match): add `replay players`
  - feat(match): play day reset, sent-result read and outcomes
  - feat(migration): add `id` primary key for `team_match_submission_player_matches`
  - fix(match): require both teams' results before the next put-up
  - feat(claude-code): tighten `db-readonly-guard` hook

[master]

- feat(migration): re-date the scorekeeping migrations so they run in the right order

- [#PR21](https://github.com/mini-apps-org/league-be/pull/21)
  - feat(match): add `home_innings` / `away_innings` to player matches, racks and their submissions
  - feat(match): `PUT submission/player-matches/{match_order}` takes `total_innings`, `home_innings`, `away_innings` instead of `innings`
  - refactor(match): rename `innings` to `total_innings`, and `player_matches.first_put_up` to `first_put_up_side`
  - refactor(match): rename `home_team_submitted` / `away_team_submitted` to `is_home_result_submitted` / `is_away_result_submitted` in the player match response

- [#PR20](https://github.com/mini-apps-org/league-be/pull/20)
  - feat(match): add scorekeeper lock and take-over

[master] - feat(match): add an `id` primary key to `team_match_submission_player_matches` and its racks — a rack now links to its parent by `id`

- [#PR19](https://github.com/mini-apps-org/league-be/pull/19)
  - feat(match): put-up lock — one phone puts up both players while the others wait (`PUT put-up-lock`, `PUT put-up-lock/release`)
  - feat(match): `GET put-up-candidates` lists a team's roster with skill levels and who has played tonight
  - feat(match): `PUT put-up` confirms a player match, enforcing match order, the skill level cap and the played-tonight rule
  - feat(match): `PUT submission/player-matches/{match_order}` saves a team's totals and scores the points on the server
  - feat(match): the next put-up opens once either team has sent the earlier match's result
  - feat(match): a `SUPER_ADMIN` on neither roster can send results, as the home team
  - feat(match): `GET team match` also returns the put-up lock, the player matches and `viewer_side`
  - feat(match): `player_matches.status` values become `IN_PROGRESS` / `PUBLISHED`
  - feat(common): add the `common.Pointer` helper

- feat(config): pre-commit hook runs `make lint` (golangci-lint + gofmt); enable it with `make hooks`
- docs(pr-template): add a Links section for the ticket, frontend PR and references
- refactor(role): rename `roles.Code*` to `roles.RoleCode*`
- feat(makefile): remove the image build and push targets

## [0.14.0](https://github.com/mini-apps-org/league-be/releases/tag/0.14.0) - 2026-12-13

- [#PR18](https://github.com/mini-apps-org/league-be/pull/PR18)
  - docs(match): `scorekeeper` feature design
  - feat(match): coin flip API (`GET team match`, `PUT first put-up`)
  - feat(match): add scorekeeping schema (`player_matches`, `first put-up`, `scorekeepers`, `submissions`, `status` values)

## [0.13.0](https://github.com/mini-apps-org/league-be/releases/tag/0.13.0) - 2026-12-07

- [#PR17](https://github.com/mini-apps-org/league-be/pull/17)
  - feat(common): add `OptionalInt` and `JoinStrings` helpers to common
  - feat(division): add `division` CRUD
  - feat(division): add other features ignore soft-deleted `divisions`

## [0.12.0](https://github.com/mini-apps-org/league-be/releases/tag/0.12.0) - 2026-12-05

- [#PR16](https://github.com/mini-apps-org/league-be/pull/16)
  - feat(players): `roster` refuses soft-deleted `players`
  - feat(players): `players` CRUD API
  - feat(players): add `player` schema — member id generator, add `is_deleted`, `play_day`, `status` for `divisions`

## [0.11.0](https://github.com/mini-apps-org/league-be/releases/tag/0.11.0) - 2026-12-02

- [#PR14](https://github.com/mini-apps-org/league-be/pull/14)
  - fix(roster): import `internal/team-rosters`, rename router files, regenerate `swagger`
  - chore(team-roster): rename folder `roster` into `team-rosters`
  - docs(roster): add file doc `README.md`
  - refactor(team-roster): drop redundant `EscapeLike`, `constraintError` functions
  - feat(team-roster): update logic transfer roster player into another team
  - feat(claude): add rule `migration` process
  - fix(team): `team` belongs to one `division` (drop `division_teams`)
  - feat(team-roster): add `roster` package with history, rules and confirmation
  - feat(claude-code): ad more rules naming, no-cascade and <verb>_by

## [0.10.5](https://github.com/mini-apps-org/league-be/releases/tag/0.10.5) - 2026-12-02

- [#PR14](https://github.com/mini-apps-org/league-be/pull/14)
  - feat(venues): add `GET /venues` list endpoint
  - feat(divisions): add `GET /divisions` list endpoint

## [0.10.4](https://github.com/mini-apps-org/league-be/releases/tag/0.10.4) - 2026-12-01

- refactor(team): rename `UpdateTeam` -> `UpdateTeamByID` function

## [0.10.3](https://github.com/mini-apps-org/league-be/releases/tag/0.10.3) - 2026-11-30
  - refactor(db): drop `ON DELETE CASCADE` from every foreign key — breaking: deleting a row that is still referenced now fails instead of silently removing its children;
  - refactor(teams, sessions, roles): permanent deletes and team withdrawal now remove their rosters, entries, matches and grants explicitly — the API behaves as before
  - feat(seed): add `20261130-seed.sql`, which removes the dev users' roles and sessions itself instead of relying on the cascade
  - docs(claude): add the rule "never `ON DELETE CASCADE` without a strong reason" to `.claude/rules/database.md`

## [0.10.0](https://github.com/mini-apps-org/league-be/releases/tag/0.10.0) - 2026-11-25

- [#PR11](https://github.com/mini-apps-org/league-be/pull/11)
  - feat(db): add `db.Transactor` — a service can run several repository calls in one transaction that rolls back on any error
  - refactor(db): every repository query runs on the transaction carried by `ctx`, falling back to the pool
  - docs(transactions): add `docs/transactions.md` — when to use `RunInTransaction`, what rolls back, and the `txCtx` rules

## [0.9.0](https://github.com/mini-apps-org/league-be/releases/tag/0.9.0) - 2026-11-24

- [#PR8](https://github.com/mini-apps-org/league-be/pull/8)
  - refactor(errors): add error mappings for per-feature
  - feat(errors): update 6-digit int64 error codes + remove dead error code

## [0.8.0](https://github.com/mini-apps-org/league-be/releases/tag/0.8.0) - 2026-11-22

- [#PR7](https://github.com/mini-apps-org/league-be/pull/PR7)
  - feat(team): add the teams API — create a team in its home division, update it, and enter it into more divisions
  - feat(roster): add per-division rosters at `/teams-roster/{id}` — add, transfer and remove players; a captain changes only their own team
  - feat(team): filter, sort and cursor-page the team and roster lists with `q`, `sort`, `limit` and `cursor`
  - feat(team): soft-delete a team with `DELETE /teams/{id}`, then remove it for good with `DELETE /teams/{id}/permanent`
  - feat(team): bulk-delete up to 100 teams with `DELETE /teams` and `DELETE /teams/permanent`, reporting each id that failed
  - feat(roles): soft-delete roles and add `DELETE /roles/{id}/permanent` — a deleted role stops granting permissions at once
  - refactor(response): success bodies are now `{ data, metadata }`, with `count`, `total`, `has_more` and `next_cursor` on lists — breaking: top-level `count` and `session_id` are gone
  - feat(logger): inject `*slog.Logger` into services and repositories, and log runtime-built team SQL at debug level
  - refactor(db): rename the schema to `000001-init.sql` and add dated migrations under `db/migrations/2026/`

## [0.7.0](https://github.com/mini-apps-org/league-be/releases/tag/0.7.0) - 2026-11-19

- [#PR6](https://github.com/mini-apps-org/league-be/pull/PR6)
  - docs: service overview diagrams
  - feat(metrics): HTTP request metrics middleware
  - feat(metrics): serve /metrics on its own port and read server timeouts from config

## [0.6.0](https://github.com/mini-apps-org/league-be/releases/tag/0.6.0) - 2026-11-18

- [#PR5](https://github.com/mini-apps-org/league-be/pull/PR5)
  - feat(trace): add trace id for server

## [0.5.0](https://github.com/mini-apps-org/league-be/releases/tag/0.5.0) - 2026-11-15

- [#PR4](https://github.com/mini-apps-org/league-be/pull/PR4)
  - feat(authorization): seed role `PLAYER` for new user
  - fix(golangci-lint): ignore lint `S1016`
  - docs(claude): naming convention rule
  - refactor: clearer names and leaner comments in committed code
  - feat(roles-permissions): RBAC `roles/permissions` catalog and permission middleware
  - feat(auth): one session per user (`ReplaceSession`)
  - feat(authorization): add `roles/permissions` when get user info
  - refactor(database): share pgx query helpers in `platform/handler/repo`

## [0.4.0](https://github.com/mini-apps-org/league-be/releases/tag/0.4.0) - 2026-11-12

- refactor(middleware): re-structure middleware and add `go vet` in ci/cd pipeline
- refactor(router): extract `handleSwagger` and hoist route consts
- feat(logger): setup logger for server
- refactor(config): remove dead logrus config scaffolding
- docs: add `pull_request_template`/`architecture`/`tips`/`workflow` for codebase

## [0.3.0](https://github.com/mini-apps-org/league-be/releases/tag/0.3.0) - 2026-11-10
- [#PR2](https://github.com/mini-apps-org/league-be/pull/2)
  - docs(auth): rewrite the `README` against the current code
  - fix(cors): drive allowed origins from config, and narrow them per environment
  - refactor(auth): move the session sweep onto `Service` and share `RandomToken`
  - feat(db): add `leagues`, `operators` and `roster history`, and rework the `permission` catalog

## [0.2.10](https://github.com/mini-apps-org/league-be/releases/tag/0.2.10) - 2026-11-08

- fix(auth): scope cookies to the registrable domain so the SPA on `www.` can read the `csrf` token
- refactor(auth): derive cookie `Path` and `Domain` from the cookie name so the two cannot disagree
- refactor(auth): rename the cookie helpers and group their inputs into `cookieParams`

## [0.2.7](https://github.com/mini-apps-org/league-be/releases/tag/0.2.7) - 2026-11-08
- [#PR1](https://github.com/mini-apps-org/league-be/pull/1)
  - fix(auth): stop sending `__Host-` on cookies that carry a `Domain` or a non-root `Path`, which browsers discard
  - fix(auth): give the `csrf` cookie a `Domain` so a frontend on another host can read it
  - feat(config): replace `FRONTEND_URL` with `app_base_url.frontend` per environment

## [0.1.3](https://github.com/mini-apps-org/league-be/releases/tag/0.1.3) - 2026-11-07

- feat(health): answer the health check at `/api/v1` as well as `/api/v1/health`

## [0.1.1](https://github.com/mini-apps-org/league-be/releases/tag/0.1.1) - 2026-11-07

- fix(config): point the Google OAuth redirect at `be.mvip-league.com` for `staging` and `production` environment

## [0.1.0](https://github.com/mini-apps-org/league-be/releases/tag/0.1.0) - 2026-11-06

- feat(auth): add Google OAuth sign-in with server-side sessions and a daily expiry sweep
- feat(db): add the league and RBAC schema, business rules and development seed data
- feat(config): add embedded per-environment YAML config with an environment overlay
- feat(db): add the pgx connection pool
- feat(handler): add the 5-digit error-code envelope and strict JSON request decoding
- feat(middleware): add double-submit CSRF and always-on security headers
- feat(platform): add generic keyset cursor pagination
- feat(secret): add an AES-256-GCM box for sealed values
- refactor(database): collect query arguments into an `args` slice, and document the convention
- chore: add the Go module, Makefile, distroless image and CI/release workflows
