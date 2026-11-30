package sessions

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	maxSearchQueryLength = 100
	maxBulkSessionIDs    = 100
)

type Service interface {
	ListSessions(ctx context.Context, params ListSessionsServiceParams) (*model.CursorResponse[Session], error)
	GetSessionByID(ctx context.Context, sessionID string) (*Session, error)
	CreateSession(ctx context.Context, params CreateSessionServiceParams) (*Session, error)
	UpdateSessionByID(ctx context.Context, sessionID string, params UpdateSessionServiceParams) (*Session, error)
	BulkSoftDeleteSessions(ctx context.Context, ids []string) (*BulkDeleteSessionsResult, error)
	BulkPermanentDeleteSessions(ctx context.Context, ids []string) (*BulkDeleteSessionsResult, error)
	ListSessionWeeksByID(ctx context.Context, sessionID string) ([]SessionWeek, error)
}

type service struct {
	repo   Repository
	logger *slog.Logger
}

func NewService(repo Repository, logger *slog.Logger) Service {
	return &service{repo: repo, logger: logger.With(slog.String("component", "sessions.service"))}
}

func (s *service) ListSessions(ctx context.Context, params ListSessionsServiceParams) (*model.CursorResponse[Session], error) {
	params.Query = strings.TrimSpace(params.Query)
	if utf8.RuneCountInString(params.Query) > maxSearchQueryLength {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("q must be at most %d characters", maxSearchQueryLength), nil)
	}
	if params.SessionType != "" {
		if err := validateSessionType(params.SessionType); err != nil {
			return nil, err
		}
	}
	if params.SessionYear != 0 {
		if err := validateSessionYear(params.SessionYear); err != nil {
			return nil, err
		}
	}
	if params.Status != "" {
		if err := validateSessionStatus(params.Status); err != nil {
			return nil, err
		}
	}
	if err := normaliseSessionPage(&params.Page, params.Sort); err != nil {
		return nil, err
	}

	leagueID, err := s.resolveSingleLeagueID(ctx)
	if err != nil {
		return nil, err
	}

	var total *int64
	if params.Page.After == nil {
		count, err := s.repo.CountSessions(ctx, leagueID, params)
		if err != nil {
			return nil, handler.MapFeatureError(err, sessionErrorMappings)
		}
		total = &count
	}

	sessions, err := s.repo.ListSessions(ctx, leagueID, params)
	if err != nil {
		return nil, handler.MapFeatureError(err, sessionErrorMappings)
	}
	page := model.NewCursorResponse(sessions, params.Page.Limit, func(session Session) model.Cursor {
		return model.Cursor{Sort: params.Sort.String(), LastValue: sessionSortValue(session, params.Sort.Field), LastID: session.ID}
	})
	page.Total = total
	return page, nil
}

func (s *service) GetSessionByID(ctx context.Context, sessionID string) (*Session, error) {
	leagueID, err := s.resolveSingleLeagueID(ctx)
	if err != nil {
		return nil, err
	}

	session, err := s.repo.GetSessionByIDAndLeagueID(ctx, leagueID, sessionID)
	return session, handler.MapFeatureError(err, sessionErrorMappings)
}

func (s *service) CreateSession(ctx context.Context, params CreateSessionServiceParams) (*Session, error) {
	params.Name = strings.TrimSpace(params.Name)
	if params.Status == "" {
		params.Status = SessionStatusDraft
	}

	if err := validateSession(sessionFields{
		Name:        params.Name,
		SessionType: params.SessionType,
		SessionYear: params.SessionYear,
		StartsOn:    params.StartsOn,
		EndsOn:      params.EndsOn,
		Status:      params.Status,
	}); err != nil {
		return nil, err
	}

	leagueID, err := s.resolveSingleLeagueID(ctx)
	if err != nil {
		return nil, err
	}

	session, err := s.repo.CreateSession(ctx, leagueID, params)
	return session, handler.MapFeatureError(err, sessionErrorMappings)
}

