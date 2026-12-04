package router

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
	"github.com/nguyentanvinh/league-be/internal/platform/validation"
	"github.com/nguyentanvinh/league-be/internal/teams"
)

func (r *Router) registerTeamRoute(api *mux.Router, mw middleware.Middleware, validator *validation.Validator) {
	teamRepo := teams.NewRepo(r.Pool, r.Logger)
	teamService := teams.NewService(teamRepo, r.Logger)
	teamHandler := teams.NewHandler(r.Config, validator, teamService)

	guard := func(feature config.PermissionFeature, next http.HandlerFunc) http.Handler {
		return mw.RequireSession(mw.RequirePermission(feature, next))
	}

	api.Handle("/teams", guard(config.PermissionFeatureTeams, teamHandler.ListTeams)).Methods(http.MethodGet)
	api.Handle("/teams", guard(config.PermissionFeatureTeams, teamHandler.CreateTeam)).Methods(http.MethodPost)
	api.Handle("/teams", guard(config.PermissionFeatureTeams, teamHandler.BulkSoftDeleteTeams)).Methods(http.MethodDelete)
	api.Handle("/teams/permanent", guard(config.PermissionFeatureTeams, teamHandler.BulkPermanentDeleteTeams)).Methods(http.MethodDelete)
	api.Handle("/teams/{id}", guard(config.PermissionFeatureTeams, teamHandler.GetTeamByID)).Methods(http.MethodGet)
	api.Handle("/teams/{id}", guard(config.PermissionFeatureTeams, teamHandler.UpdateTeamByID)).Methods(http.MethodPatch)
	api.Handle("/teams/{id}", guard(config.PermissionFeatureTeams, teamHandler.DeleteTeamByID)).Methods(http.MethodDelete)
	api.Handle("/teams/{id}/permanent", guard(config.PermissionFeatureTeams, teamHandler.PermanentDeleteTeam)).Methods(http.MethodDelete)
}
