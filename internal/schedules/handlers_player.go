package schedules

import (
	"net/http"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// @Summary		Get my schedule
// @Description	The caller's teams in the active session, their next match (today or later; one in progress first) and what each team does within 7 days from today. `session` is null when none is active; `teams` is empty when the account has no player or team.
// @Tags			schedules
// @Produce		json
// @Success		200	{object}	handler.SuccessResponse[schedules.PlayerScheduleResponse]
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Router			/me/schedule [get]
func (h *Handler) GetPlayerSchedule(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.extractUserID(w, r)
	if !ok {
		return
	}

	schedule, err := h.service.GetPlayerSchedule(r.Context(), userID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[PlayerScheduleResponse]{Data: newPlayerScheduleResponse(*schedule)})
}

// @Summary		Get a division's published season
// @Description	The whole season: weeks, no-play nights, matches and byes. `is_published` false has empty lists. `current_week_no` is the first week dated today or later, else the last. A match moved to another date stays in its week. Points are null until the result is published.
// @Tags			schedules
// @Produce		json
// @Param			id	path		string	true	"division id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[schedules.DivisionSeasonResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/divisions/{id}/team-matches [get]
func (h *Handler) GetDivisionSeason(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	season, err := h.service.GetDivisionSeason(r.Context(), divisionID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionSeasonResponse]{Data: newDivisionSeasonResponse(*season)})
}
