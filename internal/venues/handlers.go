package venues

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

// @Summary		List venues
// @Description	Paged by name: `limit` rows per page (default 10). Pass `metadata.next_cursor` back as `cursor` for the next page; it is null on the last page.
// @Tags			venues
// @Produce		json
// @Param			limit	query		int		false	"rows per page, 1-200 (default 10)"
// @Param			cursor	query		string	false	"metadata.next_cursor of the previous page"
// @Success		200		{object}	handler.SuccessResponse[[]venues.VenueResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403005 PERMISSION_DENIED"
// @Router			/venues [get]
func (h *Handler) ListVenues(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	limit, err := model.ParseLimit(query.Get("limit"))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	page, err := h.service.ListVenues(r.Context(), ListVenuesServiceParams{
		Page: model.CursorParams{Limit: limit, Cursor: query.Get("cursor")},
	})
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	items := make([]VenueResponse, 0, len(page.Items))
	for _, venue := range page.Items {
		items = append(items, newVenueResponse(venue))
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[[]VenueResponse]{
		Data:     items,
		Metadata: handler.NewPageMetadata(len(items), page.Total, page.NextCursor),
	})
}

// @Summary		Update a venue
// @Description	Sets `matches_per_night`, the most team matches the venue takes on one night over every division; null for no limit. Schedules above it get a `VENUE_OVER_CAPACITY` warning and nothing else changes.
// @Tags			venues
// @Accept			json
// @Produce		json
// @Param			id		path		string						true	"venue id (uuid)"
// @Param			body	body		venues.UpdateVenueRequest	true	"request body"
// @Success		200		{object}	handler.SuccessResponse[venues.VenueResponse]
// @Failure		400		{object}	handler.ErrorResponse	"400001 VALIDATION_FAILED"
// @Failure		401		{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID"
// @Failure		403		{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH | 403005 PERMISSION_DENIED"
// @Failure		404		{object}	handler.ErrorResponse	"404001 NOT_FOUND"
// @Security		CSRFToken
// @Router			/venues/{id} [patch]
func (h *Handler) UpdateVenueByID(w http.ResponseWriter, r *http.Request) {
	id, err := handler.ParsePathUUID(r, "id")
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}
	var body UpdateVenueRequest
	if err := h.DecodeJSON(w, r, &body); err != nil {
		h.ReturnWithError(w, r, handler.InvalidJSONBodyError(err))
		return
	}

	venue, err := h.service.UpdateVenueByID(r.Context(), id, UpdateVenueServiceParams(body))
	if err != nil {
		h.ReturnWithError(w, r, err)
		return
	}

	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[VenueResponse]{Data: newVenueResponse(*venue)})
}
