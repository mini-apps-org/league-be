package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
)

// ErrorCode is a 6-digit number: the first three digits are the HTTP status the
// error is served with, the last three are the case within that status. So 403002
// is "the second distinct 403". The frontend switches on these values, so a
// code may be added but never reassigned to a different meaning.
//
// This block is the whole registry for the repo. Allocate a new code by taking
// the next free number for its status; never renumber one that has shipped.
type ErrorCode int64

const (
	// 400 — the request itself is malformed.
	CodeValidationFailed ErrorCode = 400001

	// 401 — the caller is not identified.
	CodeNoSession       ErrorCode = 401001
	CodeSessionInvalid  ErrorCode = 401002
	CodeNoUserInContext ErrorCode = 401003

	// 403 — identified, but the request is refused.
	CodeCSRFCookieMissing ErrorCode = 403001
	CodeCSRFTokenMismatch ErrorCode = 403002
	// CodePermissionDenied: the caller's roles lack the route's permission.
	// Distinct from the CSRF 403s, which mean "reload the page".
	CodePermissionDenied ErrorCode = 403005

	// 404
	CodeNotFound ErrorCode = 404001

	// 409
	CodeConflict ErrorCode = 409001
	// The scorekeeper lock and take-over of a player match (internal/matches, Part 4).
	CodeScorekeeperHeld         ErrorCode = 409002
	CodeScorekeeperNotHeld      ErrorCode = 409003
	CodeScorekeeperVersionStale ErrorCode = 409004
	CodeTakeoverPending         ErrorCode = 409005
	CodeTakeoverNotPending      ErrorCode = 409006
	// Put-up, results and the play day's loop (internal/matches).
	CodePutUpLockHeld         ErrorCode = 409007
	CodePutUpLockNotHeld      ErrorCode = 409008
	CodeSkillLevelCapExceeded ErrorCode = 409010
	CodePlayerAlreadyPlayed   ErrorCode = 409011
	CodeSubmissionLocked      ErrorCode = 409012
	CodeForfeitNotAllowed     ErrorCode = 409013
	CodePlayerMatchHasResult  ErrorCode = 409014
	CodeReplayNotAgreed       ErrorCode = 409015
	// Generating, publishing and changing a division's schedule (internal/schedules).
	CodeScheduleVersionStale    ErrorCode = 409016
	CodeScheduleHasIssues       ErrorCode = 409017
	CodeScheduleMatchLocked     ErrorCode = 409018
	CodeSchedulePreviewStale    ErrorCode = 409019
	CodeScheduleReasonRequired  ErrorCode = 409020
	CodeScheduleTeamClash       ErrorCode = 409021
	CodeScheduleRebuildRequired ErrorCode = 409022
	CodeScheduleIsPublished     ErrorCode = 409023
	// Starting a play day before its date (internal/matches).
	CodeTeamMatchTooEarly ErrorCode = 409024

	// 5xx
	CodeInternal ErrorCode = 500001
)

// errorDetail is the two texts every code carries. reason is for us: a stable
// slug that goes to the log and to the API docs, naming the exact failure.
// message is for the browser, so it must never name an internal cause.
type errorDetail struct {
	reason  string
	message string
}

var errorDetails = map[ErrorCode]errorDetail{
	CodeValidationFailed: {"VALIDATION_FAILED", "Some of the submitted data is invalid."},

	CodeNoSession:       {"SESSION_COOKIE_ABSENT", "Your session has expired. Please sign in again."},
	CodeSessionInvalid:  {"SESSION_INVALID", "Your session has expired. Please sign in again."},
	CodeNoUserInContext: {"USER_NOT_IN_CONTEXT", "Your session has expired. Please sign in again."},

	CodeCSRFCookieMissing: {"CSRF_COOKIE_ABSENT", "That request could not be completed. Reload the page and try again."},
	CodeCSRFTokenMismatch: {"CSRF_TOKEN_MISMATCH", "That request could not be completed. Reload the page and try again."},
	CodePermissionDenied:  {"PERMISSION_DENIED", "You do not have permission to do that."},

	CodeNotFound: {"NOT_FOUND", "That item no longer exists."},

	CodeConflict:                {"CONFLICT", "That change conflicts with something that already exists."},
	CodeScorekeeperHeld:         {"SCOREKEEPER_HELD", "A teammate is already scoring this match."},
	CodeScorekeeperNotHeld:      {"SCOREKEEPER_NOT_HELD", "Nobody is scoring this match yet."},
	CodeScorekeeperVersionStale: {"SCOREKEEPER_VERSION_STALE", "Another phone took over scoring this match."},
	CodeTakeoverPending:         {"TAKEOVER_PENDING", "A teammate has already asked to take over this match."},
	CodeTakeoverNotPending:      {"TAKEOVER_NOT_PENDING", "That take-over request has already ended."},
	CodePutUpLockHeld:           {"PUT_UP_LOCK_HELD", "Someone else is putting up right now."},
	CodePutUpLockNotHeld:        {"PUT_UP_LOCK_NOT_HELD", "Your put-up lock ran out. Start put-up again."},
	CodeSkillLevelCapExceeded:   {"SKILL_LEVEL_CAP_EXCEEDED", "That player would take the team past the skill level cap."},
	CodePlayerAlreadyPlayed:     {"PLAYER_ALREADY_PLAYED", "That player already played this play day, and the team still has a player who has not."},
	CodeSubmissionLocked:        {"SUBMISSION_LOCKED", "Your team's results are locked and can no longer change."},
	CodeForfeitNotAllowed:       {"FORFEIT_NOT_ALLOWED", "The team still has a player who can play this match."},
	CodePlayerMatchHasResult:    {"PLAYER_MATCH_HAS_RESULT", "A result for this match has already been sent, so it can't be reset."},
	CodeReplayNotAgreed:         {"REPLAY_NOT_AGREED", "A player who already played must agree before playing again."},
	CodeScheduleVersionStale:    {"SCHEDULE_VERSION_STALE", "Someone else changed this schedule. Reload it and try again."},
	CodeScheduleHasIssues:       {"SCHEDULE_HAS_ISSUES", "The schedule has issues that must be fixed before publishing."},
	CodeScheduleMatchLocked:     {"SCHEDULE_MATCH_LOCKED", "That match has started, so it can no longer change."},
	CodeSchedulePreviewStale:    {"SCHEDULE_PREVIEW_STALE", "The schedule changed since the preview. Preview it again."},
	CodeScheduleReasonRequired:  {"SCHEDULE_REASON_REQUIRED", "That change breaks a scheduling rule, so it needs a reason."},
	CodeScheduleTeamClash:       {"SCHEDULE_TEAM_CLASH", "One of the teams already plays on that date."},
	CodeScheduleRebuildRequired: {"SCHEDULE_REBUILD_REQUIRED", "That change needs the later weeks to be rebuilt."},
	CodeScheduleIsPublished:     {"SCHEDULE_IS_PUBLISHED", "The schedule is published. Make that change on the schedule page."},
	CodeTeamMatchTooEarly:       {"TEAM_MATCH_TOO_EARLY", "This match can't start before its date."},

	CodeInternal: {"INTERNAL", "Something went wrong. Please try again."},
}

