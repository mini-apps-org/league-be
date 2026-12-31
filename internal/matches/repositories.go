package matches

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
)

// teamMatchColumns is read FROM teamMatchTables.
const teamMatchColumns = `team_matches.id, team_matches.division_id, team_matches.week_no,
	team_matches.home_team_id, home_team.name AS home_team_name,
	team_matches.away_team_id, away_team.name AS away_team_name,
	team_matches.venue_id, team_matches.scheduled_at, team_matches.status,
	team_matches.first_put_up_side, team_matches.first_put_up_set_by, team_matches.first_put_up_set_at,
	CASE WHEN team_matches.put_up_locked_until > now() THEN team_matches.put_up_locked_by END AS put_up_locked_by,
	CASE WHEN team_matches.put_up_locked_until > now() THEN put_up_locker.name END AS put_up_locked_by_name,
	CASE WHEN team_matches.put_up_locked_until > now() THEN team_matches.put_up_locked_until END AS put_up_locked_until,
	divisions.skill_level_cap,
	team_matches.last_reset_match_order, team_matches.last_reset_team_id, team_matches.last_reset_at,
	team_matches.home_points, team_matches.away_points,
	team_matches.home_bonus_points, team_matches.away_bonus_points, team_matches.published_at,
	team_matches.created_at, team_matches.updated_at`

// teamMatchTables hides the team matches of a soft-deleted division, as every read of the
// division itself does. A soft-deleted team keeps its fixtures, so its name is still shown.
// A draft is hidden by the first join, a bye by the away_team join.
const teamMatchTables = `team_matches
	JOIN divisions ON divisions.id = team_matches.division_id AND NOT divisions.is_deleted
	              AND team_matches.status <> 'DRAFT'
	JOIN teams home_team ON home_team.id = team_matches.home_team_id
	JOIN teams away_team ON away_team.id = team_matches.away_team_id
	LEFT JOIN users put_up_locker ON put_up_locker.id = team_matches.put_up_locked_by`

// playerMatchColumns is read FROM playerMatchTables.
const playerMatchColumns = `player_matches.id, player_matches.team_match_id, player_matches.match_order,
	player_matches.first_put_up_side, player_matches.status, player_matches.outcome,
	player_matches.home_player_id, home_player.full_name AS home_player_name,
	player_matches.home_skill_level, player_matches.home_race,
	player_matches.away_player_id, away_player.full_name AS away_player_name,
	player_matches.away_skill_level, player_matches.away_race,
	EXISTS (` + submittedPlayerMatchQuery + ` AND team_match_submissions.team_id = team_matches.home_team_id) AS is_home_result_submitted,
	EXISTS (` + submittedPlayerMatchQuery + ` AND team_match_submissions.team_id = team_matches.away_team_id) AS is_away_result_submitted,
	player_matches.home_games, player_matches.away_games, player_matches.total_innings,
	player_matches.home_points, player_matches.away_points,
	player_matches.lag_winner_side,
	player_matches.updated_at`

// submittedPlayerMatchQuery finds a team's submitted result of the player match in scope;
// callers add the team filter.
const submittedPlayerMatchQuery = `SELECT 1
	FROM team_match_submissions
	JOIN team_match_submission_player_matches
	  ON team_match_submission_player_matches.team_match_submission_id = team_match_submissions.id
	 AND team_match_submission_player_matches.match_order = player_matches.match_order
	WHERE team_match_submissions.team_match_id = player_matches.team_match_id`

// playerMatchTables joins team_matches only for its home and away team IDs, which the result
// checks in playerMatchColumns compare against. It doesn't hide a deleted division's matches:
// callers load the team match first, and that read does. It can't be combined with
// teamMatchTables as is: both name team_matches, so one of them needs an alias.
const playerMatchTables = `player_matches
	JOIN team_matches ON team_matches.id = player_matches.team_match_id
	LEFT JOIN players home_player ON home_player.id = player_matches.home_player_id
	LEFT JOIN players away_player ON away_player.id = player_matches.away_player_id`

// playerMatchConstraintErrors maps each constraint a player match write can trip to its sentinel.
var playerMatchConstraintErrors = map[string]error{
	"player_matches_team_match_id_match_order_key": ErrPlayerMatchAlreadyPutUp,
}

