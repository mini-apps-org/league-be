package matches

import (
	"net/http"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// @Summary		Get a sent player match result
// @Description	The caller's team's sent version of one player match: totals, points, the lag winner and the racks in order, so the scorekeeper can correct it from where it was sent. A SUPER_ADMIN gets the home team's.
// @Tags			team-matches
// @Produce		json
// @Param			id			path		string	true	"team match id (uuid)"
// @Param			match_order	path		int		true	"1 to 5"
// @Success		200			{object}	handler.SuccessResponse[matches.SubmissionPlayerMatchResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team match, or the team has not sent this match)"
// @Router			/team-matches/{id}/submission/player-matches/{match_order} [get]
func (h *Handler) GetSubmissionPlayerMatch(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, matchOrder, ok := h.parsePlayerMatchRequest(w, r)
	if !ok {
		return
	}

	submission, err := h.service.GetSubmissionPlayerMatch(r.Context(), userID, teamMatchID, matchOrder)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[SubmissionPlayerMatchResponse]{Data: newSubmissionPlayerMatchResponse(*submission)})
}

// @Summary		Reset a player match back to put-up
// @Description	When the wrong player was put up: the player match, both teams' scorekeepers and its take-over requests are removed, both players go back to the pool, and put-up of the match starts again for both teams. `last_reset` on the team match names the team that reset it. Only the caller's team's scorekeeper of the match may reset it (anyone on the team while nobody has claimed it), and only before either team has sent its result. Each phone drops its own draft.
// @Tags			team-matches
// @Produce		json
// @Param			id			path		string	true	"team match id (uuid)"
// @Param			match_order	path		int		true	"1 to 5"
// @Success		200			{object}	handler.SuccessResponse[matches.TeamMatchResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not on either roster, or a teammate scores the match)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team match, or the match is not put up)"
// @Failure		409			{object}	handler.ErrorResponse	"409014 PLAYER_MATCH_HAS_RESULT"
// @Security		CSRFToken
// @Router			/team-matches/{id}/player-matches/{match_order}/reset [put]
func (h *Handler) ResetPlayerMatch(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, matchOrder, ok := h.parsePlayerMatchRequest(w, r)
	if !ok {
		return
	}

	detail, err := h.service.ResetPlayerMatch(r.Context(), userID, teamMatchID, matchOrder)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchResponse]{Data: newTeamMatchResponse(*detail)})
}
