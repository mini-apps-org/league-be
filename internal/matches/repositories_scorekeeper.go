package matches

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

// takeoverRequestColumns is read FROM takeoverRequestTables.
const takeoverRequestColumns = `team_match_takeover_requests.id, team_match_takeover_requests.team_match_id,
	team_match_takeover_requests.team_id, team_match_takeover_requests.match_order,
	team_match_takeover_requests.requested_by, requester.name AS requested_by_name,
	team_match_takeover_requests.from_version, team_match_takeover_requests.status,
	team_match_takeover_requests.expires_at, team_match_takeover_requests.resolved_by,
	team_match_takeover_requests.resolved_at, team_match_takeover_requests.handoff_draft,
	team_match_takeover_requests.handoff_schema_version, team_match_takeover_requests.handoff_delivered_at,
	team_match_takeover_requests.created_at,
	team_match_scorekeepers.scorekeeper_user_id, team_match_scorekeepers.version AS scorekeeper_version,
	now() AS server_time`

const takeoverRequestTables = `team_match_takeover_requests
	JOIN users requester ON requester.id = team_match_takeover_requests.requested_by
	LEFT JOIN team_match_scorekeepers
	       ON team_match_scorekeepers.team_match_id = team_match_takeover_requests.team_match_id
	      AND team_match_scorekeepers.team_id = team_match_takeover_requests.team_id
	      AND team_match_scorekeepers.match_order = team_match_takeover_requests.match_order`

// takeoverRequestConstraintErrors maps each constraint a take-over request write can trip to
// its sentinel.
var takeoverRequestConstraintErrors = map[string]error{
	"team_match_takeover_requests_pending_key": ErrTakeoverPending,
}

// ListScorekeepersByTeamID is the scorekeeper of matches 1 to 5 of one team, in match order,
// each with its pending take-over request. A match nobody holds is still listed.
func (r *repository) ListScorekeepersByTeamID(ctx context.Context, teamMatchID, teamID string) ([]Scorekeeper, error) {
	const query = `
SELECT match_orders.match_order::SMALLINT AS match_order,
       team_match_scorekeepers.scorekeeper_user_id,
       scorekeeper.name                        AS scorekeeper_name,
       team_match_scorekeepers.version,
       team_match_scorekeepers.claimed_at,
       team_match_scorekeepers.last_seen_at,
       pending.id                              AS pending_takeover_id,
       pending.requested_by                    AS pending_takeover_requested_by,
       requester.name                          AS pending_takeover_requested_by_name,
       pending.from_version                    AS pending_takeover_from_version,
       pending.expires_at                      AS pending_takeover_expires_at,
       now()                                   AS server_time
FROM generate_series(1, $3::INT) AS match_orders (match_order)
LEFT JOIN team_match_scorekeepers
       ON team_match_scorekeepers.team_match_id = $1
      AND team_match_scorekeepers.team_id = $2
      AND team_match_scorekeepers.match_order = match_orders.match_order
LEFT JOIN users scorekeeper ON scorekeeper.id = team_match_scorekeepers.scorekeeper_user_id
LEFT JOIN team_match_takeover_requests pending
       ON pending.team_match_id = $1
      AND pending.team_id = $2
      AND pending.match_order = match_orders.match_order
      AND pending.status = 'PENDING'
LEFT JOIN users requester ON requester.id = pending.requested_by
ORDER BY match_orders.match_order`
	args := []any{
		teamMatchID,               // $1 team_match_id
		teamID,                    // $2 team_id
		playerMatchesPerTeamMatch, // $3 last match_order
	}

	scorekeepers, err := repo.QueryAll[Scorekeeper](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("matches: list scorekeepers of team %s in team match %s: %w", teamID, teamMatchID, err)
	}
	return scorekeepers, nil
}

// UpdateScorekeepersLastSeenAt marks the matches userID scores for the team as seen now.
func (r *repository) UpdateScorekeepersLastSeenAt(ctx context.Context, teamMatchID, teamID, userID string) error {
	const query = `
UPDATE team_match_scorekeepers
SET last_seen_at = now()
WHERE team_match_id = $1 AND team_id = $2 AND scorekeeper_user_id = $3`
	args := []any{
		teamMatchID, // $1 team_match_id
		teamID,      // $2 team_id
		userID,      // $3 scorekeeper_user_id
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("matches: update last seen of scorekeeper in team match %s: %w", teamMatchID, err)
	}
	return nil
}

// CreateScorekeeper makes userID the scorekeeper of the match at version 1, unless someone
// holds it already; then it changes nothing.
func (r *repository) CreateScorekeeper(ctx context.Context, key ScorekeeperKey, userID string) error {
	const query = `
INSERT INTO team_match_scorekeepers (team_match_id, team_id, match_order, scorekeeper_user_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (team_match_id, team_id, match_order) DO NOTHING`
	args := []any{
		key.TeamMatchID, // $1 team_match_id
		key.TeamID,      // $2 team_id
		key.MatchOrder,  // $3 match_order
		userID,          // $4 scorekeeper_user_id
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("matches: create scorekeeper of match %d in team match %s: %w", key.MatchOrder, key.TeamMatchID, err)
	}
	return nil
}

