package matches

import (
	"context"
	"fmt"
)

// UpdateTeamMatchFirstPutUp saves the coin flip's outcome and starts the night. It is saved
// once: the WHERE matches only a SCHEDULED night, so two phones saving at once cannot both
// succeed, and nothing is read before the write.
func (r *repository) UpdateTeamMatchFirstPutUp(ctx context.Context, id string, params UpdateTeamMatchFirstPutUpServiceParams) error {
	const query = `
UPDATE team_matches
SET first_put_up_side   = $2,
    first_put_up_set_by = $3,
    first_put_up_set_at = now(),
    status              = 'IN_PROGRESS',
    updated_at          = now()
WHERE id = $1
  AND status = 'SCHEDULED'
  AND NOT EXISTS (
      SELECT 1 FROM player_matches
      WHERE player_matches.team_match_id = $1
        AND (player_matches.home_player_id IS NOT NULL OR player_matches.away_player_id IS NOT NULL)
  )`
	args := []any{
		id,                     // $1 team match id
		params.FirstPutUpSide,  // $2 first_put_up_side
		params.FirstPutUpSetBy, // $3 first_put_up_set_by
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: update first put-up of team match %s: %w", id, err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}

	if _, err := r.GetTeamMatchByID(ctx, id); err != nil {
		return err
	}
	return ErrFirstPutUpAlreadySet
}
