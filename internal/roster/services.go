package roster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
	"github.com/nguyentanvinh/league-be/internal/teams"
)

const maxSearchQueryLength = 100

// teamUpdatePermissionCode lets a user change any team's roster, not only one they captain.
var teamUpdatePermissionCode = config.GetPermissionByFeatureAndAction(config.PermissionFeatureTeams, config.PermissionActionUpdate)

// PermissionReader is the slice of permissions.Service the roster rules need.
type PermissionReader interface {
	GetPermissionCodesByUserID(ctx context.Context, userID string) ([]string, error)
}

// TeamReader is the slice of teams.Repository the roster rules need: a team's captain,
// and whether it has entered a division.
type TeamReader interface {
	GetTeamByID(ctx context.Context, id string) (*teams.Team, error)
	GetDivisionTeam(ctx context.Context, divisionID, teamID string) (*teams.DivisionTeam, error)
}

type Service interface {
	ListRosterPlayersByTeamID(ctx context.Context, params ListRosterPlayersServiceParams) (*model.CursorResponse[RosterPlayer], error)
	AddRosterPlayer(ctx context.Context, actorUserID string, params RosterEntryServiceParams) (*RosterPlayer, error)
	RemoveRosterPlayer(ctx context.Context, actorUserID string, params RosterEntryServiceParams) error
	TransferRosterPlayer(ctx context.Context, actorUserID string, params TransferRosterPlayerServiceParams) (*RosterPlayer, error)
	ListRosterEventsByTeamID(ctx context.Context, params ListRosterEventsServiceParams) (*model.CursorResponse[RosterEvent], error)
	GetRosterConfirmationByTeamID(ctx context.Context, divisionID, teamID string) (*RosterConfirmation, error)
	ConfirmRoster(ctx context.Context, actorUserID, divisionID, teamID string) (*RosterConfirmation, error)
}

type service struct {
	repo             Repository
	teamReader       TeamReader
	permissionReader PermissionReader
	transactor       db.Transactor
	logger           *slog.Logger
}

func NewService(repo Repository, teamReader TeamReader, permissionReader PermissionReader, transactor db.Transactor, logger *slog.Logger) Service {
	return &service{
		repo:             repo,
		teamReader:       teamReader,
		permissionReader: permissionReader,
		transactor:       transactor,
		logger:           logger.With(slog.String("component", "roster.service")),
	}
}

func (s *service) ListRosterPlayersByTeamID(ctx context.Context, params ListRosterPlayersServiceParams) (*model.CursorResponse[RosterPlayer], error) {
	if err := validateUUIDByFieldAndValue("division_id", params.DivisionID); err != nil {
		return nil, err
	}
	query, err := normaliseSearchQuery(params.Query)
	if err != nil {
		return nil, err
	}
	params.Query = query

	if err := normalisePage(&params.Page, params.Sort); err != nil {
		return nil, err
	}

	if _, err := s.teamReader.GetDivisionTeam(ctx, params.DivisionID, params.TeamID); err != nil {
		return nil, handler.MapFeatureError(err, rosterErrorMappings)
	}

	total, err := model.CountOnFirstPage(params.Page, func() (int64, error) { return s.repo.CountRosterPlayersByTeamID(ctx, params) })
	if err != nil {
		return nil, err
	}

	players, err := s.repo.ListRosterPlayersByTeamID(ctx, params)
	if err != nil {
		return nil, err
	}
	page := model.NewCursorResponse(players, params.Page.Limit, func(player RosterPlayer) model.Cursor {
		return model.Cursor{Sort: params.Sort.String(), LastValue: rosterSortValue(player, params.Sort.Field), LastID: player.PlayerID}
	})
	page.Total = total
	return page, nil
}

