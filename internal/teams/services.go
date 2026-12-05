package teams

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const maxSearchQueryLength = 100

type Service interface {
	CreateTeam(ctx context.Context, params CreateTeamServiceParams) (*Team, error)
	GetTeamByID(ctx context.Context, id string) (*Team, error)
	ListTeams(ctx context.Context, params ListTeamsServiceParams) (*model.CursorResponse[Team], error)
	UpdateTeamByID(ctx context.Context, id string, params UpdateTeamServiceParams) (*Team, error)
	DeleteTeamByID(ctx context.Context, id string) error
	PermanentDeleteTeam(ctx context.Context, id string) error
	BulkSoftDeleteTeams(ctx context.Context, ids []string) (*BulkDeleteTeamsResult, error)
	BulkPermanentDeleteTeams(ctx context.Context, ids []string) (*BulkDeleteTeamsResult, error)
}

type service struct {
	repo   Repository
	logger *slog.Logger
}

func NewService(repo Repository, logger *slog.Logger) Service {
	return &service{
		repo:   repo,
		logger: logger.With(slog.String("component", "teams.service")),
	}
}

// CreateTeam expects params already normalised and validated by CreateTeamRequest.
func (s *service) CreateTeam(ctx context.Context, params CreateTeamServiceParams) (*Team, error) {
	team, err := s.repo.CreateTeam(ctx, params)
	return team, handler.MapFeatureError(err, teamErrorMappings)
}

func (s *service) GetTeamByID(ctx context.Context, id string) (*Team, error) {
	team, err := s.repo.GetTeamByID(ctx, id)
	return team, handler.MapFeatureError(err, teamErrorMappings)
}

func (s *service) ListTeams(ctx context.Context, params ListTeamsServiceParams) (*model.CursorResponse[Team], error) {
	if params.DivisionID != "" {
		if err := validateUUIDByFieldAndValue("division_id", params.DivisionID); err != nil {
			return nil, err
		}
	}
	if params.VenueID != "" {
		if err := validateUUIDByFieldAndValue("venue_id", params.VenueID); err != nil {
			return nil, err
		}
	}
	query, err := normaliseSearchQuery(params.Query)
	if err != nil {
		return nil, err
	}
	params.Query = query
	if err := normalisePage(&params.Page, params.Sort); err != nil {
		return nil, err
	}

	total, err := model.CountOnFirstPage(params.Page, func() (int64, error) { return s.repo.CountTeams(ctx, params) })
	if err != nil {
		return nil, err
	}

	teams, err := s.repo.ListTeams(ctx, params)
	if err != nil {
		return nil, err
	}
	page := model.NewCursorResponse(teams, params.Page.Limit, func(team Team) model.Cursor {
		return model.Cursor{Sort: params.Sort.String(), LastValue: teamSortValue(team, params.Sort.Field), LastID: team.ID}
	})
	page.Total = total
	return page, nil
}

// UpdateTeamByID expects params already normalised and validated by UpdateTeamRequest; it
// checks only the rules a tag cannot: at least one field, and a captain on the roster.
func (s *service) UpdateTeamByID(ctx context.Context, id string, params UpdateTeamServiceParams) (*Team, error) {
	if params.TeamCode == nil && params.Name == nil && params.CaptainPlayerID == nil && params.VenueID == nil {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, noTeamFieldMessage, nil)
	}

	if params.CaptainPlayerID != nil {
		isActive, err := s.repo.IsActiveTeamPlayer(ctx, id, *params.CaptainPlayerID)
		if err != nil {
			return nil, err
		}
		if !isActive {
			return nil, handler.FieldValidationError("captain_player_id", ruleActiveRosterPlayer, captainNotOnRosterMessage)
		}
	}

	team, err := s.repo.UpdateTeamByID(ctx, id, params)
	return team, handler.MapFeatureError(err, teamErrorMappings)
}

func (s *service) DeleteTeamByID(ctx context.Context, id string) error {
	return handler.MapFeatureError(s.repo.SoftDeleteTeam(ctx, id), teamErrorMappings)
}

func (s *service) PermanentDeleteTeam(ctx context.Context, id string) error {
	return handler.MapFeatureError(s.repo.PermanentDeleteTeam(ctx, id), teamErrorMappings)
}

// BulkSoftDeleteTeams soft-deletes the teams in one statement, best effort: a team that
// cannot be deleted is reported with the error DeleteTeamByID would return, and the rest
// still are.
func (s *service) BulkSoftDeleteTeams(ctx context.Context, ids []string) (*BulkDeleteTeamsResult, error) {
	result, err := s.repo.BulkSoftDeleteTeams(ctx, uniqueTeamIDs(ids))
	if err != nil {
		return nil, handler.MapFeatureError(err, teamErrorMappings)
	}
	return withAPIErrors(result), nil
}

// BulkPermanentDeleteTeams permanently deletes the soft-deleted teams without fixtures,
// best effort, each failure being the error PermanentDeleteTeam would return.
func (s *service) BulkPermanentDeleteTeams(ctx context.Context, ids []string) (*BulkDeleteTeamsResult, error) {
	result, err := s.repo.BulkPermanentDeleteTeams(ctx, uniqueTeamIDs(ids))
	if err != nil {
		return nil, handler.MapFeatureError(err, teamErrorMappings)
	}
	return withAPIErrors(result), nil
}

// withAPIErrors turns each failure's repository sentinel into the API error the single
// delete serves for it.
func withAPIErrors(result *BulkDeleteTeamsResult) *BulkDeleteTeamsResult {
	for i := range result.Failures {
		result.Failures[i].Err = handler.MapFeatureError(result.Failures[i].Err, teamErrorMappings)
	}
	return result
}

// TODO vincent: Will move into the reuse function later
// uniqueTeamIDs drops repeated ids, keeping their first position. BulkDeleteTeamsRequest
// has already checked each id and written it in canonical form.
func uniqueTeamIDs(ids []string) []string {
	unique := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return unique
}

// normalisePage bounds the page and decodes its cursor, then checks the cursor's values
// parse as the sort column's type. The cursor is client-held, so an edited one must stop
// at a 400 rather than reach Postgres as a failed cast and a 500.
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
	case TeamSortByCreatedAt:
		_, err = time.Parse(time.RFC3339Nano, page.After.LastValue)
	}
	if err != nil {
		return model.InvalidCursorError()
	}
	return nil
}

// teamSortValue is the row's value in the sort column, as a cursor carries it. Keep in
// step with teamSortColumn.
func teamSortValue(team Team, field string) string {
	switch field {
	case TeamSortByName:
		return team.Name
	case TeamSortByCreatedAt:
		return team.CreatedAt.Format(time.RFC3339Nano)
	default:
		return team.TeamCode
	}
}

// validateUUIDByFieldAndValue stops a malformed id before Postgres rejects the cast with a 500.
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
