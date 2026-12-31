package divisions

import (
	"net/http"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

type Handler struct {
	handler.Handler
	service Service
}

func NewHandler(cfg *config.Config, service Service) Handler {
	return Handler{Handler: handler.Handler{Config: cfg}, service: service}
}

// @Summary		List divisions
// @Description	Paged by name: `limit` rows per page (default 10). Pass `metadata.next_cursor` back as `cursor` for the next page, with the same filters; it is null on the last page. Divisions of a deleted session are left out.
// @Tags			divisions
// @Produce		json
// @Param			session_id	query		string	false	"only divisions of this session (uuid)"
// @Param			limit		query		int		false	"rows per page, 1-200 (default 10)"
// @Param			cursor		query		string	false	"metadata.next_cursor of the previous page"
// @Success		200			{object}	handler.SuccessResponse[[]divisions.DivisionResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Router			/divisions [get]
func (h *Handler) ListDivisions(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	limit, err := model.ParseLimit(query.Get("limit"))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	page, err := h.service.ListDivisions(r.Context(), ListDivisionsServiceParams{
		SessionID: query.Get("session_id"),
		Page:      model.CursorParams{Limit: limit, Cursor: query.Get("cursor")},
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]DivisionResponse, 0, len(page.Items))
	for _, division := range page.Items {
		items = append(items, newDivisionResponse(division))
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]DivisionResponse]{
		Data:     items,
		Metadata: handler.NewPageMetadata(len(items), page.Total, page.NextCursor),
	})
}

// @Summary	Get a division
// @Tags		divisions
// @Produce	json
// @Param		id	path		string	true	"division id (uuid)"
// @Success	200	{object}	handler.SuccessResponse[divisions.DivisionResponse]
// @Failure	400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure	401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure	403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Failure	404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router		/divisions/{id} [get]
func (h *Handler) GetDivisionByID(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	division, err := h.service.GetDivisionByID(r.Context(), id)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionResponse]{Data: newDivisionResponse(*division)})
}

