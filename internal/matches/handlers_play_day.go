package matches

import (
	"fmt"
	"net/http"

	"github.com/google/uuid"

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

// @Summary		Forfeit a player match at put-up
// @Description	A team that cannot field a player forfeits Match `match_order`: the match is logged at once with `outcome` `FORFEIT_HOME` or `FORFEIT_AWAY`, the other side's put-up player is credited with the win, and both teams' submissions get it (2 points to the winning team, 0 to the forfeiting one), so the play day moves on. Like a Confirm, the caller holds the put-up lock and the match is next in order. The forfeiting team must be short of players (`is_short_of_players`), and the winner passes the put-up rules. Releases the lock.
// @Tags			team-matches
// @Accept			json
// @Produce		json
// @Param			id			path		string								true	"team match id (uuid)"
// @Param			match_order	path		int									true	"1 to 5"
// @Param			body		body		matches.ForfeitPlayerMatchRequest	true	"who forfeits, and the other side's player"
// @Success		200			{object}	handler.SuccessResponse[matches.PlayerMatchResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (already put up, out of order, put-up not open) | 409008 PUT_UP_LOCK_NOT_HELD | 409009 PREVIOUS_RESULTS_MISSING | 409010 SKILL_LEVEL_CAP_EXCEEDED | 409011 PLAYER_ALREADY_PLAYED | 409012 SUBMISSION_LOCKED | 409013 FORFEIT_NOT_ALLOWED | 409015 REPLAY_NOT_AGREED"
// @Security		CSRFToken
// @Router			/team-matches/{id}/player-matches/{match_order}/forfeit [put]
func (h *Handler) ForfeitPlayerMatch(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, matchOrder, ok := h.parsePlayerMatchRequest(w, r)
	if !ok {
		return
	}

	var body ForfeitPlayerMatchRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}
	winnerPlayerID, err := uuid.Parse(body.WinnerPlayerID)
	if err != nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "winner_player_id must be a uuid", err))
		return
	}

	playerMatch, err := h.service.ForfeitPlayerMatch(r.Context(), userID, teamMatchID, ForfeitPlayerMatchServiceParams{
		MatchOrder:     matchOrder,
		ForfeitingSide: MatchSide(body.ForfeitingSide),
		WinnerPlayerID: winnerPlayerID.String(),
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[PlayerMatchResponse]{Data: newPlayerMatchResponse(*playerMatch)})
}

// @Summary		Record a replay player's answer
// @Description	When a team is short of players, the put-up phone picks a player who already played this play day and records, there and then, whether they agree to play Match `match_order` too (`is_agreed` true) or decline (false). The answer is upserted: one row per player per match in `replay_requests`, so answers for other players stay and answering again for the same player replaces theirs. Confirm accepts a player who already played only with an agreement for that match; once every replay player who fits under the cap has declined, the team may forfeit. The caller holds the put-up lock; the player must still fit under the skill level cap.
// @Tags			team-matches
// @Accept			json
// @Produce		json
// @Param			id			path		string								true	"team match id (uuid)"
// @Param			match_order	path		int									true	"1 to 5"
// @Param			body		body		matches.UpsertReplayRequestRequest	true	"the player and their answer"
// @Success		200			{object}	handler.SuccessResponse[matches.TeamMatchResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (not needed: has not played or the team is not short; put-up not open) | 409008 PUT_UP_LOCK_NOT_HELD | 409010 SKILL_LEVEL_CAP_EXCEEDED"
// @Security		CSRFToken
// @Router			/team-matches/{id}/player-matches/{match_order}/replay-request [put]
func (h *Handler) UpsertReplayRequest(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, matchOrder, ok := h.parsePlayerMatchRequest(w, r)
	if !ok {
		return
	}

	var body UpsertReplayRequestRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}
	playerID, err := uuid.Parse(body.PlayerID)
	if err != nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "player_id must be a uuid", err))
		return
	}
	if body.IsAgreed == nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "is_agreed is required", nil))
		return
	}

	status := ReplayRequestStatusDeclined
	if *body.IsAgreed {
		status = ReplayRequestStatusAgreed
	}
	detail, err := h.service.UpsertReplayRequest(r.Context(), userID, teamMatchID, UpsertReplayRequestServiceParams{
		MatchOrder: matchOrder,
		PlayerID:   playerID.String(),
		Status:     status,
	})
	if err != nil {
		fmt.Println(err.Error(), "err")
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchResponse]{Data: newTeamMatchResponse(*detail)})
}
