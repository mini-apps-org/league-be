package matches

import (
	"encoding/json"
	"time"
)

// takeoverRequestDuration is how long the scorekeeper has to answer a take-over request
// before the next call auto-grants it.
const takeoverRequestDuration = 20 * time.Second

// maxHandoffDraftBytes caps the draft a RELEASE carries to the new scorekeeper.
const maxHandoffDraftBytes = 256 << 10

// TakeoverRequestStatus is where a take-over request is. The schema doesn't check it.
type TakeoverRequestStatus string

const (
	TakeoverRequestStatusPending     TakeoverRequestStatus = "PENDING"
	TakeoverRequestStatusReleased    TakeoverRequestStatus = "RELEASED"
	TakeoverRequestStatusDeclined    TakeoverRequestStatus = "DECLINED"
	TakeoverRequestStatusAutoGranted TakeoverRequestStatus = "AUTO_GRANTED"
	TakeoverRequestStatusCancelled   TakeoverRequestStatus = "CANCELLED"
)

// TakeoverDecision is an answer to a take-over request.
type TakeoverDecision string

const (
	TakeoverDecisionRelease         TakeoverDecision = "RELEASE"
	TakeoverDecisionDecline         TakeoverDecision = "DECLINE"
	TakeoverDecisionCancel          TakeoverDecision = "CANCEL"
	TakeoverDecisionHandoffReceived TakeoverDecision = "HANDOFF_RECEIVED"
)

var takeoverDecisions = []TakeoverDecision{
	TakeoverDecisionRelease,
	TakeoverDecisionDecline,
	TakeoverDecisionCancel,
	TakeoverDecisionHandoffReceived,
}

// ScorekeeperKey names one player match of one team: the unit a scorekeeper holds.
type ScorekeeperKey struct {
	TeamMatchID string
	TeamID      string
	MatchOrder  int
}

// Scorekeeper is who scores one player match for one team, with its pending take-over
// request. A match nobody has claimed has every scorekeeper field nil.
type Scorekeeper struct {
	MatchOrder        int16      `db:"match_order"`
	ScorekeeperUserID *string    `db:"scorekeeper_user_id"`
	ScorekeeperName   *string    `db:"scorekeeper_name"`
	Version           *int32     `db:"version"`
	ClaimedAt         *time.Time `db:"claimed_at"`
	LastSeenAt        *time.Time `db:"last_seen_at"`
	// The pending take-over request, all nil when there is none.
	PendingTakeoverID              *string    `db:"pending_takeover_id"`
	PendingTakeoverRequestedBy     *string    `db:"pending_takeover_requested_by"`
	PendingTakeoverRequestedByName *string    `db:"pending_takeover_requested_by_name"`
	PendingTakeoverFromVersion     *int32     `db:"pending_takeover_from_version"`
	PendingTakeoverExpiresAt       *time.Time `db:"pending_takeover_expires_at"`
	ServerTime                     time.Time  `db:"server_time"`
}

// isHeldBy is whether userID scores the match now.
func (s Scorekeeper) isHeldBy(userID string) bool {
	return s.ScorekeeperUserID != nil && *s.ScorekeeperUserID == userID
}

// ScorekeeperList is the scorekeepers of matches 1 to 5 of one team.
type ScorekeeperList struct {
	TeamID       string
	ServerTime   time.Time
	Scorekeepers []Scorekeeper
}

// TakeoverRequest is a teammate asking to score a player match, with the scorekeeper's
// current version of that match.
type TakeoverRequest struct {
	ID                   string                `db:"id"`
	TeamMatchID          string                `db:"team_match_id"`
	TeamID               string                `db:"team_id"`
	MatchOrder           int16                 `db:"match_order"`
	RequestedBy          string                `db:"requested_by"`
	RequestedByName      string                `db:"requested_by_name"`
	FromVersion          int32                 `db:"from_version"`
	Status               TakeoverRequestStatus `db:"status"`
	ExpiresAt            time.Time             `db:"expires_at"`
	ResolvedBy           *string               `db:"resolved_by"`
	ResolvedAt           *time.Time            `db:"resolved_at"`
	HandoffDraft         []byte                `db:"handoff_draft"`
	HandoffSchemaVersion *int16                `db:"handoff_schema_version"`
	HandoffDeliveredAt   *time.Time            `db:"handoff_delivered_at"`
	CreatedAt            time.Time             `db:"created_at"`
	ScorekeeperUserID    *string               `db:"scorekeeper_user_id"`
	ScorekeeperVersion   *int32                `db:"scorekeeper_version"`
	ServerTime           time.Time             `db:"server_time"`
}

// isExpired is whether the scorekeeper's time to answer has run out, by the database clock.
func (t TakeoverRequest) isExpired() bool {
	return !t.ServerTime.Before(t.ExpiresAt)
}

// withDraftFor keeps the handed-over draft only for the requester, while it waits for them.
func (t TakeoverRequest) withDraftFor(userID string) TakeoverRequest {
	if t.RequestedBy != userID || t.Status != TakeoverRequestStatusReleased || t.HandoffDeliveredAt != nil {
		t.HandoffDraft = nil
		t.HandoffSchemaVersion = nil
	}
	return t
}

// UpdateTakeoverRequestServiceParams answers a take-over request.
type UpdateTakeoverRequestServiceParams struct {
	RequestID     string
	Decision      TakeoverDecision
	Draft         json.RawMessage
	SchemaVersion *int
}

// ResolveTakeoverRequestServiceParams ends a pending take-over request.
type ResolveTakeoverRequestServiceParams struct {
	Status        TakeoverRequestStatus
	ResolvedBy    string
	Draft         json.RawMessage
	SchemaVersion *int
}