// UpdateSessionByID validates the merged result, not just the supplied fields: a PATCH
// that moves only ends_on can still put it before the stored starts_on.
func (s *service) UpdateSessionByID(ctx context.Context, sessionID string, params UpdateSessionServiceParams) (*Session, error) {
	if params == (UpdateSessionServiceParams{}) {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "supply at least one of name, session_type, session_year, starts_on, ends_on, status or is_active", nil)
	}
	if params.Name != nil {
		trimmed := strings.TrimSpace(*params.Name)
		params.Name = &trimmed
	}

	leagueID, err := s.resolveSingleLeagueID(ctx)
	if err != nil {
		return nil, err
	}

	current, err := s.repo.GetSessionByIDAndLeagueID(ctx, leagueID, sessionID)
	if err != nil {
		return nil, handler.MapFeatureError(err, sessionErrorMappings)
	}
	if err := validateSession(mergeSessionFields(*current, params)); err != nil {
		return nil, err
	}

	session, err := s.repo.UpdateSession(ctx, leagueID, sessionID, params)
	return session, handler.MapFeatureError(err, sessionErrorMappings)
}

// BulkSoftDeleteSessions soft-deletes the sessions in one statement, best effort: a session
// that cannot be deleted is reported with its error, and the rest still are.
func (s *service) BulkSoftDeleteSessions(ctx context.Context, ids []string) (*BulkDeleteSessionsResult, error) {
	ids, err := normaliseBulkSessionIDs(ids)
	if err != nil {
		return nil, err
	}
	leagueID, err := s.resolveSingleLeagueID(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.repo.BulkSoftDeleteSessions(ctx, leagueID, ids)
	if err != nil {
		return nil, handler.MapFeatureError(err, sessionErrorMappings)
	}
	return withSessionAPIErrors(result), nil
}

// BulkPermanentDeleteSessions permanently deletes the soft-deleted sessions that home no
// shared team, best effort, each failure being reported with its error.
func (s *service) BulkPermanentDeleteSessions(ctx context.Context, ids []string) (*BulkDeleteSessionsResult, error) {
	ids, err := normaliseBulkSessionIDs(ids)
	if err != nil {
		return nil, err
	}
	leagueID, err := s.resolveSingleLeagueID(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.repo.BulkPermanentDeleteSessions(ctx, leagueID, ids)
	if err != nil {
		return nil, handler.MapFeatureError(err, sessionErrorMappings)
	}
	return withSessionAPIErrors(result), nil
}

// withSessionAPIErrors turns each failure's repository sentinel into its API error.
func withSessionAPIErrors(result *BulkDeleteSessionsResult) *BulkDeleteSessionsResult {
	for i := range result.Failures {
		result.Failures[i].Err = handler.MapFeatureError(result.Failures[i].Err, sessionErrorMappings)
	}
	return result
}

// normaliseBulkSessionIDs rejects a malformed request as a whole — that is a client
// bug, not one session's outcome — puts each id in canonical form, and drops repeated ids,
// keeping their first position.
func normaliseBulkSessionIDs(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "ids must hold at least one league session id", nil)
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

	if len(unique) > maxBulkSessionIDs {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("ids must hold at most %d league sessions", maxBulkSessionIDs), nil)
	}
	return unique, nil
}

func (s *service) ListSessionWeeksByID(ctx context.Context, sessionID string) ([]SessionWeek, error) {
	leagueID, err := s.resolveSingleLeagueID(ctx)
	if err != nil {
		return nil, err
	}

	weeks, err := s.repo.ListSessionWeeksByIDAndLeagueID(ctx, leagueID, sessionID)
	return weeks, handler.MapFeatureError(err, sessionErrorMappings)
}

