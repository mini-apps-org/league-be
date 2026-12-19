package matches

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

const (
	testScorekeeperID = "user-scorekeeper"
	testRequesterID   = "user-requester"
	testRequestID     = "22222222-2222-4222-8222-222222222222"
)

// fakeTakeoverRepository holds one take-over request and records how it ends.
type fakeTakeoverRepository struct {
	fakeRepository
	request    *TakeoverRequest
	isLocked   bool
	handedOver bool
	resolved   *ResolveTakeoverRequestServiceParams
	delivered  bool
}

func (f *fakeTakeoverRepository) IsSubmissionLocked(context.Context, string, string) (bool, error) {
	return f.isLocked, nil
}

func (f *fakeTakeoverRepository) UpdateExpiredTakeoverRequests(context.Context, string, string) error {
	return nil
}

func (f *fakeTakeoverRepository) LockTakeoverRequestByID(context.Context, string, string, string) (*TakeoverRequest, error) {
	if f.request == nil {
		return nil, ErrTakeoverRequestNotFound
	}
	request := *f.request
	return &request, nil
}

func (f *fakeTakeoverRepository) GetTakeoverRequestByID(ctx context.Context, teamMatchID, teamID, id string) (*TakeoverRequest, error) {
	return f.LockTakeoverRequestByID(ctx, teamMatchID, teamID, id)
}

func (f *fakeTakeoverRepository) UpdateScorekeeperHandover(context.Context, ScorekeeperKey, string, int32) error {
	f.handedOver = true
	return nil
}

func (f *fakeTakeoverRepository) UpdateTakeoverRequestResolution(_ context.Context, _ string, params ResolveTakeoverRequestServiceParams) error {
	f.resolved = &params
	return nil
}

func (f *fakeTakeoverRepository) UpdateTakeoverRequestDelivered(context.Context, string) error {
	f.delivered = true
	return nil
}

// takeoverRequest is a request by testRequesterID against testScorekeeperID's version 3, with
// expiresIn left to answer it (negative: already expired).
func takeoverRequest(status TakeoverRequestStatus, expiresIn time.Duration) *TakeoverRequest {
	now := time.Date(2026, 12, 18, 20, 52, 31, 0, time.UTC)
	return &TakeoverRequest{
		ID: testRequestID, TeamMatchID: testTeamMatchID, TeamID: "home-team", MatchOrder: 3,
		RequestedBy: testRequesterID, FromVersion: 3, Status: status,
		ExpiresAt: now.Add(expiresIn), ServerTime: now,
		ScorekeeperUserID: common.Pointer(testScorekeeperID), ScorekeeperVersion: common.Pointer[int32](3),
	}
}

func newTakeoverService(request *TakeoverRequest) (Service, *fakeTakeoverRepository) {
	repo := &fakeTakeoverRepository{
		fakeRepository: fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team"},
		request:        request,
	}
	return NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger), repo
}

