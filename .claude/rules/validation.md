# Rules: validating request input

Applies to every request struct in `internal/*/model_handlers.go`, and to any check on
request input. `teams` is the reference module; copy its shape. Why the check happens at the
handler: `docs/adr/0001-validate-request-shape-at-handler.md`.

---

## 1. Where each piece lives

| File | Holds |
|---|---|
| `internal/platform/validation/validation.go` | `New`, `ValidateStruct`, `FieldError`, `Rule`, `Normaliser` |
| `internal/platform/validation/messages.go` | the shared `uuid` tag and the wording of the built-in tags in use |
| `internal/platform/handler/validate.go` | `DecodeAndValidateJSON` |
| `internal/<feature>/validation.go` | the feature's rule names, messages, patterns and `ValidationRules()` |
| `internal/<feature>/model_handlers.go` | `validate` tags and `Normalise()` on each request |
| `internal/<feature>/validation_test.go` | a table test per request |

---

## 2. Shape goes in tags, rules go in the service

| Check | Where |
|---|---|
| required, length, uuid, enum, a fixed format | `validate` tag on the request struct |
| one field compared with another (`ends_on >= starts_on`) | service |
| needs the database (captain on the active roster) | service |
| "supply at least one field" on a PATCH | service |

### Avoid
```go
func (s *service) CreateTeam(ctx context.Context, params CreateTeamServiceParams) (*Team, error) {
	if utf8.RuneCountInString(params.Name) > maxTeamNameLength {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "name must be at most 100 characters", nil)
	}
```

### Prefer
```go
type CreateTeamRequest struct {
	Name string `json:"name" validate:"required,max=100" example:"Cue Masters"`
}
```

---

## 3. Decode with `h.DecodeAndValidateJSON`

It decodes, runs `Normalise()`, checks the tags, and returns an `*APIError`. Pass it on:

```go
var body CreateTeamRequest
if err := h.DecodeAndValidateJSON(w, r, &body); err != nil {
	h.ReturnWithError(w, r, err)
	return
}
```

The feature's `NewHandler` takes the validator — `NewHandler(cfg, validator, service)` — and
the router passes the one built in `NewRouter`. A module not moved yet keeps `h.DecodeJSON`.

---

## 4. Trim and upper-case in `Normalise()`, before the tags run

Tags check and never change a value. A field that is trimmed or upper-cased gets it in the
request's `Normalise()` (pointer receiver), so `"ab123"` passes `team_code`. The service
receives the normalised value and does not trim it again.

---

## 5. Tag patterns

| Field | Tag |
|---|---|
| required string | `required,max=N`; `Normalise` trims, so blank fails `required` |
| string on a PATCH (`*string`) | `omitnil,min=1,max=N` (not `required`: swag would mark it required) |
| required id | `required,uuid` |
| optional field on a POST (`*T`) | `omitnil,…` |
| field on a PATCH (`*T`) | `omitnil,…`. Nil means "not sent", so it is skipped. |
| list of ids | `required,min=1,max=N,dive,uuid` |
| anything else (`oneof`, `gte`, a date) | add its wording to `builtInMessages`, or a platform `Rule`, in the PR that first uses it |

- `uuid` is the platform's, built on `uuid.Parse`, so it accepts exactly what
  `handler.ParsePathUUID` accepts.
- Lengths count runes, so Vietnamese text is not cut short.
- swag reads `required`, `min` and `max` from `validate` (as `minLength` / `maxLength` /
  `minItems` / `maxItems`), so don't repeat limits in swagger tags. It does not know custom
  tags; describe those in the handler's `@Description`.
- A list of ids is written in canonical form in `Normalise()` (`common.NormaliseUUID`), so
  the service compares ids as plain strings.

---

## 6. Messages

Every failure is served as `{field, rule, message}`. `rule` is the tag, and the frontend
keys its en/vi copy on it, so never rename one that has shipped. `message` is English.

- **Built-in tag** (`required`, `min`, `max`): worded in `builtInMessages`. A tag with
  no wording there is served as `<field> is invalid`; add the wording when a request first
  uses it.
- **Feature tag** (`team_code`): a `validation.Rule` in the feature's `validation.go`,
  carrying its own message. `validation.New` rejects a rule without one.
- **Service rule on one field**: a rule-name constant and a message constant in the
  feature's `validation.go`, returned with
  `handler.FieldValidationError(field, rule, message)`.
- **Service rule with no single field** ("supply at least one of …"): a message constant,
  returned with `handler.ErrorWithMessage(handler.CodeValidationFailed, …)`. No `details`.

```go
// internal/teams/validation.go
const (
	ruleTeamCode           = "team_code"
	ruleActiveRosterPlayer = "active_roster_player"
)

func ValidationRules() []validation.Rule {
	return []validation.Rule{{
		Tag:     ruleTeamCode,
		Check:   func(fl validator.FieldLevel) bool { return teamCodePattern.MatchString(fl.Field().String()) },
		Message: func(field string) string { return field + teamCodeMessage },
	}}
}
```

Add the feature's rules to the one `validation.New(...)` call in `NewRouter`. Never register
a tag while requests are being served.

---

## 7. Every request struct has a table test

`internal/<feature>/validation_test.go` builds the validator with
`validation.New(ValidationRules()...)`, runs `Normalise()`, then `ValidateStruct`: one valid
case, one failing case per rule, and one case with several failures giving several
`details`. Service tests keep only the service's own rules.
