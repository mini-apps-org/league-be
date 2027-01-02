package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
)

type Handler struct {
	Config    *config.Config
	logger    *slog.Logger
	validator *validator.Validate
}

func New(cfg *config.Config, logger *slog.Logger) Handler {
	return Handler{
		Config:    cfg,
		logger:    logger,
		validator: requestValidator,
	}
}

// log and validate keep a zero Handler usable: one built without New logs to
// slog.Default() and validates with the shared requestValidator.
func (h *Handler) log() *slog.Logger {
	if h.logger == nil {
		return slog.Default()
	}
	return h.logger
}

func (h *Handler) validate() *validator.Validate {
	if h.validator == nil {
		return requestValidator
	}
	return h.validator
}

func (h *Handler) ReturnWithJSON(w http.ResponseWriter, statusCode int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)

	if statusCode == http.StatusNoContent {
		return
	}

	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The status is already on the wire, so logging is all that is left.
		h.log().Error("handler: encode response failed", "type", fmt.Sprintf("%T", v), "err", err)
	}
}

// maxBodyBytes caps a request body. These endpoints carry a handful of short
// strings, so anything larger is a mistake or an attempt to make us allocate.
const maxBodyBytes = 1 << 20

// DecodeJSON reads exactly one JSON object, rejects unknown fields so a mistyped field
// name fails loudly instead of being ignored, then checks dest's `validate` tags. The
// error is an *APIError, ready for ReturnWithError.
func (h *Handler) DecodeJSON(w http.ResponseWriter, r *http.Request, dest any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return InvalidJSONBodyError(err)
	}
	if err := decoder.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		return InvalidJSONBodyError(errors.New("body must contain a single JSON object"))
	}
	return h.validateRequest(dest)
}

func ContextWithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, config.ContextKeyUserID, userID)
}

func (h *Handler) ExtractUserIDFromContext(ctx context.Context) (string, bool) {
	userID, ok := ctx.Value(config.ContextKeyUserID).(string)
	return userID, ok && userID != ""
}
