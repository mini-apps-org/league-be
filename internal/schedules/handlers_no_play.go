package schedules

import (
	"net/http"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// @Summary		List a session's no-play dates
// @Description	The nights the whole session is closed, by date.
// @Tags			schedules
// @Produce		json
// @Param			id	path		string	true	"session id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[[]schedules.SessionNoPlayDateResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/sessions/{id}/no-play-dates [get]
func (h *Handler) ListSessionNoPlayDates(w http.ResponseWriter, r *http.Request) {
	sessionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	dates, err := h.service.ListSessionNoPlayDates(r.Context(), sessionID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]SessionNoPlayDateResponse]{Data: newSessionNoPlayDateResponses(dates)})
}

// @Summary		Replace a session's no-play dates
// @Description	Sends the whole list, at most 100 dates inside the session, each with a reason of up to 100 characters. No schedule moves: a draft must be regenerated and a published schedule rebuilt. `affected_divisions` are those that play on a date just added or removed.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id		path		string										true	"session id (uuid)"
// @Param			body	body		schedules.ReplaceSessionNoPlayDatesRequest	true	"request body"
// @Success		200		{object}	handler.SuccessResponse[schedules.ReplaceSessionNoPlayDatesResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Security		CSRFToken
// @Router			/sessions/{id}/no-play-dates [put]
func (h *Handler) ReplaceSessionNoPlayDates(w http.ResponseWriter, r *http.Request) {
	sessionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	userID, ok := h.extractUserID(w, r)
	if !ok {
		return
	}
	var body ReplaceSessionNoPlayDatesRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	params := make([]NoPlayDateServiceParams, 0, len(body.Dates))
	for _, date := range body.Dates {
		params = append(params, NoPlayDateServiceParams{PlayDate: date.PlayDate, Reason: date.Reason})
	}
	result, err := h.service.ReplaceSessionNoPlayDates(r.Context(), userID, sessionID, params)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[ReplaceSessionNoPlayDatesResponse]{Data: newReplaceSessionNoPlayDatesResponse(*result)})
}

// @Summary		List a division's no-play dates
// @Description	The session's dates on the division's `play_day`, merged with the division's own entries. `is_play_allowed` true: the division plays although the session is closed.
// @Tags			schedules
// @Produce		json
// @Param			id	path		string	true	"division id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[[]schedules.DivisionNoPlayDateResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/divisions/{id}/no-play-dates [get]
func (h *Handler) ListDivisionNoPlayDates(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	dates, err := h.service.ListDivisionNoPlayDates(r.Context(), divisionID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]DivisionNoPlayDateResponse]{Data: newDivisionNoPlayDateResponses(dates)})
}

// @Summary		Replace a division's own no-play dates
// @Description	Sends the division's own entries, not the session's dates: an extra closed night (with a reason), or a session date it plays on (`is_play_allowed` true). Answers the merged list. No schedule moves.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id		path		string										true	"division id (uuid)"
// @Param			body	body		schedules.ReplaceDivisionNoPlayDatesRequest	true	"request body"
// @Success		200		{object}	handler.SuccessResponse[[]schedules.DivisionNoPlayDateResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Security		CSRFToken
// @Router			/divisions/{id}/no-play-dates [put]
func (h *Handler) ReplaceDivisionNoPlayDates(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	userID, ok := h.extractUserID(w, r)
	if !ok {
		return
	}
	var body ReplaceDivisionNoPlayDatesRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	params := make([]NoPlayDateServiceParams, 0, len(body.Dates))
	for _, date := range body.Dates {
		params = append(params, NoPlayDateServiceParams(date))
	}
	dates, err := h.service.ReplaceDivisionNoPlayDates(r.Context(), userID, divisionID, params)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]DivisionNoPlayDateResponse]{Data: newDivisionNoPlayDateResponses(dates)})
}
