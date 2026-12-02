package divisions

import (
	"net/http"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

type Handler struct {
	handler.Handler
	service Service
}

func NewHandler(cfg *config.Config, service Service) Handler {
	return Handler{Handler: handler.Handler{Config: cfg}, service: service}
}

// @Summary		List divisions
// @Description	Paged by name: `limit` rows per page (default 10). Pass `metadata.next_cursor` back as `cursor` for the next page; it is null on the last page.
// @Tags			divisions
// @Produce		json
// @Param			limit	query		int		false	"rows per page, 1-200 (default 10)"
// @Param			cursor	query		string	false	"metadata.next_cursor of the previous page"
// @Success		200		{object}	handler.SuccessResponse[[]divisions.DivisionResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Router			/divisions [get]
func (h *Handler) ListDivisions(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	limit, err := model.ParseLimit(query.Get("limit"))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	page, err := h.service.ListDivisions(r.Context(), ListDivisionsServiceParams{
		Page: model.CursorParams{Limit: limit, Cursor: query.Get("cursor")},
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]DivisionResponse, 0, len(page.Items))
	for _, division := range page.Items {
		items = append(items, newDivisionResponse(division))
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]DivisionResponse]{
		Data:     items,
		Metadata: handler.NewPageMetadata(len(items), page.Total, page.NextCursor),
	})
}
