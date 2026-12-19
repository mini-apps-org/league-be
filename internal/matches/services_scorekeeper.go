package matches

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// ListScorekeepers is the poll every phone on a match page makes: who scores matches 1 to 5
// for the caller's team, and each match's pending take-over request. It first auto-grants the
// requests nobody answered in time, and marks the caller's own matches as seen.
func (s *service) ListScorekeepers(ctx context.Context, userID, teamMatchID string) (*ScorekeeperList, error) {
	teamID, err := s.getScorekeeperTeamID(ctx, userID, teamMatchID)
	if err != nil {
		return nil, err
	}

	var scorekeepers []Scorekeeper
	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.UpdateExpiredTakeoverRequests(txCtx, teamMatchID, teamID); err != nil {
			return err
		}
		if err := s.repo.UpdateScorekeepersLastSeenAt(txCtx, teamMatchID, teamID, userID); err != nil {
			return err
		}
		scorekeepers, err = s.repo.ListScorekeepersByTeamID(txCtx, teamMatchID, teamID)
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	list := &ScorekeeperList{TeamID: teamID, Scorekeepers: scorekeepers}
	if len(scorekeepers) > 0 {
		list.ServerTime = scorekeepers[0].ServerTime
	}
	return list, nil
}

// ClaimScorekeeper makes the caller the scorekeeper of a match nobody holds, at version 1.
// Claiming a match the caller already holds changes nothing, so a retry is safe.
func (s *service) ClaimScorekeeper(ctx context.Context, userID, teamMatchID string, matchOrder int) (*Scorekeeper, error) {
	key, err := s.getOpenScorekeeperKey(ctx, userID, teamMatchID, matchOrder)
	if err != nil {
		return nil, err
	}

	var scorekeeper *Scorekeeper
	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.UpdateExpiredTakeoverRequests(txCtx, key.TeamMatchID, key.TeamID); err != nil {
			return err
		}
		if err := s.repo.CreateScorekeeper(txCtx, key, userID); err != nil {
			return err
		}
		scorekeeper, err = s.repo.LockScorekeeper(txCtx, key)
		if err != nil {
			return err
		}
		if !scorekeeper.isHeldBy(userID) {
			return ErrScorekeeperHeld
		}
		return nil
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	return scorekeeper, nil
}

// CreateTakeoverRequest asks the match's scorekeeper to hand control to the caller. The
// scorekeeper has takeoverRequestDuration to release or decline; after that the next call
// auto-grants it.
func (s *service) CreateTakeoverRequest(ctx context.Context, userID, teamMatchID string, matchOrder int) (*TakeoverRequest, error) {
	key, err := s.getOpenScorekeeperKey(ctx, userID, teamMatchID, matchOrder)
	if err != nil {
		return nil, err
	}

	var requestID string
	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.UpdateExpiredTakeoverRequests(txCtx, key.TeamMatchID, key.TeamID); err != nil {
			return err
		}
		scorekeeper, err := s.repo.LockScorekeeper(txCtx, key)
		if err != nil {
			return err
		}
		if scorekeeper.isHeldBy(userID) {
			return handler.ErrorWithMessage(handler.CodeValidationFailed, "you already score this match", nil)
		}
		requestID, err = s.repo.CreateTakeoverRequest(txCtx, key, userID, *scorekeeper.Version)
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	request, err := s.repo.GetTakeoverRequestByID(ctx, key.TeamMatchID, key.TeamID, requestID)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	view := request.withDraftFor(userID)
	return &view, nil
}

// GetTakeoverRequest is a request of the caller's team, read by its requester (who also gets
// the handed-over draft while it waits) or by the match's scorekeeper. It first auto-grants
// the requests nobody answered in time.
func (s *service) GetTakeoverRequest(ctx context.Context, userID, teamMatchID, requestID string) (*TakeoverRequest, error) {
	teamID, err := s.getScorekeeperTeamID(ctx, userID, teamMatchID)
	if err != nil {
		return nil, err
	}

	var request *TakeoverRequest
	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.UpdateExpiredTakeoverRequests(txCtx, teamMatchID, teamID); err != nil {
			return err
		}
		request, err = s.repo.GetTakeoverRequestByID(txCtx, teamMatchID, teamID, requestID)
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	if request.RequestedBy != userID && !isScorekeeperOf(*request, userID) {
		return nil, handler.ErrorWithMessage(handler.CodePermissionDenied,
			"only the requester or the match's scorekeeper can read this take-over request", nil)
	}
	view := request.withDraftFor(userID)
	return &view, nil
}

