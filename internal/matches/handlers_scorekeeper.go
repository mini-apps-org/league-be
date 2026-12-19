package matches

import (
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// @Summary		List the scorekeepers
// @Description	The poll every phone on a match page makes, every 2 seconds: who scores matches 1 to 5 for the caller's team, each with its `version` and pending take-over request. A match nobody holds has null scorekeeper fields. It first auto-grants the requests nobody answered by `expires_at`, and marks the caller's own matches as seen. Count down from `expires_at - server_time`, not from the phone's clock. A SUPER_ADMIN bypasses the roster check and gets the home team.
// @Tags			team-matches
// @Produce		json
// @Param			id	path		string	true	"team match id (uuid)"
// @Success		200	{object}	handler.SuccessResponse[matches.ScorekeeperListResponse]
// @Failure		400	{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403	{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404	{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/team-matches/{id}/scorekeepers [get]
func (h *Handler) ListScorekeepers(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}

	list, err := h.service.ListScorekeepers(r.Context(), userID, teamMatchID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[ScorekeeperListResponse]{Data: newScorekeeperListResponse(*list)})
}

// @Summary		Claim the scorekeeper of a player match
// @Description	The first teammate to open a put-up match scores it for their team, at version 1. Claiming a match the caller already holds changes nothing, so a retry is safe. Someone else holding it is a 409002: ask for a take-over instead.
// @Tags			team-matches
// @Produce		json
// @Param			id			path		string	true	"team match id (uuid)"
// @Param			match_order	path		int		true	"1 to 5"
// @Success		200			{object}	handler.SuccessResponse[matches.ScorekeeperResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team match, or the player match is not put up)"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (the team's submission is locked) | 409002 SCOREKEEPER_HELD"
// @Security		CSRFToken
// @Router			/team-matches/{id}/player-matches/{match_order}/scorekeeper/claim [post]
func (h *Handler) ClaimScorekeeper(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, matchOrder, ok := h.parsePlayerMatchRequest(w, r)
	if !ok {
		return
	}

	scorekeeper, err := h.service.ClaimScorekeeper(r.Context(), userID, teamMatchID, matchOrder)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[ScorekeeperResponse]{Data: newScorekeeperResponse(*scorekeeper)})
}

// @Summary		Request a take-over
// @Description	A teammate asks the match's scorekeeper for control. The scorekeeper has 20 seconds (`expires_at`) to release, with the draft, or decline; with no answer the next call auto-grants it, without a draft. One pending request per match.
// @Tags			team-matches
// @Produce		json
// @Param			id			path		string	true	"team match id (uuid)"
// @Param			match_order	path		int		true	"1 to 5"
// @Success		201			{object}	handler.SuccessResponse[matches.TakeoverRequestResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED (bad match_order, or the caller already scores the match)"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not on either roster)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND (team match, or the player match is not put up)"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (the team's submission is locked) | 409003 SCOREKEEPER_NOT_HELD | 409005 TAKEOVER_PENDING"
// @Security		CSRFToken
// @Router			/team-matches/{id}/player-matches/{match_order}/takeover-requests [post]
func (h *Handler) CreateTakeoverRequest(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, matchOrder, ok := h.parsePlayerMatchRequest(w, r)
	if !ok {
		return
	}

	request, err := h.service.CreateTakeoverRequest(r.Context(), userID, teamMatchID, matchOrder)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusCreated, handler.SuccessResponse[TakeoverRequestResponse]{Data: newTakeoverRequestResponse(*request)})
}

// @Summary		Get a take-over request
// @Description	The requester polls it every 2 seconds while the request is open; the match's scorekeeper may read it too. `handoff_draft` is sent only to the requester, while the request is `RELEASED` and the draft not yet received. After `RELEASED` or `AUTO_GRANTED`, the requester scores with `scorekeeper_version`. It first auto-grants the requests nobody answered by `expires_at`.
// @Tags			team-matches
// @Produce		json
// @Param			id			path		string	true	"team match id (uuid)"
// @Param			request_id	path		string	true	"take-over request id (uuid)"
// @Success		200			{object}	handler.SuccessResponse[matches.TakeoverRequestResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED (neither the requester nor the scorekeeper)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Router			/team-matches/{id}/takeover-requests/{request_id} [get]
func (h *Handler) GetTakeoverRequest(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}
	requestID, err := handler.ParsePathUUID(r, "request_id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	request, err := h.service.GetTakeoverRequest(r.Context(), userID, teamMatchID, requestID)
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TakeoverRequestResponse]{Data: newTakeoverRequestResponse(*request)})
}

// @Summary		Answer a take-over request
// @Description	The scorekeeper sends `RELEASE` with its `draft` and `schema_version`, or `DECLINE`; the requester sends `CANCEL`, or `HANDOFF_RECEIVED` once it saved the draft, after which no response sends it again. `RELEASE` is taken while the request is pending, even past `expires_at`; `DECLINE` and `CANCEL` past `expires_at` get 409006. The draft is a JSON object of at most 256 KiB, stored as sent.
// @Tags			team-matches
// @Accept			json
// @Produce		json
// @Param			id			path		string									true	"team match id (uuid)"
// @Param			request_id	path		string									true	"take-over request id (uuid)"
// @Param			body		body		matches.UpdateTakeoverRequestRequest	true	"the decision, and the draft on RELEASE"
// @Success		200			{object}	handler.SuccessResponse[matches.TakeoverRequestResponse]
// @Failure		400			{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401			{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403			{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED (not allowed for that decision)"
// @Failure		404			{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Failure		409			{object}	handler.ErrorResponse	"409001 CONFLICT (the team's submission is locked) | 409004 SCOREKEEPER_VERSION_STALE | 409006 TAKEOVER_NOT_PENDING"
// @Security		CSRFToken
// @Router			/team-matches/{id}/takeover-requests/{request_id} [patch]
func (h *Handler) UpdateTakeoverRequest(w http.ResponseWriter, r *http.Request) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return
	}
	requestID, err := handler.ParsePathUUID(r, "request_id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	var body UpdateTakeoverRequestRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	request, err := h.service.UpdateTakeoverRequest(r.Context(), userID, teamMatchID, UpdateTakeoverRequestServiceParams{
		RequestID:     requestID,
		Decision:      TakeoverDecision(body.Decision),
		Draft:         body.Draft,
		SchemaVersion: body.SchemaVersion,
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[TakeoverRequestResponse]{Data: newTakeoverRequestResponse(*request)})
}

// parsePlayerMatchRequest reads the team match id and match_order from the path and the
// caller from the session, answering the error itself when any is missing.
func (h *Handler) parsePlayerMatchRequest(w http.ResponseWriter, r *http.Request) (string, string, int, bool) {
	teamMatchID, userID, ok := h.parseTeamMatchRequest(w, r)
	if !ok {
		return "", "", 0, false
	}

	matchOrder, err := strconv.Atoi(mux.Vars(r)["match_order"])
	if err != nil {
		h.ReturnWithError(w, r, handler.ErrorWithMessage(handler.CodeValidationFailed, "match_order must be a whole number", err))
		return "", "", 0, false
	}
	return teamMatchID, userID, matchOrder, true
}
