package players

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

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

// @Summary		List players
// @Description	Live players with their active teams this session. Paged: `limit` rows per page (default 10). Pass `metadata.next_cursor` back as `cursor` for the next page, with the same filters and sort; it is null on the last page. `metadata.total` is sent on the first page only.
// @Tags			players
// @Produce		json
// @Param			q			query		string	false	"search: full_name contains this, or member_id starts with it"
// @Param			skill_level	query		int		false	"only this skill level, 2-7"
// @Param			is_paid		query		bool	false	"only paid (true) or unpaid (false) players"
// @Param			status		query		string	false	"only this status"	Enums(ACTIVE, INACTIVE)
// @Param			team_id		query		string	false	"only players on this team's active roster (uuid)"
// @Param			free_agent	query		bool	false	"true: only players on no active team this session"
// @Param			free_on		query		int		false	"only players with no active team this session playing on this ISO weekday, 1 (Monday) to 7 (Sunday)"
// @Param			sort		query		string	false	"sort field, - prefix for descending (default full_name)"	Enums(full_name, -full_name, skill_level, -skill_level, member_id, -member_id, created_at, -created_at)
// @Param			limit		query		int		false	"rows per page, 1-200 (default 10)"
// @Param			cursor		query		string	false	"metadata.next_cursor of the previous page"
// @Success		200			{object}	handler.SuccessResponse[[]players.PlayerResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Router			/players [get]
func (h *Handler) ListPlayers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	sort, err := model.ParseSort(query.Get("sort"), playerSortFields, PlayerSortByFullName)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	limit, err := model.ParseLimit(query.Get("limit"))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	skillLevel, err := parseQueryInt16(query.Get("skill_level"), "skill_level")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	freeOn, err := parseQueryInt16(query.Get("free_on"), "free_on")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	isPaid, err := parseQueryBool(query.Get("is_paid"), "is_paid")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	freeAgent, err := parseQueryBool(query.Get("free_agent"), "free_agent")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	page, err := h.service.ListPlayers(r.Context(), ListPlayersServiceParams{
		Query:      query.Get("q"),
		SkillLevel: skillLevel,
		IsPaid:     isPaid,
		Status:     query.Get("status"),
		TeamID:     query.Get("team_id"),
		FreeAgent:  freeAgent != nil && *freeAgent,
		FreeOn:     freeOn,
		Sort:       sort,
		Page:       model.CursorParams{Limit: limit, Cursor: query.Get("cursor")},
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]PlayerResponse, 0, len(page.Items))
	for _, player := range page.Items {
		items = append(items, newPlayerResponse(player))
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]PlayerResponse]{
		Data:     items,
		Metadata: handler.NewPageMetadata(len(items), page.Total, page.NextCursor),
	})
}

// @Summary		Players summary
// @Description	The counts above the players list, over every live player regardless of filters: total, unpaid, free agents (no active team this session) and players on two or more active teams this session.
// @Tags			players
// @Produce		json
// @Success		200	{object}	handler.SuccessResponse[players.PlayersSummaryResponse]
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Router			/players/summary [get]
func (h *Handler) GetPlayersSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := h.service.GetPlayersSummary(r.Context())
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[PlayersSummaryResponse]{Data: newPlayersSummaryResponse(*summary)})
}

// @Summary		Create a player
// @Description	`member_id` is generated on save: YYMM then the 4-digit order of sign-up that month. `status` defaults to ACTIVE.
// @Tags			players
// @Accept			json
// @Produce		json
// @Param			body	body		players.CreatePlayerRequest	true	"player to create"
// @Success		201		{object}	handler.SuccessResponse[players.PlayerResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (no member ids left this month)"
// @Security		CSRFToken
// @Router			/players [post]
func (h *Handler) CreatePlayer(w http.ResponseWriter, r *http.Request) {
	var body CreatePlayerRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	player, err := h.service.CreatePlayer(r.Context(), CreatePlayerServiceParams{ //nolint:staticcheck // S1016: explicit mapping keeps the JSON and service types independent
		FullName:   body.FullName,
		SkillLevel: body.SkillLevel,
		IsPaid:     body.IsPaid,
		Status:     body.Status,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusCreated, handler.SuccessResponse[PlayerResponse]{Data: newPlayerResponse(*player)})
}

// @Summary		Get a player
// @Description	The player with their active teams and stats this session.
// @Tags			players
// @Produce		json
// @Param			id	path		string	true	"player id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[players.PlayerProfileResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/players/{id} [get]
func (h *Handler) GetPlayerByID(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	profile, err := h.service.GetPlayerByID(r.Context(), id)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[PlayerProfileResponse]{Data: newPlayerProfileResponse(*profile)})
}