// detailFor never returns a zero value: an unregistered code would otherwise
// serve an empty message to the client.
func detailFor(code ErrorCode) errorDetail {
	if detail, ok := errorDetails[code]; ok {
		return detail
	}
	return errorDetails[CodeInternal]
}

func messageFor(code ErrorCode) string {
	return detailFor(code).message
}

func reasonFor(code ErrorCode) string {
	return detailFor(code).reason
}

// Status reads the HTTP status off the code's first three digits. A code that
// is not 6 digits, or whose prefix is not a 4xx or 5xx status, is served as 500 —
// the safe direction for a code nobody registered.
func (c ErrorCode) Status() int {
	if c < 400000 || c > 599999 {
		return http.StatusInternalServerError
	}
	return int(c / 1000)
}

// APIError is an error that knows how it should be served. Err is logged, never
// serialized, hence no json tags: the wire shape is ErrorResponse's job.
type APIError struct {
	Code    ErrorCode
	Message string
	Err     error
}

func (e *APIError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%d %s: %s: %v", e.Code, reasonFor(e.Code), e.Message, e.Err)
	}
	return fmt.Sprintf("%d %s: %s", e.Code, reasonFor(e.Code), e.Message)
}

func (e *APIError) Status() int {
	return e.Code.Status()
}

// ErrorResponse is the wire format for every failed request: {"error":{...}}.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

type ErrorBody struct {
	Code    ErrorCode `json:"code" example:"404001"`
	Message string    `json:"message" example:"That item no longer exists."`
}

// Error builds an APIError with the code's default message, keeping cause for
// the log.
func Error(code ErrorCode, cause error) *APIError {
	return &APIError{
		Code:    code,
		Message: messageFor(code),
		Err:     cause,
	}
}

// ErrorWithMessage overrides the default text; never to surface an internal detail.
func ErrorWithMessage(code ErrorCode, message string, cause error) *APIError {
	return &APIError{Code: code, Message: message, Err: cause}
}

// ReturnWithError serves err as the ErrorResponse envelope. Anything that is not
// an *APIError becomes 500001, so an unclassified failure cannot leak its text.
func (h *Handler) ReturnWithError(w http.ResponseWriter, r *http.Request, err error) {
	apiErr := AsAPIError(err)
	status := apiErr.Status()

	// Below 500 is the caller's mistake, not ours. A 404 or a missing CSRF token
	// logged at error level makes a healthy service look like it is on fire.
	level := slog.LevelError
	if status < http.StatusInternalServerError {
		level = slog.LevelWarn
	}

	h.log().LogAttrs(r.Context(), level, "request failed",
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.Int("status", status),
		slog.Int64("code", int64(apiErr.Code)),
		slog.String("reason", reasonFor(apiErr.Code)),
		slog.Any("err", apiErr.Err),
	)

	h.ReturnWithJSON(w, status, ErrorResponse{
		Error: ErrorBody{Code: apiErr.Code, Message: apiErr.Message},
	})
}

// AsAPIError resolves any error to the APIError it should be served as.
func AsAPIError(err error) *APIError {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr
	}
	return Error(CodeInternal, err)
}

// ConstraintError returns the sentinel constraintErrors gives for the constraint err
// violated, or nil when err is not a Postgres violation of a constraint in the table. Each
// feature keys its table by the constraint names in db/migrations: one SQLSTATE covers
// several constraints, so the code alone cannot tell them apart.
func ConstraintError(err error, constraintErrors map[string]error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return nil
	}
	return constraintErrors[pgErr.ConstraintName]
}
