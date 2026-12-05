package router

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
)

// mux tries routes in registration order. Registered after /players/{id}, GET
// /players/summary would reach GetPlayerByID with id "summary" and answer "id must be a
// uuid". Matching only, so no handler runs and no database is needed.
func TestPlayerRoutesMatchTheirTemplates(t *testing.T) {
	router := &Router{Config: &config.Config{}, Logger: slog.New(slog.DiscardHandler)}
	api := mux.NewRouter().PathPrefix(PrefixAPIV1).Subrouter()
	router.registerPlayerRoute(api, passThroughMiddleware{})

	const id = "11111111-1111-4111-8111-111111111111"
	tests := []struct {
		method, path, template string
	}{
		{http.MethodGet, "/players/summary", "/players/summary"},
		{http.MethodGet, "/players/" + id, "/players/{id}"},
		{http.MethodGet, "/players/" + id + "/history", "/players/{id}/history"},
		{http.MethodDelete, "/players/" + id + "/permanent", "/players/{id}/permanent"},
		{http.MethodDelete, "/players/" + id, "/players/{id}"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			var match mux.RouteMatch
			if !api.Match(httptest.NewRequest(tt.method, PrefixAPIV1+tt.path, nil), &match) {
				t.Fatal("no route matched")
			}
			template, err := match.Route.GetPathTemplate()
			if err != nil {
				t.Fatal(err)
			}
			if template != PrefixAPIV1+tt.template {
				t.Errorf("matched %s, want %s", template, PrefixAPIV1+tt.template)
			}
		})
	}
}