// @Summary		List a player's past teams
// @Description	Closed roster entries (left, removed or transferred), newest first. Paged like the players list.
// @Tags			players
// @Produce		json
// @Param			id		path		string	true	"player id (uuid)"
// @Param			limit	query		int		false	"rows per page, 1-200 (default 10)"
// @Param			cursor	query		string	false	"metadata.next_cursor of the previous page"
// @Success		200		{object}	handler.SuccessResponse[[]players.PlayerPastTeamResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/players/{id}/history [get]
func (h *Handler) ListPlayerPastTeams(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	limit, err := model.ParseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	page, err := h.service.ListPlayerPastTeams(r.Context(), id, model.CursorParams{Limit: limit, Cursor: r.URL.Query().Get("cursor")})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]PlayerPastTeamResponse, 0, len(page.Items))
	for _, pastTeam := range page.Items {
		items = append(items, newPlayerPastTeamResponse(pastTeam))
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]PlayerPastTeamResponse]{
		Data:     items,
		Metadata: handler.NewPageMetadata(len(items), nil, page.NextCursor),
	})
}

// @Summary		Update a player
// @Description	Partial update: an absent field is left unchanged. A new `skill_level` writes a skill_level_history row with the optional `skill_level_reason`; `skill_level_reason` without `skill_level` is a 400. `member_id` cannot be changed.
// @Tags			players
// @Accept			json
// @Produce		json
// @Param			id		path		string						true	"player id (uuid)"
// @Param			body	body		players.UpdatePlayerRequest	true	"fields to change"
// @Success		200		{object}	handler.SuccessResponse[players.PlayerResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Security		CSRFToken
// @Router			/players/{id} [patch]
func (h *Handler) UpdatePlayerByID(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	actorUserID, err := h.actorUserID(r)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	var body UpdatePlayerRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	player, err := h.service.UpdatePlayerByID(r.Context(), id, UpdatePlayerServiceParams{
		FullName:         body.FullName,
		SkillLevel:       body.SkillLevel,
		SkillLevelReason: body.SkillLevelReason,
		IsPaid:           body.IsPaid,
		Status:           body.Status,
		ChangedBy:        actorUserID,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[PlayerResponse]{Data: newPlayerResponse(*player)})
}

// @Summary		Delete a player
// @Description	Soft delete: the player is hidden and taken off every team. Their active roster entries close, each logged as REMOVED (which unconfirms a confirmed roster), and a team they captain loses its captain. Their member_id stays taken.
// @Tags			players
// @Produce		json
// @Param			id	path	string	true	"player id (uuid)"
// @Success		204	"deleted"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Security		CSRFToken
// @Router			/players/{id} [delete]
func (h *Handler) DeletePlayerByID(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	actorUserID, err := h.actorUserID(r)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	if err := h.service.DeletePlayerByID(r.Context(), id, actorUserID); err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusNoContent, nil)
}

// @Summary		Permanently delete a player
// @Description	Only a player already deleted with DELETE /players/{id} who left no history: any roster entry, roster event, skill level change, match or stats row keeps them (409). Their member_id is never reused. Cannot be undone.
// @Tags			players
// @Produce		json
// @Param			id	path	string	true	"player id (uuid)"
// @Success		204	"permanently deleted"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409	{object}	handler.ErrorResponse	"409001 CONFLICT (not deleted yet, or has history)"
// @Security		CSRFToken
// @Router			/players/{id}/permanent [delete]
func (h *Handler) PermanentDeletePlayerByID(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	if err := h.service.PermanentDeletePlayerByID(r.Context(), id); err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusNoContent, nil)
}

// actorUserID is the signed-in user RequireSession put in the context.
func (h *Handler) actorUserID(r *http.Request) (string, error) {
	userID, ok := h.ExtractUserIDFromContext(r.Context())
	if !ok {
		return "", handler.Error(handler.CodeNoUserInContext, errors.New("players: no user id in context"))
	}
	return userID, nil
}

// parseQueryInt16 reads an optional whole-number query parameter; absent is 0.
func parseQueryInt16(raw, name string) (int16, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(raw, 10, 16)
	if err != nil {
		return 0, handler.ErrorWithMessage(handler.CodeValidationFailed, name+" must be a whole number", err)
	}
	return int16(value), nil
}

// parseQueryBool reads an optional true/false query parameter; absent is nil.
func parseQueryBool(raw, name string) (*bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, name+" must be true or false", err)
	}
	return &value, nil
}
