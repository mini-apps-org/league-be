package router

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
	"github.com/nguyentanvinh/league-be/internal/schedules"
)

func (r *Router) registerScheduleRoute(api *mux.Router, mw middleware.Middleware) {
	scheduleRepo := schedules.NewRepo(r.Pool, r.Logger)
	scheduleService := schedules.NewService(scheduleRepo, db.NewTransactor(r.Pool), r.Logger)
	scheduleHandler := schedules.NewHandler(r.Config, r.Logger, scheduleService)

	guard := func(feature config.PermissionFeature, next http.HandlerFunc) http.Handler {
		return mw.RequireSession(mw.RequirePermission(feature, next))
	}

	api.Handle("/sessions/{id}/schedules", guard(config.PermissionFeatureSchedules, scheduleHandler.ListSessionSchedules)).Methods(http.MethodGet)
	api.Handle("/sessions/{id}/no-play-dates", guard(config.PermissionFeatureSchedules, scheduleHandler.ListSessionNoPlayDates)).Methods(http.MethodGet)
	api.Handle("/sessions/{id}/no-play-dates", guard(config.PermissionFeatureSchedules, scheduleHandler.ReplaceSessionNoPlayDates)).Methods(http.MethodPut)
	api.Handle("/divisions/{id}/schedule", guard(config.PermissionFeatureSchedules, scheduleHandler.GetScheduleByDivisionID)).Methods(http.MethodGet)
	api.Handle("/divisions/{id}/schedule", guard(config.PermissionFeatureSchedules, scheduleHandler.GenerateSchedule)).Methods(http.MethodPut)
	api.Handle("/divisions/{id}/schedule", guard(config.PermissionFeatureSchedules, scheduleHandler.DeleteDraftSchedule)).Methods(http.MethodDelete)
	api.Handle("/divisions/{id}/schedule/publish", guard(config.PermissionFeatureSchedules, scheduleHandler.PublishSchedule)).Methods(http.MethodPut)
	api.Handle("/divisions/{id}/schedule/matches", guard(config.PermissionFeatureSchedules, scheduleHandler.CreateMatch)).Methods(http.MethodPost)
	api.Handle("/divisions/{id}/schedule/matches/{match_id}", guard(config.PermissionFeatureSchedules, scheduleHandler.UpdateMatchByID)).Methods(http.MethodPatch)
	api.Handle("/divisions/{id}/schedule/matches/{match_id}", guard(config.PermissionFeatureSchedules, scheduleHandler.DeleteMatchByID)).Methods(http.MethodDelete)
	api.Handle("/divisions/{id}/schedule/matches/{match_id}/checks", guard(config.PermissionFeatureSchedules, scheduleHandler.CheckMatchUpdate)).Methods(http.MethodPost)
	api.Handle("/divisions/{id}/schedule/change-previews", guard(config.PermissionFeatureSchedules, scheduleHandler.PreviewSeasonChange)).Methods(http.MethodPost)
	api.Handle("/divisions/{id}/schedule/changes", guard(config.PermissionFeatureSchedules, scheduleHandler.ApplySeasonChange)).Methods(http.MethodPost)
	api.Handle("/divisions/{id}/schedule/changes", guard(config.PermissionFeatureSchedules, scheduleHandler.ListScheduleChanges)).Methods(http.MethodGet)
	api.Handle("/divisions/{id}/no-play-dates", guard(config.PermissionFeatureSchedules, scheduleHandler.ListDivisionNoPlayDates)).Methods(http.MethodGet)
	api.Handle("/divisions/{id}/no-play-dates", guard(config.PermissionFeatureSchedules, scheduleHandler.ReplaceDivisionNoPlayDates)).Methods(http.MethodPut)

	// Players read these, so they ask for match.read, not schedule.read.
	api.Handle("/me/schedule", guard(config.PermissionFeatureMatches, scheduleHandler.GetPlayerSchedule)).Methods(http.MethodGet)
	api.Handle("/divisions/{id}/team-matches", guard(config.PermissionFeatureMatches, scheduleHandler.GetDivisionSeason)).Methods(http.MethodGet)
}