func TestUpdateTakeoverRequest(t *testing.T) {
	draft := json.RawMessage(`{"events":[]}`)
	schemaVersion := common.Pointer(1)

	t.Run("RELEASE hands control over and stores the draft", func(t *testing.T) {
		svc, repo := newTakeoverService(takeoverRequest(TakeoverRequestStatusPending, 10*time.Second))

		_, err := svc.UpdateTakeoverRequest(context.Background(), testScorekeeperID, testTeamMatchID, UpdateTakeoverRequestServiceParams{
			RequestID: testRequestID, Decision: TakeoverDecisionRelease, Draft: draft, SchemaVersion: schemaVersion,
		})
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if !repo.handedOver || repo.resolved == nil || repo.resolved.Status != TakeoverRequestStatusReleased || string(repo.resolved.Draft) != string(draft) {
			t.Fatalf("handedOver = %v, resolved = %+v", repo.handedOver, repo.resolved)
		}
	})

	t.Run("RELEASE is taken past expires_at while still pending", func(t *testing.T) {
		svc, repo := newTakeoverService(takeoverRequest(TakeoverRequestStatusPending, -time.Second))

		_, err := svc.UpdateTakeoverRequest(context.Background(), testScorekeeperID, testTeamMatchID, UpdateTakeoverRequestServiceParams{
			RequestID: testRequestID, Decision: TakeoverDecisionRelease, Draft: draft, SchemaVersion: schemaVersion,
		})
		if err != nil || !repo.handedOver {
			t.Fatalf("err = %v, handedOver = %v", err, repo.handedOver)
		}
	})

	t.Run("HANDOFF_RECEIVED marks the draft delivered", func(t *testing.T) {
		svc, repo := newTakeoverService(takeoverRequest(TakeoverRequestStatusReleased, 10*time.Second))

		_, err := svc.UpdateTakeoverRequest(context.Background(), testRequesterID, testTeamMatchID, UpdateTakeoverRequestServiceParams{
			RequestID: testRequestID, Decision: TakeoverDecisionHandoffReceived,
		})
		if err != nil || !repo.delivered {
			t.Fatalf("err = %v, delivered = %v", err, repo.delivered)
		}
	})

	tests := []struct {
		name    string
		request *TakeoverRequest
		userID  string
		params  UpdateTakeoverRequestServiceParams
		code    handler.ErrorCode
		want    string
	}{
		{"unknown decision", takeoverRequest(TakeoverRequestStatusPending, time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: "GRANT"}, handler.CodeValidationFailed, "decision must be one of"},
		{"RELEASE without a draft", takeoverRequest(TakeoverRequestStatusPending, time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionRelease, SchemaVersion: schemaVersion}, handler.CodeValidationFailed, "draft must be a JSON object"},
		{"RELEASE with a draft that is not an object", takeoverRequest(TakeoverRequestStatusPending, time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionRelease, Draft: json.RawMessage(`[1]`), SchemaVersion: schemaVersion}, handler.CodeValidationFailed, "draft must be a JSON object"},
		{"RELEASE with a draft over the cap", takeoverRequest(TakeoverRequestStatusPending, time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionRelease, Draft: json.RawMessage(`{"x":"` + strings.Repeat("a", maxHandoffDraftBytes) + `"}`), SchemaVersion: schemaVersion}, handler.CodeValidationFailed, "at most 256 KiB"},
		{"RELEASE without a schema version", takeoverRequest(TakeoverRequestStatusPending, time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionRelease, Draft: draft}, handler.CodeValidationFailed, "schema_version"},
		{"DECLINE with a draft", takeoverRequest(TakeoverRequestStatusPending, time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionDecline, Draft: draft}, handler.CodeValidationFailed, "RELEASE only"},
		{"the requester releases", takeoverRequest(TakeoverRequestStatusPending, time.Second), testRequesterID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionRelease, Draft: draft, SchemaVersion: schemaVersion}, handler.CodePermissionDenied, "only the match's scorekeeper"},
		{"the scorekeeper cancels", takeoverRequest(TakeoverRequestStatusPending, time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionCancel}, handler.CodePermissionDenied, "only the requester"},
		{"DECLINE past expires_at", takeoverRequest(TakeoverRequestStatusPending, -time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionDecline}, handler.CodeTakeoverNotPending, "already ended"},
		{"CANCEL past expires_at", takeoverRequest(TakeoverRequestStatusPending, -time.Second), testRequesterID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionCancel}, handler.CodeTakeoverNotPending, "already ended"},
		{"RELEASE after a DECLINE", takeoverRequest(TakeoverRequestStatusDeclined, time.Second), testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionRelease, Draft: draft, SchemaVersion: schemaVersion}, handler.CodeTakeoverNotPending, "already ended"},
		{"HANDOFF_RECEIVED before a RELEASE", takeoverRequest(TakeoverRequestStatusPending, time.Second), testRequesterID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionHandoffReceived}, handler.CodeTakeoverNotPending, "not released this match yet"},
		{"no such request", nil, testScorekeeperID,
			UpdateTakeoverRequestServiceParams{Decision: TakeoverDecisionDecline}, handler.CodeNotFound, "take-over request not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newTakeoverService(tt.request)
			tt.params.RequestID = testRequestID

			_, err := svc.UpdateTakeoverRequest(context.Background(), tt.userID, testTeamMatchID, tt.params)
			wantAPIError(t, err, tt.code, tt.want)
			if repo.handedOver || repo.resolved != nil || repo.delivered {
				t.Fatalf("wrote on a refused decision: handedOver = %v, resolved = %+v, delivered = %v", repo.handedOver, repo.resolved, repo.delivered)
			}
		})
	}
}

func TestTakeoverRequestWithDraftFor(t *testing.T) {
	request := *takeoverRequest(TakeoverRequestStatusReleased, time.Second)
	request.HandoffDraft = []byte(`{"events":[]}`)
	request.HandoffSchemaVersion = common.Pointer[int16](1)

	if got := request.withDraftFor(testRequesterID); got.HandoffDraft == nil {
		t.Fatal("the requester did not get the draft")
	}
	if got := request.withDraftFor(testScorekeeperID); got.HandoffDraft != nil || got.HandoffSchemaVersion != nil {
		t.Fatal("the scorekeeper got the draft")
	}
	request.HandoffDeliveredAt = common.Pointer(request.ServerTime)
	if got := request.withDraftFor(testRequesterID); got.HandoffDraft != nil {
		t.Fatal("the requester got the draft after receiving it")
	}
}
