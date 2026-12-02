package router

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/divisions"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
)

func (r *Router) registerDivisionRoute(api *mux.Router, mw middleware.Middleware) {
	divisionRepo := divisions.NewRepo(r.Pool, r.Logger)
	divisionService := divisions.NewService(divisionRepo, r.Logger)
	divisionHandler := divisions.NewHandler(r.Config, divisionService)

	guard := func(feature config.PermissionFeature, next http.HandlerFunc) http.Handler {
		return mw.RequireSession(mw.RequirePermission(feature, next))
	}

	api.Handle("/divisions", guard(config.PermissionFeatureDivisions, divisionHandler.ListDivisions)).Methods(http.MethodGet)
}
