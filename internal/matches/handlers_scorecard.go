package matches

import (
	"net/http"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// @Summary		Submit the team's scorecard
// @Description	A roster member's Submit our scorecard, once all 5 player matches are in the team's submission. The team comes from the caller's active roster; any player on it may submit. A league operator (a holder of `match.delete`, SUPER_ADMIN today) bypasses the roster check and submits the home team's. Submitting again moves `submitted_at` until the other team submits. The second team's submit locks both scorecards, compares them match by match, gives each team +1 bonus when they agree on every match (0 otherwise) and moves the play day to `PENDING_VERIFICATION`. Answers with the scorecards the caller may see (see `GET /team-matches/{id}/submissions`).
// @Tags			team-matches
// @Produce		json
// @Param			id	path		string	true	"team match id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[matches.TeamMatchScorecardsResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409	{object}	handler.ErrorResponse	"409001 CONFLICT (a player match is missing, or both scorecards are already in)"
// @Security		CSRFToken
// @Router			/team-matches/{id}/submission [put]
func (h *Handler) SubmitTeamMatchSubmission(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	scorecards, err := h.service.SubmitTeamMatchSubmission(r.Context(), userID, teamMatchID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchScorecardsResponse]{Data: newTeamMatchScorecardsResponse(*scorecards)})
}

// @Summary		Get both teams' scorecards
// @Description	Each team's submission of the play day: the player matches its scorekeepers sent (without racks; `GET …/submission/player-matches/{match_order}` has them) and whether its captain has submitted. A player reads their own team's at any time and the other team's only once both captains have submitted (`PENDING_VERIFICATION` or `PUBLISHED`); a SUPER_ADMIN reads both. `differing_match_orders` lists the matches the two scorecards disagree on, null until both are in; the League Operator picks a side for each when publishing.
// @Tags			team-matches
// @Produce		json
// @Param			id	path		string	true	"team match id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[matches.TeamMatchScorecardsResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/team-matches/{id}/submissions [get]
func (h *Handler) GetTeamMatchScorecards(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	scorecards, err := h.service.GetTeamMatchScorecards(r.Context(), userID, teamMatchID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchScorecardsResponse]{Data: newTeamMatchScorecardsResponse(*scorecards)})
}

// @Summary		Publish a team match
// @Description	The League Operator's publish, while the play day is `PENDING_VERIFICATION`: copies one version of each player match into the official result and moves the play day to `PUBLISHED`. Where the scorecards agree either version is the same; `chosen_submissions` must name the side whose version wins for every match in `differing_match_orders`. Stamps `published_at`; each team's total becomes its player match points plus the bonus set when the second captain submitted. Afterwards everyone reads `result` (subtotal, bonus, total) and each match's `official_result` on `GET /team-matches/{id}`. SUPER_ADMIN only, until a League Operator role exists.
// @Tags			team-matches
// @Accept			json
// @Produce		json
// @Param			id		path		string							true	"team match id (uuid)"
// @Param			body	body		matches.PublishTeamMatchRequest	true	"the side chosen for each differing match"
// @Success		200		{object}	handler.SuccessResponse[matches.TeamMatchResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (bad id, a match_order outside 1 to 5 or chosen twice, or an unknown side)"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not a SUPER_ADMIN)"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409		{object}	handler.ErrorResponse	"409001 CONFLICT (not PENDING_VERIFICATION, or a differing match has no chosen side)"
// @Security		CSRFToken
// @Router			/team-matches/{id}/publish [put]
func (h *Handler) PublishTeamMatch(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	var body PublishTeamMatchRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}
	chosen := make([]ChosenSubmission, 0, len(body.ChosenSubmissions))
	for _, choice := range body.ChosenSubmissions {
		chosen = append(chosen, ChosenSubmission{MatchOrder: choice.MatchOrder, Side: MatchSide(choice.Side)})
	}

	detail, err := h.service.PublishTeamMatch(r.Context(), userID, teamMatchID, chosen)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TeamMatchResponse]{Data: newTeamMatchResponse(*detail)})
}
