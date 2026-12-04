# Plan: request validation with go-playground/validator

Date: 2026-12-03. Decision record: [ADR 0001](../adr/0001-validate-request-shape-at-handler.md).
Rules for new code: [`.claude/rules/validation.md`](../../.claude/rules/validation.md).

## Goal

Replace the hand-written shape checks in the services with `validate` tags on the handler's
request structs, checked by one `go-playground/validator/v10` instance. A failed check is
still `400001`, but the error now lists every failing field.

The request **shape** (required, length, format, uuid, enum) is checked in the handler,
right after decoding. **Business rules** stay in the service: cross-field rules, rules that
need the database, and "supply at least one field" on a PATCH.

## Decisions

| # | Decision |
|---|---|
| 1 | Tags go on `XRequest` (body) and on new `ListXQuery` / `XQuery` (query string) structs, not on `XServiceParams`. |
| 2 | `ErrorBody` gains an optional `details: [{field, rule, message}]` (`validation.FieldError`). `code` stays `400001`. The top-level `message` is the first detail's message. |
| 3 | Query filters are validated too. `sort`, `limit` and `cursor` keep `model.ParseSort` / `ParseLimit` / `Normalise`. Path params keep `handler.ParsePathUUID`. |
| 4 | One platform PR, then one PR per module. |
| 5 | Every request field gets a row in this plan. Modules with no input are listed below with the reason. |
| 6 | A request may implement `Normalise()` (trim, upper-case). It runs before validation. |
| 7 | `DecodeJSON` always normalises and validates. A new `DecodeQuery` does the same for the query string. |
| 8 | The query string is decoded with `go-playground/form/v4` (`form:"…"` tags). |
| 9 | `field` is the JSON/query name. `rule` is the tag name (the FE keys en/vi copy on it). `message` is English, from one template per tag. |
| 10 | A service rule tied to one field returns `handler.FieldValidationError(field, rule, message)`, so it carries `details` too. "Supply at least one field" has no field and keeps a plain message. |
| 11 | Enums use inline `oneof=…`. A test per module asserts the tag matches the Go slice. |
| 12 | Optional fields on a PATCH use `omitnil,…`. Lengths count runes, as today. |
| 13 | swag reads `required`, `min`, `max` and `oneof` from `validate`, so the limits are not repeated in swagger tags. |
| 15 | `divisions`, `venues`, `permissions` and `auth` are out of scope (see below). |
| 16 | Bulk `ids` are limited by tag on the raw list (`max=100`). Removing duplicates and putting each id in canonical form stay in the service. |
| 17 | A JSON type error and an unknown field each return one detail (`type`, `unknown_field`). Malformed JSON stays generic. |
| 18 | `internal/platform/validation.New(rules...)` builds the instance. A feature with a custom format exposes `ValidationRules() []validation.Rule` (tag, check, message). The router passes them to the one `New` call at startup. |
| 19 | Session dates use the `date` tag (`YYYY-MM-DD`). `ends_on >= starts_on` stays in the service. |

## Wire format

```json
{
  "error": {
    "code": 400001,
    "message": "name must be at most 100 characters",
    "details": [
      { "field": "name",      "rule": "max",       "message": "name must be at most 100 characters" },
      { "field": "team_code", "rule": "team_code", "message": "team_code must be 5 characters of 0-9 and A-Z" },
      { "field": "ids[3]",    "rule": "uuid",      "message": "ids[3] must be a uuid" }
    ]
  }
}
```

`details` is omitted (`omitempty`) for every other code, and for a `400001` that has no
single field.

## Rule tags and message templates

| `rule` | Source | Message template |
|---|---|---|
| `required` | validator | `{field} is required` |
| `min` / `max` (string) | validator | `{field} must be at least / at most {param} characters` |
| `min` / `max` (slice) | validator | `{field} must hold at least / at most {param} items` |
| `gte` / `lte` (number) | validator | `{field} must be at least / at most {param}` |
| `oneof` | validator | `{field} must be one of {param with commas}` |
| `uuid` | validator | `{field} must be a uuid` |
| `date` | platform | `{field} must be a date as YYYY-MM-DD` |
| `team_code` | teams | `team_code must be 5 characters of 0-9 and A-Z: region, host location, team sequence` |
| `role_code` | roles | `code must be 2-50 characters of A-Z, 0-9 and _, starting with a letter` |
| `type` | decoder | `{field} has the wrong type` |
| `unknown_field` | decoder | `{field} is not a field of this request` |
| `after_starts_on` | sessions service | `ends_on must be on or after starts_on` |
| `active_roster_player` | teams service | `captain_player_id must be a player on the team's active roster` |
| `different_team` | team-rosters service | `team_id must differ from the player's current team` |

A feature `Rule` must carry its message, or `validation.New` rejects it. A built-in tag with no template is served as `{field} is invalid`.

---

## Scope change (2026-12-03): basic platform + teams first

PR 1 was cut down to what `teams` needs, so it can be reviewed in one sitting. Deferred
until a module needs them: query-string validation (`DecodeQuery`, `go-playground/form`),
`details` for JSON type errors and unknown fields, and validating every `DecodeJSON` call.
The table rows for decisions 3, 7, 8 and 17 wait for those.

