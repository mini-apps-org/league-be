package teams

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	maxTeamNameLength    = 100
	maxSearchQueryLength = 100
	maxBulkTeamIDs       = 100
)

// teamCodePattern is XXyyA (region, host location, team sequence); the schema doesn't check it.
var teamCodePattern = regexp.MustCompile(`^[0-9A-Z]{5}$`)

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
	repo       Repository
	transactor db.Transactor
	logger     *slog.Logger
}

func NewService(repo Repository, transactor db.Transactor, logger *slog.Logger) Service {
	return &service{
		repo:       repo,
		transactor: transactor,
		logger:     logger.With(slog.String("component", "teams.service")),
	}
}

func (s *service) CreateTeam(ctx context.Context, params CreateTeamServiceParams) (*Team, error) {
	params.TeamCode = normaliseTeamCode(params.TeamCode)
	params.Name = strings.TrimSpace(params.Name)

	if err := validateUUIDByFieldAndValue("division_id", params.DivisionID); err != nil {
		return nil, err
	}
	if err := validateTeamFields(&params.TeamCode, &params.Name); err != nil {
		return nil, err
	}
	if err := validateOptionalUUIDByFieldAndValue("venue_id", params.VenueID); err != nil {
		return nil, err
	}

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

func (s *service) UpdateTeamByID(ctx context.Context, id string, params UpdateTeamServiceParams) (*Team, error) {
	if params.TeamCode == nil && params.Name == nil && params.CaptainPlayerID == nil && params.VenueID == nil {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "supply at least one of team_code, name, captain_player_id or venue_id", nil)
	}
	if params.TeamCode != nil {
		normalised := normaliseTeamCode(*params.TeamCode)
		params.TeamCode = &normalised
	}
	if params.Name != nil {
		trimmed := strings.TrimSpace(*params.Name)
		params.Name = &trimmed
	}

	if err := validateTeamFields(params.TeamCode, params.Name); err != nil {
		return nil, err
	}
	if err := validateOptionalUUIDByFieldAndValue("venue_id", params.VenueID); err != nil {
		return nil, err
	}
	if err := validateOptionalUUIDByFieldAndValue("captain_player_id", params.CaptainPlayerID); err != nil {
		return nil, err
	}

	if params.CaptainPlayerID != nil {
		isActive, err := s.repo.IsActiveTeamPlayer(ctx, id, *params.CaptainPlayerID)
		if err != nil {
			return nil, err
		}
		if !isActive {
			return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "captain_player_id must be a player on the team's active roster", nil)
		}
	}

	if params.VenueID == nil {
		team, err := s.repo.UpdateTeamByID(ctx, id, params)
		return team, handler.MapFeatureError(err, teamErrorMappings)
	}

	var team *Team
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.checkTeamVenueChange(txCtx, id, *params.VenueID); err != nil {
			return err
		}
		var err error
		team, err = s.repo.UpdateTeamByID(txCtx, id, params)
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, teamErrorMappings)
	}
	return team, nil
}

// checkTeamVenueChange refuses a new venue for a team in a published schedule: its home
// matches would stay at the old one.
func (s *service) checkTeamVenueChange(ctx context.Context, id, venueID string) error {
	publishedIDs, err := s.lockPublishedScheduleTeamIDs(ctx, []string{id})
	if err != nil {
		return err
	}
	if len(publishedIDs) == 0 {
		return nil
	}
	current, err := s.repo.GetTeamByID(ctx, id)
	if err != nil {
		return err
	}
	if current.VenueID != nil && strings.EqualFold(*current.VenueID, venueID) {
		return nil
	}
	return ErrSchedulePublished
}

// lockPublishedScheduleTeamIDs is which of the teams are in a published schedule. No schedule
// can be published, and no team join one, until the transaction ends.
func (s *service) lockPublishedScheduleTeamIDs(ctx context.Context, ids []string) ([]string, error) {
	if err := s.repo.LockDivisionsByTeamIDs(ctx, ids); err != nil {
		return nil, err
	}
	return s.repo.ListPublishedScheduleTeamIDs(ctx, ids)
}

func (s *service) DeleteTeamByID(ctx context.Context, id string) error {
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		publishedIDs, err := s.lockPublishedScheduleTeamIDs(txCtx, []string{id})
		if err != nil {
			return err
		}
		if len(publishedIDs) > 0 {
			return ErrSchedulePublished
		}
		return s.repo.SoftDeleteTeam(txCtx, id)
	})
	return handler.MapFeatureError(err, teamErrorMappings)
}

