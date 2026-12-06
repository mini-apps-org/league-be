---
status: accepted
---

# Validate request shape at the handler, business rules in the service

Request input is checked with `go-playground/validator` tags on the handler's request
structs (`XRequest`, `XQuery`) when `DecodeJSON` / `DecodeQuery` run. Those tags cover the
shape: required, length, format, uuid and enum. The service checks only what tags cannot:
rules across fields, rules that read the database, and "supply at least one field" on a
PATCH. We chose the handler because the request structs already carry the swagger
constraint tags, and because each service is only ever called by its own handler. Keeping
database-backed rules in the service leaves one layer responsible for them.

## Considered options

- **Tags on `XServiceParams`, validated in the service.** Rejected. It would also
  validate calls that don't come from HTTP, but there are none. And the swagger tags would
  live on a different struct from the rules they describe.
- **Both layers.** Rejected. Every rule would be written twice and could drift.

## Consequences

- A service assumes its params are already well-formed. A new caller that isn't HTTP
  (a job or a CLI) must validate with the same `*validator.Validate` first.
- A failure that belongs to one field, at either layer, returns `details: [{field, rule, message}]`
  under code `400001`. The FE translates by `rule`.
