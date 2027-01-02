package router

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
	roster "github.com/nguyentanvinh/league-be/internal/team-rosters"
	"github.com/nguyentanvinh/league-be/internal/teams"
)

func (r *Router) registerRosterRoute(api *mux.Router, mw middleware.Middleware, permissionReader roster.PermissionReader) {
	rosterRepo := roster.NewRepo(r.Pool, r.Logger)
	rosterService := roster.NewService(rosterRepo, teams.NewRepo(r.Pool, r.Logger), permissionReader, db.NewTransactor(r.Pool), r.Logger)
	rosterHandler := roster.NewHandler(r.Config, r.Logger, rosterService)

	guard := func(feature config.PermissionFeature, next http.HandlerFunc) http.Handler {
		return mw.RequireSession(mw.RequirePermission(feature, next))
	}

	api.Handle("/teams-roster/{id}", guard(config.PermissionFeatureTeamRosters, rosterHandler.ListRosterPlayersByTeamID)).Methods(http.MethodGet)
	api.Handle("/teams-roster/{id}", guard(config.PermissionFeatureTeamRosters, rosterHandler.AddRosterPlayer)).Methods(http.MethodPost)
	// Before /teams-roster/{id}/{player_id}: mux matches in order, so …/confirm would
	// otherwise hit the transfer.
	api.Handle("/teams-roster/{id}/history", guard(config.PermissionFeatureTeamRosters, rosterHandler.ListRosterEventsByTeamID)).Methods(http.MethodGet)
	api.Handle("/teams-roster/{id}/confirm", guard(config.PermissionFeatureTeamRosters, rosterHandler.GetRosterConfirmationByTeamID)).Methods(http.MethodGet)
	api.Handle("/teams-roster/{id}/confirm", guard(config.PermissionFeatureTeamRosters, rosterHandler.ConfirmRoster)).Methods(http.MethodPatch)
	api.Handle("/teams-roster/{id}/{player_id}", guard(config.PermissionFeatureTeamRosters, rosterHandler.TransferRosterPlayer)).Methods(http.MethodPatch)
	api.Handle("/teams-roster/{id}/{player_id}", guard(config.PermissionFeatureTeamRosters, rosterHandler.RemoveRosterPlayer)).Methods(http.MethodDelete)
}