func (s *service) PermanentDeleteTeam(ctx context.Context, id string) error {
	return handler.MapFeatureError(s.repo.PermanentDeleteTeam(ctx, id), teamErrorMappings)
}

// BulkSoftDeleteTeams soft-deletes the teams in one transaction, best effort: a team that
// cannot be deleted, such as one in a published schedule, is reported with the error DeleteTeamByID would return, and the rest
// still are.
func (s *service) BulkSoftDeleteTeams(ctx context.Context, ids []string) (*BulkDeleteTeamsResult, error) {
	ids, err := normaliseBulkTeamIDs(ids)
	if err != nil {
		return nil, err
	}

	var result *BulkDeleteTeamsResult
	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		publishedIDs, err := s.lockPublishedScheduleTeamIDs(txCtx, ids)
		if err != nil {
			return err
		}
		deletableIDs := slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
			return slices.Contains(publishedIDs, id)
		})
		deleted, err := s.repo.BulkSoftDeleteTeams(txCtx, deletableIDs)
		if err != nil {
			return err
		}

		failures := make(map[string]error, len(deleted.Failures))
		for _, failure := range deleted.Failures {
			failures[failure.TeamID] = failure.Err
		}
		result = newBulkDeleteTeamsResult(ids, deleted.DeletedIDs, func(id string) error {
			if slices.Contains(publishedIDs, id) {
				return ErrSchedulePublished
			}
			return failures[id]
		})
		return nil
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, teamErrorMappings)
	}
	return withAPIErrors(result), nil
}

// BulkPermanentDeleteTeams permanently deletes the soft-deleted teams without fixtures,
// best effort, each failure being the error PermanentDeleteTeam would return.
func (s *service) BulkPermanentDeleteTeams(ctx context.Context, ids []string) (*BulkDeleteTeamsResult, error) {
	ids, err := normaliseBulkTeamIDs(ids)
	if err != nil {
		return nil, err
	}

	result, err := s.repo.BulkPermanentDeleteTeams(ctx, ids)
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
// normaliseBulkTeamIDs rejects a malformed request as a whole — that is a client bug, not
// one team's outcome — puts each id in canonical form, and drops repeated ids, keeping
// their first position.
func normaliseBulkTeamIDs(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "ids must hold at least one team id", nil)
	}

	unique := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for i, raw := range ids {
		// Canonical, so a repeat in another case is dropped and each id matches the form the
		// delete statements return.
		id, err := common.NormaliseUUID(raw)
		if err != nil {
			return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("ids[%d] must be a uuid", i), nil)
		}
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}

	if len(unique) > maxBulkTeamIDs {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("ids must hold at most %d teams", maxBulkTeamIDs), nil)
	}
	return unique, nil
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

// normaliseTeamCode accepts a code typed in lower case; the stored form is upper case.
func normaliseTeamCode(teamCode string) string {
	return strings.ToUpper(strings.TrimSpace(teamCode))
}

// validateTeamFields checks the supplied (non-nil) fields. Lengths count runes, not
// bytes, so Vietnamese names are not cut short.
func validateTeamFields(teamCode, name *string) error {
	if teamCode != nil && !teamCodePattern.MatchString(*teamCode) {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, "team_code must be 5 characters of 0-9 and A-Z: region, host location, team sequence", nil)
	}
	if name != nil {
		if *name == "" {
			return handler.ErrorWithMessage(handler.CodeValidationFailed, "name is required", nil)
		}
		if utf8.RuneCountInString(*name) > maxTeamNameLength {
			return handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("name must be at most %d characters", maxTeamNameLength), nil)
		}
	}
	return nil
}

// validateUUIDByFieldAndValue stops a malformed id before Postgres rejects the cast with a 500.
func validateUUIDByFieldAndValue(field, value string) error {
	if err := common.ValidateUUID(value); err != nil {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, field+" must be a uuid", err)
	}
	return nil
}

func validateOptionalUUIDByFieldAndValue(field string, value *string) error {
	if value == nil {
		return nil
	}
	return validateUUIDByFieldAndValue(field, *value)
}

// normaliseSearchQuery trims ?q; blank means no search.
func normaliseSearchQuery(query string) (string, error) {
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > maxSearchQueryLength {
		return "", handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("q must be at most %d characters", maxSearchQueryLength), nil)
	}
	return query, nil
}