// resolveSingleLeagueID stands in for league scoping while the MVP runs a single league; it
// must be replaced before a second league exists.
func (s *service) resolveSingleLeagueID(ctx context.Context) (string, error) {
	leagueID, err := s.repo.GetDefaultLeagueID(ctx)
	return leagueID, handler.MapFeatureError(err, sessionErrorMappings)
}

// normaliseSessionPage bounds the page and decodes its cursor, then checks the
// cursor's values parse as the sort column's type. The cursor is client-held, so an edited
// one must stop at a 400 rather than reach Postgres as a failed cast and a 500.
func normaliseSessionPage(page *model.CursorParams, sort model.SortParams) error {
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
	case SessionSortByStartsOn:
		_, err = time.Parse(time.DateOnly, page.After.LastValue)
	case SessionSortBySessionYear:
		_, err = strconv.ParseInt(page.After.LastValue, 10, 16)
	}
	if err != nil {
		return model.InvalidCursorError()
	}
	return nil
}

// sessionSortValue is the row's value in the sort column, as a cursor carries it.
// Keep in step with sessionSortColumn.
func sessionSortValue(session Session, field string) string {
	switch field {
	case SessionSortByName:
		return session.Name
	case SessionSortBySessionYear:
		return strconv.Itoa(int(session.SessionYear))
	default:
		return session.StartsOn.Format(time.DateOnly)
	}
}

// sessionFields is every validated field of a session, whether it comes from a
// create body or from a stored row merged with a PATCH.
type sessionFields struct {
	Name        string
	SessionType SessionType
	SessionYear int
	StartsOn    time.Time
	EndsOn      time.Time
	Status      SessionStatus
}

func mergeSessionFields(current Session, params UpdateSessionServiceParams) sessionFields {
	fields := sessionFields{
		Name:        current.Name,
		SessionType: current.SessionType,
		SessionYear: int(current.SessionYear),
		StartsOn:    current.StartsOn,
		EndsOn:      current.EndsOn,
		Status:      current.Status,
	}
	if params.Name != nil {
		fields.Name = *params.Name
	}
	if params.SessionType != nil {
		fields.SessionType = *params.SessionType
	}
	if params.SessionYear != nil {
		fields.SessionYear = *params.SessionYear
	}
	if params.StartsOn != nil {
		fields.StartsOn = *params.StartsOn
	}
	if params.EndsOn != nil {
		fields.EndsOn = *params.EndsOn
	}
	if params.Status != nil {
		fields.Status = *params.Status
	}
	return fields
}

// validateSession repeats the schema's checks so a bad request gets a clear
// message instead of a generic one from the constraint.
func validateSession(fields sessionFields) error {
	if length := utf8.RuneCountInString(fields.Name); length < sessionNameMinLength || length > sessionNameMaxLength {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("name must be %d to %d characters",
			sessionNameMinLength, sessionNameMaxLength), nil)
	}
	if err := validateSessionType(fields.SessionType); err != nil {
		return err
	}
	if err := validateSessionYear(fields.SessionYear); err != nil {
		return err
	}
	if err := validateSessionStatus(fields.Status); err != nil {
		return err
	}
	if fields.EndsOn.Before(fields.StartsOn) {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, "ends_on must be on or after starts_on", nil)
	}
	return nil
}

func validateSessionType(sessionType SessionType) error {
	if !slices.Contains(sessionTypes, sessionType) {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, "session_type must be one of SPRING, SUMMER, FALL", nil)
	}
	return nil
}

func validateSessionStatus(status SessionStatus) error {
	if !slices.Contains(sessionStatuses, status) {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, "status must be one of DRAFT, IN_PROGRESS, COMPLETE, CANCELLED", nil)
	}
	return nil
}

func validateSessionYear(year int) error {
	if year < sessionMinSessionYear || year > sessionMaxSessionYear {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("session_year must be between %d and %d",
			sessionMinSessionYear, sessionMaxSessionYear), nil)
	}
	return nil
}
