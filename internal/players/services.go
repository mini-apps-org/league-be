package players

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	minFullNameLength         = 2
	maxFullNameLength         = 80
	maxSkillLevelReasonLength = 200
	maxSearchQueryLength      = 100
)

// pastTeamsSort is the one order ListPlayerPastTeams pages in; cursors carry it.
var pastTeamsSort = model.SortParams{Field: "left_at", Desc: true}

type Service interface {
	CreatePlayer(ctx context.Context, params CreatePlayerServiceParams) (*Player, error)
	GetPlayerByID(ctx context.Context, id string) (*PlayerProfile, error)
	ListPlayers(ctx context.Context, params ListPlayersServiceParams) (*model.CursorResponse[Player], error)
	UpdatePlayerByID(ctx context.Context, id string, params UpdatePlayerServiceParams) (*Player, error)
	DeletePlayerByID(ctx context.Context, id, changedBy string) error
	PermanentDeletePlayerByID(ctx context.Context, id string) error
	ListPlayerPastTeams(ctx context.Context, id string, page model.CursorParams) (*model.CursorResponse[PlayerPastTeam], error)
	GetPlayersSummary(ctx context.Context) (*PlayersSummary, error)
}

type service struct {
	repo       Repository
	transactor db.Transactor
	logger     *slog.Logger
}

func NewService(repo Repository, transactor db.Transactor, logger *slog.Logger) Service {
	return &service{
		repo:       repo,
		transactor: transactor,
		logger:     logger.With(slog.String("component", "players.service")),
	}
}

func (s *service) CreatePlayer(ctx context.Context, params CreatePlayerServiceParams) (*Player, error) {
	params.FullName = strings.TrimSpace(params.FullName)
	if params.Status == "" {
		params.Status = PlayerStatusActive
	}

	if err := validateFullName(params.FullName); err != nil {
		return nil, err
	}
	if err := validateSkillLevel(params.SkillLevel); err != nil {
		return nil, err
	}
	if err := validatePlayerStatus(params.Status); err != nil {
		return nil, err
	}

	player, err := s.repo.CreatePlayer(ctx, params)
	if err != nil {
		return nil, handler.MapFeatureError(err, playerErrorMappings)
	}
	player.ActiveTeams = []PlayerTeam{}
	return player, nil
}

func (s *service) GetPlayerByID(ctx context.Context, id string) (*PlayerProfile, error) {
	player, err := s.repo.GetPlayerByID(ctx, id)
	if err != nil {
		return nil, handler.MapFeatureError(err, playerErrorMappings)
	}

	players := []Player{*player}
	if err := s.attachActiveTeams(ctx, players); err != nil {
		return nil, err
	}
	stats, err := s.repo.GetPlayerSeasonStats(ctx, id)
	if err != nil {
		return nil, err
	}
	return &PlayerProfile{Player: players[0], Stats: *stats}, nil
}

func (s *service) ListPlayers(ctx context.Context, params ListPlayersServiceParams) (*model.CursorResponse[Player], error) {
	query, err := normaliseSearchQuery(params.Query)
	if err != nil {
		return nil, err
	}
	params.Query = query

	if params.SkillLevel != 0 {
		if err := validateSkillLevel(params.SkillLevel); err != nil {
			return nil, err
		}
	}
	if params.Status != "" {
		if err := validatePlayerStatus(params.Status); err != nil {
			return nil, err
		}
	}
	if params.TeamID != "" {
		if err := common.ValidateUUID(params.TeamID); err != nil {
			return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "team_id must be a uuid", err)
		}
	}
	if params.FreeOn != 0 && (params.FreeOn < 1 || params.FreeOn > 7) {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "free_on must be a weekday from 1 (Monday) to 7 (Sunday)", nil)
	}
	if err := normalisePage(&params.Page, params.Sort); err != nil {
		return nil, err
	}

	total, err := model.CountOnFirstPage(params.Page, func() (int64, error) { return s.repo.CountPlayers(ctx, params) })
	if err != nil {
		return nil, err
	}

	players, err := s.repo.ListPlayers(ctx, params)
	if err != nil {
		return nil, err
	}
	page := model.NewCursorResponse(players, params.Page.Limit, func(player Player) model.Cursor {
		return model.Cursor{Sort: params.Sort.String(), LastValue: playerSortValue(player, params.Sort.Field), LastID: player.ID}
	})
	page.Total = total

	if err := s.attachActiveTeams(ctx, page.Items); err != nil {
		return nil, err
	}
	return page, nil
}

