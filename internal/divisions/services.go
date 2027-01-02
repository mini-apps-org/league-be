package divisions

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	maxDivisionNameLength = 100
	maxBulkDivisionIDs    = 100
)

var divisionStatuses = []DivisionStatus{DivisionStatusDraft, DivisionStatusOpen, DivisionStatusInPlay, DivisionStatusCompleted}

var divisionFormats = []DivisionFormat{DivisionFormat8Ball, DivisionFormat9Ball, DivisionFormat10Ball}

// startTimePattern is 24-hour "HH:MM", as served.
var startTimePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

type Service interface {
	ListDivisions(ctx context.Context, params ListDivisionsServiceParams) (*model.CursorResponse[Division], error)
	GetDivisionByID(ctx context.Context, id string) (*Division, error)
	CreateDivision(ctx context.Context, params CreateDivisionServiceParams) (*Division, error)
	UpdateDivisionByID(ctx context.Context, id string, params UpdateDivisionServiceParams) (*Division, error)
	BulkSoftDeleteDivisions(ctx context.Context, ids []string) (*BulkDeleteDivisionsResult, error)
	BulkPermanentDeleteDivisions(ctx context.Context, ids []string) (*BulkDeleteDivisionsResult, error)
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
		logger:     logger.With(slog.String("component", "divisions.service")),
	}
}

func (s *service) ListDivisions(ctx context.Context, params ListDivisionsServiceParams) (*model.CursorResponse[Division], error) {
	// Stops a malformed id before Postgres rejects the cast with a 500.
	if params.SessionID != "" {
		if err := common.ValidateUUID(params.SessionID); err != nil {
			return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "session_id must be a uuid", err)
		}
	}
	if err := params.Page.Normalise(divisionSort); err != nil {
		return nil, err
	}

	divisions, err := s.repo.ListDivisions(ctx, params)
	if err != nil {
		return nil, err
	}
	return model.NewCursorResponse(divisions, params.Page.Limit, func(division Division) model.Cursor {
		return model.Cursor{Sort: divisionSort.String(), LastValue: division.Name, LastID: division.ID}
	}), nil
}

func (s *service) GetDivisionByID(ctx context.Context, id string) (*Division, error) {
	division, err := s.repo.GetDivisionByID(ctx, id)
	return division, handler.MapFeatureError(err, divisionErrorMappings)
}

func (s *service) CreateDivision(ctx context.Context, params CreateDivisionServiceParams) (*Division, error) {
	params.Name = strings.TrimSpace(params.Name)

	if err := common.ValidateUUID(params.SessionID); err != nil {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "session_id must be a uuid", err)
	}
	fields := common.CopyFieldsByName[divisionFields](&params)
	if err := fields.validate(); err != nil {
		return nil, err
	}
	if params.StartTime != nil && params.PlayDay == nil {
		return nil, handler.MapFeatureError(ErrStartTimeWithoutPlayDay, divisionErrorMappings)
	}

	params.ByePoints = params.Format.defaultByePoints()

	division, err := s.repo.CreateDivision(ctx, params)
	return division, handler.MapFeatureError(err, divisionErrorMappings)
}

