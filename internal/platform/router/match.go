package router

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/matches"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
)

func (r *Router) registerMatchRoute(api *mux.Router, mw middleware.Middleware, permissionReader matches.PermissionReader) {
	matchRepo := matches.NewRepo(r.Pool, r.Logger)
	matchService := matches.NewService(matchRepo, permissionReader, r.Logger)
	matchHandler := matches.NewHandler(r.Config, matchService)

	guard := func(feature config.PermissionFeature, next http.HandlerFunc) http.Handler {
		return mw.RequireSession(mw.RequirePermission(feature, next))
	}

	api.Handle("/team-matches/{id}", guard(config.PermissionFeatureMatches, matchHandler.GetTeamMatchByID)).Methods(http.MethodGet)
	api.Handle("/team-matches/{id}/first-put-up", guard(config.PermissionFeatureMatches, matchHandler.UpdateTeamMatchFirstPutUp)).Methods(http.MethodPut)
}