## PR 1: platform + teams (branch `feat/request-validation-platform`)

**Dependency:** `github.com/go-playground/validator/v10` v10.30.6. It requires newer
`golang.org/x/{crypto,net,sync,sys,text,tools}`, so those move up too.

1. **`internal/platform/validation`** (imports no project package)
   - `validation.go`: `New(rules ...Rule)`, `(*Validator).ValidateStruct`, `FieldError`,
     `Rule`, `Normaliser`. Field names come from the `json` tag; list items read `ids[3]`.
   - `messages.go`: platform tag `uuid` (on `uuid.Parse`, replacing validator's
     own, which rejects `{braces}`), `date`; wording for `required`, `min`, `max`, `gte`,
     `lte`, `len`, `oneof`.
2. **`internal/platform/handler`**
   - `APIError.Details` / `ErrorBody.Details` (`omitempty`), logged as `failed_rules`.
   - `ValidationError(details, cause)`, `FieldValidationError(field, rule, message)`.
   - `Handler.Validator`, and `validate.go`: `DecodeAndValidateJSON` = `DecodeJSON` +
     `Normalise()` + tags. `DecodeJSON` itself is unchanged; other modules keep using it.
3. **`internal/platform/router`**: `NewRouter` builds `validation.New(teams.ValidationRules()...)`
   and passes it to the team routes only.
4. **`internal/teams`**
   - `validation.go`: rule names, messages, `teamCodePattern`, `ValidationRules()`.
   - `model_handlers.go`: tags and `Normalise()` per the PR 2 table below.
   - `handlers.go`: `NewHandler(cfg, validator, service)`; the four body handlers call
     `DecodeAndValidateJSON`.
   - `services.go`: create no longer checks anything; update keeps "supply at least one"
     and the roster captain (`FieldValidationError`, rule `active_roster_player`); bulk keeps
     only dedupe + canonical ids. List filters keep their service checks for now.
   - `validation_test.go`: a table per request, and swagger tags vs `validate` tags.
5. **Docs**: architecture, workflow, `CLAUDE.md`, `.claude/rules/validation.md`, swagger.

**Behaviour changes in teams:** a body with several bad fields now lists them all in
`details`; a bulk delete counts repeated ids against the 100 (Q16); a malformed or
unknown-field body is still the generic message.

**Cross-repo follow-up** (separate PR in `league-fe`): `ErrorBody.details` in
`src/types/errors.ts`, plus en/vi copy keyed by `rule` in `src/i18n/`. Until then the FE
keeps showing `message`, which is unchanged in kind.

---

## Teams field table (applied in PR 1)

| Request | Field | `validate` | Notes |
|---|---|---|---|
| `CreateTeamRequest` | `division_id` | `required,uuid` | |
| | `team_code` | `required,team_code` | `Normalise`: trim + upper-case |
| | `name` | `required,max=100` | `Normalise`: trim |
| | `venue_id` | `omitnil,uuid` | |
| `UpdateTeamRequest` | `team_code` | `omitnil,team_code` | `Normalise`: trim + upper-case when non-nil |
| | `name` | `omitnil,min=1,max=100` | `Normalise`: trim when non-nil |
| | `captain_player_id` | `omitnil,uuid` | |
| | `venue_id` | `omitnil,uuid` | |
| `BulkDeleteTeamsRequest` | `ids` | `required,min=1,max=100,dive,uuid` | Both bulk routes |
| `ListTeamsQuery` (new) | `division_id` | `omitempty,uuid` | |
| | `venue_id` | `omitempty,uuid` | |
| | `q` | `max=100` | `Normalise`: trim (deferred with query validation) |

- `ValidationRules()` returns the `team_code` rule (`^[0-9A-Z]{5}$`; `teamCodePattern` moves here). Add it to `validation.New` in `NewRouter`.
- **Stays in the service:** "supply at least one of …" on update. The captain on the
  active roster check becomes `FieldValidationError("captain_player_id", "active_roster_player", …)`.
  Removing duplicate ids and putting them in canonical form (`normaliseBulkTeamIDs`, minus
  its count and uuid checks).
- **Removed from the service:** `validateTeamFields`, `validateUUIDByFieldAndValue`,
  `validateOptionalUUIDByFieldAndValue`, `normaliseSearchQuery`, `normaliseTeamCode`, the
  trims, and `maxTeamNameLength` / `maxSearchQueryLength` / `maxBulkTeamIDs`.
- **Tests:** a `model_handlers_test.go` table per request (valid; each rule failing;
  several failing at once give several details) using `validation.New(ValidationRules()...)`. A test that
  `maxLength` swagger tags equal `max=`. Service tests that asserted the removed checks
  move to the request table.

## PR 2: sessions

