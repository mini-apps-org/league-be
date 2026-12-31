package matches

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/common"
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
// @Description	One team play day. `put_up_order` is the side that puts up first in Match 1 to 5, null until the coin flip is saved. `player_matches` are the matches put up so far, each with whether each team has sent its result; `viewer_side` is the caller's team: `HOME` for a league operator (a holder of `match.delete`, SUPER_ADMIN today), whose `viewer_team_points` are then the home team's; null when they are on neither roster. Team matches of a deleted division are left out.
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
	id, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	teamMatch, err := h.service.GetTeamMatchByID(r.Context(), userID, id)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchResponse]{Data: newTeamMatchResponse(*teamMatch)})
}

// @Summary		Save the first put-up (coin flip)
// @Description	Saves which side puts up first in Match 1, chosen by the coin flip on the phone; Matches 2 to 5 alternate. The coin result itself is not sent. The play day moves from `SCHEDULED` to `IN_PROGRESS`. It is saved once: the phone may flip as often as it likes, then sends the final choice. A second save gets 409. Only a player on either team's active roster, or an admin, may save it, and only an admin before the match's date in the league's time zone.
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
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (already saved, or the play day is no longer SCHEDULED) | 409024 TEAM_MATCH_TOO_EARLY"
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

// @Summary		List put-up candidates
// @Description	A team's active roster for its next put-up in this team match. A player gets their own team, from their roster, and `team_id` is ignored. A SUPER_ADMIN bypasses the roster check: `team_id` picks the home or the away team (any other is a 400), and without it they get the home team. `played_match_orders` lists the player matches this play day the team already put each player up for; empty means the player has not played. `is_short_of_players` is true when no player who has not played can be put up within the skill level cap of 23, so one who has may play twice.
// @Tags			team-matches
// @Produce		json
// @Param			id		path		string	true	"team match id (uuid)"
// @Param			team_id	query		string	false	"SUPER_ADMIN only: the home or the away team id (uuid)"
// @Success		200		{object}	handler.SuccessResponse[matches.PutUpCandidatesResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/team-matches/{id}/put-up-candidates [get]
func (h *Handler) ListPutUpCandidates(w http.ResponseWriter, r *http.Request) {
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

	teamID := r.URL.Query().Get("team_id")
	if teamID != "" {
		parsedTeamID, err := uuid.Parse(teamID)
		if err != nil {
			h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "team_id must be a uuid", err))
			return
		}
		teamID = parsedTeamID.String()
	}

	putUpCandidates, err := h.service.ListPutUpCandidates(r.Context(), userID, id, teamID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[PutUpCandidatesResponse]{Data: newPutUpCandidatesResponse(*putUpCandidates)})
}

// @Summary		Claim or renew the put-up lock
// @Description	One phone puts up both players of a match while every other phone waits. Opening the put-up screen claims the lock for 60 seconds; the phone calls again to renew it while the screen is open. `GET /team-matches/{id}` shows the holder (`put_up_locked_by`, `put_up_locked_by_name`, `put_up_locked_until`) so other phones show the put-up as locked. A lock past `put_up_locked_until` is free. Only a player of either team, or an admin, may claim it, once the first put-up is saved.
// @Tags			team-matches
// @Produce		json
// @Param			id	path		string	true	"team match id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[matches.TeamMatchResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409	{object}	handler.ErrorResponse	"409001 CONFLICT (put-up is not open) | 409007 PUT_UP_LOCK_HELD"
// @Security		CSRFToken
// @Router			/team-matches/{id}/put-up-lock [put]
func (h *Handler) UpdateTeamMatchPutUpLock(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	detail, err := h.service.UpdateTeamMatchPutUpLock(r.Context(), userID, teamMatchID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchResponse]{Data: newTeamMatchResponse(*detail)})
}

// @Summary		Release the put-up lock
// @Description	Releases the caller's put-up lock, as when they leave the put-up screen without confirming. Releasing a lock the caller does not hold changes nothing. A PUT rather than a DELETE, so a player needs only `match.update`.
// @Tags			team-matches
// @Produce		json
// @Param			id	path		string	true	"team match id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[matches.TeamMatchResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Security		CSRFToken
// @Router			/team-matches/{id}/put-up-lock/release [put]
func (h *Handler) DeleteTeamMatchPutUpLock(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	detail, err := h.service.DeleteTeamMatchPutUpLock(r.Context(), userID, teamMatchID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchResponse]{Data: newTeamMatchResponse(*detail)})
}