// TODO vincent: Consider make this function more abstract
// normalisePage bounds the page and rejects a cursor whose values don't parse as the sort
// column's type: an edited cursor is a 400, not a failed cast and a 500.
func normalisePage(page *model.CursorParams, sort model.SortParams) error {
	if err := page.Normalise(sort); err != nil {
		return err
	}
	if page.After == nil {
		return nil
	}

	if err := common.ValidateUUID(page.After.LastID); err != nil {
		return model.InvalidCursorError()
	}

	var err error
	switch sort.Field {
	case RosterSortByJoinedAt:
		_, err = time.Parse(time.RFC3339Nano, page.After.LastValue)
	case RosterSortBySkillLevel, RosterSortByMatchesPlayed, RosterSortByMatchesWon, RosterSortByTotalPoints:
		_, err = strconv.Atoi(page.After.LastValue)
	}
	if err != nil {
		return model.InvalidCursorError()
	}
	return nil
}

// rosterSortValue is the cursor value of the sort column; keep in step with rosterSortColumn.
func rosterSortValue(player RosterPlayer, field string) string {
	switch field {
	case RosterSortByMemberID:
		return player.MemberID
	case RosterSortBySkillLevel:
		return strconv.Itoa(int(player.SkillLevel))
	case RosterSortByMatchesPlayed:
		return strconv.Itoa(int(player.MatchesPlayed))
	case RosterSortByMatchesWon:
		return strconv.Itoa(int(player.MatchesWon))
	case RosterSortByTotalPoints:
		return strconv.Itoa(int(player.TotalPoints))
	case RosterSortByJoinedAt:
		return player.JoinedAt.Format(time.RFC3339Nano)
	default:
		return player.FullName
	}
}

func (s *service) AddRosterPlayer(ctx context.Context, actorUserID string, params RosterEntryServiceParams) (*RosterPlayer, error) {
	if err := validateUUIDByFieldAndValue("division_id", params.DivisionID); err != nil {
		return nil, err
	}
	if err := validateUUIDByFieldAndValue("player_id", params.PlayerID); err != nil {
		return nil, err
	}

	canManageAllRosters, err := s.authorizeRosterWrite(ctx, actorUserID, params.TeamID)
	if err != nil {
		return nil, err
	}
	if !canManageAllRosters {
		isPaid, err := s.repo.IsPaidPlayer(ctx, params.PlayerID)
		if err != nil {
			return nil, handler.MapFeatureError(err, rosterErrorMappings)
		}
		if !isPaid {
			return nil, handler.ErrorWithMessage(handler.CodePermissionDenied,
				"a captain can add only paid members; ask a league operator to add this player", nil)
		}
	}

	// Insert, then check: the summary sees the new row, and a failed rule rolls it back.
	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		rules, err := s.repo.LockRosterRules(txCtx, params.DivisionID, params.TeamID)
		if err != nil {
			return err
		}
		if err := s.repo.AddRosterPlayer(txCtx, params); err != nil {
			return err
		}
		if err := s.checkRosterRulesOnAdd(txCtx, *rules, params.DivisionID, params.TeamID); err != nil {
			return err
		}
		return s.logRosterChanges(txCtx, CreateRosterEventServiceParams{
			DivisionID: params.DivisionID,
			TeamID:     params.TeamID,
			PlayerID:   params.PlayerID,
			EventType:  RosterEventAdded,
			ChangedBy:  actorUserID,
		})
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, rosterErrorMappings)
	}

	player, err := s.repo.GetRosterPlayer(ctx, params)
	return player, handler.MapFeatureError(err, rosterErrorMappings)
}

func (s *service) RemoveRosterPlayer(ctx context.Context, actorUserID string, params RosterEntryServiceParams) error {
	if err := validateUUIDByFieldAndValue("division_id", params.DivisionID); err != nil {
		return err
	}
	if _, err := s.authorizeRosterWrite(ctx, actorUserID, params.TeamID); err != nil {
		return err
	}
	if err := s.rejectCaptain(ctx, params.TeamID, params.PlayerID); err != nil {
		return err
	}

	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if _, err := s.repo.LockRosterRules(txCtx, params.DivisionID, params.TeamID); err != nil {
			return err
		}
		if err := s.repo.RemoveRosterPlayer(txCtx, params); err != nil {
			return err
		}
		return s.logRosterChanges(txCtx, CreateRosterEventServiceParams{
			DivisionID: params.DivisionID,
			TeamID:     params.TeamID,
			PlayerID:   params.PlayerID,
			EventType:  RosterEventRemoved,
			ChangedBy:  actorUserID,
		})
	})
	return handler.MapFeatureError(err, rosterErrorMappings)
}

