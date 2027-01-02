package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

type Handler struct {
	handler.Handler
	service Service
}

func NewHandler(cfg *config.Config, logger *slog.Logger, service Service) Handler {
	return Handler{
		Handler: handler.New(cfg, logger),
		service: service,
	}
}

// loginErrorReason is the ?error= value on the redirect back to the SPA. A
// separate set from handler.ErrorCode — failed navigation, not a failed JSON
// call — and read by different frontend code.
type loginErrorReason string

const (
	reasonCancelled   loginErrorReason = "cancelled"    // user pressed Cancel at Google
	reasonLoginFailed loginErrorReason = "login_failed" // bad state, bad id_token, expired tx
	reasonServerError loginErrorReason = "server_error" // our fault
)

// Login starts the Google redirect flow.
//
//	@Summary		Start Google sign-in
//	@Description	Sets the sealed oauth_tx cookie and 302s to Google. Open this in the browser, not from Swagger UI's "Try it out" — it is a navigation, not an XHR.
//	@Tags			auth
//	@Success		302	"redirect to Google"
//	@Failure		302	"redirect to FRONTEND_URL/login?error=server_error"
//	@Router			/auth/google/login [get]
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	login, err := h.service.StartGoogleLogin(r.Context())
	if err != nil {
		h.redirectLoginFailure(w, r, reasonServerError, err)
		return
	}

	h.setOAuthTxCookie(w, login.OAuthTx)
	h.setNoStoreHeader(w)
	http.Redirect(w, r, login.AuthURL, http.StatusFound)
}

// CallbackLogin is where Google sends the user back.
//
//	@Summary		Google OAuth callback
//	@Description	Verifies state and the ID token, upserts the user, issues the sid + csrf cookies, then 302s to the frontend. Called by Google, never by the SPA.
//	@Tags			auth
//	@Param			code	query	string	true	"authorization code from Google"
//	@Param			state	query	string	true	"opaque state, must match the oauth_tx cookie"
//	@Param			error	query	string	false	"set by Google when the user cancels"
//	@Success		302		"redirect to FRONTEND_URL"
//	@Failure		302		"redirect to FRONTEND_URL/login?error=cancelled|login_failed|server_error"
//	@Router			/auth/google/callback [get]
func (h *Handler) CallbackLogin(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	oauthTx := h.getCookie(r, oauthTxCookie)
	h.clearCookie(w, oauthTxCookie)

	if reason := q.Get("error"); reason != "" {
		h.redirectLoginFailure(w, r, reasonCancelled, errors.New("google: "+reason))
		return
	}

	if q.Get("code") == "" || q.Get("state") == "" {
		h.redirectLoginFailure(w, r, reasonLoginFailed, errors.New("callback missing code or state"))
		return
	}

	login, err := h.service.CompleteLogin(r.Context(), CallbackInput{
		Code:    q.Get("code"),
		State:   q.Get("state"),
		OAuthTx: oauthTx,
	})
	switch {
	case errors.Is(err, ErrLoginRejected):
		h.redirectLoginFailure(w, r, reasonLoginFailed, err)
		return
	case err != nil:
		h.redirectLoginFailure(w, r, reasonServerError, err)
		return
	}

	csrfToken, err := common.RandomToken()
	if err != nil {
		h.redirectLoginFailure(w, r, reasonServerError, err)
		return
	}

	h.setSessionCookie(w, login.SessionID)
	h.setCSRFCookie(w, csrfToken)
	h.setNoStoreHeader(w)

	target := h.Config.AppBaseURL.Frontend
	if login.IsNewUser {
		target += "/onboarding"
	}
	http.Redirect(w, r, target, http.StatusFound)
}

// GetCurrentUser returns the signed-in user.
//
//	@Summary	Current user
//	@Tags		auth
//	@Produce	json
//	@Success	200	{object}	handler.SuccessResponse[auth.CurrentUserResponse]
//	@Failure	401	{object}	handler.ErrorResponse	"401001 SESSION_COOKIE_ABSENT | 401002 SESSION_INVALID | 401003 USER_NOT_IN_CONTEXT"
//	@Router		/me [get]
func (h *Handler) GetCurrentUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID, ok := h.ExtractUserIDFromContext(ctx)
	if !ok {
		h.ReturnWithError(w, r, handler.Error(handler.CodeNoUserInContext, errors.New("no user id in context")))
		return
	}

	user, err := h.service.GetUser(ctx, userID)
	switch {
	case errors.Is(err, ErrNoUser):
		// Deleted after RequireSession, its session removed first.
		h.ReturnWithError(w, r, handler.Error(handler.CodeSessionInvalid, err))
		return
	case err != nil:
		h.ReturnWithError(w, r, handler.Error(handler.CodeInternal, err))
		return
	}

	h.setNoStoreHeader(w)
	h.ReturnWithJSON(w, http.StatusOK, handler.SuccessResponse[CurrentUserResponse]{Data: CurrentUserResponse{
		User:        newUserResponse(&user.User),
		Roles:       user.Roles,
		Permissions: user.Permissions,
	}})
}

// Logout revokes this session.
//
//	@Summary		Sign out
//	@Description	Deletes the session row and clears the sid + csrf cookies. A user has one session, so this signs them out everywhere.
//	@Tags			auth
//	@Produce		json
//	@Success		204	"signed out"
//	@Failure		403	{object}	handler.ErrorResponse	"403001 CSRF_COOKIE_ABSENT | 403002 CSRF_TOKEN_MISMATCH"
//	@Failure		500	{object}	handler.ErrorResponse	"500001 INTERNAL"
//	@Security		CSRFToken
//	@Router			/auth/logout [post]
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Logout(r.Context(), h.getCookie(r, sessionCookie)); err != nil {
		h.ReturnWithError(w, r, handler.Error(handler.CodeInternal, err))
		return
	}

	h.clearCookie(w, sessionCookie)
	h.clearCookie(w, csrfCookie)
	h.setNoStoreHeader(w)
	h.ReturnWithJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) redirectLoginFailure(w http.ResponseWriter, r *http.Request, reason loginErrorReason, cause error) {
	slog.WarnContext(r.Context(), "auth: login failed", "reason", reason, "err", cause)

	h.setNoStoreHeader(w)
	target := h.Config.AppBaseURL.Frontend + "/login?" + url.Values{"error": {string(reason)}}.Encode()
	http.Redirect(w, r, target, http.StatusFound)
}

func (h *Handler) setNoStoreHeader(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
}

func (h *Handler) AuthenticateSession(ctx context.Context, sessionID string) (context.Context, error) {
	userID, err := h.service.GetSessionUserID(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return handler.ContextWithUserID(ctx, userID), nil
}
