# Rules: naming

Applies to every Go file. A name says what the thing is or does without the reader
opening its package or its body. Clarity beats brevity.

This deliberately departs from Effective Go's "avoid stutter" advice:
`permissions.ListPermissions` is preferred over `permissions.List`. A full name greps,
reads unambiguously in a stack trace or log line, and matches the repository style
already used in `auth` (`GetUserByID`, `DeleteSession`).

---

## 1. Functions and methods: verb + entity

Every handler, service and repository method names its action and its entity.

### Avoid
```go
func (h *Handler) List(w http.ResponseWriter, r *http.Request)
func (s *service) All(ctx context.Context) ([]Role, error)
func (r *repository) ByID(ctx context.Context, id string) (*Role, error)
```

### Prefer
```go
func (h *Handler) ListRoles(w http.ResponseWriter, r *http.Request)
func (s *service) ListRoles(ctx context.Context) ([]Role, error)
func (r *repository) GetRoleByID(ctx context.Context, id string) (*Role, error)
```

Verbs, used consistently across layers: `List…` (many), `Get…` / `Get…ByID` (one),
`Create…`, `Update…ByID`, `Delete…`. A function that returns an `error` value is named
for the error (`superAdminProtectedError`, `InvalidJSONBodyError`).

### An update of one entity by its ID ends in `ByID`

When the method finds the row to change by its `id`, the name says so, the same way
`Get…ByID` does. It sets an update by ID apart from one that matches by something else
(`UpdateUserByEmail`) or changes many rows.

#### Avoid
```go
func (h *Handler) UpdateTeam(w http.ResponseWriter, r *http.Request)
func (s *service) UpdateTeam(ctx context.Context, id string, params UpdateTeamServiceParams) (*Team, error)
func (r *repository) UpdateTeam(ctx context.Context, id string, params UpdateTeamServiceParams) (*Team, error)
```

#### Prefer
```go
func (h *Handler) UpdateTeamByID(w http.ResponseWriter, r *http.Request)
func (s *service) UpdateTeamByID(ctx context.Context, id string, params UpdateTeamServiceParams) (*Team, error)
func (r *repository) UpdateTeamByID(ctx context.Context, id string, params UpdateTeamServiceParams) (*Team, error)
```

The rule covers whole-entity updates, `Update<Entity>(ctx, id, params)`. A method that
sets one named field already says what it changes and keeps its name without the suffix:
`UpdateSessionLastSeenAt(ctx, id)`.

The suffix goes on all three layers, so a handler, its service method and its repository
method share one name. The params type keeps its name (`UpdateTeamServiceParams`): it
describes the change, not how the row is found. `UpdateRole` predates this
rule; rename it when its package is next changed.

---

## 2. Types and constants carry the entity

Package-level names are read far from their declaration.

### Avoid
```go
type Response struct{ … }
const columns = "id, code, name"
const listLimit = 200
var ErrNotFound = errors.New("roles: not found")
```

### Prefer
```go
type RoleResponse struct{ … }
const roleColumns = "id, code, name"
const roleListLimit = 200
var ErrRoleNotFound = errors.New("roles: not found")
```

---

## 3. Parameters and variables: words, not letters

### Avoid
```go
func (r *repository) CreateRole(ctx context.Context, p CreateRoleServiceParams) (*Role, error)
func (r *repository) ReplaceSession(ctx context.Context, s Session) error
var u User
```

### Prefer
```go
func (r *repository) CreateRole(ctx context.Context, params CreateRoleServiceParams) (*Role, error)
func (r *repository) ReplaceSession(ctx context.Context, session Session) error
var user User
```

---

## 4. What stays short

Go idiom wins for these: everyone reads them the same way, and a longer form adds
nothing.

| Kept as is | Why |
|---|---|
| `ctx`, `err`, `w`, `r`, `id`, `i` | universal Go names |
| receivers: `h *Handler`, `s *service`, `r *repository`, `m *middleware` | one or two letters by convention |
| `New`, `NewService`, `NewRepo`, `NewHandler` | constructors; the package names the type |
| `Load`, `Connect`, `Seal`, `Open` | the package already says what is loaded or sealed |

---

## 5. Acronyms keep one case

`HTTPMethodToPermissionAction`, `GetUserByID`, `ParsePathUUID` — never `Http…`, `Id`,
`Uuid`.

---

## 6. Columns: who did it is `<verb>_by`

Applies to column names in `db/migrations/`. A column recording which account performed
an action is named `<past-tense verb>_by` and always references `users (id)`; the
`_user_id` is implied. A column pointing at any other entity keeps `<entity>_id`.

### Avoid
```sql
changed_by_user_id           TEXT REFERENCES users (id) ON DELETE SET NULL,
roster_confirmed_by_user_id  TEXT REFERENCES users (id) ON DELETE SET NULL,
captain                      UUID REFERENCES players (id),  -- an entity, not an actor
```

### Prefer
```sql
changed_by           TEXT REFERENCES users (id) ON DELETE SET NULL,
roster_confirmed_by  TEXT REFERENCES users (id) ON DELETE SET NULL,
captain_player_id    UUID REFERENCES players (id),
```

This matches `granted_by` and `submitted_by` in `000001-init.sql`. A `_by` column is
always a sign-in account, never a player: operators who are not players change data too.
Pair it with the time of the action where one is kept (`roster_confirmed_at` /
`roster_confirmed_by`). In Go the field keeps the same words: `ChangedBy`,
`RosterConfirmedBy`.
