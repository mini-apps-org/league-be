package router

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
	"github.com/nguyentanvinh/league-be/internal/players"
)

func (r *Router) registerPlayerRoute(api *mux.Router, mw middleware.Middleware) {
	playerRepo := players.NewRepo(r.Pool, r.Logger)
	playerService := players.NewService(playerRepo, db.NewTransactor(r.Pool), r.Logger)
	playerHandler := players.NewHandler(r.Config, r.Logger, playerService)

	guard := func(feature config.PermissionFeature, next http.HandlerFunc) http.Handler {
		return mw.RequireSession(mw.RequirePermission(feature, next))
	}

	api.Handle("/players", guard(config.PermissionFeaturePlayers, playerHandler.ListPlayers)).Methods(http.MethodGet)
	api.Handle("/players", guard(config.PermissionFeaturePlayers, playerHandler.CreatePlayer)).Methods(http.MethodPost)
	// Before /players/{id}: mux matches in order, so "summary" would otherwise be read as an id.
	api.Handle("/players/summary", guard(config.PermissionFeaturePlayers, playerHandler.GetPlayersSummary)).Methods(http.MethodGet)
	api.Handle("/players/{id}", guard(config.PermissionFeaturePlayers, playerHandler.GetPlayerByID)).Methods(http.MethodGet)
	api.Handle("/players/{id}", guard(config.PermissionFeaturePlayers, playerHandler.UpdatePlayerByID)).Methods(http.MethodPatch)
	api.Handle("/players/{id}", guard(config.PermissionFeaturePlayers, playerHandler.DeletePlayerByID)).Methods(http.MethodDelete)
	api.Handle("/players/{id}/history", guard(config.PermissionFeaturePlayers, playerHandler.ListPlayerPastTeams)).Methods(http.MethodGet)
	api.Handle("/players/{id}/permanent", guard(config.PermissionFeaturePlayers, playerHandler.PermanentDeletePlayerByID)).Methods(http.MethodDelete)
}
