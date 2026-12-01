package roster

import (
	"errors"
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

// @Summary		List a team's roster in a division
// @Description	Active players with their division stats (0 before the first match). Paged: pass `metadata.next_cursor` back as `cursor` with the same search and sort; `metadata.total` comes on the first page only.
// @Tags			rosters
// @Produce		json
// @Param			id			path		string	true	"team id (uuid)"
// @Param			division_id	query		string	true	"division id (uuid)"
// @Param			q			query		string	false	"search: full_name or member_id contains this, case-insensitive"
// @Param			sort		query		string	false	"sort field, - prefix for descending (default full_name)"	Enums(full_name, -full_name, member_id, -member_id, skill_level, -skill_level, matches_played, -matches_played, matches_won, -matches_won, total_points, -total_points, joined_at, -joined_at)
// @Param			limit		query		int		false	"rows per page, 1-200 (default 10)"
// @Param			cursor		query		string	false	"metadata.next_cursor of the previous page"
// @Success		200			{object}	handler.SuccessResponse[[]roster.RosterPlayerResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team has not entered the division)"
// @Router			/teams-roster/{id} [get]
func (h *Handler) ListRosterPlayersByTeamID(w http.ResponseWriter, r *http.Request) {
	teamID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	query := r.URL.Query()

	sort, err := model.ParseSort(query.Get("sort"), rosterSortFields, RosterSortByFullName)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	limit, err := model.ParseLimit(query.Get("limit"))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	page, err := h.service.ListRosterPlayersByTeamID(r.Context(), ListRosterPlayersServiceParams{
		DivisionID: query.Get("division_id"),
		TeamID:     teamID,
		Query:      query.Get("q"),
		Sort:       sort,
		Page:       model.CursorParams{Limit: limit, Cursor: query.Get("cursor")},
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]RosterPlayerResponse, 0, len(page.Items))
	for _, player := range page.Items {
		items = append(items, newRosterPlayerResponse(player))
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]RosterPlayerResponse]{
		Data:     items,
		Metadata: handler.NewPageMetadata(len(items), page.Total, page.NextCursor),
	})
}

// @Summary		Add a player to a team's roster in a division
// @Description	A player can be on only one active roster per division, and the team must have entered the division.
// @Tags			rosters
// @Accept			json
// @Produce		json
// @Param			id			path		string							true	"team id (uuid)"
// @Param			division_id	query		string							true	"division id (uuid)"
// @Param			body		body		roster.AddRosterPlayerRequest	true	"player to add"
// @Success		201			{object}	handler.SuccessResponse[roster.RosterPlayerResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (player, or team has not entered the division)"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (already on a roster in the division, over a roster rule, or the session has ended)"
// @Security		CSRFToken
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (not the team captain, or an unpaid member)"
// @Router			/teams-roster/{id} [post]
func (h *Handler) AddRosterPlayer(w http.ResponseWriter, r *http.Request) {
	teamID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	var body AddRosterPlayerRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	actorUserID, err := h.actorUserID(r)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	player, err := h.service.AddRosterPlayer(r.Context(), actorUserID, RosterEntryServiceParams{
		DivisionID: r.URL.Query().Get("division_id"),
		TeamID:     teamID,
		PlayerID:   body.PlayerID,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusCreated, handler.SuccessResponse[RosterPlayerResponse]{Data: newRosterPlayerResponse(*player)})
}

// @Summary		Transfer a player to another team
// @Description	Closes the player's entry and opens one on `team_id` (in `division_id`, default the current one) in one transaction. The captain cannot be transferred.
// @Tags			rosters
// @Accept			json
// @Produce		json
// @Param			id			path		string								true	"current team id (uuid)"
// @Param			player_id	path		string								true	"player id (uuid)"
// @Param			division_id	query		string								true	"current division id (uuid)"
// @Param			body		body		roster.TransferRosterPlayerRequest	true	"target team and division"
// @Success		200			{object}	handler.SuccessResponse[roster.RosterPlayerResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team, roster entry, or target team has not entered the division)"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (captain, already on a roster in the target division, over a roster rule there, or a session has ended)"
// @Security		CSRFToken
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (not the team captain, or an unpaid member)"
// @Router			/teams-roster/{id}/{player_id} [patch]
func (h *Handler) TransferRosterPlayer(w http.ResponseWriter, r *http.Request) {
	fromTeamID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	playerID, err := handler.ParsePathUUID(r, "player_id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	var body TransferRosterPlayerRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	actorUserID, err := h.actorUserID(r)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	player, err := h.service.TransferRosterPlayer(r.Context(), actorUserID, TransferRosterPlayerServiceParams{
		From: RosterEntryServiceParams{
			DivisionID: r.URL.Query().Get("division_id"),
			TeamID:     fromTeamID,
			PlayerID:   playerID,
		},
		ToDivisionID: body.DivisionID,
		ToTeamID:     body.TeamID,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[RosterPlayerResponse]{Data: newRosterPlayerResponse(*player)})
}

// @Summary		Remove a player from a team's roster in a division
// @Description	Closes the roster entry rather than deleting it, so match history keeps the player's team. The team captain cannot be removed.
// @Tags			rosters
// @Produce		json
// @Param			id			path	string	true	"team id (uuid)"
// @Param			player_id	path	string	true	"player id (uuid)"
// @Param			division_id	query	string	true	"division id (uuid)"
// @Success		204			"removed"
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team or roster entry)"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (captain, or the session has ended)"
// @Security		CSRFToken
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (not the team captain, or an unpaid member)"
// @Router			/teams-roster/{id}/{player_id} [delete]
func (h *Handler) RemoveRosterPlayer(w http.ResponseWriter, r *http.Request) {
	teamID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	playerID, err := handler.ParsePathUUID(r, "player_id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	actorUserID, err := h.actorUserID(r)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	err = h.service.RemoveRosterPlayer(r.Context(), actorUserID, RosterEntryServiceParams{
		DivisionID: r.URL.Query().Get("division_id"),
		TeamID:     teamID,
		PlayerID:   playerID,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusNoContent, nil)
}

