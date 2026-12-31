package schedules

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

type Handler struct {
	handler.Handler
	service Service
}

func NewHandler(cfg *config.Config, service Service) Handler {
	return Handler{Handler: handler.Handler{Config: cfg}, service: service}
}

// extractUserID answers the request itself when there is no signed-in user.
func (h *Handler) extractUserID(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID, ok := h.ExtractUserIDFromContext(r.Context())
	if !ok {
		h.ReturnWithError(w, r, handler.Error(handler.CodeNoUserInContext, errors.New("schedules: no user id in context")))
	}
	return userID, ok
}

// @Summary		List a session's schedules
// @Description	Every division of the session by name, with its schedule state and how many blocking issues and warnings it has. `NONE`: not scheduled yet.
// @Tags			schedules
// @Produce		json
// @Param			id	path		string	true	"session id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[[]schedules.SessionScheduleResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/sessions/{id}/schedules [get]
func (h *Handler) ListSessionSchedules(w http.ResponseWriter, r *http.Request) {
	sessionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	details, err := h.service.ListSessionSchedules(r.Context(), sessionID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]SessionScheduleResponse, 0, len(details))
	for _, detail := range details {
		items = append(items, newSessionScheduleResponse(detail))
	}
	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]SessionScheduleResponse]{Data: items})
}

// @Summary		Get a division's schedule
// @Description	For admins: drafts included. `issues` are worked out on every read, blocking ones first; a `BLOCKING` one stops publishing. A division that is not scheduled answers state `NONE` with empty lists. Send `version` back with the next write.
// @Tags			schedules
// @Produce		json
// @Param			id	path		string	true	"division id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[schedules.DivisionScheduleResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/divisions/{id}/schedule [get]
func (h *Handler) GetScheduleByDivisionID(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	detail, err := h.service.GetScheduleByDivisionID(r.Context(), divisionID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionScheduleResponse]{Data: newDivisionScheduleResponse(*detail)})
}

// @Summary		Generate a division's draft schedule
// @Description	Replaces the whole draft, manual edits included. `version` is null for a first draft and required after that. The same inputs and `seed` give the same schedule; send another `seed` to try another. Needs the division's `play_day` and `start_time` and at least 2 active teams; `first_play_date` must fall on `play_day`, inside the session and not on a no-play night. Players never see a draft.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id		path		string								true	"division id (uuid)"
// @Param			body	body		schedules.GenerateScheduleRequest	true	"request body"
// @Success		200		{object}	handler.SuccessResponse[schedules.DivisionScheduleResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (an input, or too many nights for the session)"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (already published) | 409016 SCHEDULE_VERSION_STALE"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule [put]
func (h *Handler) GenerateSchedule(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	var body GenerateScheduleRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	detail, err := h.service.GenerateSchedule(r.Context(), divisionID, GenerateScheduleServiceParams(body))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionScheduleResponse]{Data: newDivisionScheduleResponse(*detail)})
}

// @Summary		Discard a division's draft schedule
// @Description	Removes the draft's matches and byes: the division is not scheduled any more. A published schedule can't be removed.
// @Tags			schedules
// @Produce		json
// @Param			id		path	string	true	"division id (uuid)"
// @Param			version	query	int		true	"version of the draft"
// @Success		204		"deleted"
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (already published) | 409016 SCHEDULE_VERSION_STALE"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule [delete]
func (h *Handler) DeleteDraftSchedule(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	version, err := strconv.ParseInt(r.URL.Query().Get("version"), 10, 32)
	if err != nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "version must be the draft's version", err))
		return
	}

	if err := h.service.DeleteDraftSchedule(r.Context(), divisionID, int32(version)); err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusNoContent, nil)
}

// @Summary		Publish a division's schedule
// @Description	Checks the draft again, then turns its matches and byes into the season in one transaction. Refused while a blocking issue exists; warnings don't stop it. A published schedule can't go back to a draft.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id		path		string								true	"division id (uuid)"
// @Param			body	body		schedules.PublishScheduleRequest	true	"request body"
// @Success		200		{object}	handler.SuccessResponse[schedules.DivisionScheduleResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (already published) | 409016 SCHEDULE_VERSION_STALE | 409017 SCHEDULE_HAS_ISSUES"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule/publish [put]
func (h *Handler) PublishSchedule(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	userID, ok := h.extractUserID(w, r)
	if !ok {
		return
	}
	var body PublishScheduleRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	detail, err := h.service.PublishSchedule(r.Context(), userID, divisionID, body.Version)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionScheduleResponse]{Data: newDivisionScheduleResponse(*detail)})
}
