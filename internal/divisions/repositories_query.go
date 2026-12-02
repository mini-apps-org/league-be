package divisions

import (
	"context"
	"fmt"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

func (r *repository) ListDivisions(ctx context.Context, params ListDivisionsServiceParams) ([]Division, error) {
	var (
		filter = "TRUE"
		args   []any
	)
	if after := params.Page.After; after != nil {
		args = append(args, after.LastValue, after.LastID)
		filter = "(name, id) > ($1::text, $2::uuid)"
	}
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf("SELECT %s FROM divisions WHERE %s ORDER BY name, id LIMIT $%d",
		divisionColumns, filter, len(args))

	divisions, err := repo.QueryAll[Division](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("divisions: list divisions: %w", err)
	}
	return divisions, nil
}