// @Summary		Create a division
// @Description	A division belongs to one session for good and starts `DRAFT`. `name` is unique within the session. `start_time` is league-local `HH:MM` and needs `play_day`; null `max_teams` sets no limit. `bye_points` starts at 8 (8-ball), 60 (9-ball) or null (10-ball).
// @Tags			divisions
// @Accept			json
// @Produce		json
// @Param			body	body		divisions.CreateDivisionRequest	true	"division to create"
// @Success		201		{object}	handler.SuccessResponse[divisions.DivisionResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (a field, min above max, or session_id matches no session)"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (name taken in the session)"
// @Security		CSRFToken
// @Router			/divisions [post]
func (h *Handler) CreateDivision(w http.ResponseWriter, r *http.Request) {
	var body CreateDivisionRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	division, err := h.service.CreateDivision(r.Context(), CreateDivisionServiceParams{ //nolint:staticcheck // S1016: explicit mapping keeps the JSON and service types independent
		SessionID:        body.SessionID,
		Name:             body.Name,
		Format:           DivisionFormat(body.Format),
		PlayDay:          body.PlayDay,
		StartTime:        body.StartTime,
		MaxTeams:         body.MaxTeams,
		RosterMinPlayers: body.RosterMinPlayers,
		RosterMaxPlayers: body.RosterMaxPlayers,
		SkillLevelCap:    body.SkillLevelCap,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusCreated, handler.SuccessResponse[DivisionResponse]{Data: newDivisionResponse(*division)})
}

// @Summary		Update a division
// @Description	Partial update: an absent field is left unchanged; `start_time`, `max_teams` and `bye_points` accept null to clear; a new `format` resets `bye_points` unless it is sent too. `play_day` and `start_time` are fixed while the schedule is published (409023). A new `play_day` takes effect from the next generated fixture. Refused when `max_teams` drops below `team_count`, when `format` changes after fixtures exist (400001), or when some of the division's players already play the new night in another division of the session (409001). Status changes are free between the four values.
// @Tags			divisions
// @Accept			json
// @Produce		json
// @Param			id		path		string							true	"division id (uuid)"
// @Param			body	body		divisions.UpdateDivisionRequest	true	"fields to change"
// @Success		200		{object}	handler.SuccessResponse[divisions.DivisionResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (name taken in the session, or a same-night clash) | 409023 SCHEDULE_IS_PUBLISHED"
// @Security		CSRFToken
// @Router			/divisions/{id} [patch]
func (h *Handler) UpdateDivisionByID(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	var body UpdateDivisionRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	division, err := h.service.UpdateDivisionByID(r.Context(), id, UpdateDivisionServiceParams{ //nolint:staticcheck // S1016: explicit mapping keeps the JSON and service types independent
		Name:             body.Name,
		Format:           (*DivisionFormat)(body.Format),
		PlayDay:          body.PlayDay,
		StartTime:        body.StartTime,
		MaxTeams:         body.MaxTeams,
		RosterMinPlayers: body.RosterMinPlayers,
		RosterMaxPlayers: body.RosterMaxPlayers,
		SkillLevelCap:    body.SkillLevelCap,
		Status:           (*DivisionStatus)(body.Status),
		ByePoints:        body.ByePoints,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[DivisionResponse]{Data: newDivisionResponse(*division)})
}

// @Summary		Soft-delete several divisions
// @Description	Best effort, in one transaction: every live division in `ids` with no live team is hidden from every read; its deleted teams, fixtures and stats are kept. A division that cannot be deleted is listed in `failed` (404001 missing or already deleted, 409001 it still has teams); the others are still deleted. Always 200 once the request itself is valid. 1-100 ids; repeats are ignored.
// @Tags			divisions
// @Accept			json
// @Produce		json
// @Param			body	body		divisions.BulkDeleteDivisionsRequest	true	"divisions to soft-delete"
// @Success		200		{object}	handler.SuccessResponse[divisions.BulkDeleteDivisionsResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (no ids, more than 100, or one is not a uuid)"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Security		CSRFToken
// @Router			/divisions [delete]
func (h *Handler) BulkSoftDeleteDivisions(w http.ResponseWriter, r *http.Request) {
	var body BulkDeleteDivisionsRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	result, err := h.service.BulkSoftDeleteDivisions(r.Context(), body.IDs)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[BulkDeleteDivisionsResponse]{Data: newBulkDeleteDivisionsResponse(*result)})
}

// @Summary		Permanently delete several divisions
// @Description	Best effort, in one transaction: every soft-deleted division in `ids` with no live team, published fixture or player stats is removed, with its schedule and drafts, its deleted teams, their rosters and roster log. Match results are never removed. A division that cannot be deleted is listed in `failed` (404001 missing, 409001 not soft-deleted yet, still has teams, or has matches or stats); the others are still deleted. Always 200 once the request itself is valid. 1-100 ids; repeats are ignored. Cannot be undone.
// @Tags			divisions
// @Accept			json
// @Produce		json
// @Param			body	body		divisions.BulkDeleteDivisionsRequest	true	"soft-deleted divisions to remove"
// @Success		200		{object}	handler.SuccessResponse[divisions.BulkDeleteDivisionsResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (no ids, more than 100, or one is not a uuid)"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (a team, fixture or stats row was written into one of the divisions mid-delete; nothing was deleted)"
// @Security		CSRFToken
// @Router			/divisions/permanent [delete]
func (h *Handler) BulkPermanentDeleteDivisions(w http.ResponseWriter, r *http.Request) {
	var body BulkDeleteDivisionsRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	result, err := h.service.BulkPermanentDeleteDivisions(r.Context(), body.IDs)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[BulkDeleteDivisionsResponse]{Data: newBulkDeleteDivisionsResponse(*result)})
}