| Request | Field | `validate` | Notes |
|---|---|---|---|
| `CreateSessionRequest` | `name` | `required,min=3,max=60` | `Normalise`: trim |
| | `session_type` | `required,oneof=SPRING SUMMER FALL` | |
| | `session_year` | `required,gte=2000,lte=2100` | |
| | `starts_on` | `required,date` | |
| | `ends_on` | `required,date` | |
| | `status` | `omitnil,oneof=DRAFT IN_PROGRESS COMPLETE CANCELLED` | Default `DRAFT` stays in the service |
| | `is_active` | (none) | |
| `UpdateSessionRequest` | `name` | `omitnil,min=3,max=60` | `Normalise`: trim when non-nil |
| | `session_type` | `omitnil,oneof=SPRING SUMMER FALL` | |
| | `session_year` | `omitnil,gte=2000,lte=2100` | |
| | `starts_on` / `ends_on` | `omitnil,date` | |
| | `status` | `omitnil,oneof=DRAFT IN_PROGRESS COMPLETE CANCELLED` | |
| | `is_active` | (none) | |
| `BulkDeleteSessionsRequest` | `ids` | `required,min=1,max=100,dive,uuid` | |
| `ListSessionsQuery` (new) | `q` | `max=100` | `Normalise`: trim |
| | `session_type` | `omitempty,oneof=SPRING SUMMER FALL` | |
| | `session_year` | `omitempty,gte=2000,lte=2100` | `int`; non-numeric → `type` |
| | `status` | `omitempty,oneof=DRAFT IN_PROGRESS COMPLETE CANCELLED` | |

- The existing `validate:"required"` tags were swagger-only. They now run, extended as above.
- `parseSessionDate` / `parseOptionalSessionDate` keep converting to `time.Time` after
  validation, so they can no longer fail. `parseOptionalSessionYear` is removed
  (`DecodeQuery` converts it).
- **Stays in the service:** "supply at least one of …". `ends_on >= starts_on` on the
  merged fields, as `FieldValidationError("ends_on", "after_starts_on", …)`. `validateSession`
  shrinks to that check. Removing duplicate bulk ids.
- **Removed from the service:** `validateSessionType`, `validateSessionStatus`,
  `validateSessionYear`, the name length check, the list `q` / filter checks, and their
  constants.
- **Tests:** as for teams, plus `oneof` matches `sessionTypes` / `sessionStatuses`.

## PR 3: team-rosters

| Request | Field | `validate` | Notes |
|---|---|---|---|
| `AddRosterPlayerRequest` | `player_id` | `required,uuid` | |
| `TransferRosterPlayerRequest` | `team_id` | `required,uuid` | |
| `RosterDivisionQuery` (new) | `division_id` | `required,uuid` | Add, transfer, remove, get and confirm confirmation |
| `ListRosterPlayersQuery` (new) | `division_id` | `required,uuid` | |
| | `q` | `max=100` | `Normalise`: trim |
| `ListRosterEventsQuery` (new) | `division_id` | `required,uuid` | |

- **Stays in the service:** "target team must differ" as
  `FieldValidationError("team_id", "different_team", …)`. Every roster rule that reads the
  database (the message at `services.go:396`, among others).
- **Removed from the service:** the `validateUUIDByFieldAndValue` calls, the `q` length
  check, `maxSearchQueryLength`.
- Before writing this PR, confirm that every route that reads `division_id` today requires
  it. The table assumes `required`, because every current call validates it as a uuid.

## PR 4: roles

| Request | Field | `validate` | Notes |
|---|---|---|---|
| `CreateRoleRequest` | `code` | `required,role_code` | `Normalise`: trim |
| | `name` | `required,max=100` | `Normalise`: trim |
| | `description` | `omitnil,max=500` | |
| `UpdateRoleRequest` | `name` | `omitnil,min=1,max=100` | `Normalise`: trim when non-nil |
| | `description` | `omitnil,max=500` | |

- `ValidationRules()` returns the `role_code` rule (`^[A-Z][A-Z0-9_]{1,49}$`; `roleCodePattern` moves here). Add it to `validation.New` in `NewRouter`.
- **Stays in the service:** "supply at least one of …". The `SUPER_ADMIN` protection (`409`).
- **Removed from the service:** `validateRoleFields`, `newValidationError`, the trims, the
  length constants.
- Rename `UpdateRole` → `UpdateRoleByID` in the same PR (`naming.md` §1 asks for this
  the next time the package changes).

---

## Nothing to validate

| Module | Why |
|---|---|
| `divisions` | `ListDivisions` reads only `limit` / `cursor` (`model.ParseLimit`, `Normalise`). |
| `venues` | `ListVenues` reads only `limit` / `cursor`. |
| `permissions` | List takes no input. Get reads a path uuid (`ParsePathUUID`). |
| `auth` | `CallbackLogin`'s `code` / `state` / `error` failures redirect to the FE with a reason. They never return `400001`, so its hand-written check stays. |

A request field or query filter added to any of these later follows
`.claude/rules/validation.md` like any other module.

## Done when

- No service checks a length, uuid, enum or format on input.
  `grep -rn "RuneCountInString\|ValidateUUID\|MatchString" internal/*/services.go` returns
  only database-backed or cross-field rules.
- Every `XRequest` / `XQuery` has a `model_handlers_test.go` table.
- `make test` and `make swagger` pass. The swagger diff shows no lost constraints.
- The `league-fe` follow-up PR is open.
