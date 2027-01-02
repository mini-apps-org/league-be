package router

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
	"github.com/nguyentanvinh/league-be/internal/venues"
)

func (r *Router) registerVenueRoute(api *mux.Router, mw middleware.Middleware) {
	venueRepo := venues.NewRepo(r.Pool, r.Logger)
	venueService := venues.NewService(venueRepo, r.Logger)
	venueHandler := venues.NewHandler(r.Config, r.Logger, venueService)

	guard := func(feature config.PermissionFeature, next http.HandlerFunc) http.Handler {
		return mw.RequireSession(mw.RequirePermission(feature, next))
	}

	api.Handle("/venues", guard(config.PermissionFeatureVenues, venueHandler.ListVenues)).Methods(http.MethodGet)
	api.Handle("/venues/{id}", guard(config.PermissionFeatureVenues, venueHandler.UpdateVenueByID)).Methods(http.MethodPatch)
}