// UpdateTakeoverRequest answers a request: the scorekeeper releases it with the draft or
// declines it; the requester cancels it, or confirms it saved the draft. A RELEASE is taken
// while the request is pending, even past expires_at, since it ends with the same scorekeeper
// and brings the draft; a DECLINE or CANCEL past expires_at would undo an auto-grant, so it
// is refused.
func (s *service) UpdateTakeoverRequest(ctx context.Context, userID, teamMatchID string, params UpdateTakeoverRequestServiceParams) (*TakeoverRequest, error) {
	if err := validateTakeoverDecision(params); err != nil {
		return nil, err
	}

	teamID, err := s.getScorekeeperTeamID(ctx, userID, teamMatchID)
	if err != nil {
		return nil, err
	}
	if err := s.checkSubmissionOpen(ctx, teamMatchID, teamID); err != nil {
		return nil, err
	}

	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		request, err := s.repo.LockTakeoverRequestByID(txCtx, teamMatchID, teamID, params.RequestID)
		if err != nil {
			return err
		}
		return s.applyTakeoverDecision(txCtx, userID, *request, params)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	request, err := s.repo.GetTakeoverRequestByID(ctx, teamMatchID, teamID, params.RequestID)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	view := request.withDraftFor(userID)
	return &view, nil
}

// applyTakeoverDecision runs one answer on a request locked FOR UPDATE.
func (s *service) applyTakeoverDecision(ctx context.Context, userID string, request TakeoverRequest, params UpdateTakeoverRequestServiceParams) error {
	isRequester := request.RequestedBy == userID
	isPending := request.Status == TakeoverRequestStatusPending

	switch params.Decision {
	case TakeoverDecisionRelease, TakeoverDecisionDecline:
		if !isScorekeeperOf(request, userID) {
			return handler.ErrorWithMessage(handler.CodePermissionDenied,
				"only the match's scorekeeper can release or decline a take-over request", nil)
		}
		if !isPending || (params.Decision == TakeoverDecisionDecline && request.isExpired()) {
			return ErrTakeoverNotPending
		}
		if params.Decision == TakeoverDecisionDecline {
			return s.repo.UpdateTakeoverRequestResolution(ctx, request.ID, ResolveTakeoverRequestServiceParams{
				Status: TakeoverRequestStatusDeclined, ResolvedBy: userID,
			})
		}
		key := ScorekeeperKey{TeamMatchID: request.TeamMatchID, TeamID: request.TeamID, MatchOrder: int(request.MatchOrder)}
		if err := s.repo.UpdateScorekeeperHandover(ctx, key, request.RequestedBy, request.FromVersion); err != nil {
			return err
		}
		return s.repo.UpdateTakeoverRequestResolution(ctx, request.ID, ResolveTakeoverRequestServiceParams{
			Status: TakeoverRequestStatusReleased, ResolvedBy: userID,
			Draft: params.Draft, SchemaVersion: params.SchemaVersion,
		})

	case TakeoverDecisionCancel:
		if !isRequester {
			return handler.ErrorWithMessage(handler.CodePermissionDenied, "only the requester can cancel a take-over request", nil)
		}
		if !isPending || request.isExpired() {
			return ErrTakeoverNotPending
		}
		return s.repo.UpdateTakeoverRequestResolution(ctx, request.ID, ResolveTakeoverRequestServiceParams{
			Status: TakeoverRequestStatusCancelled, ResolvedBy: userID,
		})

	default: // TakeoverDecisionHandoffReceived
		if !isRequester {
			return handler.ErrorWithMessage(handler.CodePermissionDenied, "only the requester can confirm the handoff", nil)
		}
		if request.Status != TakeoverRequestStatusReleased {
			return ErrTakeoverNotReleased
		}
		return s.repo.UpdateTakeoverRequestDelivered(ctx, request.ID)
	}
}

