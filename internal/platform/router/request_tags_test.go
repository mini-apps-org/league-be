package router

import (
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/divisions"
	"github.com/nguyentanvinh/league-be/internal/matches"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/players"
	"github.com/nguyentanvinh/league-be/internal/roles"
	"github.com/nguyentanvinh/league-be/internal/schedules"
	"github.com/nguyentanvinh/league-be/internal/sessions"
	roster "github.com/nguyentanvinh/league-be/internal/team-rosters"
	"github.com/nguyentanvinh/league-be/internal/teams"
	"github.com/nguyentanvinh/league-be/internal/venues"
)

// requestBodies is every JSON request body. Struct types nested in a slice (racks,
// chosen_submissions) are listed too: the validator parses a nested type's tags only
// when it reaches an element, and "{}" has none.
var requestBodies = []any{
	divisions.BulkDeleteDivisionsRequest{},
	divisions.CreateDivisionRequest{},
	divisions.UpdateDivisionRequest{},
	matches.ForfeitPlayerMatchRequest{},
	matches.PublishChosenSubmissionRequest{},
	matches.PublishTeamMatchRequest{},
	matches.PutUpPlayerMatchRequest{},
	matches.SubmitPlayerMatchResultRequest{},
	matches.SubmitRackRequest{},
	matches.UpdateTakeoverRequestRequest{},
	matches.UpdateTeamMatchFirstPutUpRequest{},
	matches.UpsertReplayRequestRequest{},
	players.CreatePlayerRequest{},
	players.UpdatePlayerRequest{},
	roles.CreateRoleRequest{},
	roles.UpdateRoleRequest{},
	roster.AddRosterPlayerRequest{},
	roster.TransferRosterPlayerRequest{},
	schedules.ApplySeasonChangeRequest{},
	schedules.CreateMatchRequest{},
	schedules.DeleteMatchRequest{},
	schedules.DivisionNoPlayDateRequest{},
	schedules.GenerateScheduleRequest{},
	schedules.PreviewSeasonChangeRequest{},
	schedules.PublishScheduleRequest{},
	schedules.ReplaceDivisionNoPlayDatesRequest{},
	schedules.ReplaceSessionNoPlayDatesRequest{},
	schedules.SeasonChangeRequest{},
	schedules.SessionNoPlayDateRequest{},
	schedules.UpdateMatchRequest{},
	sessions.BulkDeleteSessionsRequest{},
	sessions.CreateSessionRequest{},
	sessions.UpdateSessionRequest{},
	teams.BulkDeleteTeamsRequest{},
	teams.CreateTeamRequest{},
	teams.UpdateTeamRequest{},
	venues.UpdateVenueRequest{},
}

// A misspelt tag (`omitempt`) compiles, and the validator panics on it the first time a
// request of that type arrives. Decoding "{}" into each body parses every tag here instead.
func TestRequestBodyValidateTagsParse(t *testing.T) {
	h := handler.New(nil, slog.New(slog.DiscardHandler))

	for _, body := range requestBodies {
		bodyType := reflect.TypeOf(body)
		t.Run(bodyType.String(), func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("validate tags of %s do not parse: %v", bodyType, recovered)
				}
			}()

			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}"))
			// A validation failure is expected for most bodies; only a panic is a bad tag.
			_ = h.DecodeJSON(httptest.NewRecorder(), r, reflect.New(bodyType).Interface())
		})
	}
}

// TestRequestBodiesListsEveryRequest keeps requestBodies complete: any struct named
// …Request with a json tag under internal/ must be in it.
func TestRequestBodiesListsEveryRequest(t *testing.T) {
	listed := map[string]bool{}
	for _, body := range requestBodies {
		listed[reflect.TypeOf(body).Name()] = true
	}

	var missing []string
	for _, name := range jsonRequestStructNames(t, filepath.Join("..", "..")) {
		if !listed[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Errorf("add these to requestBodies: %s", strings.Join(missing, ", "))
	}
}

func jsonRequestStructNames(t *testing.T, root string) []string {
	t.Helper()

	var names []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			spec, ok := node.(*ast.TypeSpec)
			if !ok || !strings.HasSuffix(spec.Name.Name, "Request") {
				return true
			}
			if structType, ok := spec.Type.(*ast.StructType); ok && hasJSONTag(structType) {
				names = append(names, spec.Name.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("scan request structs: %v", err)
	}
	return names
}

// hasJSONTag tells a request body from a database row that happens to be named …Request
// (matches.TakeoverRequest, matches.ReplayRequest carry db tags only).
func hasJSONTag(structType *ast.StructType) bool {
	for _, field := range structType.Fields.List {
		if field.Tag != nil && strings.Contains(field.Tag.Value, `json:"`) {
			return true
		}
	}
	return false
}
