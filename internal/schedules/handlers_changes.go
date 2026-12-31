package schedules

import (
	"net/http"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// @Summary		Add a match or a bye
// @Description	In a draft anything goes; the issues show what it breaks. In a published schedule both teams must be free that week or on a bye, which the match replaces, and the make-up rules apply when the date isn't the week's night. A bye is refused when the week has one already.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id		path		string							true	"division id (uuid)"
// @Param			body	body		schedules.CreateMatchRequest	true	"request body"
// @Success		201		{object}	handler.SuccessResponse[schedules.DivisionScheduleResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND (division or schedule)"
// @Failure		409		{object}	handler.ErrorResponse	"409016 SCHEDULE_VERSION_STALE | 409020 SCHEDULE_REASON_REQUIRED | 409021 SCHEDULE_TEAM_CLASH | 409022 SCHEDULE_REBUILD_REQUIRED"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule/matches [post]
func (h *Handler) CreateMatch(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	userID, ok := h.extractUserID(w, r)
	if !ok {
		return
	}
	var body CreateMatchRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	detail, err := h.service.CreateMatch(r.Context(), userID, divisionID, CreateMatchServiceParams(body))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusCreated, handler.SuccessResponse[DivisionScheduleResponse]{Data: newDivisionScheduleResponse(*detail)})
}

// @Summary		Change a match
// @Description	Changes the date, time, venue or a team; `week_no` never changes. A new home team brings its venue unless `venue_id` is sent. In a published schedule only a `SCHEDULED` match can change, a new team swaps places with the one it replaces, and a broken make-up rule needs a `reason`, which is logged. Check first with `POST …/checks`.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id			path		string							true	"division id (uuid)"
// @Param			match_id	path		string							true	"team match id (uuid)"
// @Param			body		body		schedules.UpdateMatchRequest	true	"request body"
// @Success		200			{object}	handler.SuccessResponse[schedules.DivisionScheduleResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (division, schedule or match)"
// @Failure		409			{object}	handler.ErrorResponse	"409016 SCHEDULE_VERSION_STALE | 409018 SCHEDULE_MATCH_LOCKED | 409020 SCHEDULE_REASON_REQUIRED | 409021 SCHEDULE_TEAM_CLASH"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule/matches/{match_id} [patch]
func (h *Handler) UpdateMatchByID(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	matchID, err := handler.ParsePathUUID(r, "match_id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	userID, ok := h.extractUserID(w, r)
	if !ok {
		return
	}
	var body UpdateMatchRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	detail, err := h.service.UpdateMatchByID(r.Context(), userID, divisionID, matchID, UpdateMatchServiceParams(body))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionScheduleResponse]{Data: newDivisionScheduleResponse(*detail)})
}

// @Summary		Delete a match
// @Description	A published match needs a `reason`, and its teams show as `TEAM_MISSING` until each has a match or a bye. A published bye can't be deleted; adding a match replaces it.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id			path		string							true	"division id (uuid)"
// @Param			match_id	path		string							true	"team match id (uuid)"
// @Param			body		body		schedules.DeleteMatchRequest	true	"request body"
// @Success		200			{object}	handler.SuccessResponse[schedules.DivisionScheduleResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (division, schedule or match)"
// @Failure		409			{object}	handler.ErrorResponse	"409016 SCHEDULE_VERSION_STALE | 409018 SCHEDULE_MATCH_LOCKED | 409020 SCHEDULE_REASON_REQUIRED"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule/matches/{match_id} [delete]
func (h *Handler) DeleteMatchByID(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	matchID, err := handler.ParsePathUUID(r, "match_id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	userID, ok := h.extractUserID(w, r)
	if !ok {
		return
	}
	var body DeleteMatchRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	detail, err := h.service.DeleteMatchByID(r.Context(), userID, divisionID, matchID, body.Version, body.Reason)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionScheduleResponse]{Data: newDivisionScheduleResponse(*detail)})
}

