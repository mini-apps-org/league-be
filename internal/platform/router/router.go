package router

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	httpSwagger "github.com/swaggo/http-swagger"

	"github.com/nguyentanvinh/league-be/internal/auth"
	"github.com/nguyentanvinh/league-be/internal/permissions"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
	"github.com/nguyentanvinh/league-be/internal/platform/validation"
	"github.com/nguyentanvinh/league-be/internal/teams"
)

const (
	PrefixAPIV1       = "/api/v1"
	PathSwagger       = "/swagger"
	PathSwaggerPrefix = "/swagger/"
	PathSwaggerUI     = "/swagger/index.html"
)

type Router struct {
	Config *config.Config
	Pool   *pgxpool.Pool
	Logger *slog.Logger // handed to every service and repository
}

func (r *Router) NewRouter(ctx context.Context) (*mux.Router, error) {
	authHandler, err := r.newAuthHandler(ctx)
	if err != nil {
		return nil, err
	}

	validator, err := newRequestValidator()
	if err != nil {
		return nil, err
	}

	permissionService := permissions.NewService(permissions.NewRepo(r.Pool, r.Logger), r.Logger)

	mw := middleware.New(r.Config, auth.CSRFCookieName(r.Config), authHandler, permissionService)

	router := mux.NewRouter()
	router.Use(mw.Trace)
	// Before CSRF, session and permission checks, so their rejections are counted.
	router.Use(mw.RecordRequestMetrics)
	router.Use(mw.SecurityHeaders)

	if r.Config.IsProduction() {
		router.Use(mw.HSTS)
	}

	handleSwagger(router)

	api := router.PathPrefix(PrefixAPIV1).Subrouter()

	api.Use(mw.RequireCSRF)

	r.registerHealthRoute(api)
	registerAuthRoute(api, authHandler, mw)
	r.registerRoleRoute(api, mw, permissionService)
	r.registerTeamRoute(api, mw, validator)
	r.registerSessionRoute(api, mw)
	r.registerRosterRoute(api, mw, permissionService)
	r.registerDivisionRoute(api, mw)
	r.registerVenueRoute(api, mw)
	r.registerPlayerRoute(api, mw)

	return router, nil
}

func newRequestValidator() (*validation.Validator, error) {
	return validation.New(teams.ValidationRules()...)
}

// NewMetricsRouter serves /metrics alone, for a listener separate from the API.
func NewMetricsRouter() *mux.Router {
	router := mux.NewRouter()
	router.Handle("/metrics", promhttp.Handler()).Methods(http.MethodGet)
	return router
}

func handleSwagger(router *mux.Router) {
	router.HandleFunc(PathSwagger, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, PathSwaggerUI, http.StatusMovedPermanently)
	}).Methods(http.MethodGet)

	router.PathPrefix(PathSwaggerPrefix).Handler(httpSwagger.Handler(
		httpSwagger.URL("doc.json"),
	)).Methods(http.MethodGet)
}
