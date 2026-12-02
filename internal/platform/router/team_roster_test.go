package router

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
)

// PATCH …/confirm must reach the confirm handler (401003 with no user), not the transfer
// route with player_id "confirm".
func TestRosterConfirmRouteReachesConfirmHandler(t *testing.T) {
	router := &Router{Config: &config.Config{}, Logger: slog.New(slog.DiscardHandler)}
	api := mux.NewRouter().PathPrefix(PrefixAPIV1).Subrouter()
	router.registerRosterRoute(api, passThroughMiddleware{}, nil)

	request := httptest.NewRequest(http.MethodPatch, PrefixAPIV1+"/teams-roster/11111111-1111-4111-8111-111111111111/confirm", nil)
	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, request)

	if body := recorder.Body.String(); !strings.Contains(body, "401003") {
		t.Errorf("PATCH confirm reached the wrong handler: %d %s", recorder.Code, body)
	}
}