// UpdateDivisionByID checks the rules that depend on the division as stored: the team limit
// against its teams, the format against its fixtures, and a new night against its players'
// other divisions. They run in one transaction with the division row locked, so a team or
// roster entry added meanwhile waits rather than slipping past a check. A rule that only the
// database sees together (start_time on a division with no night, min above the stored max)
// comes back from the constraint.
func (s *service) UpdateDivisionByID(ctx context.Context, id string, params UpdateDivisionServiceParams) (*Division, error) {
	if params.isEmpty() {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed,
			"supply at least one of name, format, play_day, start_time, max_teams, roster_min_players, roster_max_players, skill_level_cap, status or bye_points", nil)
	}
	if params.Name != nil {
		trimmed := strings.TrimSpace(*params.Name)
		params.Name = &trimmed
	}

	fields := divisionFields{
		Name:             params.Name,
		Format:           params.Format,
		PlayDay:          params.PlayDay,
		StartTime:        params.StartTime.Value,
		MaxTeams:         params.MaxTeams.Value,
		RosterMinPlayers: params.RosterMinPlayers,
		RosterMaxPlayers: params.RosterMaxPlayers,
		SkillLevelCap:    params.SkillLevelCap,
		Status:           params.Status,
		ByePoints:        params.ByePoints.Value,
	}
	if err := fields.validate(); err != nil {
		return nil, err
	}

	var division *Division
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		// Locked before the read, so the read sees every team committed while waiting.
		if err := s.repo.LockDivisionByID(txCtx, id); err != nil {
			return err
		}
		current, err := s.repo.GetDivisionByID(txCtx, id)
		if err != nil {
			return err
		}
		if err := s.checkStoredDivisionRules(txCtx, current, params); err != nil {
			return err
		}
		if err := checkByePointsLimit(current.Format, params); err != nil {
			return err
		}
		// bye_points depends on the format, so a new format takes its own unless one was sent.
		if params.Format != nil && *params.Format != current.Format && !params.ByePoints.Set {
			params.ByePoints = common.Nullable[int16]{Set: true, Value: params.Format.defaultByePoints()}
		}

		division, err = s.repo.UpdateDivisionByID(txCtx, id, params)
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, divisionErrorMappings)
	}
	return division, nil
}

// checkByePointsLimit holds bye_points to the format the division has after the update.
func checkByePointsLimit(currentFormat DivisionFormat, params UpdateDivisionServiceParams) error {
	format := currentFormat
	if params.Format != nil {
		format = *params.Format
	}
	if points := params.ByePoints.Value; points != nil && *points > format.maxByePoints() {
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("bye_points must be at most %d in %s", format.maxByePoints(), format), nil)
	}
	return nil
}

// checkStoredDivisionRules holds an update to the division as stored: max_teams not below its
// teams, format fixed once it has matches, night and start time fixed once its schedule is
// published, and a new night free of its players' other divisions. Run it inside the update's
// transaction, after LockDivisionByID.
func (s *service) checkStoredDivisionRules(ctx context.Context, current *Division, params UpdateDivisionServiceParams) error {
	if limit := params.MaxTeams.Value; limit != nil && int64(*limit) < current.TeamCount {
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("max_teams can't be below the division's %d teams", current.TeamCount), nil)
	}

	if params.Format != nil && *params.Format != current.Format {
		hasMatches, err := s.repo.HasMatchesByID(ctx, current.ID)
		if err != nil {
			return err
		}
		if hasMatches {
			return handler.ErrorWithMessage(handler.CodeValidationFailed, "format can't change once the division has matches", nil)
		}
	}

	hasNewPlayDay := params.PlayDay != nil && (current.PlayDay == nil || *current.PlayDay != *params.PlayDay)
	hasNewStartTime := params.StartTime.Set && !equalStartTimes(current.StartTime, params.StartTime.Value)
	if hasNewPlayDay || hasNewStartTime {
		hasPublishedSchedule, err := s.repo.HasPublishedScheduleByID(ctx, current.ID)
		if err != nil {
			return err
		}
		if hasPublishedSchedule {
			return ErrSchedulePublished
		}
	}

	if hasNewPlayDay {
		hasClashPlayers, err := s.repo.HasClashPlayersByPlayDay(ctx, current.ID, *params.PlayDay)
		if err != nil {
			return err
		}
		if hasClashPlayers {
			return handler.ErrorWithMessage(handler.CodeConflict,
				"some of the division's players already play that night in another division", nil)
		}
	}
	return nil
}

func equalStartTimes(current, requested *string) bool {
	if current == nil || requested == nil {
		return current == requested
	}
	return *current == *requested
}

// BulkSoftDeleteDivisions soft-deletes the divisions without live teams, best effort: a
// division that cannot be deleted is reported with its error, and the rest still are.
func (s *service) BulkSoftDeleteDivisions(ctx context.Context, ids []string) (*BulkDeleteDivisionsResult, error) {
	ids, err := normaliseBulkDivisionIDs(ids)
	if err != nil {
		return nil, err
	}

	result, err := s.repo.BulkSoftDeleteDivisions(ctx, ids)
	if err != nil {
		return nil, handler.MapFeatureError(err, divisionErrorMappings)
	}
	return withDivisionAPIErrors(result), nil
}

