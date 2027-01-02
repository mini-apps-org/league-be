package router

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/matches"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
)

func (r *Router) registerMatchRoute(api *mux.Router, mw middleware.Middleware, permissionReader matches.PermissionReader) {
	matchRepo := matches.NewRepo(r.Pool, r.Logger)
	matchService := matches.NewService(matchRepo, permissionReader, db.NewTransactor(r.Pool), r.Logger)
	matchHandler := matches.NewHandler(r.Config, r.Logger, matchService)

	guard := func(feature config.PermissionFeature, next http.HandlerFunc) http.Handler {
		return mw.RequireSession(mw.RequirePermission(feature, next))
	}

	// Play day and coin flip
	api.Handle("/team-matches/{id}", guard(config.PermissionFeatureMatches, matchHandler.GetTeamMatchByID)).Methods(http.MethodGet)
	api.Handle("/team-matches/{id}/first-put-up", guard(config.PermissionFeatureMatches, matchHandler.UpdateTeamMatchFirstPutUp)).Methods(http.MethodPut)

	// Put-up
	api.Handle("/team-matches/{id}/put-up-candidates", guard(config.PermissionFeatureMatches, matchHandler.ListPutUpCandidates)).Methods(http.MethodGet)
	api.Handle("/team-matches/{id}/put-up-lock", guard(config.PermissionFeatureMatches, matchHandler.UpdateTeamMatchPutUpLock)).Methods(http.MethodPut)
	api.Handle("/team-matches/{id}/put-up-lock/release", guard(config.PermissionFeatureMatches, matchHandler.DeleteTeamMatchPutUpLock)).Methods(http.MethodPut)
	api.Handle("/team-matches/{id}/player-matches/{match_order}/put-up", guard(config.PermissionFeatureMatches, matchHandler.PutUpPlayerMatch)).Methods(http.MethodPut)

	// Scorekeeper and take-over
	api.Handle("/team-matches/{id}/scorekeepers", guard(config.PermissionFeatureMatches, matchHandler.ListScorekeepers)).Methods(http.MethodGet)
	api.Handle("/team-matches/{id}/player-matches/{match_order}/scorekeeper/claim", guard(config.PermissionFeatureMatches, matchHandler.ClaimScorekeeper)).Methods(http.MethodPost)
	api.Handle("/team-matches/{id}/player-matches/{match_order}/takeover-requests", guard(config.PermissionFeatureMatches, matchHandler.CreateTakeoverRequest)).Methods(http.MethodPost)
	api.Handle("/team-matches/{id}/takeover-requests/{request_id}", guard(config.PermissionFeatureMatches, matchHandler.GetTakeoverRequest)).Methods(http.MethodGet)
	api.Handle("/team-matches/{id}/takeover-requests/{request_id}", guard(config.PermissionFeatureMatches, matchHandler.UpdateTakeoverRequest)).Methods(http.MethodPatch)

	// A player match's sent result
	api.Handle("/team-matches/{id}/submission/player-matches/{match_order}", guard(config.PermissionFeatureMatches, matchHandler.GetSubmissionPlayerMatch)).Methods(http.MethodGet)
	api.Handle("/team-matches/{id}/submission/player-matches/{match_order}", guard(config.PermissionFeatureMatches, matchHandler.SubmitPlayerMatchResult)).Methods(http.MethodPut)

	// When a player match goes wrong
	api.Handle("/team-matches/{id}/player-matches/{match_order}/reset", guard(config.PermissionFeatureMatches, matchHandler.ResetPlayerMatch)).Methods(http.MethodPut)
	api.Handle("/team-matches/{id}/player-matches/{match_order}/forfeit", guard(config.PermissionFeatureMatches, matchHandler.ForfeitPlayerMatch)).Methods(http.MethodPut)
	api.Handle("/team-matches/{id}/player-matches/{match_order}/replay-request", guard(config.PermissionFeatureMatches, matchHandler.UpsertReplayRequest)).Methods(http.MethodPut)

	// Scorecards: each captain submits, the league operator publishes
	api.Handle("/team-matches/{id}/submission", guard(config.PermissionFeatureMatches, matchHandler.SubmitTeamMatchSubmission)).Methods(http.MethodPut)
	api.Handle("/team-matches/{id}/submissions", guard(config.PermissionFeatureMatches, matchHandler.GetTeamMatchScorecards)).Methods(http.MethodGet)
	api.Handle("/team-matches/{id}/publish", guard(config.PermissionFeatureMatches, matchHandler.PublishTeamMatch)).Methods(http.MethodPut)
}