func (s *service) TransferRosterPlayer(ctx context.Context, actorUserID string, params TransferRosterPlayerServiceParams) (*RosterPlayer, error) {
	if params.ToDivisionID == "" {
		params.ToDivisionID = params.From.DivisionID
	}

	if err := validateUUIDByFieldAndValue("division_id", params.From.DivisionID); err != nil {
		return nil, err
	}
	if err := validateUUIDByFieldAndValue("team_id", params.ToTeamID); err != nil {
		return nil, err
	}
	if err := validateUUIDByFieldAndValue("target division_id", params.ToDivisionID); err != nil {
		return nil, err
	}
	if params.ToTeamID == params.From.TeamID && params.ToDivisionID == params.From.DivisionID {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "the target team and division must differ from the player's current ones", nil)
	}
	// Both teams: otherwise a captain could pull a player off another team.
	if _, err := s.authorizeRosterWrite(ctx, actorUserID, params.From.TeamID, params.ToTeamID); err != nil {
		return nil, err
	}
	if err := s.rejectCaptain(ctx, params.From.TeamID, params.From.PlayerID); err != nil {
		return nil, err
	}

	from := divisionTeam{DivisionID: params.From.DivisionID, TeamID: params.From.TeamID}
	to := divisionTeam{DivisionID: params.ToDivisionID, TeamID: params.ToTeamID}

	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		// Lock both rosters in a fixed order, so opposite transfers cannot deadlock.
		var toRules *RosterRules
		for _, entry := range lockOrder(from, to) {
			rules, err := s.repo.LockRosterRules(txCtx, entry.DivisionID, entry.TeamID)
			if err != nil {
				return err
			}
			if entry == to {
				toRules = rules
			}
		}

		if err := s.repo.TransferRosterPlayer(txCtx, params); err != nil {
			return err
		}
		if err := s.checkRosterRulesOnAdd(txCtx, *toRules, to.DivisionID, to.TeamID); err != nil {
			return err
		}
		return s.logRosterChanges(txCtx,
			CreateRosterEventServiceParams{
				DivisionID:    from.DivisionID,
				TeamID:        from.TeamID,
				PlayerID:      params.From.PlayerID,
				EventType:     RosterEventTransferredOut,
				ChangedBy:     actorUserID,
				RelatedTeamID: to.TeamID,
			},
			CreateRosterEventServiceParams{
				DivisionID:    to.DivisionID,
				TeamID:        to.TeamID,
				PlayerID:      params.From.PlayerID,
				EventType:     RosterEventTransferredIn,
				ChangedBy:     actorUserID,
				RelatedTeamID: from.TeamID,
			},
		)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, rosterErrorMappings)
	}

	player, err := s.repo.GetRosterPlayer(ctx, RosterEntryServiceParams{
		DivisionID: params.ToDivisionID,
		TeamID:     params.ToTeamID,
		PlayerID:   params.From.PlayerID,
	})
	return player, handler.MapFeatureError(err, rosterErrorMappings)
}

// divisionTeam names one team's roster within one division.
type divisionTeam struct {
	DivisionID string
	TeamID     string
}

// lockOrder sorts the entries so every transaction locks in the same order.
func lockOrder(entries ...divisionTeam) []divisionTeam {
	slices.SortFunc(entries, func(a, b divisionTeam) int {
		return strings.Compare(a.DivisionID+a.TeamID, b.DivisionID+b.TeamID)
	})
	return entries
}