type Repository interface {
	GetTeamMatchByID(ctx context.Context, id string) (*TeamMatch, error)
	// LockTeamMatchByID reads the team match FOR UPDATE; call it inside a transaction.
	LockTeamMatchByID(ctx context.Context, id string) (*TeamMatch, error)
	ListPlayerMatchesByTeamMatchID(ctx context.Context, teamMatchID string) ([]PlayerMatch, error)
	GetPlayerMatchByMatchOrder(ctx context.Context, teamMatchID string, matchOrder int) (*PlayerMatch, error)
	CreatePlayerMatch(ctx context.Context, teamMatchID string, params PutUpPlayerMatchServiceParams) error
	UpdateTeamMatchPutUpLock(ctx context.Context, id, userID string) error
	DeleteTeamMatchPutUpLock(ctx context.Context, id, userID string) error
	UpsertSubmissionPlayerMatch(ctx context.Context, teamMatchID string, params SubmitPlayerMatchResultServiceParams) (string, error)
	ReplaceSubmissionRacks(ctx context.Context, submissionPlayerMatchID string, racks []RackResult) error
	GetSubmissionPlayerMatch(ctx context.Context, teamMatchID, teamID string, matchOrder int) (*SubmissionPlayerMatch, error)
	ListSubmissionPointsByTeamID(ctx context.Context, teamMatchID, teamID string) (map[int]PlayerMatchPoints, error)
	ResetPlayerMatchByMatchOrder(ctx context.Context, teamMatchID string, matchOrder int, resetByTeamID string) error
	CreateForfeitPlayerMatch(ctx context.Context, teamMatchID string, params ForfeitPlayerMatchServiceParams) error
	ListReplayRequestsByTeamMatchID(ctx context.Context, teamMatchID string) ([]ReplayRequest, error)
	UpsertReplayRequest(ctx context.Context, teamMatchID string, params UpsertReplayRequestServiceParams) error
	DeleteReplayRequestsByMatchOrder(ctx context.Context, teamMatchID string, matchOrder int) error
	HasRosterUserByTeamMatchID(ctx context.Context, teamMatchID, userID string) (bool, error)
	GetRosterTeamIDByTeamMatchID(ctx context.Context, teamMatchID, userID string, bypassRoster bool) (string, error)
	ListPutUpRosterPlayersByTeamID(ctx context.Context, teamMatchID, teamID string) ([]PutUpRosterPlayer, error)
	GetPutUpSkillLevelUsedByTeamID(ctx context.Context, teamMatchID, teamID string) (int, error)
	UpdateTeamMatchFirstPutUp(ctx context.Context, id string, params UpdateTeamMatchFirstPutUpServiceParams) error

	ListScorekeepersByTeamID(ctx context.Context, teamMatchID, teamID string) ([]Scorekeeper, error)
	UpdateScorekeepersLastSeenAt(ctx context.Context, teamMatchID, teamID, userID string) error
	CreateScorekeeper(ctx context.Context, key ScorekeeperKey, userID string) error
	// LockScorekeeper reads the scorekeeper FOR UPDATE; call it inside a transaction.
	LockScorekeeper(ctx context.Context, key ScorekeeperKey) (*Scorekeeper, error)
	UpdateScorekeeperHandover(ctx context.Context, key ScorekeeperKey, toUserID string, fromVersion int32) error
	UpdateExpiredTakeoverRequests(ctx context.Context, teamMatchID, teamID string) error
	CreateTakeoverRequest(ctx context.Context, key ScorekeeperKey, userID string, fromVersion int32) (string, error)
	GetTakeoverRequestByID(ctx context.Context, teamMatchID, teamID, id string) (*TakeoverRequest, error)
	// LockTakeoverRequestByID reads the request FOR UPDATE; call it inside a transaction.
	LockTakeoverRequestByID(ctx context.Context, teamMatchID, teamID, id string) (*TakeoverRequest, error)
	UpdateTakeoverRequestResolution(ctx context.Context, id string, params ResolveTakeoverRequestServiceParams) error
	UpdateTakeoverRequestDelivered(ctx context.Context, id string) error
	IsSubmissionLocked(ctx context.Context, teamMatchID, teamID string) (bool, error)

	ListSubmissionsByTeamMatchID(ctx context.Context, teamMatchID string) ([]TeamMatchSubmission, error)
	ListSubmissionPlayerMatchesByTeamID(ctx context.Context, teamMatchID, teamID string) ([]SubmissionPlayerMatch, error)
	UpdateSubmissionSubmittedAt(ctx context.Context, teamMatchID, teamID, userID string) error
	UpdateTeamMatchVerification(ctx context.Context, id string, bonus TeamMatchBonusPoints) error
	UpdatePlayerMatchesPublished(ctx context.Context, teamMatchID string, chosenTeamIDs map[int]string) error
	UpdateTeamMatchPublished(ctx context.Context, id string) error
}

type repository struct {
	pgPool *pgxpool.Pool
	logger *slog.Logger
}

func NewRepo(pool *pgxpool.Pool, logger *slog.Logger) Repository {
	return &repository{pgPool: pool, logger: logger.With(slog.String("component", "matches.repository"))}
}

// conn is the transaction carried by ctx, if a service opened one, else the pool.
func (r *repository) conn(ctx context.Context) db.Querier {
	return db.ConnFromContext(ctx, r.pgPool)
}
