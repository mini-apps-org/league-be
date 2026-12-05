package handler

import (
	"errors"
	"net/http"

	"github.com/nguyentanvinh/league-be/internal/platform/validation"
)

// DecodeAndValidateJSON decodes the body like DecodeJSON, runs the request's Normalise,
// then checks its validate tags. Every error it returns is an *APIError to serve as is.
func (h *Handler) DecodeAndValidateJSON(w http.ResponseWriter, r *http.Request, dest any) error {
	if err := h.DecodeJSON(w, r, dest); err != nil {
		return InvalidJSONBodyError(err)
	}
	if normaliser, ok := dest.(validation.Normaliser); ok {
		normaliser.Normalise()
	}
	return h.validateRequest(dest)
}

func (h *Handler) validateRequest(request any) error {
	if h.Validator == nil {
		return Error(CodeInternal, errors.New("handler: no validator; pass one to NewHandler"))
	}

	fieldErrors, err := h.Validator.ValidateStruct(request)
	if err != nil {
		return Error(CodeInternal, err)
	}
	if len(fieldErrors) > 0 {
		return ValidationError(fieldErrors, nil)
	}
	return nil
}
