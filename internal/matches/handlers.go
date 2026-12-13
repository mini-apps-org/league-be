package matches

import (
	"errors"
	"net/http"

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

// @Summary		Get a team match
// @Description	One team night. `put_up_order` is the side that puts up first in Match 1 to 5, null until the coin flip is saved. Team matches of a deleted division are left out.
// @Tags			team-matches
// @Produce		json
// @Param			id	path		string	true	"team match id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[matches.TeamMatchResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/team-matches/{id} [get]
func (h *Handler) GetTeamMatchByID(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	teamMatch, err := h.service.GetTeamMatchByID(r.Context(), id)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchResponse]{Data: newTeamMatchResponse(*teamMatch)})
}

// @Summary		Save the first put-up (coin flip)
// @Description	Saves which side puts up first in Match 1, chosen by the coin flip on the phone; Matches 2 to 5 alternate. The coin result itself is not sent. The night moves from `SCHEDULED` to `IN_PROGRESS`. It is saved once: the phone may flip as often as it likes, then sends the final choice. A second save gets 409. Only a player on either team's active roster, or an admin, may save it.
// @Tags			team-matches
// @Accept			json
// @Produce		json
// @Param			id		path		string										true	"team match id (uuid)"
// @Param			body	body		matches.UpdateTeamMatchFirstPutUpRequest	true	"the side that puts up first in Match 1"
// @Success		200		{object}	handler.SuccessResponse[matches.TeamMatchResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (already saved, or the night is no longer SCHEDULED)"
// @Security		CSRFToken
// @Router			/team-matches/{id}/first-put-up [put]
func (h *Handler) UpdateTeamMatchFirstPutUp(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	userID, ok := h.ExtractUserIDFromContext(r.Context())
	if !ok {
		h.ReturnWithError(w, r, handler.Error(handler.CodeNoUserInContext, errors.New("matches: no user id in context")))
		return
	}

	var body UpdateTeamMatchFirstPutUpRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	teamMatch, err := h.service.UpdateTeamMatchFirstPutUp(r.Context(), userID, id, MatchSide(body.FirstPutUpSide))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchResponse]{Data: newTeamMatchResponse(*teamMatch)})
}