// LockScorekeeper reads the scorekeeper of the match FOR UPDATE; call it inside a
// transaction. ErrScorekeeperNotHeld when nobody holds the match.
func (r *repository) LockScorekeeper(ctx context.Context, key ScorekeeperKey) (*Scorekeeper, error) {
	const query = `
SELECT team_match_scorekeepers.match_order,
       team_match_scorekeepers.scorekeeper_user_id,
       scorekeeper.name AS scorekeeper_name,
       team_match_scorekeepers.version,
       team_match_scorekeepers.claimed_at,
       team_match_scorekeepers.last_seen_at,
       NULL::UUID        AS pending_takeover_id,
       NULL::TEXT        AS pending_takeover_requested_by,
       NULL::TEXT        AS pending_takeover_requested_by_name,
       NULL::INT         AS pending_takeover_from_version,
       NULL::TIMESTAMPTZ AS pending_takeover_expires_at,
       now()             AS server_time
FROM team_match_scorekeepers
JOIN users scorekeeper ON scorekeeper.id = team_match_scorekeepers.scorekeeper_user_id
WHERE team_match_scorekeepers.team_match_id = $1
  AND team_match_scorekeepers.team_id = $2
  AND team_match_scorekeepers.match_order = $3
FOR UPDATE OF team_match_scorekeepers`
	args := []any{
		key.TeamMatchID, // $1 team_match_id
		key.TeamID,      // $2 team_id
		key.MatchOrder,  // $3 match_order
	}

	scorekeeper, err := repo.QueryOne[Scorekeeper](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrScorekeeperNotHeld
	}
	if err != nil {
		return nil, fmt.Errorf("matches: lock scorekeeper of match %d in team match %s: %w", key.MatchOrder, key.TeamMatchID, err)
	}
	return scorekeeper, nil
}

// UpdateScorekeeperHandover makes toUserID the scorekeeper and adds 1 to the version, only
// while the version is still fromVersion. ErrScorekeeperVersionStale when it moved on.
func (r *repository) UpdateScorekeeperHandover(ctx context.Context, key ScorekeeperKey, toUserID string, fromVersion int32) error {
	const query = `
UPDATE team_match_scorekeepers
SET scorekeeper_user_id = $4,
    version             = version + 1,
    claimed_at          = now(),
    last_seen_at        = now()
WHERE team_match_id = $1
  AND team_id       = $2
  AND match_order   = $3
  AND version       = $5`
	args := []any{
		key.TeamMatchID, // $1 team_match_id
		key.TeamID,      // $2 team_id
		key.MatchOrder,  // $3 match_order
		toUserID,        // $4 scorekeeper_user_id
		fromVersion,     // $5 the request's from_version
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: hand over scorekeeper of match %d in team match %s: %w", key.MatchOrder, key.TeamMatchID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrScorekeeperVersionStale
	}
	return nil
}

// UpdateExpiredTakeoverRequests settles the team's pending requests past expires_at: each one
// hands control to its requester when the version is still its from_version (AUTO_GRANTED),
// else it is CANCELLED. Locking the requests first makes a concurrent RELEASE or a second poll
// wait, then skip what is no longer pending.
func (r *repository) UpdateExpiredTakeoverRequests(ctx context.Context, teamMatchID, teamID string) error {
	const query = `
WITH expired AS (
    SELECT id, team_match_id, team_id, match_order, requested_by, from_version
    FROM team_match_takeover_requests
    WHERE team_match_id = $1 AND team_id = $2 AND status = 'PENDING' AND expires_at <= now()
    FOR UPDATE
), granted AS (
    UPDATE team_match_scorekeepers
    SET scorekeeper_user_id = expired.requested_by,
        version             = team_match_scorekeepers.version + 1,
        claimed_at          = now(),
        last_seen_at        = now()
    FROM expired
    WHERE team_match_scorekeepers.team_match_id = expired.team_match_id
      AND team_match_scorekeepers.team_id = expired.team_id
      AND team_match_scorekeepers.match_order = expired.match_order
      AND team_match_scorekeepers.version = expired.from_version
    RETURNING expired.id
)
UPDATE team_match_takeover_requests
SET status      = CASE WHEN team_match_takeover_requests.id IN (SELECT id FROM granted)
                       THEN 'AUTO_GRANTED' ELSE 'CANCELLED' END,
    resolved_at = now()
FROM expired
WHERE team_match_takeover_requests.id = expired.id`
	args := []any{
		teamMatchID, // $1 team_match_id
		teamID,      // $2 team_id
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("matches: settle expired take-over requests of team %s in team match %s: %w", teamID, teamMatchID, err)
	}
	return nil
}