// UpdatePlayerByID changes the supplied fields. A skill level change locks the row, updates
// it and writes skill_level_history in one transaction, so the history's old level is the
// one replaced even under concurrent edits; an unchanged level writes no history.
func (s *service) UpdatePlayerByID(ctx context.Context, id string, params UpdatePlayerServiceParams) (*Player, error) {
	if err := normaliseUpdatePlayerParams(&params); err != nil {
		return nil, err
	}

	var player *Player
	if params.SkillLevel == nil {
		updated, err := s.repo.UpdatePlayerByID(ctx, id, params)
		if err != nil {
			return nil, handler.MapFeatureError(err, playerErrorMappings)
		}
		player = updated
	} else {
		err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
			current, err := s.repo.GetPlayerByIDForUpdate(txCtx, id)
			if err != nil {
				return err
			}
			updated, err := s.repo.UpdatePlayerByID(txCtx, id, params)
			if err != nil {
				return err
			}
			player = updated

			if current.SkillLevel == *params.SkillLevel {
				return nil
			}
			return s.repo.CreateSkillLevelHistory(txCtx, CreateSkillLevelHistoryParams{
				PlayerID:      id,
				OldSkillLevel: current.SkillLevel,
				NewSkillLevel: *params.SkillLevel,
				Reason:        params.SkillLevelReason,
				ChangedBy:     params.ChangedBy,
			})
		})
		if err != nil {
			return nil, handler.MapFeatureError(err, playerErrorMappings)
		}
	}

	players := []Player{*player}
	if err := s.attachActiveTeams(ctx, players); err != nil {
		return nil, err
	}
	return &players[0], nil
}

func (s *service) DeletePlayerByID(ctx context.Context, id, changedBy string) error {
	return handler.MapFeatureError(s.repo.SoftDeletePlayerByID(ctx, id, changedBy), playerErrorMappings)
}

func (s *service) PermanentDeletePlayerByID(ctx context.Context, id string) error {
	return handler.MapFeatureError(s.repo.PermanentDeletePlayerByID(ctx, id), playerErrorMappings)
}

func (s *service) ListPlayerPastTeams(ctx context.Context, id string, page model.CursorParams) (*model.CursorResponse[PlayerPastTeam], error) {
	if err := page.Normalise(pastTeamsSort); err != nil {
		return nil, err
	}
	if after := page.After; after != nil {
		if common.ValidateUUID(after.LastID) != nil {
			return nil, model.InvalidCursorError()
		}
		if _, err := time.Parse(time.RFC3339Nano, after.LastValue); err != nil {
			return nil, model.InvalidCursorError()
		}
	}

	// A missing or deleted player is a 404, not an empty history.
	if _, err := s.repo.GetPlayerByID(ctx, id); err != nil {
		return nil, handler.MapFeatureError(err, playerErrorMappings)
	}

	pastTeams, err := s.repo.ListPlayerPastTeams(ctx, id, page)
	if err != nil {
		return nil, err
	}
	return model.NewCursorResponse(pastTeams, page.Limit, func(pastTeam PlayerPastTeam) model.Cursor {
		return model.Cursor{Sort: pastTeamsSort.String(), LastValue: pastTeam.LeftAt.Format(time.RFC3339Nano), LastID: pastTeam.ID}
	}), nil
}

func (s *service) GetPlayersSummary(ctx context.Context) (*PlayersSummary, error) {
	return s.repo.GetPlayersSummary(ctx)
}

// attachActiveTeams fills each player's ActiveTeams from one query for the whole slice. A free
// agent gets an empty slice, so it encodes as [] rather than null.
func (s *service) attachActiveTeams(ctx context.Context, players []Player) error {
	if len(players) == 0 {
		return nil
	}

	ids := make([]string, len(players))
	for i, player := range players {
		ids[i] = player.ID
	}
	teams, err := s.repo.ListActiveTeamsByPlayerIDs(ctx, ids)
	if err != nil {
		return err
	}

	teamsByPlayerID := make(map[string][]PlayerTeam, len(players))
	for _, team := range teams {
		teamsByPlayerID[team.PlayerID] = append(teamsByPlayerID[team.PlayerID], team)
	}
	for i := range players {
		players[i].ActiveTeams = teamsByPlayerID[players[i].ID]
		if players[i].ActiveTeams == nil {
			players[i].ActiveTeams = []PlayerTeam{}
		}
	}
	return nil
}