// logRosterChanges records each change, which also unconfirms the roster. Call it with the
// change's txCtx, so the log rolls back with it.
func (s *service) logRosterChanges(txCtx context.Context, events ...CreateRosterEventServiceParams) error {
	for _, event := range events {
		if err := s.repo.CreateRosterEvent(txCtx, event); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) ListRosterEventsByTeamID(ctx context.Context, params ListRosterEventsServiceParams) (*model.CursorResponse[RosterEvent], error) {
	if err := validateUUIDByFieldAndValue("division_id", params.DivisionID); err != nil {
		return nil, err
	}
	if err := normaliseRosterEventPage(&params.Page); err != nil {
		return nil, err
	}

	if _, err := s.teamReader.GetDivisionTeam(ctx, params.DivisionID, params.TeamID); err != nil {
		return nil, handler.MapFeatureError(err, rosterErrorMappings)
	}

	events, err := s.repo.ListRosterEventsByTeamID(ctx, params)
	if err != nil {
		return nil, err
	}
	return model.NewCursorResponse(events, params.Page.Limit, func(event RosterEvent) model.Cursor {
		return model.Cursor{Sort: rosterEventSort.String(), LastValue: event.CreatedAt.Format(time.RFC3339Nano), LastID: event.ID}
	}), nil
}

// normaliseRosterEventPage is normalisePage for the history's one fixed order.
func normaliseRosterEventPage(page *model.CursorParams) error {
	if err := page.Normalise(rosterEventSort); err != nil {
		return err
	}
	if page.After == nil {
		return nil
	}
	if err := common.ValidateUUID(page.After.LastID); err != nil {
		return model.InvalidCursorError()
	}
	if _, err := time.Parse(time.RFC3339Nano, page.After.LastValue); err != nil {
		return model.InvalidCursorError()
	}
	return nil
}

func (s *service) GetRosterConfirmationByTeamID(ctx context.Context, divisionID, teamID string) (*RosterConfirmation, error) {
	if err := validateUUIDByFieldAndValue("division_id", divisionID); err != nil {
		return nil, err
	}
	confirmation, err := s.repo.GetRosterConfirmationByTeamID(ctx, divisionID, teamID)
	return confirmation, handler.MapFeatureError(err, rosterErrorMappings)
}

// ConfirmRoster records that the roster passes every division rule; a failure lists them all.
func (s *service) ConfirmRoster(ctx context.Context, actorUserID, divisionID, teamID string) (*RosterConfirmation, error) {
	if err := validateUUIDByFieldAndValue("division_id", divisionID); err != nil {
		return nil, err
	}
	if _, err := s.authorizeRosterWrite(ctx, actorUserID, teamID); err != nil {
		return nil, err
	}

	var confirmation *RosterConfirmation
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		rules, err := s.repo.LockRosterRules(txCtx, divisionID, teamID)
		if err != nil {
			return err
		}
		summary, err := s.repo.GetRosterSummaryByTeamID(txCtx, divisionID, teamID)
		if err != nil {
			return err
		}
		if failures := checkRosterRules(*rules, *summary, rosterCheckOnConfirm); len(failures) > 0 {
			return handler.ErrorWithMessage(handler.CodeValidationFailed,
				"the roster cannot be confirmed: "+strings.Join(failures, "; "), nil)
		}

		err = s.repo.CreateRosterEvent(txCtx, CreateRosterEventServiceParams{
			DivisionID: divisionID,
			TeamID:     teamID,
			EventType:  RosterEventConfirmed,
			ChangedBy:  actorUserID,
		})
		if err != nil {
			return err
		}
		confirmation, err = s.repo.GetRosterConfirmationByTeamID(txCtx, divisionID, teamID)
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, rosterErrorMappings)
	}
	return confirmation, nil
}

// rosterCheckStage picks the rules: minimum players and all-paid apply only on confirm.
type rosterCheckStage int

const (
	rosterCheckOnAdd rosterCheckStage = iota
	rosterCheckOnConfirm
)