// validateTakeoverDecision checks the body of an answer: a known decision, and a draft with
// its schema version on RELEASE only.
func validateTakeoverDecision(params UpdateTakeoverRequestServiceParams) error {
	if !slices.Contains(takeoverDecisions, params.Decision) {
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			"decision must be one of "+common.JoinStrings(takeoverDecisions, ", "), nil)
	}

	hasDraft := len(params.Draft) > 0 && !bytes.Equal(bytes.TrimSpace(params.Draft), []byte("null"))
	if params.Decision != TakeoverDecisionRelease {
		if hasDraft || params.SchemaVersion != nil {
			return handler.ErrorWithMessage(handler.CodeValidationFailed, "draft and schema_version are sent with RELEASE only", nil)
		}
		return nil
	}

	switch {
	case !hasDraft || bytes.TrimSpace(params.Draft)[0] != '{':
		return handler.ErrorWithMessage(handler.CodeValidationFailed, "draft must be a JSON object", nil)
	case len(params.Draft) > maxHandoffDraftBytes:
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("draft must be at most %d KiB", maxHandoffDraftBytes>>10), nil)
	case params.SchemaVersion == nil || *params.SchemaVersion < 1:
		return handler.ErrorWithMessage(handler.CodeValidationFailed, "schema_version must be a positive integer", nil)
	}
	return nil
}

// isScorekeeperOf is whether userID scores the request's match now.
func isScorekeeperOf(request TakeoverRequest, userID string) bool {
	return request.ScorekeeperUserID != nil && *request.ScorekeeperUserID == userID
}

// getScorekeeperTeamID is the team whose scorekeepers the caller works with: their own, as
// for a submission (see getSubmissionTeamID).
func (s *service) getScorekeeperTeamID(ctx context.Context, userID, teamMatchID string) (string, error) {
	teamMatch, err := s.repo.GetTeamMatchByID(ctx, teamMatchID)
	if err != nil {
		return "", handler.MapFeatureError(err, matchErrorMappings)
	}
	return s.getSubmissionTeamID(ctx, userID, *teamMatch)
}

// getOpenScorekeeperKey is the caller's team's scorekeeper of Match matchOrder, when that
// match is put up and the team's submission still takes changes.
func (s *service) getOpenScorekeeperKey(ctx context.Context, userID, teamMatchID string, matchOrder int) (ScorekeeperKey, error) {
	if matchOrder < 1 || matchOrder > playerMatchesPerTeamMatch {
		return ScorekeeperKey{}, handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("match_order must be between 1 and %d", playerMatchesPerTeamMatch), nil)
	}

	teamID, err := s.getScorekeeperTeamID(ctx, userID, teamMatchID)
	if err != nil {
		return ScorekeeperKey{}, err
	}
	if _, err := s.repo.GetPlayerMatchByMatchOrder(ctx, teamMatchID, matchOrder); err != nil {
		return ScorekeeperKey{}, handler.MapFeatureError(err, matchErrorMappings)
	}
	if err := s.checkSubmissionOpen(ctx, teamMatchID, teamID); err != nil {
		return ScorekeeperKey{}, err
	}
	return ScorekeeperKey{TeamMatchID: teamMatchID, TeamID: teamID, MatchOrder: matchOrder}, nil
}

// checkSubmissionOpen refuses a scorekeeping write once the team's submission is locked.
func (s *service) checkSubmissionOpen(ctx context.Context, teamMatchID, teamID string) error {
	isLocked, err := s.repo.IsSubmissionLocked(ctx, teamMatchID, teamID)
	if err != nil {
		return err
	}
	if isLocked {
		return handler.MapFeatureError(ErrSubmissionLocked, matchErrorMappings)
	}
	return nil
}

// checkScorekeeperVersion allows a scorekeeper's write only from the match's scorekeeper,
// with the version it holds now: a phone that lost control is refused.
func checkScorekeeperVersion(scorekeeper Scorekeeper, userID string, version int) error {
	if !scorekeeper.isHeldBy(userID) || scorekeeper.Version == nil || int(*scorekeeper.Version) != version {
		return ErrScorekeeperVersionStale
	}
	return nil
}