// @Summary		List the change history of a team's roster in a division
// @Description	Every add, removal, transfer and confirm, newest first, with who made it; readable after the session ends. Paged: pass `metadata.next_cursor` back as `cursor`.
// @Tags			rosters
// @Produce		json
// @Param			id			path		string	true	"team id (uuid)"
// @Param			division_id	query		string	true	"division id (uuid)"
// @Param			limit		query		int		false	"rows per page, 1-200 (default 10)"
// @Param			cursor		query		string	false	"metadata.next_cursor of the previous page"
// @Success		200			{object}	handler.SuccessResponse[[]roster.RosterEventResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team has not entered the division)"
// @Router			/teams-roster/{id}/history [get]
func (h *Handler) ListRosterEventsByTeamID(w http.ResponseWriter, r *http.Request) {
	teamID, err := handler.ParsePathUUID(r, "id")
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

	page, err := h.service.ListRosterEventsByTeamID(r.Context(), ListRosterEventsServiceParams{
		DivisionID: query.Get("division_id"),
		TeamID:     teamID,
		Page:       model.CursorParams{Limit: limit, Cursor: query.Get("cursor")},
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]RosterEventResponse, 0, len(page.Items))
	for _, event := range page.Items {
		items = append(items, newRosterEventResponse(event))
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]RosterEventResponse]{
		Data:     items,
		Metadata: handler.NewPageMetadata(len(items), page.Total, page.NextCursor),
	})
}

// @Summary		Get whether a team's roster in a division is confirmed
// @Description	`roster_confirmed_at` and `roster_confirmed_by` are null until a confirm and after any roster change.
// @Tags			rosters
// @Produce		json
// @Param			id			path		string	true	"team id (uuid)"
// @Param			division_id	query		string	true	"division id (uuid)"
// @Success		200			{object}	handler.SuccessResponse[roster.RosterConfirmationResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team has not entered the division)"
// @Router			/teams-roster/{id}/confirm [get]
func (h *Handler) GetRosterConfirmationByTeamID(w http.ResponseWriter, r *http.Request) {
	teamID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	confirmation, err := h.service.GetRosterConfirmationByTeamID(r.Context(), r.URL.Query().Get("division_id"), teamID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[RosterConfirmationResponse]{Data: newRosterConfirmationResponse(*confirmation)})
}

// @Summary		Confirm a team's roster in a division
// @Description	Checks the division's rules (player range, every player paid) and records who confirmed and when; a failure lists every broken rule. Any later roster change clears it.
// @Tags			rosters
// @Produce		json
// @Param			id			path		string	true	"team id (uuid)"
// @Param			division_id	query		string	true	"division id (uuid)"
// @Success		200			{object}	handler.SuccessResponse[roster.RosterConfirmationResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (lists every broken rule)"
// @Failure		403			{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (not the team captain)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team has not entered the division)"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (the session has ended)"
// @Security		CSRFToken
// @Router			/teams-roster/{id}/confirm [patch]
func (h *Handler) ConfirmRoster(w http.ResponseWriter, r *http.Request) {
	teamID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	actorUserID, err := h.actorUserID(r)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	confirmation, err := h.service.ConfirmRoster(r.Context(), actorUserID, r.URL.Query().Get("division_id"), teamID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[RosterConfirmationResponse]{Data: newRosterConfirmationResponse(*confirmation)})
}

// actorUserID is the signed-in user RequireSession put in the context.
func (h *Handler) actorUserID(r *http.Request) (string, error) {
	userID, ok := h.ExtractUserIDFromContext(r.Context())
	if !ok {
		return "", handler.Error(handler.CodeNoUserInContext, errors.New("roster: no user id in context"))
	}
	return userID, nil
}