// CreateTakeoverRequest opens a PENDING request from userID against fromVersion, answerable
// for takeoverRequestDuration, and returns its id. ErrTakeoverPending when one is open.
func (r *repository) CreateTakeoverRequest(ctx context.Context, key ScorekeeperKey, userID string, fromVersion int32) (string, error) {
	const query = `
INSERT INTO team_match_takeover_requests (team_match_id, team_id, match_order, requested_by, from_version, expires_at)
VALUES ($1, $2, $3, $4, $5, now() + $6 * interval '1 second')
RETURNING id`
	args := []any{
		key.TeamMatchID,                        // $1 team_match_id
		key.TeamID,                             // $2 team_id
		key.MatchOrder,                         // $3 match_order
		userID,                                 // $4 requested_by
		fromVersion,                            // $5 from_version
		int(takeoverRequestDuration.Seconds()), // $6 seconds to answer
	}

	var id string
	err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&id)
	if sentinel := handler.ConstraintError(err, takeoverRequestConstraintErrors); sentinel != nil {
		return "", sentinel
	}
	if err != nil {
		return "", fmt.Errorf("matches: create take-over request of match %d in team match %s: %w", key.MatchOrder, key.TeamMatchID, err)
	}
	return id, nil
}

// GetTakeoverRequestByID is a request of the team in the team match.
func (r *repository) GetTakeoverRequestByID(ctx context.Context, teamMatchID, teamID, id string) (*TakeoverRequest, error) {
	return r.getTakeoverRequest(ctx, teamMatchID, teamID, id, "")
}

// LockTakeoverRequestByID reads a request FOR UPDATE; call it inside a transaction.
func (r *repository) LockTakeoverRequestByID(ctx context.Context, teamMatchID, teamID, id string) (*TakeoverRequest, error) {
	return r.getTakeoverRequest(ctx, teamMatchID, teamID, id, " FOR UPDATE OF team_match_takeover_requests")
}

func (r *repository) getTakeoverRequest(ctx context.Context, teamMatchID, teamID, id, lockClause string) (*TakeoverRequest, error) {
	query := `SELECT ` + takeoverRequestColumns + ` FROM ` + takeoverRequestTables + `
WHERE team_match_takeover_requests.id = $1
  AND team_match_takeover_requests.team_match_id = $2
  AND team_match_takeover_requests.team_id = $3` + lockClause
	args := []any{
		id,          // $1 id
		teamMatchID, // $2 team_match_id
		teamID,      // $3 team_id
	}

	request, err := repo.QueryOne[TakeoverRequest](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTakeoverRequestNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("matches: get take-over request %s: %w", id, err)
	}
	return request, nil
}

// UpdateTakeoverRequestResolution ends a pending request with params.Status, storing the
// draft a RELEASE carries.
func (r *repository) UpdateTakeoverRequestResolution(ctx context.Context, id string, params ResolveTakeoverRequestServiceParams) error {
	const query = `
UPDATE team_match_takeover_requests
SET status                 = $2,
    resolved_by            = $3,
    resolved_at            = now(),
    handoff_draft          = $4,
    handoff_schema_version = $5
WHERE id = $1 AND status = 'PENDING'`
	args := []any{
		id,                   // $1 id
		params.Status,        // $2 status
		params.ResolvedBy,    // $3 resolved_by
		[]byte(params.Draft), // $4 handoff_draft, raw JSON or NULL
		params.SchemaVersion, // $5 handoff_schema_version
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: resolve take-over request %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrTakeoverNotPending
	}
	return nil
}

// UpdateTakeoverRequestDelivered marks the handed-over draft delivered once the requester
// saved it. The draft stays on the row as a snapshot of the handover.
func (r *repository) UpdateTakeoverRequestDelivered(ctx context.Context, id string) error {
	const query = `
UPDATE team_match_takeover_requests
SET handoff_delivered_at = now()
WHERE id = $1 AND status = 'RELEASED' AND handoff_delivered_at IS NULL`
	args := []any{
		id,
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("matches: mark take-over request %s delivered: %w", id, err)
	}
	return nil
}

// IsSubmissionLocked is whether the team's submission of the team match is locked. A team
// with no submission yet is not locked.
func (r *repository) IsSubmissionLocked(ctx context.Context, teamMatchID, teamID string) (bool, error) {
	const query = `
SELECT EXISTS (
    SELECT 1 FROM team_match_submissions
    WHERE team_match_id = $1 AND team_id = $2 AND is_locked
)`
	args := []any{
		teamMatchID, // $1 team_match_id
		teamID,      // $2 team_id
	}

	var isLocked bool
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&isLocked); err != nil {
		return false, fmt.Errorf("matches: check submission lock of team %s in team match %s: %w", teamID, teamMatchID, err)
	}
	return isLocked, nil
}