// @Summary		Put up a player match
// @Description	The put-up Confirm: both players of Match `match_order`, picked on the phone that holds the put-up lock, saved as one new player match, `IN_PROGRESS`, with each player's skill level and the races from the race chart. Matches are put up in order. Each pick must be on its team's active roster, keep the team within the division's skill level cap, and not have played this play day unless the team is short of players (see `put-up-candidates`). Releases the lock.
// @Tags			team-matches
// @Accept			json
// @Produce		json
// @Param			id			path		string							true	"team match id (uuid)"
// @Param			match_order	path		int								true	"1 to 5"
// @Param			body		body		matches.PutUpPlayerMatchRequest	true	"one player of each team"
// @Success		200			{object}	handler.SuccessResponse[matches.PlayerMatchResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (bad id, match_order, or a player not on that team's roster)"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (already put up, earlier match not put up, put-up not open) | 409008 PUT_UP_LOCK_NOT_HELD | 409010 SKILL_LEVEL_CAP_EXCEEDED | 409011 PLAYER_ALREADY_PLAYED | 409015 REPLAY_NOT_AGREED"
// @Security		CSRFToken
// @Router			/team-matches/{id}/player-matches/{match_order}/put-up [put]
func (h *Handler) PutUpPlayerMatch(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	matchOrder, err := strconv.Atoi(mux.Vars(r)["match_order"])
	if err != nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "match_order must be a whole number", err))
		return
	}

	var body PutUpPlayerMatchRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}
	homePlayerID, err := uuid.Parse(body.HomePlayerID)
	if err != nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "home_player_id must be a uuid", err))
		return
	}
	awayPlayerID, err := uuid.Parse(body.AwayPlayerID)
	if err != nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "away_player_id must be a uuid", err))
		return
	}

	playerMatch, err := h.service.PutUpPlayerMatch(r.Context(), userID, teamMatchID, PutUpPlayerMatchServiceParams{
		MatchOrder:   matchOrder,
		HomePlayerID: homePlayerID.String(),
		AwayPlayerID: awayPlayerID.String(),
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[PlayerMatchResponse]{Data: newPlayerMatchResponse(*playerMatch)})
}

// parseTeamMatchRequest reads the team match id from the path and the caller from the
// session, answering the error itself when either is missing.
func (h *Handler) parseTeamMatchRequest(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	teamMatchID, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return "", "", false
	}

	userID, ok := h.ExtractUserIDFromContext(r.Context())
	if !ok {
		h.ReturnWithError(w, r, handler.Error(handler.CodeNoUserInContext, errors.New("matches: no user id in context")))
		return "", "", false
	}
	return teamMatchID, userID, true
}

// @Summary		Submit a player match result
// @Description	Sends the caller's team's result of one player match to that team's submission. Each team scores the match on its own phone and sends its own version; the team comes from the caller's active roster. Only the match's scorekeeper may send it, with the `scorekeeper_version` it holds; a phone that lost control gets 409004. Exactly one player must reach their race. `lag_winner_side` and `racks` are optional; sent racks are numbered from 1 and each side won as many as its games, and they replace the racks sent before. The players, skill levels and races are copied from the put-up, and the points are computed: 3-0 on a shutout, 2-1 when the loser reached the hill, 2-0 otherwise. Sending again replaces it until the submission locks. The next match's put-up does not wait for either team's result. A SUPER_ADMIN bypasses the roster check and sends the home team's result.
// @Tags			team-matches
// @Accept			json
// @Produce		json
// @Param			id			path		string									true	"team match id (uuid)"
// @Param			match_order	path		int										true	"1 to 5"
// @Param			body		body		matches.SubmitPlayerMatchResultRequest	true	"games, innings and defensive shots"
// @Success		200			{object}	handler.SuccessResponse[matches.PlayerMatchResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (bad id, match_order, or a result that does not fit the races)"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team match, or the player match is not put up)"
// @Failure		409			{object}	handler.ErrorResponse	"409012 SUBMISSION_LOCKED | 409003 SCOREKEEPER_NOT_HELD | 409004 SCOREKEEPER_VERSION_STALE"
// @Security		CSRFToken
// @Router			/team-matches/{id}/submission/player-matches/{match_order} [put]
func (h *Handler) SubmitPlayerMatchResult(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	matchOrder, err := strconv.Atoi(mux.Vars(r)["match_order"])
	if err != nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "match_order must be a whole number", err))
		return
	}

	var body SubmitPlayerMatchResultRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	if body.ScorekeeperVersion == nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "scorekeeper_version is required", nil))
		return
	}

	result := common.CopyFieldsByName[PlayerMatchResult](&body)
	if body.LagWinnerSide != nil {
		result.LagWinner = common.Pointer(MatchSide(*body.LagWinnerSide))
	}
	result.RackResults = newRackResults(body.Racks)
	playerMatch, err := h.service.SubmitPlayerMatchResult(r.Context(), userID, teamMatchID, matchOrder, *body.ScorekeeperVersion, result)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[PlayerMatchResponse]{Data: newPlayerMatchResponse(*playerMatch)})
}