// @Summary		Check a change to a match
// @Description	Takes the body of `PATCH …/matches/{match_id}` and saves nothing. `blocks` would refuse it; `warnings` need a reason. Both are empty for a draft.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id			path		string							true	"division id (uuid)"
// @Param			match_id	path		string							true	"team match id (uuid)"
// @Param			body		body		schedules.UpdateMatchRequest	true	"request body"
// @Success		200			{object}	handler.SuccessResponse[schedules.MatchChecksResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (division, schedule or match)"
// @Failure		409			{object}	handler.ErrorResponse	"409016 SCHEDULE_VERSION_STALE | 409018 SCHEDULE_MATCH_LOCKED"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule/matches/{match_id}/checks [post]
func (h *Handler) CheckMatchUpdate(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	matchID, err := handler.ParsePathUUID(r, "match_id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	var body UpdateMatchRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	checks, location, err := h.service.CheckMatchUpdate(r.Context(), divisionID, matchID, UpdateMatchServiceParams(body))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[MatchChecksResponse]{Data: newMatchChecksResponse(*checks, location)})
}

// @Summary		Preview a change to the season
// @Description	Works out a rebuild, or a team leaving, joining or changing venue, and saves nothing. Weeks are kept up to the last one that has a started match or a date of today or earlier. `BYES` is refused when a week would have two, `FILL_BYES` when a later week has none (409022): use `REBUILD`.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id		path		string									true	"division id (uuid)"
// @Param			body	body		schedules.PreviewSeasonChangeRequest	true	"request body"
// @Success		200		{object}	handler.SuccessResponse[schedules.SeasonChangePreviewResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND (division or schedule)"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (still a draft) | 409016 SCHEDULE_VERSION_STALE | 409022 SCHEDULE_REBUILD_REQUIRED"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule/change-previews [post]
func (h *Handler) PreviewSeasonChange(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	var body PreviewSeasonChangeRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	preview, err := h.service.PreviewSeasonChange(r.Context(), divisionID, body.Version, newSeasonChange(body.Change))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[SeasonChangePreviewResponse]{Data: newSeasonChangePreviewResponse(*preview)})
}

// @Summary		Apply a previewed change to the season
// @Description	Send the previewed `change` with its `preview_hash`. It is worked out again, and refused when the result differs, as when a night started meanwhile (409019), or when a kept make-up falls on a team's new night (409021). A leaving team becomes `INACTIVE`. The change is logged.
// @Tags			schedules
// @Accept			json
// @Produce		json
// @Param			id		path		string								true	"division id (uuid)"
// @Param			body	body		schedules.ApplySeasonChangeRequest	true	"request body"
// @Success		200		{object}	handler.SuccessResponse[schedules.DivisionScheduleResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND (division or schedule)"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (still a draft) | 409016 SCHEDULE_VERSION_STALE | 409019 SCHEDULE_PREVIEW_STALE | 409021 SCHEDULE_TEAM_CLASH | 409022 SCHEDULE_REBUILD_REQUIRED"
// @Security		CSRFToken
// @Router			/divisions/{id}/schedule/changes [post]
func (h *Handler) ApplySeasonChange(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	userID, ok := h.extractUserID(w, r)
	if !ok {
		return
	}
	var body ApplySeasonChangeRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	detail, err := h.service.ApplySeasonChange(r.Context(), userID, divisionID, ApplySeasonChangeServiceParams{
		Version:     body.Version,
		Change:      newSeasonChange(body.Change),
		PreviewHash: body.PreviewHash,
		Reason:      body.Reason,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionScheduleResponse]{Data: newDivisionScheduleResponse(*detail)})
}

// @Summary		List what changed in a published schedule
// @Description	Newest first: who, when, what, why, and the warnings that were overridden.
// @Tags			schedules
// @Produce		json
// @Param			id		path		string	true	"division id (uuid)"
// @Param			limit	query		int		false	"page size, 1 to 200"	default(10)
// @Param			cursor	query		string	false	"next_cursor of the previous page"
// @Success		200		{object}	handler.SuccessResponse[[]schedules.ScheduleChangeResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/divisions/{id}/schedule/changes [get]
func (h *Handler) ListScheduleChanges(w http.ResponseWriter, r *http.Request) {
	divisionID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	query := r.URL.Query()
	limit, err := model.ParseLimit(query.Get("limit"))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	page, err := h.service.ListScheduleChangesByDivisionID(r.Context(), ListScheduleChangesServiceParams{
		DivisionID: divisionID,
		Page:       model.CursorParams{Limit: limit, Cursor: query.Get("cursor")},
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]ScheduleChangeResponse, 0, len(page.Items))
	for _, change := range page.Items {
		items = append(items, newScheduleChangeResponse(change))
	}
	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]ScheduleChangeResponse]{
		Data:     items,
		Metadata: handler.NewPageMetadata(len(items), page.Total, page.NextCursor),
	})
}