type UpdateTakeoverRequestRequest struct {
	Decision      string          `json:"decision" validate:"required,oneof=RELEASE DECLINE CANCEL HANDOFF_RECEIVED" example:"RELEASE" enums:"RELEASE,DECLINE,CANCEL,HANDOFF_RECEIVED"`
	Draft         json.RawMessage `json:"draft" swaggertype:"object"` // RELEASE only: the phone's draft, stored as sent
	SchemaVersion *int            `json:"schema_version" example:"1"` // RELEASE only: the draft's shape, owned by the FE
}

type PendingTakeoverResponse struct {
	ID              string    `json:"id" format:"uuid"`
	RequestedBy     string    `json:"requested_by"`
	RequestedByName string    `json:"requested_by_name" example:"Linh Vo"`
	FromVersion     int       `json:"from_version" example:"3"`
	ExpiresAt       time.Time `json:"expires_at"`
}

type ScorekeeperResponse struct {
	MatchOrder        int                      `json:"match_order" example:"3"`
	ScorekeeperUserID *string                  `json:"scorekeeper_user_id"`
	ScorekeeperName   *string                  `json:"scorekeeper_name" example:"Nam Pham"`
	Version           *int                     `json:"version" example:"3"`
	ClaimedAt         *time.Time               `json:"claimed_at"`
	LastSeenAt        *time.Time               `json:"last_seen_at"`
	PendingTakeover   *PendingTakeoverResponse `json:"pending_takeover"`
}

type ScorekeeperListResponse struct {
	TeamID       string                `json:"team_id" format:"uuid"`
	ServerTime   time.Time             `json:"server_time"`
	Scorekeepers []ScorekeeperResponse `json:"scorekeepers"`
}

type TakeoverRequestResponse struct {
	ID                   string          `json:"id" format:"uuid"`
	MatchOrder           int             `json:"match_order" example:"3"`
	RequestedBy          string          `json:"requested_by"`
	RequestedByName      string          `json:"requested_by_name" example:"Linh Vo"`
	FromVersion          int             `json:"from_version" example:"3"`
	Status               string          `json:"status" example:"PENDING" enums:"PENDING,RELEASED,DECLINED,AUTO_GRANTED,CANCELLED"`
	ExpiresAt            time.Time       `json:"expires_at"`
	ResolvedBy           *string         `json:"resolved_by"`
	ResolvedAt           *time.Time      `json:"resolved_at"`
	CreatedAt            time.Time       `json:"created_at"`
	ScorekeeperVersion   *int            `json:"scorekeeper_version" example:"4"`
	HandoffDraft         json.RawMessage `json:"handoff_draft" swaggertype:"object"`
	HandoffSchemaVersion *int            `json:"handoff_schema_version" example:"1"`
	HandoffDeliveredAt   *time.Time      `json:"handoff_delivered_at"`
	ServerTime           time.Time       `json:"server_time"`
}

func newScorekeeperResponse(scorekeeper Scorekeeper) ScorekeeperResponse {
	response := ScorekeeperResponse{
		MatchOrder:        int(scorekeeper.MatchOrder),
		ScorekeeperUserID: scorekeeper.ScorekeeperUserID,
		ScorekeeperName:   scorekeeper.ScorekeeperName,
		Version:           intPointer(scorekeeper.Version),
		ClaimedAt:         scorekeeper.ClaimedAt,
		LastSeenAt:        scorekeeper.LastSeenAt,
	}
	if scorekeeper.PendingTakeoverID != nil {
		response.PendingTakeover = &PendingTakeoverResponse{
			ID:              *scorekeeper.PendingTakeoverID,
			RequestedBy:     stringValue(scorekeeper.PendingTakeoverRequestedBy),
			RequestedByName: stringValue(scorekeeper.PendingTakeoverRequestedByName),
			FromVersion:     int(*scorekeeper.PendingTakeoverFromVersion),
			ExpiresAt:       *scorekeeper.PendingTakeoverExpiresAt,
		}
	}
	return response
}

func newScorekeeperListResponse(list ScorekeeperList) ScorekeeperListResponse {
	scorekeepers := make([]ScorekeeperResponse, 0, len(list.Scorekeepers))
	for _, scorekeeper := range list.Scorekeepers {
		scorekeepers = append(scorekeepers, newScorekeeperResponse(scorekeeper))
	}
	return ScorekeeperListResponse{TeamID: list.TeamID, ServerTime: list.ServerTime, Scorekeepers: scorekeepers}
}

func newTakeoverRequestResponse(request TakeoverRequest) TakeoverRequestResponse {
	response := TakeoverRequestResponse{
		ID:                 request.ID,
		MatchOrder:         int(request.MatchOrder),
		RequestedBy:        request.RequestedBy,
		RequestedByName:    request.RequestedByName,
		FromVersion:        int(request.FromVersion),
		Status:             string(request.Status),
		ExpiresAt:          request.ExpiresAt,
		ResolvedBy:         request.ResolvedBy,
		ResolvedAt:         request.ResolvedAt,
		CreatedAt:          request.CreatedAt,
		ScorekeeperVersion: intPointer(request.ScorekeeperVersion),
		HandoffDeliveredAt: request.HandoffDeliveredAt,
		ServerTime:         request.ServerTime,
	}
	if request.HandoffDraft != nil {
		response.HandoffDraft = json.RawMessage(request.HandoffDraft)
	}
	if request.HandoffSchemaVersion != nil {
		schemaVersion := int(*request.HandoffSchemaVersion)
		response.HandoffSchemaVersion = &schemaVersion
	}
	return response
}

func intPointer(value *int32) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
