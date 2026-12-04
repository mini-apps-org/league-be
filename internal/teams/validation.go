package teams

import (
	"regexp"

	"github.com/go-playground/validator/v10"

	"github.com/nguyentanvinh/league-be/internal/platform/validation"
)

// Rules the frontend keys its copy on. Never rename one that has shipped.
const (
	ruleTeamCode           = "team_code"
	ruleActiveRosterPlayer = "active_roster_player"
)

const (
	teamCodeMessage           = " must be 5 characters of 0-9 and A-Z: region, host location, team sequence"
	captainNotOnRosterMessage = "captain_player_id must be a player on the team's active roster"
	noTeamFieldMessage        = "supply at least one of team_code, name, captain_player_id or venue_id"
)

// teamCodePattern is XXyyA (region, host location, team sequence); the schema doesn't check it.
var teamCodePattern = regexp.MustCompile(`^[0-9A-Z]{5}$`)

// ValidationRules are the teams tags the router registers once at startup.
func ValidationRules() []validation.Rule {
	return []validation.Rule{
		{
			Tag:     ruleTeamCode,
			Check:   func(fl validator.FieldLevel) bool { return teamCodePattern.MatchString(fl.Field().String()) },
			Message: func(field string) string { return field + teamCodeMessage },
		},
	}
}
