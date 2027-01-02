package router

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/middleware"
)

func serveScheduleRoute(t *testing.T, permissions grantedPermissions, method, path, body string) (int, handler.ErrorCode) {
	t.Helper()
	router := &Router{Config: &config.Config{}, Logger: slog.New(slog.DiscardHandler)}
	mw := middleware.New(router.Config, "csrf", signedInSession{}, permissions, router.Logger)
	api := mux.NewRouter().PathPrefix(PrefixAPIV1).Subrouter()
	router.registerScheduleRoute(api, mw)

	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, httptest.NewRequest(method, PrefixAPIV1+path, strings.NewReader(body)))
	var response handler.ErrorResponse
	_ = json.Unmarshal(recorder.Body.Bytes(), &response)
	return recorder.Code, response.Error.Code
}

// Every player holds match.* for scorekeeping, so a schedule route guarded by it would let any
// player rewrite a season or read a draft. Requests are malformed: past the permission check the
// handler answers 400 before it needs a database.
func TestScheduleRoutesRequireSchedulePermission(t *testing.T) {
	playerPermissions := grantedPermissions{"match.read", "match.create", "match.update", "session.read", "division.read"}
	routes := []struct {
		method, path, permission string
	}{
		{http.MethodGet, "/sessions/x/schedules", "schedule.read"},
		{http.MethodGet, "/sessions/x/no-play-dates", "schedule.read"},
		{http.MethodPut, "/sessions/x/no-play-dates", "schedule.update"},
		{http.MethodGet, "/divisions/x/schedule", "schedule.read"},
		{http.MethodPut, "/divisions/x/schedule", "schedule.update"},
		{http.MethodDelete, "/divisions/x/schedule", "schedule.delete"},
		{http.MethodPut, "/divisions/x/schedule/publish", "schedule.update"},
		{http.MethodPost, "/divisions/x/schedule/matches", "schedule.create"},
		{http.MethodPatch, "/divisions/x/schedule/matches/x", "schedule.update"},
		{http.MethodDelete, "/divisions/x/schedule/matches/x", "schedule.delete"},
		{http.MethodPost, "/divisions/x/schedule/matches/x/checks", "schedule.create"},
		{http.MethodPost, "/divisions/x/schedule/change-previews", "schedule.create"},
		{http.MethodPost, "/divisions/x/schedule/changes", "schedule.create"},
		{http.MethodGet, "/divisions/x/schedule/changes", "schedule.read"},
		{http.MethodGet, "/divisions/x/no-play-dates", "schedule.read"},
		{http.MethodPut, "/divisions/x/no-play-dates", "schedule.update"},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			if status, code := serveScheduleRoute(t, playerPermissions, route.method, route.path, "{}"); code != handler.CodePermissionDenied {
				t.Errorf("a player got %d/%d, want %d", status, code, handler.CodePermissionDenied)
			}
			if status, code := serveScheduleRoute(t, grantedPermissions{route.permission}, route.method, route.path, "{}"); status != http.StatusBadRequest {
				t.Errorf("with %s: got %d/%d, want the handler's 400", route.permission, status, code)
			}
		})
	}
}

func TestPlayerScheduleRoutesNeedOnlyMatchRead(t *testing.T) {
	if status, code := serveScheduleRoute(t, grantedPermissions{"match.read"}, http.MethodGet, "/divisions/x/team-matches", ""); status != http.StatusBadRequest {
		t.Errorf("with match.read: got %d/%d, want the handler's 400", status, code)
	}
	for _, path := range []string{"/divisions/x/team-matches", "/me/schedule"} {
		if _, code := serveScheduleRoute(t, grantedPermissions{"schedule.read"}, http.MethodGet, path, ""); code != handler.CodePermissionDenied {
			t.Errorf("%s without match.read: code %d, want %d", path, code, handler.CodePermissionDenied)
		}
	}
}