// normaliseUpdatePlayerParams trims and checks the supplied fields. A reason is only
// meaningful with a level, and an empty one is stored as NULL.
func normaliseUpdatePlayerParams(params *UpdatePlayerServiceParams) error {
	if params.FullName == nil && params.SkillLevel == nil && params.IsPaid == nil && params.Status == nil {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, "supply at least one of full_name, skill_level, is_paid or status", nil)
	}

	if params.FullName != nil {
		trimmed := strings.TrimSpace(*params.FullName)
		if err := validateFullName(trimmed); err != nil {
			return err
		}
		params.FullName = &trimmed
	}
	if params.SkillLevel != nil {
		if err := validateSkillLevel(*params.SkillLevel); err != nil {
			return err
		}
	}
	if params.Status != nil {
		if err := validatePlayerStatus(*params.Status); err != nil {
			return err
		}
	}

	if params.SkillLevelReason != nil {
		if params.SkillLevel == nil {
			return handler.ErrorWithMessage(handler.CodeValidationFailed, "skill_level_reason needs skill_level", nil)
		}
		reason := strings.TrimSpace(*params.SkillLevelReason)
		if utf8.RuneCountInString(reason) > maxSkillLevelReasonLength {
			return handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("skill_level_reason must be at most %d characters", maxSkillLevelReasonLength), nil)
		}
		params.SkillLevelReason = &reason
		if reason == "" {
			params.SkillLevelReason = nil
		}
	}
	return nil
}

// normalisePage bounds the page and decodes its cursor, then checks the cursor's values
// parse as the sort column's type. The cursor is client-held, so an edited one must stop
// at a 400 rather than reach Postgres as a failed cast and a 500.
func normalisePage(page *model.CursorParams, sort model.SortParams) error {
	if err := page.Normalise(sort); err != nil {
		return err
	}
	if page.After == nil {
		return nil
	}

	if err := common.ValidateUUID(page.After.LastID); err != nil {
		return model.InvalidCursorError()
	}

	var err error
	switch sort.Field {
	case PlayerSortBySkillLevel:
		_, err = strconv.ParseInt(page.After.LastValue, 10, 16)
	case PlayerSortByCreatedAt:
		_, err = time.Parse(time.RFC3339Nano, page.After.LastValue)
	}
	if err != nil {
		return model.InvalidCursorError()
	}
	return nil
}

// playerSortValue is the row's value in the sort column, as a cursor carries it. Keep in
// step with playerSortColumn.
func playerSortValue(player Player, field string) string {
	switch field {
	case PlayerSortBySkillLevel:
		return strconv.Itoa(int(player.SkillLevel))
	case PlayerSortByMemberID:
		return player.MemberID
	case PlayerSortByCreatedAt:
		return player.CreatedAt.Format(time.RFC3339Nano)
	default:
		return player.FullName
	}
}

// validateFullName counts runes, not bytes, so Vietnamese names are not cut short.
func validateFullName(fullName string) error {
	length := utf8.RuneCountInString(fullName)
	if length < minFullNameLength || length > maxFullNameLength {
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("full_name must be %d to %d characters", minFullNameLength, maxFullNameLength), nil)
	}
	return nil
}

func validateSkillLevel(skillLevel int16) error {
	if skillLevel < minSkillLevel || skillLevel > maxSkillLevel {
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("skill_level must be from %d to %d", minSkillLevel, maxSkillLevel), nil)
	}
	return nil
}

// validatePlayerStatus is the only guard on players.status: the schema has no CHECK.
func validatePlayerStatus(status string) error {
	if !slices.Contains(playerStatuses, status) {
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			"status must be one of "+strings.Join(playerStatuses, ", "), nil)
	}
	return nil
}

// normaliseSearchQuery trims ?q; blank means no search.
func normaliseSearchQuery(query string) (string, error) {
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > maxSearchQueryLength {
		return "", handler.ErrorWithMessage(handler.CodeValidationFailed, fmt.Sprintf("q must be at most %d characters", maxSearchQueryLength), nil)
	}
	return query, nil
}