// BulkPermanentDeleteDivisions permanently deletes the soft-deleted divisions without teams
// or results, best effort, reporting each failure.
func (s *service) BulkPermanentDeleteDivisions(ctx context.Context, ids []string) (*BulkDeleteDivisionsResult, error) {
	ids, err := normaliseBulkDivisionIDs(ids)
	if err != nil {
		return nil, err
	}

	result, err := s.repo.BulkPermanentDeleteDivisions(ctx, ids)
	if err != nil {
		return nil, handler.MapFeatureError(err, divisionErrorMappings)
	}
	return withDivisionAPIErrors(result), nil
}

// withDivisionAPIErrors turns each failure's repository sentinel into its API error.
func withDivisionAPIErrors(result *BulkDeleteDivisionsResult) *BulkDeleteDivisionsResult {
	for i := range result.Failures {
		result.Failures[i].Err = handler.MapFeatureError(result.Failures[i].Err, divisionErrorMappings)
	}
	return result
}

// normaliseBulkDivisionIDs rejects a malformed request as a whole — that is a client bug,
// not one division's outcome — puts each id in canonical form, and drops repeated ids,
// keeping their first position.
func normaliseBulkDivisionIDs(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "ids must hold at least one division id", nil)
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

	if len(unique) > maxBulkDivisionIDs {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("ids must hold at most %d divisions", maxBulkDivisionIDs), nil)
	}
	return unique, nil
}

type divisionFields struct {
	Name             *string
	Format           *DivisionFormat
	PlayDay          *int16
	StartTime        *string
	MaxTeams         *int16
	RosterMinPlayers *int16
	RosterMaxPlayers *int16
	SkillLevelCap    *int16
	Status           *DivisionStatus
	ByePoints        *int16
}

// validate checks each supplied field alone, and min against max when both are supplied.
// Lengths count runes, not bytes, so Vietnamese names are not cut short.
func (f divisionFields) validate() error {
	invalid := func(message string) error {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, message, nil)
	}

	if f.Name != nil {
		if *f.Name == "" {
			return invalid("name is required")
		}
		if utf8.RuneCountInString(*f.Name) > maxDivisionNameLength {
			return invalid(fmt.Sprintf("name must be at most %d characters", maxDivisionNameLength))
		}
	}
	if f.Format != nil && !slices.Contains(divisionFormats, *f.Format) {
		return invalid("format must be one of " + common.JoinStrings(divisionFormats, ", "))
	}
	if f.PlayDay != nil && (*f.PlayDay < 1 || *f.PlayDay > 7) {
		return invalid("play_day must be an ISO weekday, 1 (Monday) to 7 (Sunday)")
	}
	if f.StartTime != nil && !startTimePattern.MatchString(*f.StartTime) {
		return invalid("start_time must be HH:MM, 24-hour")
	}
	if f.MaxTeams != nil && *f.MaxTeams < 1 {
		return invalid("max_teams must be at least 1")
	}
	if f.RosterMinPlayers != nil && *f.RosterMinPlayers < 1 {
		return invalid("roster_min_players must be at least 1")
	}
	if f.RosterMaxPlayers != nil && *f.RosterMaxPlayers < 1 {
		return invalid("roster_max_players must be at least 1")
	}
	if f.RosterMinPlayers != nil && f.RosterMaxPlayers != nil && *f.RosterMinPlayers > *f.RosterMaxPlayers {
		return handler.MapFeatureError(ErrRosterRange, divisionErrorMappings)
	}
	if f.SkillLevelCap != nil && *f.SkillLevelCap < 1 {
		return invalid("skill_level_cap must be at least 1")
	}
	if f.ByePoints != nil && *f.ByePoints < 0 {
		return invalid("bye_points must be at least 0")
	}
	if f.Status != nil && !slices.Contains(divisionStatuses, *f.Status) {
		return invalid("status must be one of " + common.JoinStrings(divisionStatuses, ", "))
	}
	return nil
}