// checkRosterRulesOnAdd rejects a join that leaves the team's roster over a limit.
func (s *service) checkRosterRulesOnAdd(txCtx context.Context, rules RosterRules, divisionID, teamID string) error {
	summary, err := s.repo.GetRosterSummaryByTeamID(txCtx, divisionID, teamID)
	if err != nil {
		return err
	}
	if failures := checkRosterRules(rules, *summary, rosterCheckOnAdd); len(failures) > 0 {
		return handler.ErrorWithMessage(handler.CodeConflict, strings.Join(failures, "; "), nil)
	}
	return nil
}

// checkRosterRules returns one message per rule broken at stage; a nil rule is skipped.
func checkRosterRules(rules RosterRules, summary RosterSummary, stage rosterCheckStage) []string {
	var failures []string
	if stage == rosterCheckOnConfirm && rules.MinPlayers != nil && summary.ActivePlayers < int64(*rules.MinPlayers) {
		failures = append(failures, fmt.Sprintf("roster has %d players; the division requires at least %d", summary.ActivePlayers, *rules.MinPlayers))
	}
	if rules.MaxPlayers != nil && summary.ActivePlayers > int64(*rules.MaxPlayers) {
		failures = append(failures, fmt.Sprintf("roster has %d players; the division allows at most %d", summary.ActivePlayers, *rules.MaxPlayers))
	}
	if stage == rosterCheckOnConfirm && summary.UnpaidPlayers > 0 {
		failures = append(failures, fmt.Sprintf("roster has %d unpaid players; every player must have paid", summary.UnpaidPlayers))
	}
	return failures
}

// authorizeRosterWrite allows a user with team.update, or the captain of every teamID, and
// reports which: captains are held to further rules.
func (s *service) authorizeRosterWrite(ctx context.Context, actorUserID string, teamIDs ...string) (canManageAllRosters bool, err error) {
	permissionCodes, err := s.permissionReader.GetPermissionCodesByUserID(ctx, actorUserID)
	if err != nil {
		return false, err
	}
	if slices.Contains(permissionCodes, teamUpdatePermissionCode) {
		return true, nil
	}

	actorPlayerID, err := s.repo.GetPlayerIDByUserID(ctx, actorUserID)
	if errors.Is(err, ErrPlayerNotFound) {
		return false, notTeamCaptainError()
	}
	if err != nil {
		return false, err
	}

	for _, teamID := range teamIDs {
		team, err := s.teamReader.GetTeamByID(ctx, teamID)
		if err != nil {
			return false, handler.MapFeatureError(err, rosterErrorMappings)
		}
		if team.CaptainPlayerID == nil || *team.CaptainPlayerID != actorPlayerID {
			return false, notTeamCaptainError()
		}
	}
	return false, nil
}

func notTeamCaptainError() error {
	return handler.ErrorWithMessage(handler.CodePermissionDenied,
		"only the team captain or a league operator can change this roster", nil)
}

// rejectCaptain keeps the captain on the roster, so teams.captain_player_id stays playable.
func (s *service) rejectCaptain(ctx context.Context, teamID, playerID string) error {
	team, err := s.teamReader.GetTeamByID(ctx, teamID)
	if err != nil {
		return handler.MapFeatureError(err, rosterErrorMappings)
	}
	if team.CaptainPlayerID != nil && *team.CaptainPlayerID == playerID {
		return handler.ErrorWithMessage(handler.CodeConflict,
			"the player is the team captain; assign another captain first", nil)
	}
	return nil
}

// validateUUIDByFieldAndValue makes a malformed id a 400, not a failed cast and a 500.
func validateUUIDByFieldAndValue(field, value string) error {
	if err := common.ValidateUUID(value); err != nil {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, field+" must be a uuid", err)
	}
	return nil
}

// normaliseSearchQuery trims ?q; blank means no search.
func normaliseSearchQuery(query string) (string, error) {
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > maxSearchQueryLength {
		return "", handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("q must be at most %d characters", maxSearchQueryLength), nil)
	}
	return query, nil
}
